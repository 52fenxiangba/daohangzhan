package main

import (
	"crypto/rand"
	"crypto/subtle"
	"daohangzhan/internal/localalias"
	_ "embed"
	"encoding/json"
	"fmt"
	"html/template"
	"log"
	"net"
	"net/http"
	"net/url"
	"os"
	"os/signal"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"sync"
	"syscall"
	"time"
)

type project struct {
	Hash     string `json:",omitempty"`
	Source   string
	Limit    int
	Disabled bool
}
type usage struct{ Count, Failed, Up, Down int64 }
type state struct {
	Alias    string
	Projects map[string]project
	Nodes    []node
	Days     map[string]map[string]usage
}
type hub struct {
	state
	mu          sync.Mutex
	active      map[string]int
	lastAuth    map[string]string
	authLog     []string
	testing     sync.Mutex
	failedAdmin int
	window      time.Time
	admin, csrf string
	dirty       bool
}

func token() string {
	b := make([]byte, 24)
	if _, err := rand.Read(b); err != nil {
		panic(err)
	}
	return fmt.Sprintf("%x", b)
}
func clone(s state) state {
	b, _ := json.Marshal(s)
	var v state
	json.Unmarshal(b, &v)
	return v
}
func save(s state) error {
	b, e := json.Marshal(s)
	if e != nil {
		return e
	}
	f, e := os.CreateTemp(".", "hub-*.tmp")
	if e != nil {
		return e
	}
	defer os.Remove(f.Name())
	_, e = f.Write(b)
	if e == nil {
		e = f.Sync()
	}
	err := f.Close()
	if e != nil {
		return e
	}
	if err != nil {
		return err
	}
	return os.Rename(f.Name(), "hub.json")
}

var nameRE = regexp.MustCompile("^[a-zA-Z0-9_-]{1,48}$")

func (h *hub) change(r *http.Request) (string, bool) {
	get := r.PostFormValue
	action := get("action")
	alias := strings.TrimSpace(get("alias"))
	if action == "alias" && alias != "" && !localalias.Valid(alias) {
		return "请先在本机 hosts 将域名指向 127.0.0.1", false
	}
	h.mu.Lock()
	defer h.mu.Unlock()
	s := clone(h.state)
	msg := "保存成功"
	user := get("user")
	port, _ := strconv.Atoi(get("port"))
	p, exists := s.Projects[user]
	switch action {
	case "alias":
		s.Alias = alias
	case "project", "reset", "enable", "disable":
		if !nameRE.MatchString(user) || (!exists && action != "project") {
			return "项目账号格式错误", false
		}
		if action == "project" {
			limit, _ := strconv.Atoi(get("limit"))
			src := net.ParseIP(get("source"))
			if limit < 1 || limit > 128 || src == nil || !src.IsLoopback() || src.To4() == nil {
				return "仅允许本机回环 IPv4，并发 1–128", false
			}
			p.Source = src.String()
			p.Limit = limit
		}
		if action == "reset" && !p.Disabled {
			return "请先停用账号再重置密码", false
		}
		if !exists || action == "reset" {
			pw := token()
			p.Hash = hash(pw)
			msg = user + " 的密码仅展示一次，请立即保存 " + pw
		}
		if action == "enable" || action == "disable" {
			p.Disabled = action == "disable"
		}
		s.Projects[user] = p
	case "node", "remove", "node-on", "node-off", "first":
		i := slices.IndexFunc(s.Nodes, func(n node) bool { return n.Port == port })
		if action == "node" {
			pw := get("password")
			if port < 1024 || port > 65535 || port == 11080 || port == 19090 || user == "" || len(user) > 255 || pw == "" || len(pw) > 255 {
				return "检查节点端口和账号密码", false
			}
			n := node{Port: port, User: user, Password: pw, Status: "待检测"}
			if i < 0 {
				if len(s.Nodes) >= 8 {
					return "最多 8 个节点", false
				}
				s.Nodes = append(s.Nodes, n)
			} else {
				n.Disabled = s.Nodes[i].Disabled
				s.Nodes[i] = n
			}
		} else if i < 0 {
			return "节点不存在", false
		} else if action == "remove" {
			s.Nodes = slices.Delete(s.Nodes, i, i+1)
		} else if action == "first" {
			n := s.Nodes[i]
			copy(s.Nodes[1:i+1], s.Nodes[:i])
			s.Nodes[0] = n
		} else {
			s.Nodes[i].Disabled = action == "node-off"
		}
	default:
		return "操作无效", false
	}
	if save(s) != nil {
		return "写入失败，未应用修改", false
	}
	h.state = s
	return msg, true
}
func (h *hub) probe() {
	h.mu.Lock()
	nodes := slices.Clone(h.Nodes)
	h.mu.Unlock()
	for _, n := range nodes {
		if n.Disabled {
			continue
		}
		u := &url.URL{Scheme: "socks5", Host: n.addr(), User: url.UserPassword(n.User, n.Password)}
		tr := &http.Transport{Proxy: http.ProxyURL(u), DisableKeepAlives: true}
		client := http.Client{Transport: tr, Timeout: 12 * time.Second, CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}
		start := time.Now()
		resp, e := client.Get("https://www.baidu.com/")
		status := "连接失败"
		if e == nil {
			status = fmt.Sprintf("HTTP %d · %d ms", resp.StatusCode, time.Since(start).Milliseconds())
			resp.Body.Close()
		}
		h.mu.Lock()
		for i, v := range h.Nodes {
			if v == n {
				h.Nodes[i].Status = time.Now().Format("15:04:05") + " " + status
			}
		}
		h.mu.Unlock()
	}
}

//go:embed index.html
var page string
var view = template.Must(template.New("hub").Parse(page))

func (h *hub) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Cache-Control", "no-store")
	w.Header().Set("Content-Security-Policy", "default-src 'none'; style-src 'unsafe-inline'; frame-ancestors 'none'; form-action 'self'; base-uri 'none'")
	user, pw, ok := r.BasicAuth()
	if ok {
		h.mu.Lock()
		limited := h.failedAdmin >= 10 && time.Now().Before(h.window)
		h.mu.Unlock()
		if limited {
			w.Header().Set("Retry-After", "60")
			w.WriteHeader(429)
			return
		}
	}
	if !ok || user != "admin" || subtle.ConstantTimeCompare([]byte(pw), []byte(h.admin)) != 1 {
		if ok {
			h.mu.Lock()
			if time.Now().After(h.window) {
				h.window = time.Now().Add(time.Minute)
				h.failedAdmin = 0
			}
			h.failedAdmin++
			h.mu.Unlock()
		}
		w.Header().Set("WWW-Authenticate", `Basic realm="ProxyHub"`)
		w.WriteHeader(401)
		return
	}
	msg := ""
	if r.Method == "POST" && r.URL.Path == "/" {
		r.Body = http.MaxBytesReader(w, r.Body, 8192)
		if r.ParseForm() != nil || r.PostFormValue("csrf") != h.csrf {
			w.WriteHeader(403)
			return
		}
		var success bool
		if r.PostFormValue("action") == "compare" {
			msg, success = h.compare(r)
		} else {
			msg, success = h.change(r)
		}
		if success {
			switch r.PostFormValue("action") {
			case "enable", "disable", "node-on", "node-off":
				http.Redirect(w, r, "/?saved=1", http.StatusSeeOther)
				return
			}
		} else {
			w.WriteHeader(400)
		}
	} else if r.Method != "GET" {
		w.WriteHeader(405)
		return
	}
	if r.Method == "GET" && r.URL.Query().Get("saved") == "1" {
		msg = "状态已保存，请核对下方的当前状态"
	}
	h.mu.Lock()
	s := clone(h.state)
	auth := map[string]string{}
	for k, v := range h.lastAuth {
		auth[k] = v
	}
	active := map[string]int{}
	events := slices.Clone(h.authLog)
	for k, v := range h.active {
		active[k] = v
	}
	h.mu.Unlock()
	for i := range s.Nodes {
		s.Nodes[i].Password = ""
	}
	for k, p := range s.Projects {
		p.Hash = ""
		s.Projects[k] = p
	}
	data := struct {
		state
		Active         map[string]int
		Auth           map[string]string
		Events         []string
		CSRF, Msg, Day string
	}{s, active, auth, events, "", msg, time.Now().Format("2006-01-02")}
	switch r.URL.Path {
	case "/api/status":
		w.Header().Set("Content-Type", "application/json")
		json.NewEncoder(w).Encode(data)
	case "/":
		data.CSRF = h.csrf
		w.Header().Set("Content-Type", "text/html; charset=utf-8")
		if err := view.Execute(w, data); err != nil {
			log.Print(err)
		}
	default:
		http.NotFound(w, r)
	}
}
func (h *hub) flush() {
	h.mu.Lock()
	defer h.mu.Unlock()
	if h.dirty {
		if err := save(h.state); err != nil {
			log.Print(err)
		} else {
			h.dirty = false
		}
	}
}
func main() {
	h := &hub{state: state{Projects: map[string]project{}, Days: map[string]map[string]usage{}}, active: map[string]int{}, csrf: token()}
	b, e := os.ReadFile("hub.json")
	if e == nil {
		if json.Unmarshal(b, &h.state) != nil || h.Projects == nil || h.Days == nil {
			log.Fatal("配置损坏")
		}
	} else if !os.IsNotExist(e) {
		log.Fatal(e)
	}
	b, e = os.ReadFile("admin.key")
	if os.IsNotExist(e) {
		b = []byte(token())
		e = os.WriteFile("admin.key", b, 0600)
	}
	if e != nil || len(b) != 48 {
		log.Fatal("检查 admin.key")
	}
	h.admin = string(b)
	l, e := net.Listen("tcp4", "127.0.0.1:11080")
	if e != nil {
		log.Fatal(e)
	}
	go func() {
		slots := make(chan struct{}, 256)
		for {
			c, e := l.Accept()
			if e != nil {
				log.Fatal(e)
			}
			select {
			case slots <- struct{}{}:
				go func() { defer func() { <-slots }(); h.serve(c) }()
			default:
				c.Close()
			}
		}
	}()
	go func() {
		for {
			h.probe()
			time.Sleep(time.Minute)
		}
	}()
	go func() {
		for range time.Tick(10 * time.Second) {
			h.flush()
		}
	}()
	srv := http.Server{Addr: "127.0.0.1:19090", Handler: h, ReadTimeout: 8 * time.Second, WriteTimeout: 15 * time.Second, IdleTimeout: 45 * time.Second}
	stop := make(chan os.Signal, 1)
	signal.Notify(stop, os.Interrupt, syscall.SIGTERM)
	go func() { <-stop; h.flush(); srv.Close() }()
	if e := srv.ListenAndServe(); e != http.ErrServerClosed {
		log.Fatal(e)
	}
}
