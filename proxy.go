package main

import (
	"context"
	"crypto/rand"
	"daohangzhan/internal/localalias"

	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"
)

type proxyNode struct {
	Backup                               string
	ID, Name, Kind, Host, User, Password string
	Port                                 int
	Enabled                              bool
}
type proxyConfig struct {
	Tuning proxySettings
	Nodes  []proxyNode
	Routes map[string]string
}
type proxyStat struct {
	Up, Down, Fresh, Reused, ColdMS, WarmMS, Resumed, Switches int64
	Checked                                                    time.Time
	Misses                                                     int
	Report                                                     speedReport
	Trend                                                      []speedSample
	Requests, Failed                                           int
	LastMS                                                     int64
	Last, IP                                                   string
}
type proxyManager struct {
	dns      map[string]dnsEntry
	pools    map[poolKey]proxyPool
	slots    map[string]*nodeSlots
	memory   map[string]time.Time
	dirty    bool
	mu       sync.Mutex
	path     string
	config   proxyConfig
	stats    map[string]proxyStat
	failures []string
}
type proxyRule struct{ Key, Label, Route string }

var proxyRules = []proxyRule{
	{"monitor", "站点存活与随检 SEO", ""}, {"seo", "单独刷新 SEO", ""}, {"feed", "采集列表与订阅", ""}, {"article", "原文与链接检查", ""}, {"image", "正文图片下载", ""}, {"icon", "远程 ICO 探测", ""}, {"backlink", "友链回访", ""},
}

func (p *proxyManager) load(storePath string) error {
	if storePath == "" {
		return nil
	}
	p.path = filepath.Join(filepath.Dir(storePath), "proxy-private.json")
	b, e := os.ReadFile(p.path)
	if os.IsNotExist(e) {
		return nil
	}
	if e != nil || json.Unmarshal(b, &p.config) != nil {
		return errors.New("代理配置读取失败，请检查 proxy-private.json")
	}
	p.restore()
	return nil
}
func writeProxyFile(path string, c any) error {
	if path != "" {
		b, e := json.Marshal(c)
		if e != nil {
			return e
		}
		f, e := os.CreateTemp(filepath.Dir(path), "proxy-private.*")
		if e != nil {
			return e
		}
		defer os.Remove(f.Name())
		_, e = f.Write(b)
		ce := f.Close()
		if e != nil {
			return e
		}
		if ce != nil {
			return ce
		}
		if e = os.Rename(f.Name(), path); e != nil {
			return e
		}
	}
	return nil
}
func (p *proxyManager) save(c proxyConfig) error {
	if e := writeProxyFile(p.path, c); e != nil {
		return e
	}
	p.config = c
	return nil
}
func (c proxyConfig) find(id string) (proxyNode, bool) {
	for _, n := range c.Nodes {
		if id == n.ID {
			return n, true
		}
	}
	return proxyNode{}, false
}
func (s *Store) proxyConfig() proxyConfig {
	if s == nil {
		return proxyConfig{}
	}
	p := &s.proxies
	p.mu.Lock()
	defer p.mu.Unlock()
	return p.config // immutable after publication
}

type routeKey struct{}
type routeChoice struct{ module, route string }

func withRoute(ctx context.Context, module, route string) context.Context {
	return context.WithValue(ctx, routeKey{}, routeChoice{module, route})
}

// Pin the validated public address on each redirect, preserving HTTP Host and TLS identity.
type pinnedProxy struct {
	endpoint *url.URL
	manager  *proxyManager
	node     proxyNode
}

func (p pinnedProxy) RoundTrip(r *http.Request) (*http.Response, error) {
	u := r.URL
	if u.User != nil || (u.Scheme != "http" && u.Scheme != "https") || u.Hostname() == "" {
		return nil, errors.New("不允许的代理目标")
	}
	ips, e := p.manager.resolve(r.Context(), u.Hostname())
	if e != nil {
		return nil, e
	}
	q := r.Clone(r.Context())
	q.Host = u.Host
	port := u.Port()
	if port == "" {
		port = "80"
		if u.Scheme == "https" {
			port = "443"
		}
	}
	q.URL.Host = p.manager.address(p.node, u.Hostname(), port, u.Scheme, ips)
	if p.endpoint.Scheme == "http" && u.Scheme == "http" {
		// Force an absolute URI with the pinned IP even when the Host header is a domain.
		q.URL.Opaque = "http://" + q.URL.Host + u.EscapedPath()
		if u.Path == "" {
			q.URL.Opaque += "/"
		}
	}
	tr := p.manager.transport(poolKey{p.node, u.Hostname(), q.URL.Host, u.Scheme}, p.endpoint)
	release, e := p.manager.acquire(q.Context(), p.node.ID)
	if e != nil {
		return nil, e
	}
	resp, e := p.manager.round(tr, q, p.node)
	if e != nil {
		release()
	} else {
		resp.Body = &slotBody{ReadCloser: resp.Body, release: release}
	}
	if resp != nil {
		resp.Request = r
	}
	return resp, e
}
func (p *proxyManager) run(client *http.Client, r *http.Request, n proxyNode, module string) (*http.Response, error) {
	if !n.Enabled {
		return nil, errors.New("代理节点不存在或未启用")
	}
	host := n.Host
	if net.ParseIP(host) == nil {
		if !localalias.Valid(host) {
			return nil, errors.New("代理域名须解析至 127.0.0.1")
		}
		host = "127.0.0.1"
	}
	endpoint := &url.URL{Scheme: n.Kind, Host: net.JoinHostPort(host, fmt.Sprint(n.Port))}
	if n.User != "" {
		endpoint.User = url.UserPassword(n.User, n.Password)
	}
	c := *client
	c.Transport = pinnedProxy{endpoint, p, n}
	start := time.Now()
	resp, e := c.Do(r)
	reason := ""
	if e != nil {
		reason = "代理连接失败"
		if errors.Is(e, context.DeadlineExceeded) {
			reason = "代理超时"
		} else if strings.Contains(strings.ToLower(e.Error()), "authentic") || strings.Contains(e.Error(), "credentials") {
			reason = "代理认证失败"
		}
		e = errors.New(reason)
	} else if resp.StatusCode >= 400 {
		reason = fmt.Sprintf("HTTP %d", resp.StatusCode)
	}
	p.mu.Lock()
	defer p.mu.Unlock()
	if p.stats == nil {
		p.stats = map[string]proxyStat{}
	}
	st := p.stats[n.ID]
	if module == "出口测试" {
		st.IP = ""
	}
	st.Requests++
	st.LastMS = time.Since(start).Milliseconds()
	st.Last = start.Format("01-02 15:04:05")
	if reason != "" {
		st.Failed++

		p.failures = append([]string{fmt.Sprintf("%s · %s · %s · %s · %s", st.Last, n.Name, module, r.URL.Hostname(), reason)}, p.failures...)
		p.failures = cut(p.failures, 50)
	}
	p.stats[n.ID] = st
	p.dirty = true
	return resp, e
}

func (s *Store) outbound(client *http.Client, r *http.Request, module string) (*http.Response, error) {
	c := s.proxyConfig()
	choice, _ := r.Context().Value(routeKey{}).(routeChoice)
	if module == "feed" && choice.module != "" {
		module = choice.module
	}
	route := choice.route
	if route == "" {
		route = c.Routes[module]
	}
	if route == "" || route == "direct" {
		return client.Do(r)
	}
	mode, id, _ := strings.Cut(route, ":")
	n, _ := c.find(id)
	via := func(cl *http.Client) (*http.Response, error) { return s.proxies.via(cl, r, c, n, module) }
	if mode == "only" {
		return via(client)
	}
	if mode != "auto" && mode != "first" {
		return nil, errors.New("无效代理策略")
	}
	first := func(cl *http.Client) (*http.Response, error) { return cl.Do(r) }
	second := via
	key := id + "|" + r.URL.Scheme + "://" + strings.ToLower(r.URL.Host)
	remembered, down := s.proxies.prefer(id, key)
	proxyFirst := mode == "first" || remembered
	if down {
		proxyFirst = false
	}
	if proxyFirst {
		first, second = second, first
	}
	cl := *client
	if deadline, ok := r.Context().Deadline(); ok {
		half := time.Until(deadline) / 2
		if half > 0 && (cl.Timeout == 0 || cl.Timeout > half) {
			cl.Timeout = half
		}
	}
	resp, e := first(&cl)
	if r.Context().Err() != nil || e == nil && resp.StatusCode != 403 && resp.StatusCode != 408 && resp.StatusCode != 429 && resp.StatusCode != 451 && resp.StatusCode < 500 {
		return resp, e
	}
	if e == nil {
		resp.Body.Close()
	}
	resp, e = second(client)
	if mode == "auto" && e == nil && resp.StatusCode >= 200 && resp.StatusCode < 400 {
		s.proxies.remember(key, !proxyFirst)
	}
	return resp, e
}

func (p *proxyManager) probe(ctx context.Context, n proxyNode) (string, error) {
	r, _ := http.NewRequestWithContext(ctx, "GET", "https://myip.ipip.net/", nil)
	start := time.Now()
	resp, e := p.run(&http.Client{Timeout: 12 * time.Second, CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}, r, n, "出口测试")
	if e != nil {
		return "", e
	}
	defer resp.Body.Close()
	b, e := io.ReadAll(io.LimitReader(resp.Body, 2048))
	ip := parseExitIP(string(b))
	if e != nil || resp.StatusCode != 200 || ip == "" {
		if resp.StatusCode < 400 {
			p.mu.Lock()
			st := p.stats[n.ID]
			st.Failed++
			p.stats[n.ID] = st
			p.dirty = true
			p.failures = cut(append([]string{start.Format("01-02 15:04:05") + " · " + n.Name + " · 出口检测未返回有效 IP"}, p.failures...), 50)
			p.mu.Unlock()
		}
		return "", errors.New("出口检测未返回有效 IP")
	}
	p.mu.Lock()
	st := p.stats[n.ID]
	st.IP = ip
	p.stats[n.ID] = st
	p.dirty = true
	p.mu.Unlock()
	return fmt.Sprintf("出口 IP %s，耗时 %d ms", ip, time.Since(start).Milliseconds()), nil
}
func parseExitIP(body string) string {
	for _, field := range strings.Fields(strings.ReplaceAll(body, "：", " ")) {
		if ip := net.ParseIP(field); ip != nil && ip.IsGlobalUnicast() && !isCrawlerDisallowedIP(ip) {
			return ip.String()
		}
	}
	return ""
}

type proxyOption struct {
	Value, Label string
	Selected     bool
}
type proxyRow struct {
	proxyNode
	Stat        proxyStat
	HasPassword bool
}
type proxyView struct {
	Tuning     proxySettings
	Remembered int
	Nodes      []proxyRow
	Rules      []proxyRule
	Editing    proxyRow
	Errors     []string
}

func (v proxyView) Options(key, route string) []proxyOption {
	var opts []proxyOption
	add := func(value, label string) { opts = append(opts, proxyOption{value, label, value == route}) }
	if key == "source" {
		add("", "跟随各模块")
	}
	add("direct", "直连")
	for _, n := range v.Nodes {
		if !n.Enabled {
			continue
		}
		add("only:"+n.ID, "仅代理 · "+n.Name)
		add("auto:"+n.ID, "直连失败转代理 · "+n.Name)
		add("first:"+n.ID, "代理失败转直连 · "+n.Name)
		if key == "monitor" {
			add("dual:"+n.ID, "双线路检测 · "+n.Name)
		}
	}
	for _, opt := range opts {
		if opt.Selected {
			return opts
		}
	}
	if route != "" {
		add(route, "节点不可用，请重新选择")
	}
	return opts
}
func (p *proxyManager) view(id string) proxyView {
	p.mu.Lock()
	defer p.mu.Unlock()
	p.expire()
	v := proxyView{Tuning: p.config.Tuning.defaults(), Remembered: len(p.memory), Errors: p.failures, Editing: proxyRow{proxyNode: proxyNode{Host: "127.0.0.1", Port: 1080, User: "dhzproxy", Enabled: true}}}
	for _, n := range p.config.Nodes {
		row := proxyRow{n, p.stats[n.ID], n.Password != ""}
		row.Password = ""
		v.Nodes = append(v.Nodes, row)
		if id == n.ID {
			v.Editing = row
		}
	}
	for _, rule := range proxyRules {
		rule.Route = p.config.Routes[rule.Key]
		v.Rules = append(v.Rules, rule)
	}
	return v
}
func (c proxyConfig) valid(key, route string) bool {
	if route == "" || route == "direct" {
		return true
	}
	mode, id, _ := strings.Cut(route, ":")
	n, ok := c.find(id)
	return ok && n.Enabled && (mode == "auto" || mode == "first" || mode == "only" || mode == "dual" && key == "monitor")
}
func (a *App) proxyAdmin(w http.ResponseWriter, r *http.Request) {
	sess, ok := a.requireAdmin(w, r)
	if !ok {
		return
	}
	if r.Method == "POST" {
		if !a.verifyAdminCSRF(w, r, sess) {
			return
		}
		msg, e := a.store.changeProxy(r)
		failure := ""
		if e != nil {
			failure = e.Error()
			msg = ""
		}
		a.adminRedirect(w, r, "/admin/proxy", msg, failure)
		return
	}
	if r.URL.Query().Get("live") == "1" {
		p := &a.store.proxies
		data := map[string][]string{}
		p.mu.Lock()
		for _, n := range p.config.Nodes {
			st := p.stats[n.ID]
			data[n.ID] = []string{fmt.Sprint(st.Fresh) + " / " + st.Avg(st.ColdMS, st.Fresh), fmt.Sprint(st.Reused) + " / " + st.Avg(st.WarmMS, st.Reused), st.ReuseRate(), fmt.Sprint(st.Resumed), st.Volume(st.Up) + " / " + st.Volume(st.Down), fmt.Sprint(st.Switches)}
		}
		p.mu.Unlock()
		w.Header().Set("Content-Type", "application/json")
		w.Header().Set("Cache-Control", "no-store")
		_ = json.NewEncoder(w).Encode(data)
		return
	}
	d := a.baseAdminData(r, sess, "proxy", "代理管理")
	d.Proxy = a.store.proxies.view(r.URL.Query().Get("edit"))
	a.renderAdmin(w, "admin.html", d)
}
func (s *Store) changeProxy(r *http.Request) (string, error) {
	p := &s.proxies
	id, action := r.PostFormValue("id"), r.PostFormValue("action")
	if action == "speed" {
		cfg := s.proxyConfig()
		n, _ := cfg.find(id)
		return p.measure(r.Context(), n, cfg.Tuning.defaults().Target, 5)
	}
	if action == "test" {
		n, _ := s.proxyConfig().find(id)
		return p.probe(r.Context(), n)
	}
	s.mu.RLock()
	defer s.mu.RUnlock()
	p.mu.Lock()
	defer p.mu.Unlock()
	c := p.config
	c.Nodes = append([]proxyNode(nil), c.Nodes...)
	old, ok := c.find(id)
	if action == "forget" {
		p.memory = nil
		p.dirty = true
		return "已清空线路记忆", nil
	}
	if action == "tune" {
		opt := proxySettings{Limit: num(r.PostFormValue("limit")), Interval: num(r.PostFormValue("interval")), Target: strings.TrimSpace(r.PostFormValue("target"))}
		for _, field := range []struct {
			name  string
			value *int
			max   int
		}{{"idle", &opt.Idle, 600}, {"dial", &opt.Dial, 60}, {"tls", &opt.Handshake, 60}, {"header", &opt.Header, 60}, {"workers", &opt.Workers, 32}} {
			if raw := r.PostFormValue(field.name); raw != "" {
				v := num(raw)
				if v < 1 || v > field.max {
					return "", errors.New("请检查超时和并发设置范围")
				}
				*field.value = v
			}
		}
		if opt.Limit < 1 || opt.Limit > 32 || opt.Interval < 0 || opt.Interval > 1440 {
			return "", errors.New("并发范围 1–32，检测间隔 0–1440 分钟")
		}
		if e := checkProbeURL(opt.Target); e != nil {
			return "", e
		}
		c.Tuning = opt
	} else if action == "routes" {
		c.Routes = map[string]string{}
		for _, rule := range proxyRules {
			route := r.PostFormValue(rule.Key)
			if route == "" || !c.valid(rule.Key, route) {
				return "", errors.New("线路已失效，请刷新后重选")
			}
			c.Routes[rule.Key] = route
		}
	} else if action == "save" || action == "delete" {
		if !ok && (id != "" || action == "delete") {
			return "", errors.New("节点不存在")
		}
		enabled := r.PostFormValue("enabled") == "on"
		if ok && (!enabled || action == "delete") {
			for _, node := range c.Nodes {
				if node.Backup == id {
					return "", errors.New("请先解除备用节点绑定 " + node.Name)
				}
			}
			for _, route := range c.Routes {
				if strings.HasSuffix(route, ":"+id) {
					return "", errors.New("请先解除模块线路绑定")
				}
			}
			for _, src := range s.data.CrawlSources {
				if strings.HasSuffix(src.ProxyRoute, ":"+id) {
					return "", errors.New("请先解除信源绑定 " + src.Name)
				}
			}
		}
		if action == "delete" {
			for i, n := range c.Nodes {
				if id == n.ID {
					c.Nodes = append(c.Nodes[:i], c.Nodes[i+1:]...)
					break
				}
			}
		} else {
			field := func(k string) string { return strings.TrimSpace(r.PostFormValue(k)) }
			backup := field("backup")
			if backup != "" {
				alt, exists := c.find(backup)
				if !exists || !alt.Enabled || id == backup {
					return "", errors.New("请选择其他启用中的备用节点")
				}
			}
			n := proxyNode{backup, id, field("name"), field("kind"), field("host"), field("user"), r.PostFormValue("password"), num(field("port")), enabled}
			ip := net.ParseIP(n.Host)
			if n.Name == "" || len(n.Name) > 100 || (ip == nil && !localalias.Valid(n.Host)) || (ip != nil && !ip.IsLoopback() && (isDisallowedIP(ip) || !ip.IsGlobalUnicast())) || n.Port < 1 || n.Port > 65535 || (n.Kind != "socks5" && n.Kind != "http") {
				return "", errors.New("请检查名称、协议、端口和地址，支持回环或公网 IP、指向 127.0.0.1 的本地域名")
			}
			if ok && n.Password == "" && field("clear") == "" {
				if old.Password != "" && (n.Host != old.Host || n.Port != old.Port || n.Kind != old.Kind || n.User != old.User) {
					return "", errors.New("更换代理地址或账号请重新填写密码或选择清除")
				}
				n.Password = old.Password
			}
			if len(n.User) > 255 || len(n.Password) > 255 || (n.User == "") != (n.Password == "") || strings.Contains(n.User, ":") {
				return "", errors.New("账号密码请同时填写或同时留空，最多各 255 字节，账号不能包含冒号")
			}
			if ok {
				for i, node := range c.Nodes {
					if node.ID == id {
						c.Nodes[i] = n
					}
				}
			} else {
				var b [8]byte
				if _, e := rand.Read(b[:]); e != nil {
					return "", e
				}
				n.ID = fmt.Sprintf("%x", b)
				c.Nodes = append(c.Nodes, n)
			}
		}
	} else {
		return "", errors.New("无效操作")
	}
	before := p.config.Tuning.defaults()
	if p.save(c) != nil {
		return "", errors.New("代理配置写入失败，请检查数据目录权限")
	}
	after := c.Tuning.defaults()
	if before.Idle != after.Idle || before.Dial != after.Dial || before.Handshake != after.Handshake || before.Header != after.Header {
		for _, pool := range p.pools {
			pool.tr.CloseIdleConnections()
		}
		p.pools = nil
	}
	if before.Limit != c.Tuning.defaults().Limit {
		for _, v := range p.slots {
			v.wake()
		}
	}
	if before.Target != c.Tuning.defaults().Target {
		for k, st := range p.stats {
			st.Checked = time.Time{}
			st.Misses = 0
			st.Report = speedReport{}
			st.Trend = nil
			p.stats[k] = st
		}
		p.dirty = true
	}
	if (action == "save" || action == "delete") && id != "" {
		for k, v := range p.pools {
			if k.Node.ID == id {
				v.tr.CloseIdleConnections()
				delete(p.pools, k)
			}
		}
		for k := range p.memory {
			if strings.HasPrefix(k, id+"|") {
				delete(p.memory, k)
			}
		}
		next, _ := c.find(id)
		if action == "delete" || next.Host != old.Host || next.Port != old.Port || next.Kind != old.Kind {
			delete(p.stats, id)
		}
		p.dirty = true
	}
	return "代理设置已保存", nil
}
