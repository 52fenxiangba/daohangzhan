package main

import (
	"bytes"
	"context"
	"encoding/json"
	"net"
	"net/http/httptest"
	"net/url"
	"os"
	"strings"
	"testing"
	"time"
)

func TestAdmin(t *testing.T) {
	old, _ := os.Getwd()
	if e := os.Chdir(t.TempDir()); e != nil {
		t.Fatal(e)
	}
	defer os.Chdir(old)
	h := hub{admin: "private", csrf: "csrf", state: state{Projects: map[string]project{}, Nodes: []node{{Port: 1080, User: "abc", Password: "upstreamsecret"}}, Days: map[string]map[string]usage{}}}
	run := func(method, path, body, pw string, code int) string {
		r := httptest.NewRequest(method, path, strings.NewReader(body))
		r.SetBasicAuth("admin", pw)
		r.Header.Set("Content-Type", "application/x-www-form-urlencoded")
		w := httptest.NewRecorder()
		h.ServeHTTP(w, r)
		s := w.Body.String()
		if w.Code != code || strings.Contains(s, "upstreamsecret") {
			t.Fatal(w.Code)
		}
		return s
	}
	run("GET", "/", "", "bad", 401)
	for i := 1; i < 10; i++ {
		run("GET", "/", "", "bad", 401)
	}
	run("GET", "/", "", "private", 429)
	h.window = time.Now().Add(-time.Minute)
	run("POST", "/", "action=toggle", "private", 403)
	data := url.Values{"csrf": {"csrf"}, "action": {"project"}, "user": {"aihot"}, "limit": {"3"}, "source": {"127.0.0.1"}}
	s := run("POST", "/", data.Encode(), "private", 200)
	if !strings.Contains(s, "仅展示一次") || !strings.Contains(s, "只读 API") {
		t.Fatal("page incomplete")
	}
	b, e := os.ReadFile("hub.json")
	var saved state
	if e != nil || json.Unmarshal(b, &saved) != nil || saved.Projects["aihot"].Limit != 3 {
		t.Fatal("storage")
	}
	s = run("GET", "/api/status", "", "private", 200)
	if strings.Contains(s, "csrf") || strings.Contains(s, saved.Projects["aihot"].Hash) {
		t.Fatal("leak")
	}
	for _, action := range []string{"disable", "disable", "enable", "enable"} {
		run("POST", "/", "csrf=csrf&user=aihot&action="+action, "private", 303)
		b, e = os.ReadFile("hub.json")
		var disk state
		if e != nil || json.Unmarshal(b, &disk) != nil || disk.Projects["aihot"].Disabled != (action == "disable") || disk.Projects["aihot"].Hash != saved.Projects["aihot"].Hash {
			t.Fatal(action)
		}
	}
	run("POST", "/", "csrf=csrf&user=aihot&action=reset", "private", 400)
	if !strings.Contains(run("GET", "/", "", "private", 200), "当前已启用") {
		t.Fatal("status")
	}
}
func TestProbeBounds(t *testing.T) {
	for _, u := range []string{"http://example.com", "https://127.0.0.1", "https://172.19.0.1", "https://169.254.169.254", "https://example.org:444", "https://user:password@example.org", "https://example.org/?key=test"} {
		if _, _, err := probeTarget(context.Background(), u); err == nil {
			t.Fatal(u)
		}
	}
	if _, ip, err := probeTarget(context.Background(), "https://1.1.1.1/rss"); err != nil || ip.String() != "1.1.1.1" {
		t.Fatal(err)
	}
}
func TestGateway(t *testing.T) {
	listen := func() net.Listener {
		l, e := net.Listen("tcp4", "127.0.0.1:0")
		if e != nil {
			t.Fatal(e)
		}
		t.Cleanup(func() { l.Close() })
		return l
	}
	bad, ok, front := listen(), listen(), listen()
	nodeFor := func(l net.Listener) node {
		return node{Port: l.Addr().(*net.TCPAddr).Port, User: "proxy", Password: "secret"}
	}
	h := hub{state: state{Projects: map[string]project{"app": {Hash: hash("key"), Source: "127.0.0.1", Limit: 1}}, Nodes: []node{nodeFor(bad), nodeFor(ok)}, Days: map[string]map[string]usage{}}, active: map[string]int{}}
	done := make(chan bool, 4)
	go func() {
		for i := 0; i < 4; i++ {
			c, e := front.Accept()
			if e != nil {
				return
			}
			go func() { h.serve(c); done <- true }()
		}
	}()
	connect := func(password string, code byte) net.Conn {
		c, e := net.Dial("tcp", front.Addr().String())
		if e != nil {
			t.Fatal(e)
		}
		t.Cleanup(func() { c.Close() })
		c.SetDeadline(time.Now().Add(3 * time.Second))
		c.Write([]byte{5, 1, 2})
		read(c, 2)
		c.Write(append([]byte{1, 3, 'a', 'p', 'p', 3}, password...))
		if !bytes.Equal(read(c, 2), []byte{1, code}) {
			t.Fatal("auth")
		}
		return c
	}
	connect("bad", 1)
	h.mu.Lock()
	reason := h.lastAuth["app"]
	h.mu.Unlock()
	if !strings.Contains(reason, "密码不匹配") {
		t.Fatal(reason)
	}
	c := connect("key", 0)
	connect("key", 1)
	c.Write([]byte{5, 1, 0, 1, 127, 0, 0, 1, 0, 80})
	if b := read(c, 10); b == nil || b[1] != 2 {
		t.Fatal("private access")
	}
	for i := 0; i < 3; i++ {
		<-done
	}
	go func() {
		c, e := bad.Accept()
		if e == nil {
			c.Close()
		}
	}()
	req := []byte{5, 1, 0, 1, 192, 0, 2, 1, 1, 187}
	go func() {
		c, e := ok.Accept()
		if e != nil {
			return
		}
		defer c.Close()
		u, p := login(c)
		if u != "proxy" || p != "secret" {
			return
		}
		c.Write([]byte{1, 0})
		if !bytes.Equal(read(c, 10), req) {
			return
		}
		c.Write([]byte{5, 0, 0, 1, 0, 0, 0, 0, 0, 0})
		c.Write(read(c, 4))
	}()
	c = connect("key", 0)
	c.Write(req)
	if b := read(c, 10); b == nil || b[1] != 0 {
		t.Fatal("failover")
	}
	c.Write([]byte("ping"))
	if string(read(c, 4)) != "ping" {
		t.Fatal("relay")
	}
	c.Close()
	<-done
	for _, d := range h.Days {
		if d["app"] != (usage{2, 1, 4, 4}) {
			t.Fatal(d)
		}
	}
}
