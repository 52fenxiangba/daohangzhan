package main

import (
	"fmt"
	"net/http/httptest"
	"net/url"
	"os"
	"strings"
	"testing"
)

func TestOperations(t *testing.T) {
	a, s, h := newTestApp(t)
	cookie := loginAdminHelper(t, a, h, "/admin/login", "admin", "admin123")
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
