package main

import (
	"bytes"
	"context"
	"crypto/hmac"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strings"
	"sync"
	"time"
)

const (
	maxMediaUploadBytes = 8 * 1024 * 1024
)

var reSafeMediaFile = regexp.MustCompile(`^[a-f0-9]{16,64}\.(png|jpg|jpeg|gif|webp)$`)

// UploadResult 表示 R2 或本地降级媒体上传结果。
type UploadResult struct {
	Storage     string `json:"storage"` // "r2" | "local"
	Key         string `json:"key"`
	URL         string `json:"url"`
	Size        int    `json:"size"`
	ContentType string `json:"content_type"`
	R2Error     string `json:"r2_error,omitempty"`
}

// MediaStorageService 负责图片魔数校验、本地降级缓存以及 Cloudflare R2 (S3v4) 自动上传。
type MediaStorageService struct {
	mediaDir       string
	store          *Store
	allowPrivateIP bool
	client         *http.Client

	mu       sync.Mutex
	urlCache map[string]UploadResult
}

func NewMediaStorageService(mediaDir string, store *Store, allowPrivateIP bool) *MediaStorageService {
	svc := &MediaStorageService{
		mediaDir:       mediaDir,
		store:          store,
		allowPrivateIP: allowPrivateIP,
		urlCache:       make(map[string]UploadResult),
	}

	dialer := &net.Dialer{Timeout: 6 * time.Second}
	tr := &http.Transport{
		DialContext: func(ctx context.Context, network, addr string) (net.Conn, error) {
			if svc.allowPrivateIP {
				return dialer.DialContext(ctx, network, addr)
			}
			host, port, err := net.SplitHostPort(addr)
			if err != nil {
				return nil, err
			}
			ips, err := net.DefaultResolver.LookupIP(ctx, "ip", host)
			if err != nil {
				return nil, err
			}
			for _, ip := range ips {
				if isCrawlerDisallowedIP(ip) {
					return nil, fmt.Errorf("拦截非公网图片地址: %s", ip.String())
				}
			}
			if len(ips) == 0 {
				return nil, errors.New("无法解析图片主机 IP")
			}
			return dialer.DialContext(ctx, network, net.JoinHostPort(ips[0].String(), port))
		},
		MaxIdleConns:    16,
		IdleConnTimeout: 30 * time.Second,
	}

	svc.client = &http.Client{
		Timeout:   15 * time.Second,
		Transport: tr,
	}
	return svc
}

func detectImageByMagic(data []byte) (ext string, contentType string, ok bool) {
	if len(data) < 8 {
		return "", "", false
	}
	if bytes.HasPrefix(data, []byte{0x89, 0x50, 0x4E, 0x47, 0x0D, 0x0A, 0x1A, 0x0A}) {
		return "png", "image/png", true
	}
	if bytes.HasPrefix(data, []byte{0xFF, 0xD8, 0xFF}) {
		return "jpg", "image/jpeg", true
	}
	if bytes.HasPrefix(data, []byte("GIF87a")) || bytes.HasPrefix(data, []byte("GIF89a")) {
		return "gif", "image/gif", true
	}
	if len(data) >= 12 && bytes.Equal(data[0:4], []byte("RIFF")) && bytes.Equal(data[8:12], []byte("WEBP")) {
		return "webp", "image/webp", true
	}
	return "", "", false
}

func r2Configured(cfg R2Config) bool {
	if !cfg.Enabled {
		return false
	}
	hasEndpoint := strings.TrimSpace(cfg.Endpoint) != "" || strings.TrimSpace(cfg.AccountID) != ""
	return hasEndpoint &&
		strings.TrimSpace(cfg.Bucket) != "" &&
		strings.TrimSpace(cfg.AccessKeyID) != "" &&
		strings.TrimSpace(cfg.SecretAccessKey) != "" &&
		isSafeHTTPURL(strings.TrimSpace(cfg.PublicBaseURL))
}

// UploadBytes 校验真实图片字节并自动上传至 Cloudflare R2（未配置或禁用 R2 时自动降级本地 /media/）。
func (m *MediaStorageService) UploadBytes(ctx context.Context, data []byte, _ string) (UploadResult, error) {
	if len(data) == 0 {
		return UploadResult{}, errors.New("图片内容为空")
	}
	if len(data) > maxMediaUploadBytes {
		return UploadResult{}, errors.New("图片体积超过 8MB 限制")
	}
	ext, ct, ok := detectImageByMagic(data)
	if !ok {
		return UploadResult{}, errors.New("仅支持 PNG / JPG / GIF / WEBP 图片格式")
	}

	sum := sha256.Sum256(data)
	hashHex := hex.EncodeToString(sum[:])[:24]
	fileName := hashHex + "." + ext

	var cfg R2Config
	if m.store != nil {
		cfg = m.store.Settings().R2
	}

	var r2Err string
	if ctx.Value(imagePolicy{}) != "local" && r2Configured(cfg) {
		prefix := strings.Trim(strings.TrimSpace(cfg.KeyPrefix), "/")
		if prefix == "" {
			prefix = "nav-media"
		}
		key := fmt.Sprintf("%s/%s/%s", prefix, time.Now().Format("200601"), fileName)
		if err := m.putObjectR2(ctx, cfg, key, ct, data); err == nil {
			pubURL := strings.TrimRight(strings.TrimSpace(cfg.PublicBaseURL), "/") + "/" + key
			return UploadResult{
				Storage:     "r2",
				Key:         key,
				URL:         pubURL,
				Size:        len(data),
				ContentType: ct,
			}, nil
		} else {
			r2Err = err.Error()
		}
	}

	if ctx.Value(imagePolicy{}) == "strict" {
		if r2Err == "" {
			r2Err = "未启用或配置不完整"
		}
		return UploadResult{}, fmt.Errorf("仅 R2 模式上传失败，未保存到本地：%s", r2Err)
	}
	// 本地媒体目录降级存储
	if m.mediaDir != "" {
		if err := os.MkdirAll(m.mediaDir, 0o755); err != nil {
			return UploadResult{}, fmt.Errorf("创建本地媒体目录失败: %w", err)
		}
		targetPath := filepath.Join(m.mediaDir, fileName)
		if _, err := os.Stat(targetPath); os.IsNotExist(err) {
			if err := os.WriteFile(targetPath, data, 0o644); err != nil {
				return UploadResult{}, fmt.Errorf("写入本地媒体失败: %w", err)
			}
		}
	}
	return UploadResult{
		Storage:     "local",
		Key:         fileName,
		URL:         "/media/" + fileName,
		Size:        len(data),
		ContentType: ct,
		R2Error:     r2Err,
	}, nil
}

// MirrorImageURL 下载远程图片并自动上传至 R2（或本地 /media/），带 URL 去重缓存。
func (m *MediaStorageService) MirrorImageURL(ctx context.Context, rawURL, referer string) (UploadResult, error) {
	u, err := url.Parse(strings.TrimSpace(rawURL))
	if err != nil || (u.Scheme != "http" && u.Scheme != "https") || u.Hostname() == "" {
		return UploadResult{}, errors.New("图片网址无效")
	}
	if !m.allowPrivateIP {
		host := strings.ToLower(u.Hostname())
		if ip := net.ParseIP(host); ip != nil {
			if isCrawlerDisallowedIP(ip) {
				return UploadResult{}, errors.New("禁止拉取内网图片地址")
			}
		} else {
			ips, err := net.LookupIP(host)
			if err != nil || len(ips) == 0 {
				return UploadResult{}, errors.New("图片域名解析失败")
			}
			for _, ip := range ips {
				if isCrawlerDisallowedIP(ip) {
					return UploadResult{}, errors.New("图片域名指向非公网地址")
				}
			}
		}
	}

	mode, _ := ctx.Value(imagePolicy{}).(string)
	key := mode + "|" + u.String()
	if m.store != nil {
		cfg := m.store.Settings().R2
		key = fmt.Sprintf("%t|%s|%s|%s|%s|%s|%s", cfg.Enabled, cfg.AccountID, cfg.Endpoint, cfg.Bucket, cfg.PublicBaseURL, cfg.KeyPrefix, key)
	}
	m.mu.Lock()
	if cached, ok := m.urlCache[key]; ok {
		m.mu.Unlock()
		return cached, nil
	}
	m.mu.Unlock()

	referers := buildImageReferers(u, referer)
	var data []byte
	var contentType string
	var lastErr error
	for _, ref := range referers {
		req, err := http.NewRequestWithContext(ctx, http.MethodGet, u.String(), nil)
		if err != nil {
			return UploadResult{}, err
		}
		req.Header.Set("User-Agent", "Mozilla/5.0 (Windows NT 10.0; Win64; x64) AppleWebKit/537.36 (KHTML, like Gecko) Chrome/131.0.0.0 Safari/537.36")
		req.Header.Set("Accept", "image/avif,image/webp,image/png,image/jpeg,image/gif,*/*;q=0.8")
		req.Header.Set("Accept-Language", "zh-CN,zh;q=0.9,en;q=0.8")
		if ref != "" {
			req.Header.Set("Referer", ref)
		}

		resp, err := m.store.outbound(m.client, req, "image")
		if err != nil {
			lastErr = err
			continue
		}
		if resp.StatusCode >= 200 && resp.StatusCode < 400 {
			contentType = resp.Header.Get("Content-Type")
			data, err = io.ReadAll(io.LimitReader(resp.Body, maxMediaUploadBytes+1))
			_ = resp.Body.Close()
			if err != nil {
				lastErr = err
				continue
			}
			lastErr = nil
			break
		}
		status := resp.StatusCode
		_ = resp.Body.Close()
		lastErr = fmt.Errorf("图片请求返回 HTTP %d", status)
		if status != http.StatusUnauthorized && status != http.StatusForbidden && status != http.StatusUnavailableForLegalReasons && status != 567 {
			return UploadResult{}, lastErr
		}
	}
	if lastErr != nil {
		return UploadResult{}, lastErr
	}
	if len(data) > maxMediaUploadBytes {
		return UploadResult{}, errors.New("远程图片超过 8MB 限制")
	}

	res, err := m.UploadBytes(ctx, data, contentType)
	if err != nil {
		return UploadResult{}, err
	}
	m.mu.Lock()
	if len(m.urlCache) > 2000 {
		m.urlCache = make(map[string]UploadResult)
	}
	if res.R2Error == "" {
		m.urlCache[key] = res
	}
	m.mu.Unlock()
	return res, nil
}

// putObjectR2 使用标准库纯手工 AWS Signature V4 (S3 PUT) 上传到 Cloudflare R2。
func (m *MediaStorageService) putObjectR2(ctx context.Context, cfg R2Config, key, contentType string, body []byte) error {
	endpoint := strings.TrimSpace(cfg.Endpoint)
	if endpoint == "" {
		endpoint = fmt.Sprintf("https://%s.r2.cloudflarestorage.com", strings.TrimSpace(cfg.AccountID))
	}
	endpoint = strings.TrimRight(endpoint, "/")
	baseU, err := url.Parse(endpoint)
	if err != nil || baseU.Host == "" {
		return errors.New("R2 Endpoint 配置无效")
	}

	bucket := strings.Trim(strings.TrimSpace(cfg.Bucket), "/")
	cleanKey := strings.TrimLeft(key, "/")
	reqPath := "/" + bucket + "/" + escapeS3Path(cleanKey)
	targetURL := baseU.Scheme + "://" + baseU.Host + reqPath

	now := time.Now().UTC()
	amzDate := now.Format("20060102T150405Z")
	dateStamp := now.Format("20060102")
	region := "auto"
	service := "s3"

	payloadSum := sha256.Sum256(body)
	payloadHash := hex.EncodeToString(payloadSum[:])

	headers := map[string]string{
		"content-type":         contentType,
		"host":                 baseU.Host,
		"x-amz-content-sha256": payloadHash,
		"x-amz-date":           amzDate,
	}
	headerKeys := make([]string, 0, len(headers))
	for k := range headers {
		headerKeys = append(headerKeys, k)
	}
	sort.Strings(headerKeys)

	var canonHeaders strings.Builder
	for _, k := range headerKeys {
		canonHeaders.WriteString(k)
		canonHeaders.WriteByte(':')
		canonHeaders.WriteString(strings.TrimSpace(headers[k]))
		canonHeaders.WriteByte('\n')
	}
	signedHeaders := strings.Join(headerKeys, ";")

	canonicalReq := strings.Join([]string{
		http.MethodPut,
		reqPath,
		"",
		canonHeaders.String(),
		signedHeaders,
		payloadHash,
	}, "\n")

	canonSum := sha256.Sum256([]byte(canonicalReq))
	scope := fmt.Sprintf("%s/%s/%s/aws4_request", dateStamp, region, service)
	stringToSign := strings.Join([]string{
		"AWS4-HMAC-SHA256",
		amzDate,
		scope,
		hex.EncodeToString(canonSum[:]),
	}, "\n")

	kDate := hmacSHA256([]byte("AWS4"+strings.TrimSpace(cfg.SecretAccessKey)), dateStamp)
	kRegion := hmacSHA256(kDate, region)
	kService := hmacSHA256(kRegion, service)
	kSigning := hmacSHA256(kService, "aws4_request")
	signature := hex.EncodeToString(hmacSHA256(kSigning, stringToSign))

	authHeader := fmt.Sprintf(
		"AWS4-HMAC-SHA256 Credential=%s/%s, SignedHeaders=%s, Signature=%s",
		strings.TrimSpace(cfg.AccessKeyID),
		scope,
		signedHeaders,
		signature,
	)

	req, err := http.NewRequestWithContext(ctx, http.MethodPut, targetURL, bytes.NewReader(body))
	if err != nil {
		return err
	}
	req.Header.Set("Content-Type", contentType)
	req.Header.Set("x-amz-content-sha256", payloadHash)
	req.Header.Set("x-amz-date", amzDate)
	req.Header.Set("Authorization", authHeader)

	resp, err := m.client.Do(req)
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		errBody, _ := io.ReadAll(io.LimitReader(resp.Body, 512))
		return fmt.Errorf("R2 上传返回 HTTP %d: %s", resp.StatusCode, strings.TrimSpace(string(errBody)))
	}
	return nil
}

func hmacSHA256(key []byte, data string) []byte {
	mac := hmac.New(sha256.New, key)
	mac.Write([]byte(data))
	return mac.Sum(nil)
}

func buildImageReferers(u *url.URL, explicit string) []string {
	var list []string
	seen := make(map[string]bool, 4)
	add := func(v string) {
		if seen[v] {
			return
		}
		seen[v] = true
		list = append(list, v)
	}
	if isSafeHTTPURL(explicit) {
		add(strings.TrimSpace(explicit))
	}
	host := u.Hostname()
	parts := strings.Split(host, ".")
	if len(parts) >= 3 {
		rootHost := strings.Join(parts[len(parts)-2:], ".")
		add(u.Scheme + "://www." + rootHost + "/")
	}
	add(u.Scheme + "://" + u.Host + "/")
	add("")
	return list
}

func escapeS3Path(p string) string {
	parts := strings.Split(p, "/")
	for i, seg := range parts {
		parts[i] = strings.ReplaceAll(url.PathEscape(seg), "+", "%20")
	}
	return strings.Join(parts, "/")
}
