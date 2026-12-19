package main

import (
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"strings"
	"testing"
	"time"
)

func TestOperations(t *testing.T) {
	a, s, h := newTestApp(t)
	cookie := loginAdminHelper(t, a, h, "/admin/login", "admin", s.InitialAdminPassword())
	req := httptest.NewRequest("GET", "/admin/ops", nil)
	req.AddCookie(cookie)
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, req)
	if rec.Code != 200 || !strings.Contains(rec.Body.String(), "后台操作请求") || strings.Contains(rec.Body.String(), "ZgotmplZ") {
		t.Fatalf("运营中心未完整渲染 %d", rec.Code)
	}
	post := func(f url.Values) {
		t.Helper()
		r := httptest.NewRequest("POST", "/admin/ops", strings.NewReader(f.Encode()))
		r.Header.Set("Content-Type", "application/x-www-form-urlencoded")
		if _, e := a.applyOps(r); e != nil {
			t.Fatal(e)
		}
	}
	post(url.Values{"action": {"snapshot"}})
	file := s.backups()[0]
	st := s.SitesByCategory(1, "")[0]
	if e := s.DeleteSite(st.ID); e != nil {
		t.Fatal(e)
	}
	post(url.Values{"action": {"undelete"}, "id": {fmt.Sprint(st.ID)}})
	if x, ok := s.SiteByID(st.ID); !ok || x.Name != st.Name {
		t.Fatal("回收站还原失败")
	}
	post(url.Values{"action": {"category"}, "parent": {"2"}, "id": {"1"}, "hidden": {"on"}})
	if s.visible(1) {
		t.Fatal("分类未隐藏")
	}
	post(url.Values{"action": {"restore"}, "confirm": {"恢复"}, "file": {file}})
	if !s.visible(1) || len(s.backups()) != 2 {
		t.Fatal("快照还原异常")
	}
	if domain("http://www.Example.com/abc") != domain("https://example.com") {
		t.Fatal("查重")
	}
	blocks := homeBlocks(s.Settings())
	layout := url.Values{"action": {"layout"}, "top_off": {"on"}, "quick_title": {"测试导航"}}
	for _, b := range blocks {
		layout.Add("key", b.Key)
	}
	post(layout)
	home := httptest.NewRecorder()
	h.ServeHTTP(home, httptest.NewRequest("GET", "/", nil))
	if !strings.Contains(home.Body.String(), "测试导航") || strings.Contains(home.Body.String(), "panel-box indexWebList\"") {
		t.Fatal("首页模块隐藏或标题未生效")
	}
	if _, e := os.Stat(s.filePath); e != nil {
		t.Fatal(e)
	}
}

func TestEditorialReview(t *testing.T) {
	a, s, h := newTestApp(t)
	src := CrawlSource{ID: 9, Name: "源甲", TargetKind: 3, Review: true, StartAt: "22:00", EndAt: "07:00", ReplaceRules: "原文=>新标题"}
	if !src.inWindow(time.Date(2026, 1, 1, 23, 1, 1, 0, time.Local)) || src.inWindow(time.Date(2026, 1, 1, 12, 1, 1, 0, time.Local)) {
		t.Fatal("跨日时段")
	}
	if src.rewriteHTML("<p>原文</p>") != "<p>新标题</p>" {
		t.Fatal("替换")
	}
	item := CrawledItem{Title: "原文", URL: "https://alpha.example/test"}
	n, _, err := s.IngestCrawledArticles(src, []CrawledItem{item})
	if n != 1 || err != nil {
		t.Fatal(n, err)
	}
	src.Name = "源乙"
	item.URL = "https://beta.example/test"
	n, _, err = s.IngestCrawledArticles(src, []CrawledItem{item})
	if n != 0 || err != nil {
		t.Fatal("跨来源去重")
	}
	var id int
	for _, p := range s.data.Articles {
		if p.Title == "新标题" && p.Pending {
			id = p.ID
		}
	}
	if id == 0 {
		t.Fatal("审核")
	}
	for _, p := range []string{"/html/update/3/%d.html", "/article-go/%d"} {
		w := httptest.NewRecorder()
		h.ServeHTTP(w, httptest.NewRequest("GET", fmt.Sprintf(p, id), nil))
		if w.Code != 404 {
			t.Fatal(w.Code)
		}
	}
	r := httptest.NewRequest("POST", "/", nil)
	r.Form = url.Values{"article": {fmt.Sprint(id)}, "task": {"publish"}}
	if _, err = a.articleActions(r); err != nil {
		t.Fatal(err)
	}
	art, _ := s.ArticleByID(0, id)
	if art.Pending {
		t.Fatal("发布失败")
	}
}

func TestGrowth(t *testing.T) {
	_, s, h := newTestApp(t)
	s.track("search", "工具", 0)
	s.track("ad", "", 1)
	if s.terms()[0].Count != 1 || s.data.Traffic[0].AdClicks[1] != 1 {
		t.Fatal("统计")
	}
	st := s.SitesByHomeSlot("gold")[0]
	for i, v := range s.data.Sites {
		if v.ID == st.ID {
			s.data.Sites[i].Expires = map[string]int64{"gold": 1}
		}
	}
	if err := s.flush(); err != nil {
		t.Fatal(err)
	}
	updated, _ := s.SiteByID(st.ID)
	if SiteHasSlot(updated, "gold") || !SiteHasSlot(updated, "top") {
		t.Fatal("到期移出")
	}
	s.data.SEO = map[string]SEOFields{"home": {Title: "自定义首页标题"}}
	for path, want := range map[string]string{"/sitemap/category/1.xml": "/html/ls/1/", "/": "自定义首页标题"} {
		w := httptest.NewRecorder()
		h.ServeHTTP(w, httptest.NewRequest("GET", path, nil))
		if w.Code != 200 || !strings.Contains(w.Body.String(), want) {
			t.Fatal(path, w.Code)
		}
	}
}

func TestPushProvidersOffline(t *testing.T) {
	a, s, _ := newTestApp(t)
	s.data.Settings.SitemapBaseURL = "https://example.com"
	s.data.IndexKey = "abcdef123456"
	s.data.BaiduToken = "test"
	orig := http.DefaultTransport
	defer func() { http.DefaultTransport = orig }()
	for _, engine := range []string{"bing", "baidu"} {
		http.DefaultTransport = roundTripFunc(func(r *http.Request) (*http.Response, error) {
			data, _ := io.ReadAll(r.Body)
			if r.Method != "POST" || r.URL.Scheme != "https" || !strings.Contains(string(data), "https://example.com/html/ls/1.html") {
				t.Error("请求结构错误")
			}
			if engine == "bing" && r.URL.Host != "api.indexnow.org" || engine == "baidu" && r.URL.Host != "data.zz.baidu.com" {
				t.Error("推送域名错误")
			}
			return &http.Response{StatusCode: 200, Body: io.NopCloser(strings.NewReader(`{"success":1}`))}, nil
		})
		r := httptest.NewRequest("POST", "/", nil)
		r.Form = url.Values{"engine": {engine}, "paths": {"/html/ls/1.html"}}
		if _, err := a.pushURLs(r); err != nil {
			t.Fatal(err)
		}
		if s.data.PushState[engine+" https://example.com/html/ls/1.html"] != "accepted" {
			t.Fatal("missing receipt")
		}
	}
	queues, logs := a.queues()
	if len(logs) != 2 || len(queues) != 2 || queues[0].Accepted != 1 || queues[1].Accepted != 1 {
		t.Fatal("queue totals")
	}
	r := httptest.NewRequest("POST", "/", nil)
	r.Form = url.Values{"engine": {"bing"}, "paths": {"/admin/seo"}}
	if _, err := a.pushURLs(r); err == nil {
		t.Fatal("unexpected private path")
	}
}
