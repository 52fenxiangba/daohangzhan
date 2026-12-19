package main

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"html"
	"io"
	"net/http"
	"net/url"
	"regexp"
	"sort"
	"strings"
	"time"
)

type SEOFields struct{ Title, Keywords, Description string }
type Traffic struct {
	Misses                   int
	Day                      string
	Visits, Clicks, Searches int
	Ads, AdClicks            [3]int
}
type Term struct {
	Word  string
	Count int
}

func (s *Store) terms() []Term {
	s.mu.RLock()
	defer s.mu.RUnlock()
	return topTerms(s.data.Searches)
}
func topTerms(counts map[string]int) []Term {
	var out []Term
	for k, n := range counts {
		out = append(out, Term{k, n})
	}
	sort.Slice(out, func(i, j int) bool {
		if out[i].Count == out[j].Count {
			return out[i].Word < out[j].Word
		}
		return out[i].Count > out[j].Count
	})
	return cut(out, 50)
}
func (s *Store) track(kind, word string, id int) {
	s.mu.Lock()
	defer s.mu.Unlock()
	today := time.Now().Format(time.DateOnly)
	if len(s.data.Traffic) == 0 || s.data.Traffic[0].Day != today {
		s.data.Traffic = cut(append([]Traffic{{Day: today}}, s.data.Traffic...), 30)
	}
	d := &s.data.Traffic[0]
	switch kind {
	case "visit":
		d.Visits++
	case "click":
		d.Clicks++
	case "search", "miss":
		word = strings.TrimSpace(word)
		if word == "" || len([]rune(word)) > 48 {
			return
		}
		d.Searches++
		if kind == "miss" {
			d.Misses++
			if s.data.Unmatched == nil {
				s.data.Unmatched = map[string]int{}
			}
			if len(s.data.Unmatched) < 1000 || s.data.Unmatched[word] > 0 {
				s.data.Unmatched[word]++
			}
		}
		if s.data.Searches == nil {
			s.data.Searches = map[string]int{}
		}
		if len(s.data.Searches) < 1000 || s.data.Searches[word] > 0 {
			s.data.Searches[word]++
		}
	case "impression", "ad":
		if id >= 0 && id < 3 {
			if kind == "ad" {
				d.AdClicks[id]++
			} else {
				d.Ads[id]++
			}
		}
	}
	s.dirty = true
}
func (s *Store) flush() error {
	s.mu.Lock()
	defer s.mu.Unlock()
	for i := range s.data.Sites {
		p := &s.data.Sites[i]
		for key, until := range p.Expires {
			if until <= time.Now().Unix() || !SiteHasSlot(*p, key) {
				var kept []string
				for _, k := range p.HomeSlots {
					if k != key {
						kept = append(kept, k)
					}
				}
				p.HomeSlots = kept
				delete(p.Expires, key)
				delete(p.SlotOrders, key)
				syncLegacySection(p)
				s.version++
				s.markSite(p.ID)
			}
		}
	}
	if s.dirty {
		if s.backend != nil {
			return s.persistSQLite(false, true)
		}
		if e := s.saveLocked(); e != nil {
			return e
		}
		s.dirty = false
	}
	return nil
}
func (s *Store) maintenance(ctx context.Context) {
	tick := time.NewTicker(10 * time.Second)
	defer tick.Stop()
	for {
		if e := s.flush(); e != nil {
			fmt.Println("统计写入失败", e)
		}
		select {
		case <-tick.C:
		case <-ctx.Done():
			return
		}
	}
}
func (a *App) growthRoutes(m *http.ServeMux) {
	m.HandleFunc("GET /sitemap/category/{category}", func(w http.ResponseWriter, r *http.Request) {
		id := num(strings.TrimSuffix(r.PathValue("category"), ".xml"))
		if id <= 0 || !a.store.visible(id) {
			http.NotFound(w, r)
			return
		}
		base := html.EscapeString(first(strings.TrimRight(a.store.Settings().SitemapBaseURL, "/"), strings.TrimSuffix(canonicalURL(r), r.URL.Path)))
		w.Header().Set("Content-Type", "application/xml; charset=utf-8")
		fmt.Fprint(w, `<?xml version="1.0" encoding="UTF-8"?><urlset xmlns="http://www.sitemaps.org/schemas/sitemap/0.9">`)
		fmt.Fprintf(w, "<url><loc>%s/html/ls/%d.html</loc></url>", base, id)
		for _, st := range a.store.SitesByCategory(id, "") {
			if a.store.excluded(st.ID) {
				continue
			}
			fmt.Fprintf(w, "<url><loc>%s/html/ls/%d/%d.html</loc></url>", base, id, st.ID)
		}
		fmt.Fprint(w, "</urlset>")
	})
	m.HandleFunc("POST /api/events", func(w http.ResponseWriter, r *http.Request) {
		r.Body = http.MaxBytesReader(w, r.Body, 1024)
		if r.ParseForm() != nil || r.Header.Get("Sec-Fetch-Site") == "cross-site" {
			http.Error(w, "invalid", 400)
			return
		}
		switch k := r.PostForm.Get("event"); k {
		case "ad", "impression":
			a.store.track(k, r.PostForm.Get("q"), num(r.PostForm.Get("id")))
		}
		w.WriteHeader(204)
	})
	m.HandleFunc("GET /indexnow/{key}", func(w http.ResponseWriter, r *http.Request) {
		s := a.store
		s.mu.RLock()
		key := s.data.IndexKey
		s.mu.RUnlock()
		if key == "" || r.PathValue("key") != key+".txt" {
			http.NotFound(w, r)
			return
		}
		w.Header().Set("Content-Type", "text/plain")
		fmt.Fprint(w, key)
	})
}
func (a *App) checkBacklink(sub Submission) {
	base := domain(a.sitemap.resolveBase(""))
	if base == "" {
		return
	}
	body, _, final, err := a.crawler.fetchRaw(withRoute(context.Background(), "backlink", ""), sub.Link, 8*time.Second)
	result := "未发现"
	if err != nil {
		result = "检查失败"
	} else {
		for _, match := range reHTMLAnchor.FindAllStringSubmatch(string(body), 500) {
			if domain(resolveAbsoluteURL(final, firstNonEmptyStr(match[1], match[2], match[3]))) == base {
				result = "已发现"
				break
			}
		}
	}
	s := a.store
	s.mu.Lock()
	defer s.mu.Unlock()
	for i, v := range s.data.Submissions {
		if v.ID == sub.ID && v.Link == sub.Link {
			s.data.Submissions[i].Backlink = result
			s.dirty = true
			break
		}
	}
}

var keyPattern = regexp.MustCompile("^[a-zA-Z0-9-]{8,128}$")

func (a *App) pushURLs(r *http.Request) (message string, pushErr error) {
	s := a.store
	s.mu.RLock()
	key, token := s.data.IndexKey, s.data.BaiduToken
	s.mu.RUnlock()
	base := strings.TrimSuffix(s.Settings().SitemapBaseURL, "/")
	u, err := url.Parse(base)
	if err != nil || u.Host == "" || u.User != nil || !isSafeHTTPURL(base) || u.Path != "" {
		return "", errors.New("请先在系统设置配置网站根地址")
	}
	var list []string
	paths, e := a.publicPaths()
	if e != nil {
		return "", errors.New("站点地图读取失败")
	}
	eligible := make(map[string]bool, len(paths))
	for _, p := range paths {
		eligible[p] = true
	}
	seen := map[string]bool{}
	for _, p := range strings.Fields(r.FormValue("paths")) {
		if !eligible[p] {
			return "", errors.New("请仅提交当前站点地图内的公开路径")
		}
		if seen[p] {
			continue
		}
		seen[p] = true
		if !strings.HasPrefix(p, "/") || strings.HasPrefix(p, "//") || strings.ContainsAny(p, "?#\\") || strings.HasPrefix(p, s.AdminPath()) {
			return "", errors.New("仅支持本站公开路径，每行一个")
		}
		list = append(list, base+p)
	}
	if len(list) == 0 || len(list) > 100 {
		return "", errors.New("请提交 1 至 100 个地址")
	}
	endpoint, body, ct := "", "", ""
	baidu := r.FormValue("engine") == "baidu"
	if baidu {
		if token == "" {
			return "", errors.New("缺少百度推送令牌")
		}
		endpoint = "https://data.zz.baidu.com/urls?" + url.Values{"site": {base}, "token": {token}}.Encode()
		body = strings.Join(list, "\n")
		ct = "text/plain"
	} else {
		if !keyPattern.MatchString(key) {
			return "", errors.New("请先配置 IndexNow 密钥")
		}
		endpoint = "https://api.indexnow.org/indexnow"
		raw, _ := json.Marshal(map[string]any{"host": u.Host, "key": key, "keyLocation": base + "/indexnow/" + key + ".txt", "urlList": list})
		body = string(raw)
		ct = "application/json"
	}
	req, e := http.NewRequestWithContext(r.Context(), "POST", endpoint, strings.NewReader(body))
	if e != nil {
		return "", errors.New("推送请求无效")
	}
	req.Header.Set("Content-Type", ct)
	engine := r.FormValue("engine")
	if engine != "baidu" && engine != "bing" {
		return "", errors.New("未知推送渠道")
	}
	defer func() {
		result := message
		if pushErr != nil {
			result = pushErr.Error()
		}
		if err := s.recordPush(engine, base, list, pushErr == nil, result); err != nil {
			pushErr = err
		}
	}()
	client := http.Client{Timeout: 12 * time.Second, CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}
	resp, e := client.Do(req)
	if e != nil {
		return "", errors.New("推送接口连接失败，请检查网络和 HTTPS 支持")
	}
	defer resp.Body.Close()
	if resp.StatusCode != 200 && resp.StatusCode != 202 {
		return "", fmt.Errorf("推送被拒绝 HTTP %d", resp.StatusCode)
	}
	if baidu {
		var v struct{ Success int }
		if json.NewDecoder(io.LimitReader(resp.Body, 8192)).Decode(&v) != nil || v.Success < 1 {
			return "", errors.New("百度未确认接收，请检查配额和授权")
		}
		if v.Success != len(list) {
			return "", fmt.Errorf("百度确认接收 %d / %d 条，请核对该批次", v.Success, len(list))
		}
		return fmt.Sprintf("百度接收 %d 条", v.Success), nil
	}
	return fmt.Sprintf("IndexNow 已受理 %d 条，HTTP %d", len(list), resp.StatusCode), nil
}

func (s *Store) seo(key string) SEOFields { s.mu.RLock(); defer s.mu.RUnlock(); return s.data.SEO[key] }
func (s *Store) hotWords() []string       { s.mu.RLock(); defer s.mu.RUnlock(); return s.data.HotWords }
func (s *Store) growthSave(r *http.Request) error {
	f := r.FormValue
	id := num(f("id"))
	switch f("action") {
	case "keys":
		if f("key") != "" && !keyPattern.MatchString(f("key")) {
			return errors.New("密钥应为 8 至 128 位字母、数字或短横线")
		}
		if f("clear") != "" {
			s.data.IndexKey = ""
			s.data.BaiduToken = ""
		} else {
			s.data.IndexKey = first(f("key"), s.data.IndexKey)
			s.data.BaiduToken = first(f("token"), s.data.BaiduToken)
		}
	case "seo":
		key := f("kind")
		if key != "home" {
			if id <= 0 || (key != "article" && key != "site") {
				return errors.New("无效页面")
			}
			key += fmt.Sprint(id)
		}
		if s.data.SEO == nil {
			s.data.SEO = map[string]SEOFields{}
		}
		s.data.SEO[key] = SEOFields{f("title"), f("keywords"), f("desc")}
	case "words":
		s.data.HotWords = cut(strings.Fields(f("words")), 9)
	case "expiry":
		slot := f("slot")
		if !isValidHomeSlot(slot) {
			return errors.New("请选择推荐位")
		}
		var until int64
		if f("until") != "" {
			loc := time.FixedZone("CST", 8*3600)
			t, e := time.ParseInLocation("2006-01-02T15:04", f("until"), loc)
			if e != nil || !t.After(time.Now()) {
				return errors.New("请设置未来时间")
			}
			until = t.Unix()
		}
		for i := range s.data.Sites {
			p := &s.data.Sites[i]
			if p.ID == id && SiteHasSlot(*p, slot) {
				if p.Expires == nil {
					p.Expires = map[string]int64{}
				}
				if until == 0 {
					delete(p.Expires, slot)
				} else {
					p.Expires[slot] = until
				}
				return s.saveLocked()
			}
		}
		return errors.New("站点不在该推荐位")
	}
	return s.saveLocked()
}
func (st Site) Until(slot string) string {
	if u := st.Expires[slot]; u > 0 {
		return time.Unix(u, 0).In(time.FixedZone("CST", 8*3600)).Format("2006-01-02T15:04")
	}
	return ""
}
