package main

import (
	"fmt"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
	"time"
)

func TestVisitSlidingWindow(t *testing.T) {
	var v visitWindow
	now := time.Date(2026, 12, 13, 1, 1, 58, 0, time.UTC)
	for i := 0; i < 6; i++ {
		if !v.allow("a", now.Add(time.Duration(i)*time.Second)) {
			t.Fatal(i)
		}
	}
	if v.allow("a", now.Add(59999*time.Millisecond)) || !v.allow("b", now.Add(59999*time.Millisecond)) || !v.allow("a", now.Add(time.Minute)) || v.allow("a", now.Add(time.Minute)) {
		t.Fatal("window")
	}
	site := Site{TodayClicks: 9, MonthClicks: 12, TotalClicks: 25, TrendDate: "2026-11-28"}
	currentCounts(&site, "2026-11-29")
	if site.TodayClicks != 0 || site.MonthClicks != 12 {
		t.Fatal(site)
	}
	currentCounts(&site, "2026-12-01")
	if site.MonthClicks != 0 || site.TotalClicks != 25 {
		t.Fatal(site)
	}
}
func TestLiveRanking(t *testing.T) {
	_, s, h := newTestApp(t)
	site, _ := s.SiteByID(3)
	path := fmt.Sprintf("/html/ls/%d/3.html", site.CategoryID)
	req := func(method, path, addr, xff string) *httptest.ResponseRecorder {
		r := httptest.NewRequest(method, path, nil)
		r.RemoteAddr = addr
		r.Header.Set("X-Forwarded-For", xff)
		w := httptest.NewRecorder()
		h.ServeHTTP(w, r)
		return w
	}
	addr := "192.0.2.7:1234"
	before := s.HeatStats()
	req("HEAD", path, addr, "")
	initial := req("GET", "/api/ranking?type=home", addr, "")
	for i := 0; i < 7; i++ {
		w := req("GET", path, addr, fmt.Sprintf("192.0.2.%d", i))
		if w.Code != 200 || strings.Contains(w.Body.String(), `href="/go/3"`) {
			t.Fatal(w.Code)
		}
	}
	second, _ := s.SiteByID(4)
	if req("GET", "/go/4", addr, "").Code != 302 {
		t.Fatal("blocked redirect")
	}
	other, _ := s.SiteByID(4)
	if other.TotalClicks != second.TotalClicks {
		t.Fatal("global limit")
	}
	after, _ := s.SiteByID(3)
	if after.TotalClicks != site.TotalClicks+6 || after.TodayClicks != site.TodayClicks+6 || after.MonthClicks != site.MonthClicks+6 || s.HeatStats().TodayClicks != before.TodayClicks+6 {
		t.Fatal("visit count", after.TodayClicks, site.TodayClicks)
	}
	live := req("GET", "/api/ranking?type=home", addr, "")
	if live.Code != 200 || live.Header().Get("ETag") == initial.Header().Get("ETag") || !strings.Contains(live.Body.String(), fmt.Sprintf("<em>%d</em>", before.TodayClicks+6)) {
		t.Fatal("fragment", live.Code)
	}
	req("GET", path, "127.0.0.1:90", "203.0.113.4, 192.0.2.7")
	req("GET", path, "127.0.0.1:90", "192.0.2.8")
	last, _ := s.SiteByID(3)
	if last.TotalClicks != after.TotalClicks+1 {
		t.Fatal("forwarded IP")
	}
}
func TestConcurrentVisitCap(t *testing.T) {
	s := &Store{data: StoreData{Sites: []Site{{ID: 1}, {ID: 2}}}}
	var wg sync.WaitGroup
	for i := 0; i < 40; i++ {
		wg.Add(1)
		go func(id int) { defer wg.Done(); s.recordSiteVisit(id, "a") }(1 + i%2)
	}
	wg.Wait()
	if s.HeatStats().TodayClicks != 6 {
		t.Fatal("concurrent cap")
	}
}
