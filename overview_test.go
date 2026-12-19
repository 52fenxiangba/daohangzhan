package main

import (
	"net/http/httptest"
	"strings"
	"testing"
	"time"
)

func TestTrafficOverview(t *testing.T) {
	a, s, h := newTestApp(t)
	for _, p := range []string{"/html/ls/0.html?q=NoResult3774", "/html/ls/0.html?q=NoResult3774&page=2"} {
		h.ServeHTTP(httptest.NewRecorder(), httptest.NewRequest("GET", p, nil))
	}
	o := s.overview(time.Now())
	if len(o.Days) != 30 || o.Today.Misses != 1 || o.Today.Searches != 1 || len(o.Unmatched) != 1 || o.Peak < 2 {
		t.Fatal(o)
	}
	w := httptest.NewRecorder()
	h.ServeHTTP(w, httptest.NewRequest("GET", "/admin/traffic.csv", nil))
	if w.Code != 302 {
		t.Fatal(w.Code)
	}
	c := loginAdminHelper(t, a, h, "/admin/login", "admin", s.InitialAdminPassword())
	for _, path := range []string{"/admin", "/admin/traffic.csv"} {
		req := httptest.NewRequest("GET", path, nil)
		req.AddCookie(c)
		w = httptest.NewRecorder()
		h.ServeHTTP(w, req)
		body := w.Body.String()
		if w.Code != 200 || strings.Contains(body, "ZgotmplZ") {
			t.Fatal(path, w.Code)
		}
		if path == "/admin" && (!strings.Contains(body, "NoResult3774") || strings.Count(body, "preserveAspectRatio") != 30) {
			t.Fatal("missing chart or term")
		}
		if path != "/admin" && (strings.Count(body, "\n") != 31 || strings.Contains(body, "NoResult3774")) {
			t.Fatal("invalid CSV")
		}
	}
}
