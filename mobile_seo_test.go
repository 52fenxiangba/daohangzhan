package main

import (
	"net/http/httptest"
	"strings"
	"testing"
)

func TestDirectorySEO(t *testing.T) {
	a, _, h := newTestApp(t)
	for _, path := range []string{"/", "/html/tools.html", "/html/update.html", "/html/update.html?tab=2"} {
		w := httptest.NewRecorder()
		h.ServeHTTP(w, httptest.NewRequest("GET", path, nil))
		html := w.Body.String()
		if w.Code != 200 || strings.Count(html, "<h1 ") != 1 || strings.Contains(html, "dateModified") || !strings.Contains(html, "width=device-width") {
			t.Error(path)
		}
	}
	if contentDay("2024-02-29 10:00:00") != "2024-02-29" || contentDay("2025-02-29") != "" || contentDay("2999-12-31") != "" {
		t.Fatal("invalid content date")
	}
	raw, _ := a.sitemap.buildXML("https://example.test")
	if strings.Contains(string(raw), "<loc>https://example.test/html/tools.html</loc><lastmod>") {
		t.Error("tools page has no verified modification date")
	}
}
