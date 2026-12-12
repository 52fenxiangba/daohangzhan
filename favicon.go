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
	"regexp"
	"strconv"
	"strings"
	"sync"
	"time"
)

const (
	maxFaviconBytes = 512 * 1024
	maxHTMLScanSize = 128 * 1024
	faviconMemTTL   = 24 * time.Hour
	negCacheTTL     = 15 * time.Minute
)

var (
	reLinkTag   = regexp.MustCompile(`(?is)<link\b[^>]*>`)
	reAttrRel   = regexp.MustCompile(`(?is)\brel\s*=\s*(?:"([^"]*)"|'([^']*)'|([^\s>]+))`)
	reAttrHref  = regexp.MustCompile(`(?is)\bhref\s*=\s*(?:"([^"]*)"|'([^']*)'|([^\s>]+))`)
	reUnsafeSVG = regexp.MustCompile(`(?is)<script\b|on[a-z]+\s*=|javascript:`)
)

type cachedIconEntry struct {
	RemoteURL   string
	ContentType string
	ExpiresAt   time.Time
}

// FaviconService 负责探测目标平台真实远程 favicon/icon URL（纯内存缓存，绝不保存 ICO 文件到本地磁盘）。
type FaviconService struct {
	store          *Store
	route          string
	allowPrivateIP bool
	client         *http.Client

	mu       sync.Mutex
	inFlight map[string]chan struct{}
	urlCache map[string]cachedIconEntry
	negCache map[string]time.Time
}

func NewFaviconService(allowPrivateIP bool) *FaviconService {
	svc := &FaviconService{
		allowPrivateIP: allowPrivateIP,
		inFlight:       make(map[string]chan struct{}),
		urlCache:       make(map[string]cachedIconEntry),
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

// ResolveRemoteIconURL 探测目标站真实可用的远程图标 URL（不下载写入本地磁盘）。
func (f *FaviconService) ResolveRemoteIconURL(siteURL string, force bool) (remoteURL string, contentType string, err error) {
	u, err := f.validateTargetURL(siteURL)
	if err != nil {
		return "", "", err
	}
	key := cacheKeyForURL(siteURL)

	f.mu.Lock()
	if !force {
		if entry, ok := f.urlCache[key]; ok && time.Now().Before(entry.ExpiresAt) && entry.RemoteURL != "" {
			f.mu.Unlock()
			return entry.RemoteURL, entry.ContentType, nil
		}
		if until, ok := f.negCache[key]; ok && time.Now().Before(until) {
			f.mu.Unlock()
			return "", "", errors.New("近期探测未发现有效图标")
		}
	} else {
		delete(f.negCache, key)
		delete(f.urlCache, key)
	}
	if ch, busy := f.inFlight[key]; busy {
		f.mu.Unlock()
		<-ch
		f.mu.Lock()
		entry, ok := f.urlCache[key]
		f.mu.Unlock()
		if ok && entry.RemoteURL != "" {
			return entry.RemoteURL, entry.ContentType, nil
		}
		return "", "", errors.New("并发探测未发现有效图标")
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
	if finalURL, ct, ok := f.probeValidImage(rootIconURL); ok {
		f.storeMemCache(key, finalURL, ct)
		return finalURL, ct, nil
	}

	// 2. 二级探测: 解析目标页面 HTML 中的 <link rel="...icon...">；RSS/API 子路径无结果则回退探测主域首页
	candidates := f.discoverHTMLIcons(u.String())
	if len(candidates) == 0 && ((u.Path != "" && u.Path != "/") || u.RawQuery != "") {
		rootPageURL := fmt.Sprintf("%s://%s/", u.Scheme, u.Host)
		candidates = f.discoverHTMLIcons(rootPageURL)
	}
	for _, cand := range candidates {
		if finalURL, ct, ok := f.probeValidImage(cand); ok {
			f.storeMemCache(key, finalURL, ct)
			return finalURL, ct, nil
		}
	}

	f.mu.Lock()
	f.negCache[key] = time.Now().Add(negCacheTTL)
	f.mu.Unlock()
	return "", "", errors.New("未能从目标平台获取到有效图标")
}

func (f *FaviconService) storeMemCache(key, remoteURL, contentType string) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.urlCache[key] = cachedIconEntry{
		RemoteURL:   remoteURL,
		ContentType: contentType,
		ExpiresAt:   time.Now().Add(faviconMemTTL),
	}
	delete(f.negCache, key)
}

// FetchForURL 兼容调用签名：直接返回探测到的对方真实远程 ICO URL，不写本地文件。
func (f *FaviconService) FetchForURL(siteURL string, force bool) (remoteIconURL string, contentType string, sourceURL string, err error) {
	u, ct, err := f.ResolveRemoteIconURL(siteURL, force)
	if err != nil {
		return "", "", "", err
	}
	return u, ct, u, nil
}

func (f *FaviconService) doBrowserGet(targetURL string, accept string, limit int64) ([]byte, string, string, int, error) {
	if _, err := f.validateTargetURL(targetURL); err != nil {
		return nil, "", "", 0, err
	}
	req, err := http.NewRequest(http.MethodGet, targetURL, nil)
	if err != nil {
		return nil, "", "", 0, err
	}
	req.Header.Set("User-Agent", "Mozilla/5.0 (Windows NT 10.0; Win64; x64) AppleWebKit/537.36 (KHTML, like Gecko) Chrome/131.0.0.0 Safari/537.36")
	req.Header.Set("Accept", accept)
	req.Header.Set("Accept-Language", "zh-CN,zh;q=0.9,en;q=0.8")

	if f.route != "" {
		req = req.WithContext(withRoute(req.Context(), "icon", f.route))
	}
	resp, err := f.store.outbound(f.client, req, "icon")
	if err != nil {
		return nil, "", "", 0, err
	}
	defer resp.Body.Close()
	body, err := io.ReadAll(io.LimitReader(resp.Body, limit))
	if err != nil {
		return nil, "", "", resp.StatusCode, err
	}
	finalURL := targetURL
	if resp.Request != nil && resp.Request.URL != nil && isSafeHTTPURL(resp.Request.URL.String()) {
		finalURL = resp.Request.URL.String()
	}
	return body, resp.Header.Get("Content-Type"), finalURL, resp.StatusCode, nil
}

func (f *FaviconService) probeValidImage(iconURL string) (finalURL string, mime string, ok bool) {
	body, ct, resolvedURL, status, err := f.doBrowserGet(iconURL, "image/avif,image/webp,image/apng,image/svg+xml,image/*,*/*;q=0.8", maxFaviconBytes)
	if err != nil || status < 200 || status >= 300 || len(body) == 0 {
		return "", "", false
	}
	_, detectedMime, valid := detectImageFormat(body, ct)
	if !valid {
		return "", "", false
	}
	return resolvedURL, detectedMime, true
}

func (f *FaviconService) discoverHTMLIcons(pageURL string) []string {
	body, _, resolvedPage, status, err := f.doBrowserGet(pageURL, "text/html,application/xhtml+xml;q=0.9,*/*;q=0.8", maxHTMLScanSize)
	if err != nil || status < 200 || status >= 400 || len(body) == 0 {
		return nil
	}
	base, err := url.Parse(resolvedPage)
	if err != nil {
		base, err = url.Parse(pageURL)
		if err != nil {
			return nil
		}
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

func minInt(a, b int) int {
	if a < b {
		return a
	}
	return b
}

func firstShortLabel(text, fallback string) string {
	s := strings.TrimSpace(text)
	if s == "" {
		return fallback
	}
	runes := []rune(s)
	if len(runes) > 2 {
		return string(runes[:1])
	}
	return string(runes)
}

func textIconPath(text, bgHex string) string {
	lbl := firstShortLabel(text, "站")
	bg := strings.TrimSpace(bgHex)
	if !isSafeHexColor(bg) {
		bg = "#20c4ab"
	}
	q := url.Values{}
	q.Set("t", lbl)
	q.Set("bg", bg)
	return "/icon-text?" + q.Encode()
}

func renderFallbackFaviconSVG(text, bgHex string) []byte {
	if !isSafeHexColor(bgHex) {
		bgHex = "#20c4ab"
	}
	label := firstShortLabel(text, "站")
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

func (a *App) handleTextIcon(w http.ResponseWriter, r *http.Request) {
	label := strings.TrimSpace(r.URL.Query().Get("t"))
	bg := strings.TrimSpace(r.URL.Query().Get("bg"))
	writeImageResponse(w, renderFallbackFaviconSVG(label, bg), "image/svg+xml; charset=utf-8")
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

	// 1. 已有对方远程 ICO 地址：直接 302 复用对方地址，不落盘
	if isSafeHTTPURL(site.IconURL) {
		http.Redirect(w, r, site.IconURL, http.StatusFound)
		return
	}

	// 2. 在线探测目标站真实远程 ICO 地址（仅在内存中缓存 URL，避免每次访问重写整个站点库）
	if remoteURL, _, err := a.favicon.ResolveRemoteIconURL(site.URL, false); err == nil && isSafeHTTPURL(remoteURL) {
		http.Redirect(w, r, remoteURL, http.StatusFound)
		return
	}

	// 3. 未抓到时直接返回彩色短字 SVG 图标
	label := site.IconText
	if strings.TrimSpace(label) == "" {
		label = firstShortLabel(site.Name, "站")
	}
	writeImageResponse(w, renderFallbackFaviconSVG(label, site.IconBg), "image/svg+xml; charset=utf-8")
}

func (a *App) handleFaviconCache(w http.ResponseWriter, r *http.Request) {
	http.NotFound(w, r)
}

func (a *App) handleToolFavicon(w http.ResponseWriter, r *http.Request) {
	id := strings.TrimSpace(r.PathValue("id"))
	tool, ok := a.store.ToolByID(id)
	if !ok {
		http.NotFound(w, r)
		return
	}
	if isSafeHTTPURL(tool.IconURL) {
		http.Redirect(w, r, tool.IconURL, http.StatusFound)
		return
	}
	if isSafeHTTPURL(tool.URL) {
		if remoteURL, _, err := a.favicon.ResolveRemoteIconURL(tool.URL, false); err == nil && isSafeHTTPURL(remoteURL) {
			http.Redirect(w, r, remoteURL, http.StatusFound)
			return
		}
	}
	writeImageResponse(w, renderFallbackFaviconSVG(firstShortLabel(tool.Name, "工"), "#20c4ab"), "image/svg+xml; charset=utf-8")
}

func (a *App) serveRemoteIconOrFallback(w http.ResponseWriter, r *http.Request, iconURL, targetURL, fallbackName, fallbackBg string, onResolved func(string)) {
	if isSafeHTTPURL(iconURL) {
		http.Redirect(w, r, iconURL, http.StatusFound)
		return
	}
	if targetURL != "" && isSafeHTTPURL(targetURL) {
		if remoteURL, _, err := a.favicon.ResolveRemoteIconURL(targetURL, false); err == nil && isSafeHTTPURL(remoteURL) {
			if onResolved != nil {
				go onResolved(remoteURL)
			}
			http.Redirect(w, r, remoteURL, http.StatusFound)
			return
		}
	}
	writeImageResponse(w, renderFallbackFaviconSVG(firstShortLabel(fallbackName, "源"), fallbackBg), "image/svg+xml; charset=utf-8")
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
	iconURL := ""
	if isSafeHTTPURL(ch.IconURL) {
		iconURL = ch.IconURL
	}
	if src, found := a.store.CrawlSourceByName(ch.Name); found {
		if targetURL == "" {
			targetURL = src.URL
		}
		if iconURL == "" && isSafeHTTPURL(src.IconURL) {
			iconURL = src.IconURL
		}
	}
	bg := "#20c4ab"
	if ch.Mode == "third_party" {
		bg = "#087ee1"
	}
	a.serveRemoteIconOrFallback(w, r, iconURL, targetURL, ch.Name, bg, func(u string) {
		_ = a.store.UpdateResourceChannelIconURL(ch.ID, u)
	})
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
	iconURL := ""
	if isSafeHTTPURL(src.IconURL) {
		iconURL = src.IconURL
	}
	a.serveRemoteIconOrFallback(w, r, iconURL, src.URL, src.Name, "#0ea5e9", func(u string) {
		_ = a.store.UpdateCrawlSourceIconURL(src.ID, u)
	})
}

// WarmupCrawlSources 异步并发探测资源采集源的远程 ICO 地址并保存远程 URL（同步关联目录，不落本地文件）。
func (a *App) WarmupCrawlSources() {
	sources := a.store.CrawlSources()
	go func() {
		for _, src := range sources {
			if !isSafeHTTPURL(src.URL) {
				continue
			}
			if remoteURL, _, err := a.favicon.forSource(src).ResolveRemoteIconURL(src.URL, true); err == nil && isSafeHTTPURL(remoteURL) {
				_ = a.store.UpdateCrawlSourceIconURL(src.ID, remoteURL)
			}
		}
	}()
}

// WarmupSites 异步并发探测未设置远程图标 URL 的站点并回写远程 ICO 地址（不落本地文件）。
func (a *App) WarmupSites(sites []Site) {
	go func() {
		jobs := make(chan Site, len(sites))
		for _, s := range sites {
			if !isSafeHTTPURL(s.IconURL) && isSafeHTTPURL(s.URL) {
				jobs <- s
			}
		}
		close(jobs)

		var mu sync.Mutex
		resolved := make(map[int]string)

		workers := 6
		var wg sync.WaitGroup
		for i := 0; i < workers; i++ {
			wg.Add(1)
			go func() {
				defer wg.Done()
				for s := range jobs {
					if remoteURL, _, err := a.favicon.ResolveRemoteIconURL(s.URL, false); err == nil && isSafeHTTPURL(remoteURL) {
						mu.Lock()
						resolved[s.ID] = remoteURL
						mu.Unlock()
					}
				}
			}()
		}
		wg.Wait()
		if len(resolved) > 0 {
			_ = a.store.UpdateSiteIconURLsBatch(resolved)
		}
	}()
}

func (f *FaviconService) forSource(src CrawlSource) *FaviconService {
	if src.ProxyRoute == "" {
		return f
	}
	svc := NewFaviconService(f.allowPrivateIP)
	svc.store = f.store
	svc.route = src.ProxyRoute
	svc.client = f.client
	return svc
}
