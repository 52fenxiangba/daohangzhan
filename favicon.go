package main

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"html"
	"io"
	"net"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"sync"
	"time"
)

const (
	maxFaviconBytes = 512 * 1024
	maxHTMLScanSize = 128 * 1024
	faviconCacheTTL = 7 * 24 * time.Hour
	negCacheTTL     = 15 * time.Minute
)

var (
	reLinkTag       = regexp.MustCompile(`(?is)<link\b[^>]*>`)
	reAttrRel       = regexp.MustCompile(`(?is)\brel\s*=\s*(?:"([^"]*)"|'([^']*)'|([^\s>]+))`)
	reAttrHref      = regexp.MustCompile(`(?is)\bhref\s*=\s*(?:"([^"]*)"|'([^']*)'|([^\s>]+))`)
	reCacheFileName = regexp.MustCompile(`^[a-f0-9]{16,64}\.(ico|png|jpg|jpeg|gif|webp|svg)$`)
	reUnsafeSVG     = regexp.MustCompile(`(?is)<script\b|on[a-z]+\s*=|javascript:`)
)

// FaviconService 负责抓取目标平台真实 favicon/icon 并缓存到本地磁盘。
type FaviconService struct {
	cacheDir       string
	allowPrivateIP bool
	client         *http.Client

	mu       sync.Mutex
	inFlight map[string]chan struct{}
	negCache map[string]time.Time
}

func NewFaviconService(cacheDir string, allowPrivateIP bool) *FaviconService {
	svc := &FaviconService{
		cacheDir:       cacheDir,
		allowPrivateIP: allowPrivateIP,
		inFlight:       make(map[string]chan struct{}),
		negCache:       make(map[string]time.Time),
	}

	dialer := &net.Dialer{Timeout: 4 * time.Second}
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
				if isDisallowedIP(ip) {
					return nil, fmt.Errorf("拦截非公网目标地址: %s", ip.String())
				}
			}
			if len(ips) == 0 {
				return nil, errors.New("无法解析目标主机 IP")
			}
			return dialer.DialContext(ctx, network, net.JoinHostPort(ips[0].String(), port))
		},
		MaxIdleConns:       32,
		IdleConnTimeout:    30 * time.Second,
		DisableCompression: false,
	}

	svc.client = &http.Client{
		Timeout:   5 * time.Second,
		Transport: tr,
		CheckRedirect: func(req *http.Request, via []*http.Request) error {
			if len(via) >= 3 {
				return errors.New("重定向次数过多")
			}
			_, err := svc.validateTargetURL(req.URL.String())
			return err
		},
	}
	return svc
}

func isDisallowedIP(ip net.IP) bool {
	return ip.IsLoopback() ||
		ip.IsPrivate() ||
		ip.IsLinkLocalUnicast() ||
		ip.IsLinkLocalMulticast() ||
		ip.IsUnspecified() ||
		ip.IsMulticast()
}

func (f *FaviconService) validateTargetURL(rawURL string) (*url.URL, error) {
	u, err := url.Parse(strings.TrimSpace(rawURL))
	if err != nil {
		return nil, errors.New("网址格式无效")
	}
	if u.Scheme != "http" && u.Scheme != "https" {
		return nil, errors.New("仅支持 http/https 协议")
	}
	host := u.Hostname()
	if host == "" {
		return nil, errors.New("缺少有效主机名")
	}
	if !f.allowPrivateIP {
		if ip := net.ParseIP(host); ip != nil {
			if isDisallowedIP(ip) {
				return nil, errors.New("禁止请求内网或本地地址")
			}
		} else {
			ips, err := net.LookupIP(host)
			if err != nil || len(ips) == 0 {
				return nil, errors.New("域名解析失败")
			}
			for _, ip := range ips {
				if isDisallowedIP(ip) {
					return nil, errors.New("目标域名解析到非公网地址")
				}
			}
		}
	}
	return u, nil
}

func cacheKeyForURL(raw string) string {
	u, err := url.Parse(strings.TrimSpace(raw))
	norm := strings.ToLower(strings.TrimSpace(raw))
	if err == nil && u.Host != "" {
		norm = strings.ToLower(u.Scheme + "://" + u.Host)
	}
	sum := sha256.Sum256([]byte(norm))
	return hex.EncodeToString(sum[:])[:24]
}

func cacheKeyExact(raw string) string {
	sum := sha256.Sum256([]byte(strings.TrimSpace(raw)))
	return hex.EncodeToString(sum[:])[:24]
}

func (f *FaviconService) findCachedFile(key string) (string, string, bool) {
	if f.cacheDir == "" {
		return "", "", false
	}
	exts := []string{"ico", "png", "svg", "jpg", "jpeg", "gif", "webp"}
	for _, ext := range exts {
		name := key + "." + ext
		full := filepath.Join(f.cacheDir, name)
		info, err := os.Stat(full)
		if err == nil && !info.IsDir() && info.Size() > 0 && time.Since(info.ModTime()) < faviconCacheTTL {
			return name, mimeByExt(ext), true
		}
	}
	return "", "", false
}

func (f *FaviconService) removeCachedVariants(key string) {
	if f.cacheDir == "" {
		return
	}
	for _, ext := range []string{"ico", "png", "svg", "jpg", "jpeg", "gif", "webp"} {
		_ = os.Remove(filepath.Join(f.cacheDir, key+"."+ext))
	}
}

func (f *FaviconService) writeCachedFile(key, ext string, data []byte) (string, error) {
	if f.cacheDir == "" {
		return "", nil
	}
	if err := os.MkdirAll(f.cacheDir, 0o755); err != nil {
		return "", err
	}
	f.removeCachedVariants(key)
	name := key + "." + ext
	full := filepath.Join(f.cacheDir, name)
	tmp := full + ".tmp"
	if err := os.WriteFile(tmp, data, 0o644); err != nil {
		return "", err
	}
	if err := os.Rename(tmp, full); err != nil {
		return "", err
	}
	return name, nil
}

// FetchForURL 获取目标站点主域的真实 favicon，支持三级回退与本地缓存。
func (f *FaviconService) FetchForURL(siteURL string, force bool) (cacheFile string, contentType string, sourceURL string, err error) {
	u, err := f.validateTargetURL(siteURL)
	if err != nil {
		return "", "", "", err
	}
	key := cacheKeyForURL(siteURL)

	if !force {
		if name, ct, ok := f.findCachedFile(key); ok {
			return name, ct, "cache", nil
		}
	}

	// 同 key 并发合并
	f.mu.Lock()
	if !force {
		if until, ok := f.negCache[key]; ok && time.Now().Before(until) {
			f.mu.Unlock()
			return "", "", "", errors.New("近期抓取失败（负缓存命中）")
		}
	} else {
		delete(f.negCache, key)
	}
	if ch, busy := f.inFlight[key]; busy {
		f.mu.Unlock()
		<-ch
		if name, ct, ok := f.findCachedFile(key); ok {
			return name, ct, "cache", nil
		}
		return "", "", "", errors.New("并发抓取未获取到有效图标")
	}
	ch := make(chan struct{})
	f.inFlight[key] = ch
	f.mu.Unlock()

	defer func() {
		f.mu.Lock()
		delete(f.inFlight, key)
		close(ch)
		f.mu.Unlock()
	}()

	// 1. 一级探测: scheme://host/favicon.ico
	rootIconURL := fmt.Sprintf("%s://%s/favicon.ico", u.Scheme, u.Host)
	if data, ext, ct, ok := f.downloadValidImage(rootIconURL); ok {
		name, werr := f.writeCachedFile(key, ext, data)
		if werr != nil {
			return "", "", "", werr
		}
		return name, ct, rootIconURL, nil
	}

	// 2. 二级探测: 解析目标页面 HTML 中的 <link rel="...icon...">；若是 RSS/API 子路径无结果则回退探测主域首页
	candidates := f.discoverHTMLIcons(u.String())
	if len(candidates) == 0 && (u.Path != "" && u.Path != "/" || u.RawQuery != "") {
		rootPageURL := fmt.Sprintf("%s://%s/", u.Scheme, u.Host)
		candidates = f.discoverHTMLIcons(rootPageURL)
	}
	for _, cand := range candidates {
		if data, ext, ct, ok := f.downloadValidImage(cand); ok {
			name, werr := f.writeCachedFile(key, ext, data)
			if werr != nil {
				return "", "", "", werr
			}
			return name, ct, cand, nil
		}
	}

	f.mu.Lock()
	f.negCache[key] = time.Now().Add(negCacheTTL)
	f.mu.Unlock()
	return "", "", "", errors.New("未能从目标平台获取到有效图标")
}

// FetchDirectIcon 抓取指定的图标直链并缓存到本地。
func (f *FaviconService) FetchDirectIcon(iconURL string) (cacheFile string, contentType string, err error) {
	if _, err := f.validateTargetURL(iconURL); err != nil {
		return "", "", err
	}
	key := cacheKeyExact(iconURL)
	if name, ct, ok := f.findCachedFile(key); ok {
		return name, ct, nil
	}
	data, ext, ct, ok := f.downloadValidImage(iconURL)
	if !ok {
		return "", "", errors.New("指定图标地址未返回有效图像")
	}
	name, err := f.writeCachedFile(key, ext, data)
	if err != nil {
		return "", "", err
	}
	return name, ct, nil
}

func (f *FaviconService) ReadCachedFile(fileName string) ([]byte, string, bool) {
	if f.cacheDir == "" || !reCacheFileName.MatchString(fileName) {
		return nil, "", false
	}
	full := filepath.Join(f.cacheDir, fileName)
	data, err := os.ReadFile(full)
	if err != nil || len(data) == 0 {
		return nil, "", false
	}
	ext := strings.TrimPrefix(strings.ToLower(filepath.Ext(fileName)), ".")
	return data, mimeByExt(ext), true
}

func (f *FaviconService) doBrowserGet(targetURL string, accept string, limit int64) ([]byte, string, int, error) {
	if _, err := f.validateTargetURL(targetURL); err != nil {
		return nil, "", 0, err
	}
	req, err := http.NewRequest(http.MethodGet, targetURL, nil)
	if err != nil {
		return nil, "", 0, err
	}
	req.Header.Set("User-Agent", "Mozilla/5.0 (Windows NT 10.0; Win64; x64) AppleWebKit/537.36 (KHTML, like Gecko) Chrome/131.0.0.0 Safari/537.36")
	req.Header.Set("Accept", accept)
	req.Header.Set("Accept-Language", "zh-CN,zh;q=0.9,en;q=0.8")

	resp, err := f.client.Do(req)
	if err != nil {
		return nil, "", 0, err
	}
	defer resp.Body.Close()
	body, err := io.ReadAll(io.LimitReader(resp.Body, limit))
	if err != nil {
		return nil, "", resp.StatusCode, err
	}
	return body, resp.Header.Get("Content-Type"), resp.StatusCode, nil
}

func (f *FaviconService) downloadValidImage(iconURL string) ([]byte, string, string, bool) {
	body, ct, status, err := f.doBrowserGet(iconURL, "image/avif,image/webp,image/apng,image/svg+xml,image/*,*/*;q=0.8", maxFaviconBytes)
	if err != nil || status < 200 || status >= 300 || len(body) == 0 {
		return nil, "", "", false
	}
	ext, mime, ok := detectImageFormat(body, ct)
	if !ok {
		return nil, "", "", false
	}
	return body, ext, mime, true
}

func (f *FaviconService) discoverHTMLIcons(pageURL string) []string {
	body, _, status, err := f.doBrowserGet(pageURL, "text/html,application/xhtml+xml;q=0.9,*/*;q=0.8", maxHTMLScanSize)
	if err != nil || status < 200 || status >= 400 || len(body) == 0 {
		return nil
	}
	base, err := url.Parse(pageURL)
	if err != nil {
		return nil
	}
	links := reLinkTag.FindAllString(string(body), 40)
	var out []string
	seen := make(map[string]struct{})
	for _, tag := range links {
		rel := strings.ToLower(extractAttr(tag, reAttrRel))
		if !strings.Contains(rel, "icon") {
			continue
		}
		href := strings.TrimSpace(html.UnescapeString(extractAttr(tag, reAttrHref)))
		if href == "" || strings.HasPrefix(strings.ToLower(href), "data:") {
			continue
		}
		parsed, err := base.Parse(href)
		if err != nil || (parsed.Scheme != "http" && parsed.Scheme != "https") {
			continue
		}
		abs := parsed.String()
		if _, dup := seen[abs]; !dup {
			seen[abs] = struct{}{}
			out = append(out, abs)
		}
		if len(out) >= 5 {
			break
		}
	}
	return out
}

func extractAttr(tag string, re *regexp.Regexp) string {
	m := re.FindStringSubmatch(tag)
	if len(m) < 4 {
		return ""
	}
	for i := 1; i <= 3; i++ {
		if m[i] != "" {
			return m[i]
		}
	}
	return ""
}

func detectImageFormat(data []byte, headerCT string) (ext string, mime string, ok bool) {
	if len(data) < 4 {
		return "", "", false
	}
	// ICO / CUR
	if len(data) >= 4 && data[0] == 0x00 && data[1] == 0x00 && (data[2] == 0x01 || data[2] == 0x02) && data[3] == 0x00 {
		return "ico", "image/x-icon", true
	}
	// PNG
	if len(data) >= 8 && bytes.Equal(data[:8], []byte{0x89, 0x50, 0x4E, 0x47, 0x0D, 0x0A, 0x1A, 0x0A}) {
		return "png", "image/png", true
	}
	// JPEG
	if len(data) >= 3 && data[0] == 0xFF && data[1] == 0xD8 && data[2] == 0xFF {
		return "jpg", "image/jpeg", true
	}
	// GIF
	if len(data) >= 6 && (bytes.HasPrefix(data, []byte("GIF87a")) || bytes.HasPrefix(data, []byte("GIF89a"))) {
		return "gif", "image/gif", true
	}
	// WEBP
	if len(data) >= 12 && bytes.Equal(data[:4], []byte("RIFF")) && bytes.Equal(data[8:12], []byte("WEBP")) {
		return "webp", "image/webp", true
	}
	// SVG (严格过滤脚本事件防 XSS)
	head := strings.ToLower(strings.TrimSpace(string(data[:minInt(len(data), 512)])))
	if strings.Contains(head, "<svg") && (strings.Contains(strings.ToLower(headerCT), "svg") || strings.HasPrefix(head, "<svg") || strings.HasPrefix(head, "<?xml")) {
		if reUnsafeSVG.Match(data) {
			return "", "", false
		}
		return "svg", "image/svg+xml", true
	}
	return "", "", false
}

func mimeByExt(ext string) string {
	switch ext {
	case "ico":
		return "image/x-icon"
	case "png":
		return "image/png"
	case "jpg", "jpeg":
		return "image/jpeg"
	case "gif":
		return "image/gif"
	case "webp":
		return "image/webp"
	case "svg":
		return "image/svg+xml"
	default:
		return "application/octet-stream"
	}
}

func minInt(a, b int) int {
	if a < b {
		return a
	}
	return b
}

func renderFallbackFaviconSVG(text, bgHex string) []byte {
	if !isSafeHexColor(bgHex) {
		bgHex = "#20c4ab"
	}
	label := strings.TrimSpace(text)
	if label == "" {
		label = "站"
	}
	fontSize := 30
	if len([]rune(label)) >= 2 {
		fontSize = 23
	}
	svg := fmt.Sprintf(
		`<svg xmlns="http://www.w3.org/2000/svg" width="64" height="64" viewBox="0 0 64 64">`+
			`<rect width="64" height="64" rx="14" fill="%s"/>`+
			`<text x="32" y="34" dominant-baseline="central" text-anchor="middle" fill="#ffffff" font-family="PingFang SC,Microsoft YaHei,sans-serif" font-size="%d" font-weight="700">%s</text>`+
			`</svg>`,
		bgHex, fontSize, html.EscapeString(label),
	)
	return []byte(svg)
}

func writeImageResponse(w http.ResponseWriter, data []byte, contentType string) {
	w.Header().Set("Content-Type", contentType)
	w.Header().Set("X-Content-Type-Options", "nosniff")
	w.Header().Set("Cache-Control", "public, max-age=86400")
	if strings.Contains(contentType, "svg") {
		w.Header().Set("Content-Security-Policy", "default-src 'none'; style-src 'unsafe-inline'")
	}
	_, _ = w.Write(data)
}

func (a *App) handleSiteFavicon(w http.ResponseWriter, r *http.Request) {
	idStr := r.PathValue("id")
	id, err := strconv.Atoi(idStr)
	if err != nil || id <= 0 {
		http.NotFound(w, r)
		return
	}
	site, ok := a.store.SiteByID(id)
	if !ok {
		http.NotFound(w, r)
		return
	}

	// 1. 若配置了本地缓存路径 /favicon-cache/<file>
	if strings.HasPrefix(site.IconURL, "/favicon-cache/") {
		fname := strings.TrimPrefix(site.IconURL, "/favicon-cache/")
		if data, ct, ok := a.favicon.ReadCachedFile(fname); ok {
			writeImageResponse(w, data, ct)
			return
		}
	}

	// 2. 若配置了外部自定义 IconURL
	if site.IconURL != "" && isSafeHTTPURL(site.IconURL) {
		if fname, _, err := a.favicon.FetchDirectIcon(site.IconURL); err == nil {
			if data, ct, ok := a.favicon.ReadCachedFile(fname); ok {
				writeImageResponse(w, data, ct)
				return
			}
		}
	}

	// 3. 自动抓取目标站主域真实 ICO
	if fname, _, _, err := a.favicon.FetchForURL(site.URL, false); err == nil {
		if data, ct, ok := a.favicon.ReadCachedFile(fname); ok {
			writeImageResponse(w, data, ct)
			return
		}
	}

	// 4. 高清彩色 SVG 兜底
	writeImageResponse(w, renderFallbackFaviconSVG(site.IconText, site.IconBg), "image/svg+xml; charset=utf-8")
}

func (a *App) handleFaviconCache(w http.ResponseWriter, r *http.Request) {
	fname := r.PathValue("file")
	data, ct, ok := a.favicon.ReadCachedFile(fname)
	if !ok {
		http.NotFound(w, r)
		return
	}
	writeImageResponse(w, data, ct)
}

func (a *App) handleToolFavicon(w http.ResponseWriter, r *http.Request) {
	id := strings.TrimSpace(r.PathValue("id"))
	tool, ok := a.store.ToolByID(id)
	if !ok {
		http.NotFound(w, r)
		return
	}
	if strings.HasPrefix(tool.IconURL, "/favicon-cache/") {
		fname := strings.TrimPrefix(tool.IconURL, "/favicon-cache/")
		if data, ct, ok := a.favicon.ReadCachedFile(fname); ok {
			writeImageResponse(w, data, ct)
			return
		}
	}
	if tool.IconURL != "" && isSafeHTTPURL(tool.IconURL) {
		if fname, _, err := a.favicon.FetchDirectIcon(tool.IconURL); err == nil {
			if data, ct, ok := a.favicon.ReadCachedFile(fname); ok {
				writeImageResponse(w, data, ct)
				return
			}
		}
	}
	if isSafeHTTPURL(tool.URL) {
		if fname, _, _, err := a.favicon.FetchForURL(tool.URL, false); err == nil {
			if data, ct, ok := a.favicon.ReadCachedFile(fname); ok {
				writeImageResponse(w, data, ct)
				return
			}
		}
	}
	runes := []rune(strings.TrimSpace(tool.Name))
	label := "工"
	if len(runes) > 0 {
		label = string(runes[:1])
	}
	writeImageResponse(w, renderFallbackFaviconSVG(label, "#20c4ab"), "image/svg+xml; charset=utf-8")
}

func (a *App) serveIconByMeta(w http.ResponseWriter, iconURL, targetURL, fallbackName, fallbackBg string) {
	if strings.HasPrefix(iconURL, "/favicon-cache/") {
		fname := strings.TrimPrefix(iconURL, "/favicon-cache/")
		if data, ct, ok := a.favicon.ReadCachedFile(fname); ok {
			writeImageResponse(w, data, ct)
			return
		}
	}
	if strings.HasPrefix(iconURL, "/favicon/") {
		if sid, err := strconv.Atoi(strings.TrimPrefix(iconURL, "/favicon/")); err == nil && sid > 0 {
			if site, ok := a.store.SiteByID(sid); ok {
				if strings.HasPrefix(site.IconURL, "/favicon-cache/") {
					if data, ct, ok2 := a.favicon.ReadCachedFile(strings.TrimPrefix(site.IconURL, "/favicon-cache/")); ok2 {
						writeImageResponse(w, data, ct)
						return
					}
				}
				if targetURL == "" {
					targetURL = site.URL
				}
			}
		}
	}
	if iconURL != "" && isSafeHTTPURL(iconURL) {
		if fname, _, err := a.favicon.FetchDirectIcon(iconURL); err == nil {
			if data, ct, ok := a.favicon.ReadCachedFile(fname); ok {
				writeImageResponse(w, data, ct)
				return
			}
		}
	}
	if targetURL != "" && isSafeHTTPURL(targetURL) {
		if fname, _, _, err := a.favicon.FetchForURL(targetURL, false); err == nil {
			if data, ct, ok := a.favicon.ReadCachedFile(fname); ok {
				writeImageResponse(w, data, ct)
				return
			}
		}
	}
	runes := []rune(strings.TrimSpace(fallbackName))
	label := "源"
	if len(runes) > 0 {
		label = string(runes[:1])
	}
	writeImageResponse(w, renderFallbackFaviconSVG(label, fallbackBg), "image/svg+xml; charset=utf-8")
}

func (a *App) handleChannelFavicon(w http.ResponseWriter, r *http.Request) {
	id, err := strconv.Atoi(strings.TrimSpace(r.PathValue("id")))
	if err != nil || id <= 0 {
		http.NotFound(w, r)
		return
	}
	ch, ok := a.store.ResourceChannelByID(id)
	if !ok {
		http.NotFound(w, r)
		return
	}
	targetURL := ch.SourceURL
	iconURL := ch.IconURL
	if targetURL == "" || iconURL == "" {
		if src, found := a.store.CrawlSourceByName(ch.Name); found {
			if targetURL == "" {
				targetURL = src.URL
			}
			if iconURL == "" {
				iconURL = src.IconURL
			}
		}
	}
	bg := "#20c4ab"
	if ch.Mode == "third_party" {
		bg = "#087ee1"
	}
	a.serveIconByMeta(w, iconURL, targetURL, ch.Name, bg)
}

func (a *App) handleCrawlerFavicon(w http.ResponseWriter, r *http.Request) {
	id, err := strconv.Atoi(strings.TrimSpace(r.PathValue("id")))
	if err != nil || id <= 0 {
		http.NotFound(w, r)
		return
	}
	src, ok := a.store.CrawlSourceByID(id)
	if !ok {
		http.NotFound(w, r)
		return
	}
	a.serveIconByMeta(w, src.IconURL, src.URL, src.Name, "#0ea5e9")
}

// WarmupCrawlSources 异步并发抓取全部资源采集源的真实 ICO 并持久化缓存路径。
func (a *App) WarmupCrawlSources() {
	sources := a.store.CrawlSources()
	go func() {
		for _, src := range sources {
			if !isSafeHTTPURL(src.URL) {
				continue
			}
			if fname, _, _, err := a.favicon.FetchForURL(src.URL, true); err == nil && fname != "" {
				_ = a.store.UpdateCrawlSourceIconURL(src.ID, "/favicon-cache/"+fname)
			}
		}
	}()
}

// WarmupSites 异步并发预抓取未缓存站点的平台 ICO，单次最多启动 6 个工作协程。
func (f *FaviconService) WarmupSites(sites []Site) {
	go func() {
		jobs := make(chan Site, len(sites))
		for _, s := range sites {
			if s.IconURL == "" && s.URL != "" {
				jobs <- s
			}
		}
		close(jobs)

		workers := 6
		var wg sync.WaitGroup
		for i := 0; i < workers; i++ {
			wg.Add(1)
			go func() {
				defer wg.Done()
				for s := range jobs {
					_, _, _, _ = f.FetchForURL(s.URL, false)
				}
			}()
		}
		wg.Wait()
	}()
}
