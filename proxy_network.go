package main

import (
	"context"
	"errors"
	"fmt"
	"net"
	"net/http"
	"net/http/httptrace"
	"strings"
	"sync/atomic"
	"time"
)

type dnsEntry struct {
	ips   []net.IP
	until time.Time
}

func (p *proxyManager) resolve(ctx context.Context, host string) ([]net.IP, error) {
	host = strings.ToLower(host)
	p.mu.Lock()
	entry := p.dns[host]
	p.mu.Unlock()
	if time.Now().Before(entry.until) {
		return entry.ips, nil
	}
	ips, err := net.DefaultResolver.LookupIP(ctx, "ip", host)
	if err != nil || len(ips) == 0 {
		return nil, errors.New("代理目标解析失败")
	}
	for _, ip := range ips {
		if !ip.IsGlobalUnicast() || isCrawlerDisallowedIP(ip) {
			return nil, errors.New("禁止代理访问内部地址")
		}
	}
	p.mu.Lock()
	defer p.mu.Unlock()
	if p.dns == nil {
		p.dns = map[string]dnsEntry{}
	}
	if len(p.dns) >= 2048 {
		for k := range p.dns {
			delete(p.dns, k)
			break
		}
	}
	p.dns[host] = dnsEntry{ips, time.Now().Add(30 * time.Second)}
	return ips, nil
}

// Only reuse addresses still present in the validated result set.
func (p *proxyManager) address(n proxyNode, host, port, scheme string, ips []net.IP) string {
	p.mu.Lock()
	defer p.mu.Unlock()
	best := net.JoinHostPort(ips[0].String(), port)
	var latest time.Time
	for _, ip := range ips {
		addr := net.JoinHostPort(ip.String(), port)
		pool := p.pools[poolKey{n, host, addr, scheme}]
		if pool.used.After(latest) && time.Since(pool.used) < time.Duration(p.config.Tuning.defaults().Idle)*time.Second {
			best = addr
			latest = pool.used
		} else if latest.IsZero() && ip.To4() != nil {
			best = addr
		}
	}
	return best
}

type meteredConn struct {
	net.Conn
	p  *proxyManager
	id string
}

func (c *meteredConn) add(up, down int) {
	c.p.mu.Lock()
	defer c.p.mu.Unlock()
	if c.p.stats == nil {
		c.p.stats = map[string]proxyStat{}
	}
	st := c.p.stats[c.id]
	st.Up += int64(up)
	st.Down += int64(down)
	c.p.stats[c.id] = st
	c.p.dirty = true
}
func (c *meteredConn) Read(b []byte) (int, error) {
	n, e := c.Conn.Read(b)
	if n > 0 {
		c.add(0, n)
	}
	return n, e
}
func (c *meteredConn) Write(b []byte) (int, error) {
	n, e := c.Conn.Write(b)
	if n > 0 {
		c.add(n, 0)
	}
	return n, e
}

func (p *proxyManager) round(tr *http.Transport, q *http.Request, n proxyNode) (*http.Response, error) {
	var reused atomic.Bool
	trace := &httptrace.ClientTrace{GotConn: func(info httptrace.GotConnInfo) { reused.Store(info.Reused) }}
	start := time.Now()
	resp, e := tr.RoundTrip(q.WithContext(httptrace.WithClientTrace(q.Context(), trace)))
	ms := time.Since(start).Milliseconds()
	p.mu.Lock()
	defer p.mu.Unlock()
	if e != nil {
		delete(p.dns, strings.ToLower(q.Host))
		return resp, e
	}
	if p.stats == nil {
		p.stats = map[string]proxyStat{}
	}
	st := p.stats[n.ID]
	if reused.Load() {
		st.Reused++
		st.WarmMS += ms
	} else {
		st.Fresh++
		st.ColdMS += ms
		if resp.TLS != nil && resp.TLS.DidResume {
			st.Resumed++
		}
	}
	p.stats[n.ID] = st
	p.dirty = true
	return resp, e
}

func (s proxyStat) ReuseRate() string {
	if s.Fresh+s.Reused == 0 {
		return "—"
	}
	return fmt.Sprintf("%.1f%%", 100*float64(s.Reused)/float64(s.Fresh+s.Reused))
}
func (s proxyStat) Avg(ms, count int64) string {
	if count == 0 {
		return "—"
	}
	return fmt.Sprintf("%d ms", ms/count)
}
func (s proxyStat) Volume(b int64) string {
	if b < 1024 {
		return fmt.Sprintf("%d B", b)
	}
	if b < 1048576 {
		return fmt.Sprintf("%.1f KiB", float64(b)/1024)
	}
	return fmt.Sprintf("%.2f MiB", float64(b)/1048576)
}

func (p *proxyManager) via(cl *http.Client, r *http.Request, c proxyConfig, n proxyNode, module string) (*http.Response, error) {
	alt, ok := c.find(n.Backup)
	if !n.Enabled || n.Backup == "" || !ok || !alt.Enabled || alt.ID == n.ID || r.Method != "GET" {
		return p.run(cl, r, n, module)
	}
	_, down := p.prefer(n.ID, "")
	_, altDown := p.prefer(alt.ID, "")
	if down && !altDown {
		n, alt = alt, n
	}
	first := *cl
	if cl.Timeout > 0 {
		first.Timeout = cl.Timeout / 2
	}
	if deadline, ok := r.Context().Deadline(); ok {
		half := time.Until(deadline) / 2
		if half > 0 && (first.Timeout == 0 || half < first.Timeout) {
			first.Timeout = half
		}
	}
	resp, e := p.run(&first, r, n, module)
	if r.Context().Err() != nil || e == nil && resp.StatusCode != 502 && resp.StatusCode != 503 && resp.StatusCode != 504 {
		return resp, e
	}
	if e == nil {
		resp.Body.Close()
	}
	p.mu.Lock()
	st := p.stats[n.ID]
	st.Switches++
	p.stats[n.ID] = st
	p.dirty = true
	p.mu.Unlock()
	return p.run(cl, r, alt, module)
}
