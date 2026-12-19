package main

import (
	"context"
	"crypto/tls"
	"fmt"
	"net"
	"net/http"
	"net/netip"
	"net/url"
	"strings"
	"time"
)

// Resolve once, then both clients connect to the same validated address.
// Preserve hostname for HTTP Host and TLS verification, never follow redirects.
func probeTarget(ctx context.Context, raw string) (*url.URL, netip.Addr, error) {
	u, err := url.Parse(strings.TrimSpace(raw))
	var zero netip.Addr
	if err != nil || u.Scheme != "https" || u.Hostname() == "" || u.User != nil || u.Fragment != "" || u.RawQuery != "" || u.Port() != "" && u.Port() != "443" || len(raw) > 1024 {
		return nil, zero, fmt.Errorf("仅允许无账号、无参数的 HTTPS 公开网址，端口 443")
	}
	ips, err := net.DefaultResolver.LookupNetIP(ctx, "ip4", u.Hostname())
	if err != nil || len(ips) == 0 {
		return nil, zero, fmt.Errorf("无法解析 IPv4")
	}
	for _, v := range ips {
		if !public(v.Unmap()) {
			return nil, zero, fmt.Errorf("禁止访问内部地址")
		}
	}
	return u, ips[0].Unmap(), nil
}
func measureURL(ctx context.Context, u *url.URL, ip netip.Addr, n *node) string {
	tr := &http.Transport{DisableKeepAlives: true, TLSClientConfig: &tls.Config{ServerName: u.Hostname(), MinVersion: tls.VersionTLS12}}
	if n != nil {
		tr.Proxy = http.ProxyURL(&url.URL{Scheme: "socks5", Host: n.addr(), User: url.UserPassword(n.User, n.Password)})
	}
	dest := *u
	dest.Host = ip.String()
	req, e := http.NewRequestWithContext(ctx, "GET", dest.String(), nil)
	if e != nil {
		return "地址错误"
	}
	req.Host = u.Host
	start := time.Now()
	resp, e := tr.RoundTrip(req)
	if e != nil {
		if ctx.Err() != nil {
			return "超时"
		}
		return "连接、认证或 TLS 失败"
	}
	defer resp.Body.Close()
	return fmt.Sprintf("HTTP %d · %d ms", resp.StatusCode, time.Since(start).Milliseconds())
}
func (h *hub) compare(r *http.Request) (string, bool) {
	port := r.PostFormValue("port")
	h.mu.Lock()
	var selected node
	for _, n := range h.Nodes {
		if !n.Disabled && fmt.Sprint(n.Port) == port {
			selected = n
		}
	}
	h.mu.Unlock()
	if selected.Port == 0 {
		return "请选择启用中的上游", false
	}
	if !h.testing.TryLock() {
		return "已有线路对比进行中", false
	}
	defer h.testing.Unlock()
	ctx, cancel := context.WithTimeout(r.Context(), 10*time.Second)
	defer cancel()
	u, ip, err := probeTarget(ctx, r.PostFormValue("target"))
	if err != nil {
		return err.Error(), false
	}
	direct := make(chan string, 1)
	go func() { direct <- measureURL(ctx, u, ip, nil) }()
	via := measureURL(ctx, u, ip, &selected)
	return fmt.Sprintf("%s · 直连 %s ｜ 上游 %d · %s", u.Hostname(), <-direct, selected.Port, via), true
}
