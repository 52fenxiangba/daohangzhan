package main

import (
	"context"
	"errors"
	"fmt"
	"html"
	"io"
	"net"
	"net/http"
	"net/url"
	"regexp"
	"strings"
	"sync"
	"time"
)

// MonitorStatus 记录链接存活检测与 SEO 元信息抓取任务的实时进度。
type MonitorStatus struct {
	Running     bool   `json:"running"`
	TaskName    string `json:"task_name"`
	Total       int    `json:"total"`
	Done        int    `json:"done"`
	OKCount     int    `json:"ok_count"`
	DeadCount   int    `json:"dead_count"`
	ReviewCount int    `json:"review_count"`
	MetaUpdated int    `json:"meta_updated"`
	StartedAt   string `json:"started_at"`
	FinishedAt  string `json:"finished_at"`
	LastSummary string `json:"last_summary"`
}

// SiteMonitorService 负责站点链接存活检测与单次 SEO 副标题/简介自动抓取。
type SiteMonitorService struct {
	store          *Store
	allowPrivateIP bool
	client         *http.Client

	mu     sync.Mutex
	status MonitorStatus
}

var (
	rePageTitleTag   = regexp.MustCompile(`(?is)<title[^>]*>(.*?)</title>`)
	reMetaDescAttr1  = regexp.MustCompile(`(?is)<meta\b[^>]*\bname\s*=\s*["']?description["']?[^>]*\bcontent\s*=\s*(?:"([^"]*)"|'([^']*)'|([^\s>]+))`)
	reMetaDescAttr2  = regexp.MustCompile(`(?is)<meta\b[^>]*\bcontent\s*=\s*(?:"([^"]*)"|'([^']*)'|([^\s>]+))[^>]*\bname\s*=\s*["']?description["']?`)
	reOGDescAttr1    = regexp.MustCompile(`(?is)<meta\b[^>]*\bproperty\s*=\s*["']?og:description["']?[^>]*\bcontent\s*=\s*(?:"([^"]*)"|'([^']*)'|([^\s>]+))`)
	reInvalidTitleKW = regexp.MustCompile(`(?i)^(404|403|500|502|503|504|error|not found|forbidden|access denied|just a moment|attention required|安全验证|网站防火墙|拦截提示|站点已暂停|无法访问)`)
)

func NewSiteMonitorService(store *Store, allowPrivateIP bool) *SiteMonitorService {
	svc := &SiteMonitorService{
		store:          store,
		allowPrivateIP: allowPrivateIP,
	}
	dialer := &net.Dialer{Timeout: 5 * time.Second}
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
					return nil, fmt.Errorf("拦截非公网监控目标: %s", ip.String())
				}
			}
			if len(ips) == 0 {
				return nil, errors.New("无法解析目标主机 IP")
			}
			return dialer.DialContext(ctx, network, net.JoinHostPort(ips[0].String(), port))
		},
		MaxIdleConns:    24,
		IdleConnTimeout: 30 * time.Second,
	}
	svc.client = &http.Client{
		Timeout:   8 * time.Second,
		Transport: tr,
		CheckRedirect: func(req *http.Request, via []*http.Request) error {
			if len(via) >= 5 {
				return errors.New("重定向次数过多")
			}
			return svc.validateURL(req.URL.String())
		},
	}
	return svc
}

func (m *SiteMonitorService) validateURL(rawURL string) error {
	u, err := url.Parse(strings.TrimSpace(rawURL))
	if err != nil || (u.Scheme != "http" && u.Scheme != "https") {
		return errors.New("无效 http/https 地址")
	}
	host := u.Hostname()
	if host == "" {
		return errors.New("缺少主机名")
	}
	if !m.allowPrivateIP {
		if ip := net.ParseIP(host); ip != nil {
			if isDisallowedIP(ip) {
				return errors.New("禁止访问内网地址")
			}
		}
	}
	return nil
}

func (m *SiteMonitorService) Status() MonitorStatus {
	m.mu.Lock()
	defer m.mu.Unlock()
	return m.status
}

func (m *SiteMonitorService) Start(ctx context.Context) {
	if m == nil || m.store == nil {
		return
	}
	go func() {
		lastRun := time.Time{}
		ticker := time.NewTicker(1 * time.Minute)
		defer ticker.Stop()
		for {
			select {
			case <-ctx.Done():
				return
			case <-ticker.C:
				cfg := m.store.Settings()
				if !cfg.MonitorEnabled {
					continue
				}
				interval := cfg.MonitorIntervalMin
				if interval < 15 {
					interval = 360
				}
				if lastRun.IsZero() || time.Since(lastRun) >= time.Duration(interval)*time.Minute {
					if _, err := m.StartBatchTask("check", 0, nil); err == nil {
						lastRun = time.Now()
					}
				}
			}
		}
	}()
}

func firstNonEmptyCapture(m []string) string {
	for i := 1; i < len(m); i++ {
		if strings.TrimSpace(m[i]) != "" {
			return m[i]
		}
	}
	return ""
}

// extractSiteSEOMeta 从 HTML 字节流提取并清洗网站副标题 (<title>) 与简介 (<meta description>)。
func extractSiteSEOMeta(raw []byte, contentType string) (title string, desc string) {
	if len(raw) == 0 {
		return "", ""
	}
	utf8Text := string(decodeBodyToUTF8(raw, contentType))
	if m := rePageTitleTag.FindStringSubmatch(utf8Text); len(m) > 1 {
		t := cleanText(html.UnescapeString(m[1]))
		if t != "" && !reInvalidTitleKW.MatchString(t) {
			title = truncateRunes(t, 80)
		}
	}
	for _, re := range []*regexp.Regexp{reMetaDescAttr1, reMetaDescAttr2, reOGDescAttr1} {
		if m := re.FindStringSubmatch(utf8Text); len(m) > 1 {
			d := cleanText(html.UnescapeString(firstNonEmptyCapture(m)))
			if d != "" {
				desc = truncateRunes(d, 220)
				break
			}
		}
	}
	return title, desc
}

// Historical data used "dead" for every error. Reclassify on read as well.
func healthClass(status string, code int, reason string) string {
	if status != "dead" {
		return status
	}
	switch code {
	case 404, 410:
		return "dead"
	case 401, 403, 407, 451:
		return "restricted"
	case 429:
		return "limited"
	case 408, 504:
		return "timeout"
	case 0:
		switch {
		case strings.Contains(reason, "超时"):
			return "timeout"
		case strings.Contains(reason, "域名解析"):
			return "dns"
		case strings.Contains(reason, "证书"):
			return "tls"
		}
	}
	return "review"
}
func (s Site) HealthClass() string { return healthClass(s.LinkStatus, s.HTTPStatus, s.LinkError) }

var healthLabels = map[string]string{"dead": "疑似失效", "restricted": "访问受限", "limited": "请求限频", "timeout": "响应超时", "dns": "域名解析失败", "tls": "证书异常", "review": "待复核", "ok": "正常", "": "未检测"}

func (s Site) HealthLabel() string { return healthLabels[s.HealthClass()] }

func simplifyMonitorErr(err error) string {
	if err == nil {
		return ""
	}
	msg := err.Error()
	switch {
	case strings.Contains(strings.ToLower(msg), "timeout") || strings.Contains(msg, "deadline exceeded"):
		return "连接超时"
	case strings.Contains(msg, "no such host"):
		return "域名解析失败"
	case strings.Contains(msg, "connection refused"):
		return "连接被拒绝"
	case strings.Contains(msg, "certificate"):
		return "TLS证书异常"
	default:
		return truncateRunes(msg, 60)
	}
}

// InspectSite 检测单个站点链接是否存活，并按需抓取 SEO 副标题与简介。
func (m *SiteMonitorService) InspectSite(ctx context.Context, site Site, fetchMeta, forceMeta bool) SiteMonitorUpdate {

	module := "monitor"
	if choice, _ := ctx.Value(routeKey{}).(routeChoice); choice.module == "seo" {
		module = "seo"
	}
	route := m.store.proxyConfig().Routes[module]
	if !strings.HasPrefix(route, "dual:") {
		return m.inspectRoute(withRoute(ctx, module, route), site, fetchMeta, forceMeta)
	}
	results := make(chan SiteMonitorUpdate, 1)
	go func() {
		results <- m.inspectRoute(withRoute(ctx, module, "only:"+strings.TrimPrefix(route, "dual:")), site, fetchMeta, forceMeta)
	}()
	direct := m.inspectRoute(withRoute(ctx, module, "direct"), site, fetchMeta, forceMeta)
	proxy := <-results
	label := func(u SiteMonitorUpdate) string {
		if u.HTTPStatus > 0 {
			return fmt.Sprint(u.HTTPStatus)
		}
		return u.LinkError
	}
	best := direct
	if proxy.LinkStatus == "ok" && (direct.LinkStatus != "ok" || !direct.UpdateMeta && proxy.UpdateMeta) || direct.LinkStatus == "dead" && proxy.LinkStatus == "restricted" {
		best = proxy
	}
	best.LineResults = "直连 " + label(direct) + " · 代理 " + label(proxy)
	return best
}
func (m *SiteMonitorService) inspectRoute(ctx context.Context, site Site, fetchMeta, forceMeta bool) (upd SiteMonitorUpdate) {
	start := time.Now()
	defer func() {
		upd.CheckedURL = site.URL
		upd.DurationMS = max(int64(1), time.Since(start).Milliseconds())
		upd.LinkStatus = healthClass(upd.LinkStatus, upd.HTTPStatus, upd.LinkError)
		if upd.LinkStatus != "ok" {
			upd.MarkMetaFetched = false
		}
	}()
	nowStr := time.Now().Format("2006-01-02 15:04:05")
	upd = SiteMonitorUpdate{
		SiteID:        site.ID,
		LastCheckedAt: nowStr,
	}
	needMeta := forceMeta || (fetchMeta && !site.MetaFetched)

	if err := m.validateURL(site.URL); err != nil {
		upd.LinkStatus = "dead"
		upd.LinkError = err.Error()
		if needMeta {
			upd.MarkMetaFetched = true
		}
		return upd
	}

	req, err := http.NewRequestWithContext(ctx, http.MethodGet, site.URL, nil)
	if err != nil {
		upd.LinkStatus = "dead"
		upd.LinkError = simplifyMonitorErr(err)
		if needMeta {
			upd.MarkMetaFetched = true
		}
		return upd
	}
	req.Header.Set("User-Agent", "Mozilla/5.0 (Windows NT 10.0; Win64; x64) AppleWebKit/537.36 (KHTML, like Gecko) Chrome/131.0.0.0 Safari/537.36")
	req.Header.Set("Accept", "text/html,application/xhtml+xml,application/xml;q=0.9,*/*;q=0.8")
	req.Header.Set("Accept-Language", "zh-CN,zh;q=0.9,en;q=0.8")

	resp, err := m.store.outbound(m.client, req, "monitor")
	if err != nil {
		upd.LinkStatus = "dead"
		upd.LinkError = simplifyMonitorErr(err)
		if needMeta {
			upd.MarkMetaFetched = true
		}
		return upd
	}
	defer resp.Body.Close()

	upd.HTTPStatus = resp.StatusCode
	if resp.Request != nil && resp.Request.URL != nil && !strings.EqualFold(req.URL.Hostname(), resp.Request.URL.Hostname()) {
		upd.RedirectHost = resp.Request.URL.Hostname()
		needMeta = false
	}
	if resp.StatusCode >= 200 && resp.StatusCode < 400 {
		upd.LinkStatus = "ok"
	} else {
		upd.LinkStatus = "dead"
		upd.LinkError = fmt.Sprintf("HTTP %d", resp.StatusCode)
	}

	if needMeta {
		upd.MarkMetaFetched = true
		if upd.LinkStatus == "ok" {
			body, rerr := io.ReadAll(io.LimitReader(resp.Body, 128*1024))
			if rerr == nil && len(body) > 0 {
				title, desc := extractSiteSEOMeta(body, resp.Header.Get("Content-Type"))
				if title != "" || desc != "" {
					upd.UpdateMeta = true
					upd.SubTitle = title
					upd.Desc = desc
				}
			}
		}
	}
	return upd
}

// CheckOneNow 同步检测单个站点并立即落盘。
func (m *SiteMonitorService) CheckOneNow(ctx context.Context, siteID int, forceMeta bool) (SiteMonitorUpdate, error) {
	site, ok := m.store.SiteByID(siteID)
	if !ok {
		return SiteMonitorUpdate{}, errors.New("站点不存在")
	}
	upd := m.InspectSite(ctx, site, true, forceMeta)
	if _, err := m.store.ApplySiteMonitorResults([]SiteMonitorUpdate{upd}); err != nil {
		return upd, err
	}
	return upd, nil
}

// StartBatchTask 异步启动全站/指定分类/勾选站点的链接监控与 SEO 抓取任务。
func (m *SiteMonitorService) StartBatchTask(mode string, catID int, siteIDs []int) (int, error) {
	var candidates []Site
	all := m.store.SitesByCategory(catID, "")
	if len(siteIDs) > 0 {
		idSet := make(map[int]bool, len(siteIDs))
		for _, id := range siteIDs {
			if id > 0 {
				idSet[id] = true
			}
		}
		for _, s := range all {
			if idSet[s.ID] {
				candidates = append(candidates, s)
			}
		}
	} else {
		candidates = all
	}

	var targets []Site
	var taskName string
	fetchMeta := false
	forceMeta := false

	switch mode {
	case "review":
		taskName = "仅复检异常链接"
		for _, st := range candidates {
			if st.LinkStatus != "" && st.LinkStatus != "ok" {
				targets = append(targets, st)
			}
		}
	case "meta_missing":
		taskName = "单次补抓未采集 SEO 副标题/简介"
		fetchMeta = true
		for _, s := range candidates {
			if !s.MetaFetched {
				targets = append(targets, s)
			}
		}
	case "meta_force":
		taskName = "手动强制重抓 SEO 副标题/简介"
		fetchMeta = true
		forceMeta = true
		targets = candidates
	default:
		taskName = "全站链接存活检测"
		fetchMeta = m.store.Settings().MonitorAutoMeta
		targets = candidates
	}

	if len(targets) == 0 {
		return 0, errors.New("没有需要处理的目标站点（若要重抓已采集站点的 SEO，请使用「强制重新抓取更新」）")
	}

	m.mu.Lock()
	if m.status.Running {
		m.mu.Unlock()
		return 0, errors.New("当前已有监控抓取任务正在运行中，请稍候")
	}
	nowStr := time.Now().Format("2006-01-02 15:04:05")
	m.status = MonitorStatus{
		Running:   true,
		TaskName:  taskName,
		Total:     len(targets),
		StartedAt: nowStr,
	}
	m.mu.Unlock()

	go func() {
		jobs := make(chan Site, len(targets))
		for _, s := range targets {
			jobs <- s
		}
		close(jobs)

		results := make(chan SiteMonitorUpdate, len(targets))
		var wg sync.WaitGroup
		cfg := m.store.proxyConfig()
		opt := cfg.Tuning.defaults()
		workers := opt.Workers
		module := "monitor"
		if mode == "meta_missing" || mode == "meta_force" {
			module = "seo"
		}
		if route := cfg.Routes[module]; route != "" && route != "direct" {
			workers = min(workers, opt.Limit)
		}
		if len(targets) < workers {
			workers = len(targets)
		}
		for i := 0; i < workers; i++ {
			wg.Add(1)
			go func() {
				defer wg.Done()
				for s := range jobs {
					ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
					if mode == "meta_missing" || mode == "meta_force" {
						ctx = withRoute(ctx, "seo", "")
					}
					upd := m.InspectSite(ctx, s, fetchMeta, forceMeta)
					cancel()
					results <- upd
				}
			}()
		}
		go func() {
			wg.Wait()
			close(results)
		}()

		var batch []SiteMonitorUpdate
		flush := func() {
			if len(batch) == 0 {
				return
			}
			metaAdded, _ := m.store.ApplySiteMonitorResults(batch)
			m.mu.Lock()
			m.status.MetaUpdated += metaAdded
			m.mu.Unlock()
			batch = batch[:0]
		}

		for upd := range results {
			batch = append(batch, upd)
			m.mu.Lock()
			m.status.Done++
			if upd.LinkStatus == "ok" {
				m.status.OKCount++
			} else if upd.LinkStatus == "dead" {
				m.status.DeadCount++
			} else {
				m.status.ReviewCount++
			}
			m.mu.Unlock()
			if len(batch) >= 20 {
				flush()
			}
		}
		flush()

		m.mu.Lock()
		m.status.Running = false
		m.status.FinishedAt = time.Now().Format("2006-01-02 15:04:05")
		m.status.LastSummary = fmt.Sprintf("%s完成：共检测 %d 站，正常 %d，疑似失效 %d，待复核 %d，更新 SEO %d 站",
			m.status.TaskName, m.status.Done, m.status.OKCount, m.status.DeadCount, m.status.ReviewCount, m.status.MetaUpdated)
		m.mu.Unlock()
	}()

	return len(targets), nil
}
