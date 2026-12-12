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
	s.proxies.config = proxyConfig{[]proxyNode{n}, map[string]string{"monitor": "dual:x", "feed": "auto:x"}}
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
	cookie := loginAdminHelper(t, app, h, "/admin/login", "admin", "admin123")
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
