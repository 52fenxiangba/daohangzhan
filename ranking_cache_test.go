package main

import (
	"encoding/json"
	"fmt"
	"net/http/httptest"
	"strings"
	"testing"
	"time"
)

func TestHomeShellAndLiveFragments(t *testing.T) {
	app, s, h := newTestApp(t)
	get := func(path, etag string) *httptest.ResponseRecorder {
		req := httptest.NewRequest("GET", path, nil)
		req.Header.Set("If-None-Match", etag)
		w := httptest.NewRecorder()
		h.ServeHTTP(w, req)
		return w
	}
	first := get("/", "")
	if first.Code != 200 || !strings.Contains(first.Body.String(), `class="heat-lines"`) || strings.Contains(first.Body.String(), `id="liveTop"`) {
		t.Fatal("incomplete initial render")
	}
	shell := &app.home.body[0]
	before := get("/api/ranking?type=home", "").Header().Get("ETag")
	if before == "" || get("/api/ranking?type=home", before).Code != 304 {
		t.Fatal("cache miss")
	}
	if _, ok, _ := s.RecordSiteClick(3); !ok {
		t.Fatal("click")
	}
	html := get("/", "").Body.String()
	if &app.home.body[0] != shell || html == first.Body.String() || !strings.Contains(html, fmt.Sprintf("<em>%d</em>", s.HeatStats().TodayClicks)) {
		t.Fatal("stale heat or rebuilt shell")
	}
	if get("/api/ranking?type=home", before).Code != 200 {
		t.Fatal("stale etag")
	}
	s.mu.Lock()
	s.data.Settings.SiteTitle = "更新标题"
	s.version++
	s.mu.Unlock()
	if !strings.Contains(get("/", "").Body.String(), "更新标题") || &app.home.body[0] == shell {
		t.Fatal("stale title")
	}
	for _, m := range []string{"today", "yesterday", "week", "growth", "month", "total"} {
		page := get("/html/rank.html?type="+m, "")
		frag := get("/api/ranking?type="+m, "")
		if frag.Code != 200 || page.Code != 200 || !strings.Contains(page.Body.String(), frag.Body.String()) || !strings.Contains(page.Body.String(), `type=`+m+`" class="active"`) {
			t.Fatal(m)
		}
	}
}
func TestMeasuredHistory(t *testing.T) {
	var h *visitHistory
	h = h.add(1).add(7).add(8).add(13).add(14).add(14)
	if h.score("week", 14) != 4 || h.score("growth", 14) != 2 || h.score("yesterday", 14) != 1 || h.score("yesterday", 15) != 2 || h.score("week", 21) != 0 || h.add(40).score("week", 40) != 1 {
		t.Fatal(h)
	}
	now := time.Now()
	day := calendarDay(now)
	s := &Store{data: StoreData{Sites: []Site{{ID: 1, Name: "first", CategoryID: 1, TotalClicks: 1, Visits: hFrom(day - 1), TrendDate: now.Format(time.DateOnly)}, {ID: 2, Name: "second", CategoryID: 1, Trend: []int{99, 99}}}}}
	if len(s.TopSites("week", 50)) != 1 {
		t.Fatal("seeded history")
	}
	s.sitePage(1, "", "", 1, 10)
	idx := s.lookup
	s.RecordSiteClick(1)
	for i := 0; i < 3; i++ {
		s.RecordSiteClick(2)
	}
	rows := s.TopSites("today", 50)
	if len(rows) != 2 || rows[0].RankChange != "新上榜" || rows[1].RankChange != "↓ 1" {
		t.Fatal(rows)
	}
	for _, cat := range []int{0, 1} {
		sites, _ := s.sitePage(cat, "", "", 1, 10)
		if idx != s.lookup || sites[0].ID != 2 {
			t.Fatal("index order")
		}
	}
	b, err := json.Marshal(s.data)
	var data StoreData
	if err != nil || json.Unmarshal(b, &data) != nil || data.Sites[1].Visits.score("week", day) != 3 {
		t.Fatal("history persistence")
	}
}
func hFrom(d int) *visitHistory { return (*visitHistory)(nil).add(d) }
