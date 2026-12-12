package main

import (
	"context"
	"crypto/tls"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log"
	"net"
	"net/http"
	"net/http/httptrace"
	"net/url"
	"os"
	"strings"
	"sync"
	"time"
)

type proxySettings struct {
	Idle, Dial, Handshake, Header, Workers int
	Limit, Interval                        int
	Target                                 string
}

func (o proxySettings) defaults() proxySettings {
	if o.Idle <= 0 {
		o.Idle = 90
	}
	if o.Dial <= 0 {
		o.Dial = 5
	}
	if o.Handshake <= 0 {
		o.Handshake = 6
	}
	if o.Header <= 0 {
		o.Header = 8
	}
	if o.Workers <= 0 {
		o.Workers = 6
	}
	if o.Limit < 1 || o.Limit > 32 {
		o.Limit = 6
	}
	if o.Target == "" {
		o.Target = "https://www.baidu.com/"
	}
	return o
}
func checkProbeURL(raw string) error {
	u, e := url.Parse(raw)
	if e != nil || len(raw) > 512 || u.Hostname() == "" || u.User != nil || u.RawQuery != "" || u.Fragment != "" || u.Scheme != "https" && u.Scheme != "http" || u.Port() != "" && u.Port() != "80" && u.Port() != "443" {
		return errors.New("测速网址仅支持公网 HTTP/HTTPS，不含账号、查询参数或片段，端口限 80 或 443")
	}
	if ip := net.ParseIP(u.Hostname()); ip != nil && (!ip.IsGlobalUnicast() || isCrawlerDisallowedIP(ip)) || strings.EqualFold(strings.TrimSuffix(u.Hostname(), "."), "localhost") {
		return errors.New("禁止内网测速")
	}
	return nil
}

type poolKey struct {
	Node                  proxyNode
	Host, Address, Scheme string
}
type proxyPool struct {
	tr   *http.Transport
	used time.Time
}

func (p *proxyManager) transport(key poolKey, endpoint *url.URL) *http.Transport {
	p.mu.Lock()
	defer p.mu.Unlock()
	if p.pools == nil {
		p.pools = make(map[poolKey]proxyPool)
	}
	now := time.Now()
	if v, ok := p.pools[key]; ok {
		v.used = now
		p.pools[key] = v
		return v.tr
	}
	if len(p.pools) >= 128 {
		var oldest poolKey
		var at time.Time
		for k, v := range p.pools {
			if at.IsZero() || v.used.Before(at) {
				oldest = k
				at = v.used
			}
		}
		p.pools[oldest].tr.CloseIdleConnections()
		delete(p.pools, oldest)
	}
	opt := p.config.Tuning.defaults()
	dialer := net.Dialer{Timeout: time.Duration(opt.Dial) * time.Second}
	tr := &http.Transport{Proxy: http.ProxyURL(endpoint), DialContext: func(ctx context.Context, network, addr string) (net.Conn, error) {
		conn, e := dialer.DialContext(ctx, network, addr)
		if e != nil {
			return nil, e
		}
		return &meteredConn{conn, p, key.Node.ID}, nil
	}, TLSHandshakeTimeout: time.Duration(opt.Handshake) * time.Second, ResponseHeaderTimeout: time.Duration(opt.Header) * time.Second, IdleConnTimeout: time.Duration(opt.Idle) * time.Second, MaxIdleConns: 4, MaxIdleConnsPerHost: 4, TLSClientConfig: &tls.Config{ClientSessionCache: tls.NewLRUClientSessionCache(2), ServerName: key.Host, MinVersion: tls.VersionTLS12}}
	p.pools[key] = proxyPool{tr, now}
	return tr
}

type slotBody struct {
	io.ReadCloser
	once    sync.Once
	release func()
}

func (b *slotBody) Close() error { defer b.once.Do(b.release); return b.ReadCloser.Close() }
func (b *slotBody) Read(buf []byte) (int, error) {
	n, e := b.ReadCloser.Read(buf)
	if e != nil {
		b.once.Do(b.release)
	}
	return n, e
}

type nodeSlots struct {
	active  int
	changed chan struct{}
}

func (s *nodeSlots) wake() {
	if s.changed != nil {
		close(s.changed)
		s.changed = nil
	}
}
func (p *proxyManager) acquire(ctx context.Context, id string) (func(), error) {
	p.mu.Lock()
	if p.slots == nil {
		p.slots = map[string]*nodeSlots{}
	}
	slot := p.slots[id]
	if slot == nil {
		slot = &nodeSlots{}
		p.slots[id] = slot
	}
	for slot.active >= p.config.Tuning.defaults().Limit {
		if slot.changed == nil {
			slot.changed = make(chan struct{})
		}
		changed := slot.changed
		p.mu.Unlock()
		select {
		case <-ctx.Done():
			return nil, ctx.Err()
		case <-changed:
		}
		p.mu.Lock()
	}
	slot.active++
	p.mu.Unlock()
	return func() { p.mu.Lock(); slot.active--; slot.wake(); p.mu.Unlock() }, nil
}

type proxyHistory struct {
	Stats  map[string]proxyStat
	Errors []string
	Memory map[string]time.Time
}

func (p *proxyManager) restore() {
	var h proxyHistory
	b, e := os.ReadFile(p.path + ".stats")
	if os.IsNotExist(e) {
		return
	}
	if e != nil || json.Unmarshal(b, &h) != nil {
		log.Print("代理统计文件读取失败")
		return
	}
	p.stats, p.failures, p.memory = h.Stats, h.Errors, h.Memory
	p.expire()
}
func (p *proxyManager) expire() {
	now := time.Now()
	for k, until := range p.memory {
		if !now.Before(until) {
			delete(p.memory, k)
			p.dirty = true
		}
	}
}
func (p *proxyManager) flush() {
	p.mu.Lock()
	defer p.mu.Unlock()
	p.expire()
	if p.path == "" || !p.dirty {
		return
	}
	if e := writeProxyFile(p.path+".stats", proxyHistory{p.stats, p.failures, p.memory}); e != nil {
		log.Printf("代理统计写入失败 %v", e)
		return
	}
	p.dirty = false
}
func (p *proxyManager) prefer(id, key string) (bool, bool) {
	p.mu.Lock()
	defer p.mu.Unlock()
	st := p.stats[id]
	down := p.config.Tuning.Interval > 0 && st.Misses >= 2 && time.Now().Before(st.Checked.Add(time.Duration(2*p.config.Tuning.Interval+1)*time.Minute))
	return time.Now().Before(p.memory[key]), down
}
func (p *proxyManager) remember(key string, via bool) {
	p.mu.Lock()
	defer p.mu.Unlock()
	if via {
		if p.memory == nil {
			p.memory = map[string]time.Time{}
		}
		if len(p.memory) >= 4096 {
			p.expire()
			if len(p.memory) >= 4096 {
				for k := range p.memory {
					delete(p.memory, k)
					break
				}
			}
		}
		p.memory[key] = time.Now().Add(30 * time.Minute)
	} else {
		delete(p.memory, key)
	}
	p.dirty = true
}

type speedSample struct {
	Connect, TLS, Wait, Total int64
	Code                      int
	Reused                    bool
	Failure                   string
}
type speedReport struct {
	At, Target string
	Samples    []speedSample
	Success    int
	Mean       int64
}

func (p *proxyManager) sample(ctx context.Context, n proxyNode, target string) speedSample {
	var v speedSample
	if checkProbeURL(target) != nil {
		v.Failure = "测速网址无效"
		return v
	}
	ctx, cancel := context.WithTimeout(ctx, 8*time.Second)
	defer cancel()
	var mu sync.Mutex
	start := time.Now()
	var tlsStart, ready time.Time
	trace := &httptrace.ClientTrace{
		TLSHandshakeStart: func() { mu.Lock(); tlsStart = time.Now(); mu.Unlock() },
		GotConn: func(info httptrace.GotConnInfo) {
			mu.Lock()
			defer mu.Unlock()
			ready = time.Now()
			v.Reused = info.Reused
			v.Connect = ready.Sub(start).Milliseconds()
			if !tlsStart.IsZero() && !info.Reused {
				v.Connect = tlsStart.Sub(start).Milliseconds()
				v.TLS = ready.Sub(tlsStart).Milliseconds()
			}
		},
	}
	r, _ := http.NewRequestWithContext(httptrace.WithClientTrace(ctx, trace), "GET", target, nil)
	cl := &http.Client{Timeout: 8 * time.Second, CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}
	resp, err := p.run(cl, r, n, "线路测速")
	headers := time.Now()
	if err == nil {
		_, err = io.Copy(io.Discard, io.LimitReader(resp.Body, 512<<10))
		resp.Body.Close()
	}
	mu.Lock()
	defer mu.Unlock()
	if !ready.IsZero() {
		v.Wait = headers.Sub(ready).Milliseconds()
	}
	v.Total = time.Since(start).Milliseconds()
	if resp != nil {
		v.Code = resp.StatusCode
	}
	if err != nil {
		v.Failure = "请求失败"
	} else if v.Code < 200 || v.Code >= 400 {
		v.Failure = fmt.Sprintf("HTTP %d", v.Code)
	}
	return v
}
func (p *proxyManager) measure(ctx context.Context, n proxyNode, target string, count int) (string, error) {
	if !n.Enabled {
		return "", errors.New("请先启用节点")
	}
	report := speedReport{At: time.Now().Format(time.DateTime), Target: target}
	for i := 0; i < count; i++ {
		v := p.sample(ctx, n, target)
		if ctx.Err() != nil {
			return "", ctx.Err()
		}
		report.Samples = append(report.Samples, v)
		if v.Failure == "" {
			report.Success++
			report.Mean += v.Total
		}
	}
	if report.Success > 0 {
		report.Mean /= int64(report.Success)
	}
	p.mu.Lock()
	defer p.mu.Unlock()
	if cur, ok := p.config.find(n.ID); !ok || cur != n || target != p.config.Tuning.defaults().Target {
		return "", errors.New("设置已变化，请重测")
	}
	if p.stats == nil {
		p.stats = map[string]proxyStat{}
	}
	st := p.stats[n.ID]
	st.Checked = time.Now()
	if report.Success == 0 {
		st.Misses++
	} else {
		st.Misses = 0
	}
	if count > 1 {
		st.Report = report
	}
	st.Trend = cut(append([]speedSample{report.Samples[len(report.Samples)-1]}, st.Trend...), 20)
	p.stats[n.ID] = st
	p.dirty = true
	if report.Success == 0 {
		return "", errors.New("测速全部失败，请检查节点和测速网址")
	}
	return fmt.Sprintf("成功 %d/%d，成功请求平均 %d ms", report.Success, count, report.Mean), nil
}
func (p *proxyManager) start(ctx context.Context) {
	go func() {
		tick := time.NewTicker(10 * time.Second)
		defer tick.Stop()
		for {
			select {
			case <-ctx.Done():
				return
			case <-tick.C:
				p.flush()
			}
		}
	}()
	go func() {
		tick := time.NewTicker(time.Minute)
		defer tick.Stop()
		for {
			select {
			case <-ctx.Done():
				return
			case <-tick.C:
			}
			p.mu.Lock()
			cfg := p.config
			p.mu.Unlock()
			if cfg.Tuning.Interval <= 0 {
				continue
			}
			for _, n := range cfg.Nodes {
				if ctx.Err() != nil {
					return
				}
				p.mu.Lock()
				last := p.stats[n.ID].Checked
				cur, _ := p.config.find(n.ID)
				same := cur == n && p.config.Tuning == cfg.Tuning
				p.mu.Unlock()
				if same && n.Enabled && time.Since(last) >= time.Duration(cfg.Tuning.Interval)*time.Minute {
					_, _ = p.measure(ctx, n, cfg.Tuning.defaults().Target, 1)
				}
			}
		}
	}()
}
func (s proxyStat) Health() string {
	if s.Checked.IsZero() {
		return "待检测"
	}
	if s.Misses >= 2 {
		return "连续失败"
	}
	if s.Misses == 1 {
		return "检测失败"
	}
	return "正常"
}
func (s proxyStat) Rate() string {
	if s.Requests == 0 {
		return "—"
	}
	return fmt.Sprintf("%.1f%%", 100*float64(s.Requests-s.Failed)/float64(s.Requests))
}
func (s speedSample) Bar() int {
	if s.Failure != "" {
		return 32
	}
	return min(32, 3+int(s.Total/100))
}
