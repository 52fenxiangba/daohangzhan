package main

import (
	"encoding/json"
	"net/http/httptest"
	"net/url"
	"os"
	"strings"
	"testing"
)

func TestPersonalSearch(t *testing.T) {
	_, s, h := newTestApp(t)
	s.mu.Lock()
	s.data.Tools = append(s.data.Tools, ToolItem{Name: "测试资源A", URL: "https://example.test/"})
	s.data.Articles = append(s.data.Articles, Article{ID: 9087, Title: "测试资源B", Kind: 1}, Article{ID: 9088, Title: "测试资源C", Kind: 1, Pending: true})
	s.mu.Unlock()
	get := func(p string) string {
		w := httptest.NewRecorder()
		h.ServeHTTP(w, httptest.NewRequest("GET", p, nil))
		if w.Code != 200 {
			t.Fatal(p, w.Code)
		}
		return w.Body.String()
	}
	page := get("/html/ls/0.html?q=" + url.QueryEscape("测试资源"))
	if !strings.Contains(page, "测试资源A") || !strings.Contains(page, "测试资源B") || strings.Contains(page, "测试资源C") {
		t.Fatal("combined search")
	}
	st, _ := s.SiteByID(3)
	hints := get("/api/site-suggest?q=" + url.QueryEscape(st.Name))
	var result struct{ Names []string }
	if json.Unmarshal([]byte(hints), &result) != nil || len(result.Names) == 0 || len(result.Names) > 8 {
		t.Fatal(hints)
	}
	for path, name := range map[string]string{"/": "home", "/html/ls/1/3.html": "detail", "/html/ls/1/4.html": "second"} {
		html := get(path)
		if !strings.Contains(html, "personal.js") {
			t.Fatal(path)
		}
		if dir := os.Getenv("NAV_TEST_RENDER_DIR"); dir != "" {
			if err := os.WriteFile(dir+"/"+name+".html", []byte(html), 0600); err != nil {
				t.Fatal(err)
			}
		}
	}
}
