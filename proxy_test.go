package main

import (
	"bufio"
	"context"
	"crypto/tls"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"sync/atomic"
	"testing"
	"time"
)

type directStub int

func (d directStub) RoundTrip(r *http.Request) (*http.Response, error) {
	return &http.Response{Request: r, StatusCode: int(d), Body: io.NopCloser(strings.NewReader("")), Header: http.Header{}}, nil
}

func TestProxySwitchAndDual(t *testing.T) {
	proxy := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("Proxy-Authorization") != "Basic dTpw" {
			t.Error("missing proxy auth")
		}
		if r.URL.Path == "/redirect" {
			http.Redirect(w, r, "http://127.0.0.1/private", 302)
			return
		}
		if r.URL.Path == "/blocked" {
			w.WriteHeader(501)
			return
		}
		fmt.Fprint(w, "<title>示例网站</title>")
	}))
	defer proxy.Close()
	s := &Store{}
	n := proxyNode{ID: "x", Name: "test", Kind: "http", Host: "127.0.0.1", Port: proxy.Listener.Addr().(*net.TCPAddr).Port, Enabled: true, User: "u", Password: "p"}
	s.proxies.config = proxyConfig{Nodes: []proxyNode{n}, Routes: map[string]string{"monitor": "dual:x", "feed": "auto:x"}}
	m := NewSiteMonitorService(s, false)
	m.client.Transport = directStub(403)
	u := m.InspectSite(context.Background(), Site{URL: "http://192.0.2.1/"}, true, true)
	if u.LinkStatus != "ok" || u.LineResults != "直连 403 · 代理 200" {
		t.Fatalf("%+v", u)
	}
	for _, tt := range []struct {
		route, host string
		want        int
	}{
		{"", "192.0.2.1", 200}, {"direct", "192.0.2.1", 403}, {"only:x", "127.0.0.1", 0}, {"only:x", "100.64.0.1", 0}, {"only:x", "192.0.2.1/redirect", 0}, {"first:x", "192.0.2.1/blocked", 403}, {"only:missing", "192.0.2.1", 0},
	} {
		r, _ := http.NewRequestWithContext(withRoute(context.Background(), "feed", tt.route), "GET", "http://"+tt.host+"?private=secret", nil)
		resp, e := s.outbound(m.client, r, "feed")
		if e != nil {
			if tt.want != 0 {
				t.Error(e)
			}
			continue
		}
		resp.Body.Close()
		if resp.StatusCode != tt.want {
			t.Error(tt, resp.StatusCode)
		}
	}
	v := s.proxies.view("x")
	if v.Editing.Password != "" || strings.Contains(fmt.Sprint(v.Errors), "secret") || v.Nodes[0].Stat.Failed != 4 {
		t.Fatalf("%+v", v)
	}
}

func TestProxySOCKS5(t *testing.T) {
	l, e := net.Listen("tcp", "127.0.0.1:0")
	if e != nil {
		t.Fatal(e)
	}
	defer l.Close()
	done := make(chan struct{})
	go func() {
		defer close(done)
		c, e := l.Accept()
		if e != nil {
			return
		}
		defer c.Close()
		c.SetDeadline(time.Now().Add(4 * time.Second))
		read := func(n int) []byte {
			b := make([]byte, n)
			if _, e := io.ReadFull(c, b); e != nil {
				t.Error(e)
			}
			return b
		}
		h := read(2)
		read(int(h[1]))
		c.Write([]byte{5, 2})
		if string(read(5)) != string([]byte{1, 1, 'u', 1, 'p'}) {
			t.Error("bad auth")
		}
		c.Write([]byte{1, 0})
		if string(read(10)) != string([]byte{5, 1, 0, 1, 192, 0, 2, 1, 0, 80}) {
			t.Error("unexpected connect")
		}
		c.Write([]byte{5, 0, 0, 1, 0, 0, 0, 0, 0, 0})
		r, e := http.ReadRequest(bufio.NewReader(c))
		if e != nil || r.Host != "192.0.2.1" || r.Header.Get("Proxy-Authorization") != "" {
			t.Error("bad upstream request")
		}
		fmt.Fprint(c, "HTTP/1.1 200 OK\r\nContent-Length: 0\r\n\r\n")
	}()
	n := proxyNode{Kind: "socks5", Host: "127.0.0.1", Port: l.Addr().(*net.TCPAddr).Port, Enabled: true, User: "u", Password: "p"}
	r, _ := http.NewRequest("GET", "http://192.0.2.1/", nil)
	resp, e := new(proxyManager).run(&http.Client{Timeout: 5 * time.Second}, r, n, "test")
	if e != nil {
		t.Fatal(e)
	}
	resp.Body.Close()
	<-done
}

func TestProxyPrivatePersistence(t *testing.T) {
	app, s, h := newTestApp(t)
	w := httptest.NewRecorder()
	h.ServeHTTP(w, httptest.NewRequest("GET", "/admin/proxy", nil))
	if w.Code != 302 {
		t.Fatal(w.Code)
	}
	cookie := loginAdminHelper(t, app, h, "/admin/login", "admin", s.InitialAdminPassword())
	form := url.Values{"action": {"save"}, "name": {"demo"}, "kind": {"socks5"}, "host": {"127.0.0.1"}, "port": {"1080"}, "user": {"u"}, "password": {"not-rendered"}, "enabled": {"on"}}
	req := func() *http.Request {
		r := httptest.NewRequest("POST", "/admin/proxy", strings.NewReader(form.Encode()))
		r.Header.Set("Content-Type", "application/x-www-form-urlencoded")
		r.AddCookie(cookie)
		return r
	}
	w = httptest.NewRecorder()
	h.ServeHTTP(w, req())
	if len(s.proxyConfig().Nodes) != 0 {
		t.Fatal("missing CSRF guard")
	}
	if _, e := s.changeProxy(req()); e != nil {
		t.Fatal(e)
	}
	id := s.proxyConfig().Nodes[0].ID
	form.Set("id", id)
	form.Set("password", "")
	if _, e := s.changeProxy(req()); e != nil {
		t.Fatal(e)
	}
	var fresh proxyManager
	if e := fresh.load(s.filePath); e != nil || fresh.config.Nodes[0].Password != "not-rendered" {
		t.Fatal("password not retained")
	}
	w = httptest.NewRecorder()
	r := httptest.NewRequest("GET", "/admin/proxy?edit="+id, nil)
	r.AddCookie(cookie)
	h.ServeHTTP(w, r)
	if w.Code != 200 || strings.Contains(w.Body.String(), "not-rendered") || !strings.Contains(w.Body.String(), "保存线路") {
		t.Fatal("proxy page")
	}
	if _, e := s.SaveCrawlSource(CrawlSource{Name: "demo", URL: "https://example.org/feed", ProxyRoute: "only:" + id}); e != nil {
		t.Fatal(e)
	}
	form.Set("action", "delete")
	if _, e := s.changeProxy(req()); e == nil {
		t.Fatal("deleted linked node")
	}
}

func TestHTTPSProxyTunnel(t *testing.T) {
	if parseExitIP("当前 IP：192.0.2.1  来自于：中国") != "192.0.2.1" || parseExitIP("127.0.0.1") != "" {
		t.Fatal("IP parsing")
	}
	connected := make(chan bool, 1)
	upstream := httptest.NewTLSServer(http.NotFoundHandler())
	defer upstream.Close()
	proxy := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != "CONNECT" || r.Host != "192.0.2.1:443" {
			t.Error("unexpected CONNECT")
			return
		}
		c, _, err := w.(http.Hijacker).Hijack()
		if err != nil {
			t.Error(err)
			return
		}
		defer c.Close()
		fmt.Fprint(c, "HTTP/1.1 200 Connection Established\r\n\r\n")
		conn := tls.Server(c, upstream.TLS)
		connected <- conn.Handshake() != nil
	}))
	defer proxy.Close()
	n := proxyNode{Kind: "http", Host: "127.0.0.1", Port: proxy.Listener.Addr().(*net.TCPAddr).Port, Enabled: true}
	r, _ := http.NewRequest("GET", "https://192.0.2.1/", nil)
	_, err := new(proxyManager).run(&http.Client{Timeout: 4 * time.Second}, r, n, "test")
	if err == nil {
		t.Fatal("accepted untrusted TLS certificate")
	}
	select {
	case rejected := <-connected:
		if !rejected {
			t.Fatal("TLS handshake should fail")
		}
	case <-time.After(5 * time.Second):
		t.Fatal("missing TLS tunnel")
	}
}

func TestProxyPerformance(t *testing.T) {
	var bad atomic.Bool
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if bad.Load() {
			w.WriteHeader(503)
			return
		}
		io.WriteString(w, "ok")
	}))
	defer srv.Close()
	s := &Store{}
	p := &s.proxies
	path := t.TempDir() + "/store.json"
	if e := p.load(path); e != nil {
		t.Fatal(e)
	}
	n := proxyNode{ID: "n", Host: "127.0.0.1", Port: srv.Listener.Addr().(*net.TCPAddr).Port, Enabled: true, Kind: "http"}
	target := "http://192.0.2.4/"
	cfg := proxyConfig{Nodes: []proxyNode{n}, Routes: map[string]string{"feed": "auto:n"}, Tuning: proxySettings{Limit: 1, Target: target, Interval: 5}}
	if e := p.save(cfg); e != nil {
		t.Fatal(e)
	}
	ctx := context.Background()
	if _, e := p.measure(ctx, n, target, 5); e != nil {
		t.Fatal(e)
	}
	report := p.stats["n"].Report
	if len(report.Samples) != 5 || report.Success != 5 || report.Samples[0].Reused {
		t.Fatal(report)
	}
	for _, v := range report.Samples[1:] {
		if !v.Reused {
			t.Fatalf("expected reuse %+v", report)
		}
	}
	r, _ := http.NewRequest("GET", target, nil)
	cl := &http.Client{Transport: directStub(403), Timeout: time.Second}
	get := func(want int) {
		resp, e := s.outbound(cl, r, "feed")
		if e != nil {
			t.Fatal(e)
		}
		defer resp.Body.Close()
		io.Copy(io.Discard, resp.Body)
		if resp.StatusCode != want {
			t.Fatalf("got %d want %d", resp.StatusCode, want)
		}
	}
	get(200)
	cl.Transport = directStub(204)
	get(200)
	key := "n|http://192.0.2.4"
	if ok, _ := p.prefer("n", key); !ok {
		t.Fatal("missing route memory")
	}
	bad.Store(true)
	for i := 0; i < 2; i++ {
		if _, e := p.measure(ctx, n, target, 1); e == nil {
			t.Fatal("false positive")
		}
	}
	if _, down := p.prefer("n", key); !down {
		t.Fatal("not marked down")
	}
	get(204)
	bad.Store(false)
	if _, e := p.measure(ctx, n, target, 1); e != nil {
		t.Fatal(e)
	}
	get(200)
	p.flush()
	var fresh proxyManager
	if e := fresh.load(path); e != nil {
		t.Fatal(e)
	}
	if ok, down := fresh.prefer("n", key); !ok || down || fresh.stats["n"].Report.Success != 5 || fresh.stats["n"].Failed != 2 || len(fresh.failures) != 2 {
		t.Fatal("restore", fresh.stats)
	}
	fresh.memory[key] = time.Now().Add(-time.Minute)
	if ok, _ := fresh.prefer("n", key); ok {
		t.Fatal("expired preference")
	}
	bad.Store(true)
	get(204)
	if ok, _ := p.prefer("n", key); ok {
		t.Fatal("stale preference")
	}
}

func TestProxyLimitAndURL(t *testing.T) {
	p := &proxyManager{config: proxyConfig{Tuning: proxySettings{Limit: 1}}}
	release, e := p.acquire(context.Background(), "a")
	if e != nil {
		t.Fatal(e)
	}
	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Millisecond)
	defer cancel()
	if _, e = p.acquire(ctx, "a"); e == nil {
		t.Fatal("exceeded limit")
	}
	release()
	p.config.Tuning.Limit = 2
	one, _ := p.acquire(context.Background(), "a")
	two, _ := p.acquire(context.Background(), "a")
	p.config.Tuning.Limit = 1
	one()
	if _, err := p.acquire(ctx, "a"); err == nil {
		t.Fatal("reduced capacity ignored")
	}
	two()
	for _, target := range []string{"http://[::1]/", "http://127.0.0.1", "http://169.254.169.254", "http://localhost/", "https://user:pass@example.org", "http://example.org:8080", "http://example.org/?secret=1", "file:///tmp/test"} {
		if checkProbeURL(target) == nil {
			t.Fatal(target)
		}
	}
}

func TestProxyNetwork(t *testing.T) {
	primary := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { w.WriteHeader(503) }))
	defer primary.Close()
	spare := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { fmt.Fprint(w, "backup") }))
	defer spare.Close()
	node := func(id string, s *httptest.Server) proxyNode {
		return proxyNode{ID: id, Enabled: true, Kind: "http", Host: "127.0.0.1", Port: s.Listener.Addr().(*net.TCPAddr).Port}
	}
	a, b := node("a", primary), node("b", spare)
	a.Backup = b.ID
	s := &Store{}
	p := &s.proxies
	p.config = proxyConfig{Nodes: []proxyNode{a, b}, Routes: map[string]string{"feed": "only:a"}, Tuning: proxySettings{Idle: 41, Header: 3, Handshake: 4}}
	for i := 0; i < 2; i++ {
		r, _ := http.NewRequest("GET", "http://192.0.2.5/", nil)
		resp, err := s.outbound(&http.Client{Timeout: time.Second}, r, "feed")
		if err != nil {
			t.Fatal(err)
		}
		data, _ := io.ReadAll(resp.Body)
		resp.Body.Close()
		if string(data) != "backup" {
			t.Fatal(string(data))
		}
	}
	v := p.view("")
	st := v.Nodes[1].Stat
	if v.Nodes[0].Stat.Switches != 2 || st.Up == 0 || st.Down == 0 || st.Fresh != 1 || st.Reused != 1 || st.ReuseRate() != "50.0%" {
		t.Fatal(st)
	}
	if _, err := p.resolve(context.Background(), "127.0.0.1"); err == nil {
		t.Fatal("private IP")
	}
	p.mu.Lock()
	defer p.mu.Unlock()
	if len(p.dns) != 1 {
		t.Fatal("invalid DNS cache")
	}
	for _, pool := range p.pools {
		tr := pool.tr
		if tr.TLSClientConfig.ClientSessionCache == nil || tr.IdleConnTimeout != 41*time.Second || tr.TLSHandshakeTimeout != 4*time.Second || tr.ResponseHeaderTimeout != 3*time.Second {
			t.Fatal("transport config")
		}
	}
}
