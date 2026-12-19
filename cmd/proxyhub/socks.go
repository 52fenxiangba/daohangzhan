package main

import (
	"bytes"
	"context"
	"crypto/sha256"
	"crypto/subtle"
	"errors"
	"fmt"
	"io"
	"net"
	"net/netip"
	"slices"
	"time"
)

func read(c net.Conn, n int) []byte {
	b := make([]byte, n)
	if _, e := io.ReadFull(c, b); e != nil {
		return nil
	}
	return b
}
func field(c net.Conn) []byte {
	l := read(c, 1)
	if l == nil {
		return nil
	}
	return read(c, int(l[0]))
}
func login(c net.Conn) (string, string) {
	h := read(c, 2)
	if h == nil || h[0] != 5 || !slices.Contains(read(c, int(h[1])), byte(2)) {
		c.Write([]byte{5, 255})
		return "", ""
	}
	c.Write([]byte{5, 2})
	if !bytes.Equal(read(c, 1), []byte{1}) {
		return "", ""
	}
	return string(field(c)), string(field(c))
}

var blocked = []netip.Prefix{
	netip.MustParsePrefix("0.0.0.0/8"), netip.MustParsePrefix("100.64.0.0/10"), netip.MustParsePrefix("192.0.0.0/24"), netip.MustParsePrefix("198.18.0.0/15"), netip.MustParsePrefix("240.0.0.0/4"), netip.MustParsePrefix("168.63.129.16/32"),
}

func public(a netip.Addr) bool {
	if !a.Is4() || !a.IsGlobalUnicast() || a.IsPrivate() {
		return false
	}
	for _, p := range blocked {
		if p.Contains(a) {
			return false
		}
	}
	return true
}
func request(c net.Conn) []byte {
	h := read(c, 4)
	if h == nil || !bytes.Equal(h[:3], []byte{5, 1, 0}) {
		return nil
	}
	var a netip.Addr
	switch h[3] {
	case 1:
		a, _ = netip.AddrFromSlice(read(c, 4))
	case 3:
		name := field(c)
		if len(name) == 0 {
			return nil
		}
		ctx, cancel := context.WithTimeout(context.Background(), 4*time.Second)
		defer cancel()
		ips, e := net.DefaultResolver.LookupNetIP(ctx, "ip4", string(name))
		if e != nil {
			return nil
		}
		for _, ip := range ips {
			if !public(ip.Unmap()) {
				return nil
			}
			a = ip.Unmap()
		}
	default:
		return nil
	}
	port := read(c, 2)
	if !public(a) || (!bytes.Equal(port, []byte{0, 80}) && !bytes.Equal(port, []byte{1, 187})) {
		return nil
	}
	return append(append([]byte{5, 1, 0, 1}, a.AsSlice()...), port...)
}

type node struct {
	Port     int
	User     string
	Password string
	Disabled bool
	Status   string
}

func (n node) addr() string { return fmt.Sprintf("127.0.0.1:%d", n.Port) }
func (n node) connect(req []byte) (net.Conn, error) {
	c, err := net.DialTimeout("tcp4", n.addr(), 2*time.Second)
	if err != nil {
		return nil, err
	}
	c.SetDeadline(time.Now().Add(8 * time.Second))
	bad := errors.New("上游连接失败")
	c.Write([]byte{5, 1, 2})
	if !bytes.Equal(read(c, 2), []byte{5, 2}) {
		c.Close()
		return nil, bad
	}
	auth := append([]byte{1, byte(len(n.User))}, n.User...)
	c.Write(append(append(auth, byte(len(n.Password))), n.Password...))
	if !bytes.Equal(read(c, 2), []byte{1, 0}) {
		c.Close()
		return nil, bad
	}
	c.Write(req)
	h := read(c, 4)
	if h != nil && bytes.Equal(h[:3], []byte{5, 0, 0}) {
		size := map[byte]int{1: 4, 4: 16}[h[3]]
		if h[3] == 3 {
			if b := read(c, 1); b != nil {
				size = int(b[0])
			}
		}
		if size > 0 && read(c, size+2) != nil {
			return c, nil
		}
	}
	c.Close()
	return nil, bad
}
func hash(s string) string { return fmt.Sprintf("%x", sha256.Sum256([]byte(s))) }
func (h *hub) serve(c net.Conn) {
	defer c.Close()
	c.SetDeadline(time.Now().Add(15 * time.Second))
	user, pass := login(c)
	h.mu.Lock()
	p, ok := h.Projects[user]
	src, _, _ := net.SplitHostPort(c.RemoteAddr().String())
	reason := ""
	switch {
	case !ok:
		reason = "未知账号"
	case p.Disabled:
		reason = "账号已停用"
	case p.Source != src:
		reason = "来源不匹配"
	case subtle.ConstantTimeCompare([]byte(hash(pass)), []byte(p.Hash)) != 1:
		reason = "项目密码不匹配"
	case h.active[user] >= p.Limit:
		reason = "达到并发上限"
	}
	if ok {
		if h.lastAuth == nil {
			h.lastAuth = map[string]string{}
		}
		status := reason
		if status == "" {
			status = "认证成功"
		}
		h.lastAuth[user] = time.Now().Format("01-02 15:04:05") + " " + status
		h.authLog = append([]string{user + " · " + h.lastAuth[user]}, h.authLog[:min(len(h.authLog), 29)]...)
	}
	if reason != "" {
		h.mu.Unlock()
		c.Write([]byte{1, 1})
		return
	}
	h.active[user]++
	nodes := slices.Clone(h.Nodes)
	h.mu.Unlock()
	var up, down int64
	success := false
	defer func() {
		h.mu.Lock()
		defer h.mu.Unlock()
		h.active[user]--
		day := time.Now().Format("2006-01-02")
		if h.Days[day] == nil {
			h.Days[day] = map[string]usage{}
		}
		u := h.Days[day][user]
		u.Count++
		if !success {
			u.Failed++
		}
		u.Up += up
		u.Down += down
		h.Days[day][user] = u
		for d := range h.Days {
			if d < time.Now().AddDate(0, 0, -29).Format("2006-01-02") {
				delete(h.Days, d)
			}
		}
		h.dirty = true
	}()
	c.Write([]byte{1, 0})
	req := request(c)
	reply := []byte{5, 2, 0, 1, 0, 0, 0, 0, 0, 0}
	if req == nil {
		c.Write(reply)
		return
	}
	reply[1] = 5
	for _, n := range nodes {
		if n.Disabled {
			continue
		}
		remote, e := n.connect(req)
		if e != nil {
			continue
		}
		defer remote.Close()
		success = true
		reply[1] = 0
		c.Write(reply)
		deadline := time.Now().Add(10 * time.Minute)
		remote.SetDeadline(deadline)
		c.SetDeadline(deadline)
		done := make(chan int64, 1)
		go func() { n, _ := io.Copy(remote, c); remote.(*net.TCPConn).CloseWrite(); done <- n }()
		down, _ = io.Copy(c, remote)
		c.Close()
		up = <-done
		return
	}
	c.Write(reply)
}
