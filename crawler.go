package main

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"encoding/xml"
	"errors"
	"fmt"
	"html"
	"io"
	"log"
	"net"
	"net/http"
	"net/url"
	"os"
	"regexp"
	"strconv"
	"strings"
	"sync"
	"time"
	"unicode/utf8"
)

const (
	maxCrawlBodyBytes = 2 * 1024 * 1024
	crawlHTTPTimeout  = 12 * time.Second
)

var (
	reStripNoiseBlocks = regexp.MustCompile(`(?is)<script\b[^>]*>.*?</script>|<style\b[^>]*>.*?</style>|<noscript\b[^>]*>.*?</noscript>|<nav\b[^>]*>.*?</nav>|<footer\b[^>]*>.*?</footer>|<header\b[^>]*>.*?</header>`)
	reHTMLLinkTag      = regexp.MustCompile(`(?is)<link\b[^>]*>`)
	reAttrType         = regexp.MustCompile(`(?is)\btype\s*=\s*(?:"([^"]*)"|'([^']*)'|([^\s>]+))`)
	reHTMLListItem     = regexp.MustCompile(`(?is)<li\b[^>]*>(.*?)</li>`)
	reHTMLAnchor       = regexp.MustCompile(`(?is)<a\b[^>]*href\s*=\s*(?:"([^"]*)"|'([^']*)'|([^\s>]+))[^>]*>(.*?)</a>`)
	reHTMLTags         = regexp.MustCompile(`(?is)<[^>]+>`)
	reMultiSpaces      = regexp.MustCompile(`\s+`)
	reMetaCharset      = regexp.MustCompile(`(?is)(?:charset|encoding)\s*=\s*["']?\s*([a-z0-9_-]+)`)
	reFullDate         = regexp.MustCompile(`(20\d{2})[-/.年](\d{1,2})[-/.月](\d{1,2})`)
	reShortDate        = regexp.MustCompile(`(?:^|[^0-9])(\d{1,2})[-/月](\d{1,2})(?:[^0-9]|$)`)
	reHoursAgo         = regexp.MustCompile(`(\d+)\s*小时前`)
	reMinsAgo          = regexp.MustCompile(`(\d+)\s*分钟前`)
	cgnatNet           = func() *net.IPNet {
		_, n, _ := net.ParseCIDR("100.64.0.0/10")
		return n
	}()
)

// CrawlerService 参考 AIHOT 的多类型信源、RSS 自动探测、HTML 列表抽取、预筛去重与定时调度。
type CrawlerService struct {
	slots          chan struct{}
	store          *Store
	allowPrivateIP bool
	privateHosts   map[string]bool
	client         *http.Client

	mu      sync.Mutex
	running map[int]bool
}

func NewCrawlerService(store *Store, allowPrivateIP bool) *CrawlerService {
	privateHosts := make(map[string]bool)
	for _, h := range strings.Split(os.Getenv("PRIVATE_FEED_HOSTS"), ",") {
		h = strings.ToLower(strings.TrimSpace(h))
		if h != "" {
			privateHosts[h] = true
		}
	}

	svc := &CrawlerService{slots: make(chan struct{}, 4),
		store:          store,
		allowPrivateIP: allowPrivateIP,
		privateHosts:   privateHosts,
		running:        make(map[int]bool),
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
			if svc.privateHosts[strings.ToLower(host)] {
				return dialer.DialContext(ctx, network, addr)
			}
			ips, err := net.DefaultResolver.LookupIP(ctx, "ip", host)
			if err != nil {
				return nil, err
			}
			for _, ip := range ips {
				if isCrawlerDisallowedIP(ip) {
					return nil, fmt.Errorf("拦截非公网抓取目标地址: %s", ip.String())
				}
			}
			if len(ips) == 0 {
				return nil, errors.New("无法解析目标主机 IP")
			}
			return dialer.DialContext(ctx, network, net.JoinHostPort(ips[0].String(), port))
		},
		MaxIdleConns:    16,
		IdleConnTimeout: 30 * time.Second,
	}

	svc.client = &http.Client{
		Timeout:   crawlHTTPTimeout,
		Transport: tr,
		CheckRedirect: func(req *http.Request, via []*http.Request) error {
			if len(via) >= 3 {
				return errors.New("重定向次数过多")
			}
			_, err := svc.validateSourceURL(req.URL.String())
			return err
		},
	}
	return svc
}

func isCrawlerDisallowedIP(ip net.IP) bool {
	if isDisallowedIP(ip) {
		return true
	}
	if cgnatNet != nil && cgnatNet.Contains(ip) {
		return true
	}
	return false
}

func (c *CrawlerService) validateSourceURL(rawURL string) (*url.URL, error) {
	u, err := url.Parse(strings.TrimSpace(rawURL))
	if err != nil {
		return nil, errors.New("抓取地址格式无效")
	}
	if u.Scheme != "http" && u.Scheme != "https" {
		return nil, errors.New("仅支持 http/https 协议")
	}
	host := strings.ToLower(u.Hostname())
	if host == "" {
		return nil, errors.New("缺少有效主机名")
	}
	if c.allowPrivateIP || c.privateHosts[host] {
		return u, nil
	}
	if ip := net.ParseIP(host); ip != nil {
		if isCrawlerDisallowedIP(ip) {
			return nil, errors.New("禁止抓取内网、环回或云元数据地址")
		}
		return u, nil
	}
	ips, err := net.LookupIP(host)
	if err != nil || len(ips) == 0 {
		return nil, errors.New("域名解析失败")
	}
	for _, ip := range ips {
		if isCrawlerDisallowedIP(ip) {
			return nil, errors.New("目标域名解析到非公网地址")
		}
	}
	return u, nil
}

func articleFingerprint(externalURL, sourceName, title string) string {
	norm := strings.TrimSpace(externalURL)
	if norm != "" {
		if u, err := url.Parse(norm); err == nil && u.Host != "" {
			u.Fragment = ""
			u.Host = strings.ToLower(u.Host)
			u.Scheme = strings.ToLower(u.Scheme)
			norm = u.String()
		}
	} else {
		norm = strings.ToLower(strings.TrimSpace(sourceName) + "|" + strings.TrimSpace(title))
	}
	sum := sha256.Sum256([]byte(norm))
	return hex.EncodeToString(sum[:])[:24]
}

// Start 启动后台定时监控调度器，每分钟巡检到期信源。
func (c *CrawlerService) Start(ctx context.Context) {
	go func() {
		ticker := time.NewTicker(1 * time.Minute)
		defer ticker.Stop()
		for {
			select {
			case <-ctx.Done():
				return
			case <-ticker.C:
				c.runDueSources(ctx)
			}
		}
	}()
}

func (c *CrawlerService) runDueSources(ctx context.Context) {
	now := time.Now()
	sources := c.store.CrawlSources()
	for _, src := range sources {
		if ctx.Err() != nil {
			return
		}
		if !src.Enabled || !src.inWindow(now) {
			continue
		}
		due := src.NextCrawlAt == ""
		if !due {
			if nextAt, err := time.ParseInLocation("2006-01-02 15:04:05", src.NextCrawlAt, now.Location()); err == nil {
				due = !now.Before(nextAt)
			} else {
				due = true
			}
		}
		if due {
			go func(id int) {
				if _, err := c.CrawlSourceNow(ctx, id, "定时"); err != nil {
					log.Printf("定时抓取信源 #%d 失败: %v", id, err)
				}
			}(src.ID)
		}
	}
}

// PreviewSource 执行 Dry-run 试抓预览（仅提取标题与原文直达链接，不落库）。
func (c *CrawlerService) PreviewSource(ctx context.Context, src CrawlSource) ([]CrawledItem, string, error) {
	items, detectedMode, err := c.fetchAndParse(ctx, src)
	if err != nil {
		return nil, detectedMode, err
	}
	existing := c.store.ExistingArticleFingerprints()
	out := applyFilters(src, items, existing)
	if len(out) > 20 {
		out = out[:20]
	}
	return out, detectedMode, nil
}

// CrawlSourceNow 立即抓取指定信源、执行每日更新过滤与指纹去重入库并记录日志。
func (c *CrawlerService) CrawlSourceNow(ctx context.Context, id int, trigger string) (CrawlLog, error) {
	src, ok := c.store.CrawlSourceByID(id)
	if !ok {
		return CrawlLog{}, errors.New("资源抓取信源不存在")
	}

	c.mu.Lock()
	if c.running[id] {
		c.mu.Unlock()
		return CrawlLog{}, errors.New("该信源正在抓取中，请稍候")
	}
	c.running[id] = true
	c.mu.Unlock()
	defer func() {
		c.mu.Lock()
		delete(c.running, id)
		c.mu.Unlock()
	}()

	select {
	case c.slots <- struct{}{}:
		defer func() { <-c.slots }()
	case <-ctx.Done():
		return CrawlLog{}, ctx.Err()
	}
	start := time.Now()
	items, detectedMode, err := c.fetchAndParse(ctx, src)
	for attempt := 0; err != nil && attempt < src.Retries; attempt++ {
		select {
		case <-ctx.Done():
			return CrawlLog{}, ctx.Err()
		case <-time.After(time.Second << attempt):
		}
		items, detectedMode, err = c.fetchAndParse(ctx, src)
	}
	durationMs := time.Since(start).Milliseconds()
	if err != nil {
		c.store.RecordCrawlResult(id, trigger, detectedMode, 0, 0, 0, durationMs, err)
		return CrawlLog{
			Time:       time.Now().Format("2006-01-02 15:04:05"),
			Trigger:    trigger,
			SourceID:   id,
			SourceName: src.Name,
			Kind:       src.Kind,
			Status:     "异常",
			DurationMs: durationMs,
			Message:    err.Error(),
		}, err
	}

	existing := c.store.ExistingArticleFingerprints()
	filtered := applyFilters(src, items, existing)
	added, skipped, ingestErr := c.store.IngestCrawledArticles(src, filtered)
	durationMs = time.Since(start).Milliseconds()
	c.store.RecordCrawlResult(id, trigger, detectedMode, len(filtered), added, skipped, durationMs, ingestErr)

	status := "正常"
	msg := fmt.Sprintf("[%s] 抓取 %d 条，新增 %d 篇，跳过 %d 条", detectedMode, len(filtered), added, skipped)
	if ingestErr != nil {
		status = "异常"
		msg = ingestErr.Error()
	}
	return CrawlLog{
		Time:       time.Now().Format("2006-01-02 15:04:05"),
		Trigger:    trigger,
		SourceID:   id,
		SourceName: src.Name,
		Kind:       src.Kind,
		Status:     status,
		Fetched:    len(filtered),
		Added:      added,
		Skipped:    skipped,
		DurationMs: durationMs,
		Message:    msg,
	}, ingestErr
}

// CrawlAllEnabled 使用限流并发工作池抓取全部已启用的信源。
func (c *CrawlerService) CrawlAllEnabled(ctx context.Context, trigger string) (totalSources, totalAdded, failed int) {
	sources := c.store.CrawlSources()
	var enabled []CrawlSource
	for _, s := range sources {
		if s.Enabled {
			enabled = append(enabled, s)
		}
	}
	totalSources = len(enabled)
	if totalSources == 0 {
		return 0, 0, 0
	}

	jobs := make(chan int, len(enabled))
	var mu sync.Mutex
	var wg sync.WaitGroup
	workers := 3
	if len(enabled) < workers {
		workers = len(enabled)
	}
	for w := 0; w < workers; w++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			for id := range jobs {
				res, err := c.CrawlSourceNow(ctx, id, trigger)
				mu.Lock()
				if err != nil {
					failed++
				} else {
					totalAdded += res.Added
				}
				mu.Unlock()
			}
		}()
	}
	for _, s := range enabled {
		jobs <- s.ID
	}
	close(jobs)
	wg.Wait()
	return totalSources, totalAdded, failed
}

func (c *CrawlerService) fetchRaw(ctx context.Context, rawURL string, timeout time.Duration) (body []byte, contentType string, finalURL *url.URL, err error) {
	u, err := c.validateSourceURL(rawURL)
	if err != nil {
		return nil, "", nil, err
	}
	reqCtx, cancel := context.WithTimeout(ctx, timeout)
	defer cancel()

	req, err := http.NewRequestWithContext(reqCtx, http.MethodGet, u.String(), nil)
	if err != nil {
		return nil, "", nil, err
	}
	req.Header.Set("User-Agent", "Mozilla/5.0 (Windows NT 10.0; Win64; x64) AppleWebKit/537.36 (KHTML, like Gecko) Chrome/126.0.0.0 Safari/537.36")
	req.Header.Set("Accept", "application/rss+xml, application/atom+xml, application/json, text/html, application/xml;q=0.9, */*;q=0.8")

	resp, err := c.store.outbound(c.client, req, "feed")
	if err != nil {
		return nil, "", nil, err
	}
	defer resp.Body.Close()
	if resp.StatusCode < 200 || resp.StatusCode >= 400 {
		return nil, "", nil, fmt.Errorf("目标返回 HTTP %d", resp.StatusCode)
	}
	raw, err := io.ReadAll(io.LimitReader(resp.Body, maxCrawlBodyBytes))
	if err != nil {
		return nil, "", nil, err
	}
	utf8Body := decodeBodyToUTF8(raw, resp.Header.Get("Content-Type"))
	return utf8Body, resp.Header.Get("Content-Type"), resp.Request.URL, nil
}

func decodeBodyToUTF8(body []byte, contentType string) []byte {
	if len(body) == 0 {
		return body
	}
	ctLower := strings.ToLower(contentType)
	needGBK := strings.Contains(ctLower, "gb2312") || strings.Contains(ctLower, "gbk") || strings.Contains(ctLower, "gb18030")
	if !needGBK {
		head := body
		if len(head) > 4096 {
			head = head[:4096]
		}
		if m := reMetaCharset.FindSubmatch(head); len(m) >= 2 {
			cs := strings.ToLower(string(m[1]))
			if cs == "gb2312" || cs == "gbk" || cs == "gb18030" {
				needGBK = true
			}
		}
	}
	if !needGBK && !utf8.Valid(body) {
		needGBK = true
	}
	if needGBK {
		if converted, ok := decodeGBKToUTF8(body); ok && utf8.Valid(converted) {
			return converted
		}
	}
	return body
}

func (c *CrawlerService) fetchAndParse(ctx context.Context, src CrawlSource) ([]CrawledItem, string, error) {
	ctx = withRoute(ctx, "feed", src.ProxyRoute)
	body, _, finalURL, err := c.fetchRaw(ctx, src.URL, crawlHTTPTimeout)
	if err != nil {
		return nil, "", err
	}

	maxItems := src.MaxItems
	if maxItems <= 0 || maxItems > 50 {
		maxItems = 15
	}

	var items []CrawledItem
	detectedMode := ""

	switch src.Kind {
	case "rss":
		items, err = parseFeedXML(body, finalURL, maxItems)
		detectedMode = "RSS直连"
	case "web_list":
		items, err = parseWebListHTML(body, finalURL, src.HTMLSelector, src.LinkPattern, maxItems)
		detectedMode = "HTML样式抓取"
	case "json_list":
		items, err = parseJSONList(body, finalURL, src, maxItems)
		detectedMode = "JSON接口"
	default: // "auto": 优先检测 RSS/Atom，无则自动使用 HTML 列表样式抓取
		if feedItems, feedErr := parseFeedXML(body, finalURL, maxItems); feedErr == nil && len(feedItems) > 0 {
			items = feedItems
			detectedMode = "RSS直连"
			break
		}
		if feedItems, ok := c.discoverAndFetchRSS(ctx, body, finalURL, src, maxItems); ok {
			items = feedItems
			detectedMode = "RSS自动发现"
			break
		}
		items, err = parseWebListHTML(body, finalURL, src.HTMLSelector, src.LinkPattern, maxItems)
		detectedMode = "HTML样式抓取"
	}
	if err != nil {
		return nil, detectedMode, err
	}
	for i := range items {
		items[i].Fingerprint = articleFingerprint(items[i].URL, src.Name, items[i].Title)
	}
	return items, detectedMode, nil
}

func (c *CrawlerService) discoverAndFetchRSS(ctx context.Context, htmlBody []byte, baseURL *url.URL, src CrawlSource, maxItems int) ([]CrawledItem, bool) {
	candidates := extractRSSLinkTags(htmlBody, baseURL)
	if len(candidates) == 0 && strings.TrimSpace(src.HTMLSelector) == "" && baseURL != nil && baseURL.Host != "" {
		p := strings.Trim(baseURL.Path, "/")
		if p == "" || p == "blog" || p == "news" {
			origin := baseURL.Scheme + "://" + baseURL.Host
			candidates = []string{
				origin + "/rss.xml",
				origin + "/feed",
				origin + "/atom.xml",
			}
		}
	}
	seen := make(map[string]bool)
	checked := 0
	for _, cand := range candidates {
		if cand == "" || seen[cand] {
			continue
		}
		seen[cand] = true
		checked++
		if checked > 3 {
			break
		}
		feedBody, _, feedURL, err := c.fetchRaw(ctx, cand, 3500*time.Millisecond)
		if err != nil {
			continue
		}
		if items, err := parseFeedXML(feedBody, feedURL, maxItems); err == nil && len(items) > 0 {
			return items, true
		}
	}
	return nil, false
}

func extractRSSLinkTags(htmlBody []byte, baseURL *url.URL) []string {
	tags := reHTMLLinkTag.FindAllString(string(htmlBody), 40)
	var out []string
	for _, tag := range tags {
		lower := strings.ToLower(tag)
		if !strings.Contains(lower, "alternate") {
			continue
		}
		tm := reAttrType.FindStringSubmatch(tag)
		if len(tm) == 0 {
			continue
		}
		typ := strings.ToLower(firstNonEmptyStr(tm[1], tm[2], tm[3]))
		if !strings.Contains(typ, "rss") && !strings.Contains(typ, "atom") && !strings.Contains(typ, "xml") {
			continue
		}
		hm := reAttrHref.FindStringSubmatch(tag)
		if len(hm) == 0 {
			continue
		}
		href := strings.TrimSpace(html.UnescapeString(firstNonEmptyStr(hm[1], hm[2], hm[3])))
		if abs := resolveAbsoluteURL(baseURL, href); abs != "" {
			out = append(out, abs)
		}
	}
	return out
}

func applyFilters(src CrawlSource, items []CrawledItem, existingFP map[string]bool) []CrawledItem {
	inc := splitKeywords(src.IncludeKeywords)
	exc := splitKeywords(src.ExcludeKeywords)

	// DailyOnly 模式：仅当列表中存在带明确日期的条目时，才按近 48 小时过滤每日更新，防止无日期页面被全部误杀
	hasAnyExplicitDate := false
	for _, it := range items {
		if it.HasDate {
			hasAnyExplicitDate = true
			break
		}
	}
	cutoff := time.Now().Add(-48 * time.Hour)

	out := make([]CrawledItem, len(items))
	copy(out, items)
	for i := range out {
		if src.DailyOnly && hasAnyExplicitDate && out[i].HasDate {
			if parsed, err := time.ParseInLocation("2006-01-02 15:04:05", out[i].PublishedAt, time.Local); err == nil {
				if parsed.Before(cutoff) {
					out[i].Filtered = true
					out[i].FilterNote = "非近期每日更新"
				}
			}
		}

		titleLower := strings.ToLower(out[i].Title)
		if !out[i].Filtered {
			for _, kw := range exc {
				if strings.Contains(titleLower, kw) {
					out[i].Filtered = true
					out[i].FilterNote = "命中排除词: " + kw
					break
				}
			}
		}
		if !out[i].Filtered && len(inc) > 0 {
			matched := false
			for _, kw := range inc {
				if strings.Contains(titleLower, kw) {
					matched = true
					break
				}
			}
			if !matched {
				out[i].Filtered = true
				out[i].FilterNote = "未命中包含关键词"
			}
		}

		fp := out[i].Fingerprint
		if fp == "" {
			fp = articleFingerprint(out[i].URL, src.Name, out[i].Title)
			out[i].Fingerprint = fp
		}
		titleFP := articleFingerprint("", "", src.rewrite(out[i].Title))
		if existingFP[fp] || existingFP[titleFP] {
			out[i].Duplicate = true
		}
	}
	return out
}

func splitKeywords(raw string) []string {
	raw = strings.ReplaceAll(raw, "，", ",")
	parts := strings.Split(raw, ",")
	var out []string
	for _, p := range parts {
		p = strings.ToLower(strings.TrimSpace(p))
		if p != "" {
			out = append(out, p)
		}
	}
	return out
}

// ==================== RSS / Atom XML 适配器（仅标题 + 原文链接 + 发布时间） ====================

type rssDoc struct {
	Channel struct {
		Items []rssItem `xml:"item"`
	} `xml:"channel"`
}

type rssItem struct {
	Title   string `xml:"title"`
	Link    string `xml:"link"`
	PubDate string `xml:"pubDate"`
}

type atomDoc struct {
	Entries []atomEntry `xml:"entry"`
}

type atomEntry struct {
	Title     string     `xml:"title"`
	Links     []atomLink `xml:"link"`
	Published string     `xml:"published"`
	Updated   string     `xml:"updated"`
}

type atomLink struct {
	Href string `xml:"href,attr"`
	Rel  string `xml:"rel,attr"`
}

func parseFeedXML(body []byte, baseURL *url.URL, maxItems int) ([]CrawledItem, error) {
	trimmed := bytes.TrimSpace(body)
	if len(trimmed) == 0 || trimmed[0] != '<' {
		return nil, errors.New("非 XML 格式响应")
	}

	var rss rssDoc
	if err := xml.Unmarshal(trimmed, &rss); err == nil && len(rss.Channel.Items) > 0 {
		out := make([]CrawledItem, 0, minInt(len(rss.Channel.Items), maxItems))
		for _, it := range rss.Channel.Items {
			title := cleanText(it.Title)
			link := resolveAbsoluteURL(baseURL, strings.TrimSpace(it.Link))
			if title == "" || link == "" {
				continue
			}
			pub, hasDate := normalizePubTime(it.PubDate)
			out = append(out, CrawledItem{
				Title:       truncateRunes(title, 100),
				URL:         link,
				PublishedAt: pub,
				HasDate:     hasDate,
			})
			if len(out) >= maxItems {
				break
			}
		}
		if len(out) > 0 {
			return out, nil
		}
	}

	var atom atomDoc
	if err := xml.Unmarshal(trimmed, &atom); err == nil && len(atom.Entries) > 0 {
		out := make([]CrawledItem, 0, minInt(len(atom.Entries), maxItems))
		for _, it := range atom.Entries {
			title := cleanText(it.Title)
			if title == "" {
				continue
			}
			href := ""
			for _, l := range it.Links {
				if l.Rel == "" || l.Rel == "alternate" {
					href = l.Href
					break
				}
			}
			if href == "" && len(it.Links) > 0 {
				href = it.Links[0].Href
			}
			link := resolveAbsoluteURL(baseURL, strings.TrimSpace(href))
			if link == "" {
				continue
			}
			rawPub := it.Published
			if rawPub == "" {
				rawPub = it.Updated
			}
			pub, hasDate := normalizePubTime(rawPub)
			out = append(out, CrawledItem{
				Title:       truncateRunes(title, 100),
				URL:         link,
				PublishedAt: pub,
				HasDate:     hasDate,
			})
			if len(out) >= maxItems {
				break
			}
		}
		if len(out) > 0 {
			return out, nil
		}
	}

	return nil, errors.New("未识别到有效的 RSS 或 Atom 文章条目")
}

// ==================== HTML 列表样式适配器（自动提取每日更新标题 + 原文链接 + 日期） ====================

func parseWebListHTML(body []byte, baseURL *url.URL, htmlSelector, linkPattern string, maxItems int) ([]CrawledItem, error) {
	sourceHTML := string(body)
	if sel := strings.TrimSpace(htmlSelector); sel != "" {
		if idx := strings.Index(strings.ToLower(sourceHTML), strings.ToLower(sel)); idx >= 0 {
			end := idx + 120*1024
			if end > len(sourceHTML) {
				end = len(sourceHTML)
			}
			sourceHTML = sourceHTML[idx:end]
		}
	}
	cleaned := reStripNoiseBlocks.ReplaceAllString(sourceHTML, " ")

	var rePat *regexp.Regexp
	if strings.TrimSpace(linkPattern) != "" {
		if compiled, err := regexp.Compile(linkPattern); err == nil {
			rePat = compiled
		}
	}

	seen := make(map[string]bool)
	out := make([]CrawledItem, 0, maxItems)

	matchLinkAllowed := func(rawHref, absURL string) bool {
		if strings.TrimSpace(linkPattern) == "" {
			return true
		}
		if rePat != nil {
			return rePat.MatchString(rawHref) || rePat.MatchString(absURL)
		}
		return strings.Contains(absURL, linkPattern)
	}

	// 1. 优先按 <li>...</li> 列表项提取（精准对应资源站每日更新“日期 + 标题 + 链接”结构）
	liMatches := reHTMLListItem.FindAllStringSubmatch(cleaned, -1)
	for _, li := range liMatches {
		block := li[1]
		anchors := reHTMLAnchor.FindAllStringSubmatch(block, -1)
		if len(anchors) == 0 {
			continue
		}
		pubTime, hasDate := extractDateFromHTMLBlock(cleanText(block))

		for _, m := range anchors {
			rawHref := strings.TrimSpace(html.UnescapeString(firstNonEmptyStr(m[1], m[2], m[3])))
			if isIgnoredHref(rawHref) {
				continue
			}
			absURL := resolveAbsoluteURL(baseURL, rawHref)
			if absURL == "" || !isSafeHTTPURL(absURL) || !matchLinkAllowed(rawHref, absURL) {
				continue
			}
			title := cleanText(m[4])
			if len([]rune(title)) < 6 || isNoiseLinkText(title) {
				continue
			}
			if seen[absURL] {
				continue
			}
			seen[absURL] = true
			out = append(out, CrawledItem{
				Title:       truncateRunes(title, 90),
				URL:         absURL,
				PublishedAt: pubTime,
				HasDate:     hasDate,
			})
			break
		}
		if len(out) >= maxItems {
			break
		}
	}

	// 2. 若 <li> 列表条目不足，再回退扫描正文中独立 <a> 链接
	if len(out) < maxItems {
		anchors := reHTMLAnchor.FindAllStringSubmatch(cleaned, -1)
		nowStr := time.Now().Format("2006-01-02 15:04:05")
		for _, m := range anchors {
			rawHref := strings.TrimSpace(html.UnescapeString(firstNonEmptyStr(m[1], m[2], m[3])))
			if isIgnoredHref(rawHref) {
				continue
			}
			absURL := resolveAbsoluteURL(baseURL, rawHref)
			if absURL == "" || !isSafeHTTPURL(absURL) || !matchLinkAllowed(rawHref, absURL) {
				continue
			}
			title := cleanText(m[4])
			if len([]rune(title)) < 6 || isNoiseLinkText(title) {
				continue
			}
			if seen[absURL] {
				continue
			}
			seen[absURL] = true
			out = append(out, CrawledItem{
				Title:       truncateRunes(title, 90),
				URL:         absURL,
				PublishedAt: nowStr,
				HasDate:     false,
			})
			if len(out) >= maxItems {
				break
			}
		}
	}

	if len(out) == 0 {
		return nil, errors.New("未在目标网页提取到符合条件的文章链接（可尝试填写 HTML 区块特征或链接正则）")
	}
	return out, nil
}

func extractDateFromHTMLBlock(text string) (string, bool) {
	now := time.Now()
	if strings.Contains(text, "今天") || strings.Contains(text, "今日") {
		return now.Format("2006-01-02 15:04:05"), true
	}
	if m := reHoursAgo.FindStringSubmatch(text); len(m) == 2 {
		if h, err := strconv.Atoi(m[1]); err == nil {
			return now.Add(-time.Duration(h) * time.Hour).Format("2006-01-02 15:04:05"), true
		}
	}
	if m := reMinsAgo.FindStringSubmatch(text); len(m) == 2 {
		if mins, err := strconv.Atoi(m[1]); err == nil {
			return now.Add(-time.Duration(mins) * time.Minute).Format("2006-01-02 15:04:05"), true
		}
	}
	if m := reFullDate.FindStringSubmatch(text); len(m) == 4 {
		y, _ := strconv.Atoi(m[1])
		mo, _ := strconv.Atoi(m[2])
		d, _ := strconv.Atoi(m[3])
		if mo >= 1 && mo <= 12 && d >= 1 && d <= 31 {
			return fmt.Sprintf("%04d-%02d-%02d 09:00:00", y, mo, d), true
		}
	}
	if m := reShortDate.FindStringSubmatch(text); len(m) == 3 {
		mo, _ := strconv.Atoi(m[1])
		d, _ := strconv.Atoi(m[2])
		if mo >= 1 && mo <= 12 && d >= 1 && d <= 31 {
			year := now.Year()
			cand := time.Date(year, time.Month(mo), d, 9, 0, 0, 0, now.Location())
			if cand.After(now.Add(48 * time.Hour)) {
				cand = time.Date(year-1, time.Month(mo), d, 9, 0, 0, 0, now.Location())
			}
			return cand.Format("2006-01-02 15:04:05"), true
		}
	}
	return now.Format("2006-01-02 15:04:05"), false
}

func isIgnoredHref(rawHref string) bool {
	if rawHref == "" || strings.HasPrefix(rawHref, "#") {
		return true
	}
	lower := strings.ToLower(rawHref)
	return strings.HasPrefix(lower, "javascript:") || strings.HasPrefix(lower, "mailto:")
}

func isNoiseLinkText(t string) bool {
	lower := strings.ToLower(strings.TrimSpace(t))
	noise := []string{"登录", "注册", "首页", "关于我们", "联系我们", "隐私政策", "备案", "icp", "上一页", "下一页", "更多", "投稿", "广告合作"}
	for _, n := range noise {
		if lower == n {
			return true
		}
	}
	return false
}

// ==================== JSON 列表 API 适配器（仅标题 + 原文链接 + 时间） ====================

func parseJSONList(body []byte, baseURL *url.URL, src CrawlSource, maxItems int) ([]CrawledItem, error) {
	var root any
	if err := json.Unmarshal(body, &root); err != nil {
		return nil, fmt.Errorf("JSON 解析失败: %w", err)
	}

	var arr []any
	switch v := root.(type) {
	case []any:
		arr = v
	case map[string]any:
		if src.JSONItemsPath != "" {
			arr = extractJSONArrayByPath(v, src.JSONItemsPath)
		} else {
			for _, candidate := range []string{"items", "hits", "data", "articles", "list", "results"} {
				if found := extractJSONArrayByPath(v, candidate); len(found) > 0 {
					arr = found
					break
				}
			}
		}
	}
	if len(arr) == 0 {
		return nil, errors.New("未在 JSON 响应中找到条目数组（请检查列表字段路径配置）")
	}

	out := make([]CrawledItem, 0, minInt(len(arr), maxItems))
	for _, rawItem := range arr {
		obj, ok := rawItem.(map[string]any)
		if !ok {
			continue
		}
		title := jsonPickString(obj, src.JSONTitleField, []string{"title", "name", "headline", "subject"})
		if title == "" {
			continue
		}
		link := jsonPickString(obj, src.JSONLinkField, []string{"url", "link", "html_url", "story_url", "href"})
		link = resolveAbsoluteURL(baseURL, link)
		if link == "" {
			continue
		}
		pub := jsonPickString(obj, "", []string{"published_at", "created_at", "updated_at", "date", "time"})
		pubTime, hasDate := normalizePubTime(pub)

		out = append(out, CrawledItem{
			Title:       truncateRunes(cleanText(title), 100),
			URL:         link,
			PublishedAt: pubTime,
			HasDate:     hasDate,
		})
		if len(out) >= maxItems {
			break
		}
	}
	if len(out) == 0 {
		return nil, errors.New("JSON 条目中未提取到有效标题或原文链接")
	}
	return out, nil
}

func extractJSONArrayByPath(obj map[string]any, path string) []any {
	parts := strings.Split(strings.TrimSpace(path), ".")
	var cur any = obj
	for _, p := range parts {
		if p == "" {
			continue
		}
		m, ok := cur.(map[string]any)
		if !ok {
			return nil
		}
		cur = m[p]
	}
	if arr, ok := cur.([]any); ok {
		return arr
	}
	if subMap, ok := cur.(map[string]any); ok {
		for _, k := range []string{"items", "list", "rows", "records"} {
			if arr, ok := subMap[k].([]any); ok {
				return arr
			}
		}
	}
	return nil
}

func jsonPickString(obj map[string]any, preferred string, fallbacks []string) string {
	keys := make([]string, 0, len(fallbacks)+1)
	if strings.TrimSpace(preferred) != "" {
		keys = append(keys, strings.TrimSpace(preferred))
	}
	keys = append(keys, fallbacks...)
	for _, k := range keys {
		if val, ok := obj[k]; ok && val != nil {
			switch s := val.(type) {
			case string:
				if strings.TrimSpace(s) != "" {
					return strings.TrimSpace(s)
				}
			case float64:
				return fmt.Sprintf("%.0f", s)
			}
		}
	}
	return ""
}

// ==================== 文本清洗与 URL 工具 ====================

func cleanText(raw string) string {
	s := html.UnescapeString(raw)
	s = reHTMLTags.ReplaceAllString(s, " ")
	s = html.UnescapeString(s)
	s = reMultiSpaces.ReplaceAllString(s, " ")
	return strings.TrimSpace(s)
}

func truncateRunes(s string, max int) string {
	r := []rune(strings.TrimSpace(s))
	if len(r) <= max {
		return string(r)
	}
	return string(r[:max-1]) + "…"
}

func resolveAbsoluteURL(base *url.URL, raw string) string {
	raw = strings.TrimSpace(raw)
	if raw == "" {
		return ""
	}
	u, err := url.Parse(raw)
	if err != nil {
		return ""
	}
	if base != nil {
		u = base.ResolveReference(u)
	}
	if u.Scheme != "http" && u.Scheme != "https" {
		return ""
	}
	return u.String()
}

func normalizePubTime(raw string) (string, bool) {
	raw = strings.TrimSpace(raw)
	if raw == "" {
		return time.Now().Format("2006-01-02 15:04:05"), false
	}
	layouts := []string{
		time.RFC3339,
		time.RFC3339Nano,
		time.RFC1123Z,
		time.RFC1123,
		time.RFC822Z,
		time.RFC822,
		"2006-01-02 15:04:05",
		"2006-01-02T15:04:05",
		"2006-01-02",
	}
	for _, layout := range layouts {
		if t, err := time.Parse(layout, raw); err == nil {
			return t.Local().Format("2006-01-02 15:04:05"), true
		}
	}
	return time.Now().Format("2006-01-02 15:04:05"), false
}

func firstNonEmptyStr(vals ...string) string {
	for _, v := range vals {
		if strings.TrimSpace(v) != "" {
			return v
		}
	}
	return ""
}

// ==================== 第三方文章原文抓取与图片 R2/本地镜像 ====================

var (
	reArticleTagBlocks = []*regexp.Regexp{
		regexp.MustCompile(`(?is)<article\b[^>]*>(.*?)</article>`),
		regexp.MustCompile(`(?is)<div\b[^>]*(?:id|class)\s*=\s*["'][^"']*(?:article-content|post-content|entry-content|content_txt|article_content|news_txt|rich_media_content|markdown-body|detail-content|post_content|news-content)[^"']*["'][^>]*>(.*?)</div>`),
		regexp.MustCompile(`(?is)<main\b[^>]*>(.*?)</main>`),
	}
	reStripUnsafeTags = regexp.MustCompile(`(?is)<script\b[^>]*>.*?</script>|<style\b[^>]*>.*?</style>|<noscript\b[^>]*>.*?</noscript>|<iframe\b[^>]*>.*?</iframe>|<object\b[^>]*>.*?</object>|<embed\b[^>]*>.*?</embed>|<svg\b[^>]*>.*?</svg>|<form\b[^>]*>.*?</form>|<nav\b[^>]*>.*?</nav>|<header\b[^>]*>.*?</header>|<footer\b[^>]*>.*?</footer>|<aside\b[^>]*>.*?</aside>`)
	reImgTag          = regexp.MustCompile(`(?is)<img\b([^>]*)>`)
	reImgAttrSrc      = regexp.MustCompile(`(?is)\b(?:data-original|data-src|data-lazy-src|src)\s*=\s*(?:"([^"]*)"|'([^']*)'|([^\s>]+))`)
	reImgAttrAlt      = regexp.MustCompile(`(?is)\balt\s*=\s*(?:"([^"]*)"|'([^']*)')`)
	reAnyTag          = regexp.MustCompile(`(?is)</?([a-z0-9]+)([^>]*)>`)
	reMetaDesc        = regexp.MustCompile(`(?is)<meta\b[^>]*name\s*=\s*["']description["'][^>]*content\s*=\s*["']([^"']*)["']`)
	rePTagBlock       = regexp.MustCompile(`(?is)<p\b[^>]*>.*?</p>`)
)

// FetchArticleLocalMirror 按需抓取第三方原文页面，提取正文并用 MediaStorageService 转存图片到 R2 或本地。
func (c *CrawlerService) FetchArticleLocalMirror(ctx context.Context, art Article, media *MediaStorageService) (summary string, safeHTML string, err error) {
	if !isSafeHTTPURL(art.ExternalURL) {
		return "", "", errors.New("缺少合法原文地址")
	}
	var source CrawlSource
	if c.store != nil && art.SourceID > 0 {
		source, _ = c.store.CrawlSourceByID(art.SourceID)
	}
	ctx = withRoute(ctx, "article", source.ProxyRoute)
	body, _, finalURL, err := c.fetchRaw(ctx, art.ExternalURL, crawlHTTPTimeout)
	if err != nil {
		return "", "", err
	}
	pageStr := string(body)

	rawBody := extractArticleBodyHTML(pageStr)
	if source.ImageMode == "remote" {
		media = nil
	}
	ctx = context.WithValue(ctx, imagePolicy{}, source.ImageMode)
	safeHTML = source.rewriteHTML(sanitizeAndMirrorImages(ctx, rawBody, finalURL, media))
	plain := cleanText(safeHTML)
	if len([]rune(plain)) < 20 {
		if m := reMetaDesc.FindStringSubmatch(pageStr); len(m) >= 2 {
			metaTxt := cleanText(m[1])
			if metaTxt != "" {
				safeHTML = "<p>" + html.EscapeString(metaTxt) + "</p>" + safeHTML
				plain = cleanText(safeHTML)
			}
		}
	}
	if strings.TrimSpace(plain) == "" && !strings.Contains(safeHTML, "<img") {
		safeHTML = `<p>该站点正文采用动态脚本渲染或受访问限制，请点击下方「原文地址」前往原站阅读完整内容。</p>`
		plain = art.Title
	}
	summary = truncateRunes(plain, 140)
	return summary, safeHTML, nil
}

func extractArticleBodyHTML(pageHTML string) string {
	cleaned := reStripUnsafeTags.ReplaceAllString(pageHTML, " ")
	for _, re := range reArticleTagBlocks {
		if m := re.FindStringSubmatch(cleaned); len(m) >= 2 {
			if len([]rune(cleanText(m[1]))) >= 30 || strings.Contains(strings.ToLower(m[1]), "<img") {
				return m[1]
			}
		}
	}
	pBlocks := rePTagBlock.FindAllString(cleaned, 40)
	if len(pBlocks) > 0 {
		return strings.Join(pBlocks, "\n")
	}
	if idx := strings.Index(strings.ToLower(cleaned), "<body"); idx >= 0 {
		return cleaned[idx:]
	}
	return cleaned
}

func sanitizeAndMirrorImages(ctx context.Context, rawHTML string, baseURL *url.URL, media *MediaStorageService) string {
	// 1. 提前并发转存正文中的 <img> 到 R2 / 本地 /media/
	imgTags := reImgTag.FindAllStringSubmatch(rawHTML, 25)
	urlMap := make(map[string]string)
	if media != nil && len(imgTags) > 0 {
		var unique []string
		seen := make(map[string]bool)
		for _, m := range imgTags {
			sm := reImgAttrSrc.FindStringSubmatch(m[1])
			if len(sm) == 0 {
				continue
			}
			rawSrc := strings.TrimSpace(html.UnescapeString(firstNonEmptyStr(sm[1], sm[2], sm[3])))
			if rawSrc == "" || strings.HasPrefix(strings.ToLower(rawSrc), "data:") {
				continue
			}
			abs := resolveAbsoluteURL(baseURL, rawSrc)
			if abs != "" && !seen[abs] {
				seen[abs] = true
				unique = append(unique, abs)
				if len(unique) >= 20 {
					break
				}
			}
		}
		if len(unique) > 0 {
			jobs := make(chan string, len(unique))
			var mu sync.Mutex
			var wg sync.WaitGroup
			workers := 4
			if len(unique) < workers {
				workers = len(unique)
			}
			referer := ""
			if baseURL != nil {
				referer = baseURL.String()
			}
			for w := 0; w < workers; w++ {
				wg.Add(1)
				go func() {
					defer wg.Done()
					for imgURL := range jobs {
						if res, err := media.MirrorImageURL(ctx, imgURL, referer); err == nil && res.URL != "" {
							mu.Lock()
							urlMap[imgURL] = res.URL
							mu.Unlock()
						}
					}
				}()
			}
			for _, u := range unique {
				jobs <- u
			}
			close(jobs)
			wg.Wait()
		}
	}

	// 2. 重写 <img> 并进行严格白名单标签清洗（剔除一切脚本、事件处理器与内联样式）
	allowed := map[string]bool{
		"p": true, "br": true, "h2": true, "h3": true, "h4": true,
		"ul": true, "ol": true, "li": true, "blockquote": true,
		"pre": true, "code": true, "strong": true, "b": true,
		"em": true, "img": true, "a": true, "figure": true, "figcaption": true,
	}

	out := reAnyTag.ReplaceAllStringFunc(rawHTML, func(full string) string {
		isClosing := strings.HasPrefix(full, "</")
		m := reAnyTag.FindStringSubmatch(full)
		if len(m) < 3 {
			return ""
		}
		tag := strings.ToLower(m[1])
		attrs := m[2]
		if !allowed[tag] {
			return ""
		}
		if isClosing {
			if tag == "br" || tag == "img" {
				return ""
			}
			return "</" + tag + ">"
		}
		switch tag {
		case "br":
			return "<br>"
		case "img":
			sm := reImgAttrSrc.FindStringSubmatch(attrs)
			if len(sm) == 0 {
				return ""
			}
			rawSrc := strings.TrimSpace(html.UnescapeString(firstNonEmptyStr(sm[1], sm[2], sm[3])))
			abs := resolveAbsoluteURL(baseURL, rawSrc)
			if abs == "" {
				return ""
			}
			finalSrc := abs
			if mirrored, ok := urlMap[abs]; ok {
				finalSrc = mirrored
			}
			alt := "文章配图"
			if am := reImgAttrAlt.FindStringSubmatch(attrs); len(am) >= 2 {
				if v := cleanText(firstNonEmptyStr(am[1], am[2])); v != "" {
					alt = v
				}
			}
			return fmt.Sprintf(`<img src="%s" alt="%s" loading="lazy">`, html.EscapeString(finalSrc), html.EscapeString(alt))
		case "a":
			hm := reAttrHref.FindStringSubmatch(attrs)
			if len(hm) == 0 {
				return ""
			}
			rawHref := strings.TrimSpace(html.UnescapeString(firstNonEmptyStr(hm[1], hm[2], hm[3])))
			abs := resolveAbsoluteURL(baseURL, rawHref)
			if abs == "" {
				return ""
			}
			return fmt.Sprintf(`<a href="%s" target="_blank" rel="noopener noreferrer">`, html.EscapeString(abs))
		default:
			return "<" + tag + ">"
		}
	})
	return strings.TrimSpace(out)
}

var (
	reStripScript = regexp.MustCompile(`(?is)<script\b[^>]*>[\s\S]*?</script>`)
	reStripStyle  = regexp.MustCompile(`(?is)<style\b[^>]*>[\s\S]*?</style>`)
	reStripIframe = regexp.MustCompile(`(?is)<(?:iframe|object|embed)\b[^>]*>[\s\S]*?</(?:iframe|object|embed)>`)
)

// sanitizeRichHTML 对后台富文本编辑器输入的 HTML 做严格白名单清洗，保留排版、图片、链接与表格，剔除危险脚本。
func sanitizeRichHTML(rawHTML string) string {
	cleaned := reStripScript.ReplaceAllString(rawHTML, "")
	cleaned = reStripStyle.ReplaceAllString(cleaned, "")
	cleaned = reStripIframe.ReplaceAllString(cleaned, "")
	allowed := map[string]bool{
		"p": true, "br": true, "div": true, "h2": true, "h3": true, "h4": true,
		"ul": true, "ol": true, "li": true, "blockquote": true, "pre": true, "code": true,
		"strong": true, "b": true, "em": true, "i": true, "u": true, "span": true,
		"img": true, "a": true, "table": true, "thead": true, "tbody": true, "tr": true, "th": true, "td": true,
		"hr": true, "figure": true, "figcaption": true,
	}
	out := reAnyTag.ReplaceAllStringFunc(cleaned, func(full string) string {
		isClosing := strings.HasPrefix(full, "</")
		m := reAnyTag.FindStringSubmatch(full)
		if len(m) < 3 {
			return ""
		}
		tag := strings.ToLower(m[1])
		attrs := m[2]
		if !allowed[tag] {
			return ""
		}
		if isClosing {
			if tag == "br" || tag == "img" || tag == "hr" {
				return ""
			}
			return "</" + tag + ">"
		}
		switch tag {
		case "br", "hr":
			return "<" + tag + ">"
		case "table":
			return `<table class="ad-price-table">`
		case "img":
			sm := reImgAttrSrc.FindStringSubmatch(attrs)
			if len(sm) == 0 {
				return ""
			}
			src := strings.TrimSpace(html.UnescapeString(firstNonEmptyStr(sm[1], sm[2], sm[3])))
			if !strings.HasPrefix(src, "/media/") && !strings.HasPrefix(src, "/static/") && !strings.HasPrefix(src, "/favicon-cache/") && !isSafeHTTPURL(src) {
				return ""
			}
			alt := "配图"
			if am := reImgAttrAlt.FindStringSubmatch(attrs); len(am) >= 2 {
				if v := cleanText(firstNonEmptyStr(am[1], am[2])); v != "" {
					alt = v
				}
			}
			return fmt.Sprintf(`<img src="%s" alt="%s" loading="lazy">`, html.EscapeString(src), html.EscapeString(alt))
		case "a":
			hm := reAttrHref.FindStringSubmatch(attrs)
			if len(hm) == 0 {
				return ""
			}
			href := strings.TrimSpace(html.UnescapeString(firstNonEmptyStr(hm[1], hm[2], hm[3])))
			if !strings.HasPrefix(href, "/") && !isSafeHTTPURL(href) {
				return ""
			}
			if strings.HasPrefix(href, "/") {
				return fmt.Sprintf(`<a href="%s">`, html.EscapeString(href))
			}
			return fmt.Sprintf(`<a href="%s" target="_blank" rel="noopener noreferrer">`, html.EscapeString(href))
		default:
			return "<" + tag + ">"
		}
	})
	return strings.TrimSpace(out)
}
