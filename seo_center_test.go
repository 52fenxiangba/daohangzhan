package main

import (
	"encoding/xml"
	"fmt"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"
)

func TestSEOManagement(t *testing.T) {
	app, s, h := newTestApp(t)
	get := func(path string) *httptest.ResponseRecorder {
		r := httptest.NewRequest("GET", path, nil)
		r.Header.Set("User-Agent", "Googlebot")
		w := httptest.NewRecorder()
		h.ServeHTTP(w, r)
		return w
	}
	for path, marker := range map[string]string{"/html/ls/0.html?page=2&utm_source=test": "/html/ls/0.html?page=2\"", "/html/update/1/601.html": "\"@type\":\"Article\"", "/html/ls/1/3.html": "BreadcrumbList", "/sitemap-index.xml": "/sitemap/part/1.xml", "/sitemap/part/1.xml": "<urlset"} {
		w := get(path)
		if w.Code != 200 || !strings.Contains(w.Body.String(), marker) {
			t.Error(path, w.Code, marker)
		}
		if strings.HasSuffix(path, ".xml") {
			var doc struct{ XMLName xml.Name }
			if e := xml.Unmarshal(w.Body.Bytes(), &doc); e != nil {
				t.Error(e)
			}
		}
	}
	if get("/html/update.html?page=99999").Code != 404 || get("/sitemap/part/0.xml").Code != 404 {
		t.Fatal("invalid page")
	}
	if get("/admin/seo").Code != 302 {
		t.Fatal("auth")
	}
	cookie := loginAdminHelper(t, app, h, "/admin/login", "admin", s.InitialAdminPassword())
	sess, _ := app.adminAuth.Get(cookie.Value)
	for _, act := range []string{"pause", "resume"} {
		form := url.Values{"csrf_token": {sess.CSRFToken}, "id": {"3"}, "action": {act}}
		req := httptest.NewRequest("POST", "/admin/seo", strings.NewReader(form.Encode()))
		req.AddCookie(cookie)
		req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
		w := httptest.NewRecorder()
		h.ServeHTTP(w, req)
		excluded := act == "pause"
		if w.Code != 303 || s.excluded(3) != excluded || strings.Contains(get("/html/ls/1/3.html").Header().Get("X-Robots-Tag"), "noindex") != excluded {
			t.Fatal(act, w.Code)
		}
		for _, path := range []string{"/sitemap.xml", "/sitemap/category/1.xml"} {
			if strings.Contains(get(path).Body.String(), "/html/ls/1/3.html") == excluded {
				t.Error(path, act)
			}
		}
	}
	r := s.seoReport(url.Values{})
	if r.Total == 0 || len(r.Bots) == 0 || r.Bots[0].Google == 0 {
		t.Fatal(fmt.Sprint(r.Total))
	}
}

func TestSEOHeadingAndUndo(t *testing.T) {
	app, s, h := newTestApp(t)
	st := Site{Name: "示例", SubTitle: "示例 - 精选优质站点与实用技术资源入口", Desc: "示例是便捷的在线工具。第二句", URL: "http://www.example.org"}
	if text, auto := siteHeading(st, "工具"); !auto || text != "示例 · 便捷的在线工具" {
		t.Fatal(text)
	}
	st.Desc = "短"
	if text, _ := siteHeading(st, "工具"); text != "示例 · example.org" {
		t.Fatal(text)
	}
	st.SubTitle = "人工维护"
	if text, auto := siteHeading(st, "工具"); text != st.SubTitle || auto {
		t.Fatal(text)
	}
	cookie := loginAdminHelper(t, app, h, "/admin/login", "admin", s.InitialAdminPassword())
	sess, _ := app.adminAuth.Get(cookie.Value)
	for _, act := range []string{"metadata", "undo-meta"} {
		form := url.Values{"csrf_token": {sess.CSRFToken}, "id": {"3"}, "action": {act}, "key": {"site3"}, "title": {"人工标题"}}
		req := httptest.NewRequest("POST", "/admin/seo", strings.NewReader(form.Encode()))
		req.AddCookie(cookie)
		req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
		w := httptest.NewRecorder()
		h.ServeHTTP(w, req)
		if w.Code != 303 || (s.seo("site3").Title == "人工标题") != (act == "metadata") {
			t.Fatal(act, w.Code)
		}
	}
	w := httptest.NewRecorder()
	h.ServeHTTP(w, httptest.NewRequest("GET", "/idea.html?site=3", nil))
	if !strings.Contains(w.Body.String(), "站点纠错 #3") {
		t.Fatal("feedback")
	}
}
