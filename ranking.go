package main

import (
	"bytes"
	"fmt"
	"net"
	"net/http"
	"sort"
	"strings"
	"sync"
	"time"
)

// The bundled reverse proxy connects over loopback and overwrites X-Real-IP.
func rankingIP(r *http.Request) string {
	host, _, err := net.SplitHostPort(r.RemoteAddr)
	if err != nil {
		host = r.RemoteAddr
	}
	ip := net.ParseIP(host)
	if ip.IsLoopback() {
		real := strings.TrimSpace(r.Header.Get("X-Real-IP"))
		if real == "" {
			chain := strings.Split(r.Header.Get("X-Forwarded-For"), ",")
			real = strings.TrimSpace(chain[len(chain)-1])
		}
		if forwarded := net.ParseIP(real); forwarded != nil {
			ip = forwarded
		}
	}
	return ip.String()
}

type visitWindow struct {
	rejected uint64
	hits     map[string][]time.Time
	sweep    time.Time
}

// Called under Store.mu. Rejected visits do not extend the window.
func (v *visitWindow) allow(ip string, now time.Time) bool {
	if v.hits == nil {
		v.hits = map[string][]time.Time{}
	}
	cutoff := now.Add(-time.Minute)
	if !now.Before(v.sweep) {
		for k, h := range v.hits {
			if !h[len(h)-1].After(cutoff) {
				delete(v.hits, k)
			}
		}
		v.sweep = now.Add(time.Minute)
	}
	h := v.hits[ip]
	for len(h) > 0 && !h[0].After(cutoff) {
		h = h[1:]
	}
	if len(h) >= 6 {
		v.rejected++
		return false
	}
	v.hits[ip] = append(h, now)
	return true
}

func (a *App) recordVisit(r *http.Request, site Site) Site {
	if r.Method != "GET" || strings.Contains(strings.ToLower(r.Header.Get("Sec-Purpose")+" "+r.Header.Get("Purpose")), "prefetch") {
		return site
	}
	if updated, ok, _ := a.store.recordSiteVisit(site.ID, rankingIP(r)); ok {
		a.store.track("click", "", 0)
		return updated
	}
	return site
}

func currentCounts(site *Site, day string) {
	if site.TrendDate == day {
		return
	}
	site.TodayClicks = 0
	if len(site.TrendDate) != 10 || site.TrendDate[:7] != day[:7] {
		site.MonthClicks = 0
	}
}

// Only count visits observed since rollout. Legacy Trend may contain seeded data.
// Published histories are immutable so snapshots can safely share them.
type visitHistory struct {
	Day    int
	Counts [14]int
}

func calendarDay(now time.Time) int {
	y, m, d := now.Date()
	return int(time.Date(y, m, d, 0, 0, 0, 0, time.UTC).Unix() / 86400)
}
func (h *visitHistory) add(day int) *visitHistory {
	next := &visitHistory{Day: day}
	if h != nil {
		delta := day - h.Day
		if delta >= 0 && delta < len(h.Counts) {
			copy(next.Counts[delta:], h.Counts[:])
		}
	}
	next.Counts[0]++
	return next
}
func (h *visitHistory) score(mode string, day int) int {
	if h == nil || day < h.Day {
		return 0
	}
	total := 0
	for i, c := range h.Counts {
		age := day - h.Day + i
		if age >= 14 {
			break
		}
		if mode == "yesterday" {
			if age == 1 {
				return c
			}
			continue
		}
		if age < 7 {
			total += c
		} else if mode == "growth" {
			total -= c
		}
	}
	return total
}
func validRankMode(m string) bool {
	switch m {
	case "today", "yesterday", "week", "growth", "month", "total":
		return true
	}
	return false
}

func (s *Store) TopSites(mode string, limit int) []Site {
	s.mu.RLock()
	defer s.mu.RUnlock()
	now := time.Now()
	out := s.topSitesLocked(mode, limit, now)
	if mode == "today" && limit == 50 && len(out) > 0 {
		prev := s.topSitesLocked("yesterday", 50, now)
		if len(prev) > 0 {
			positions := map[int]int{}
			for i, st := range prev {
				positions[st.ID] = i + 1
			}
			for i, st := range out {
				pos := positions[st.ID]
				switch {
				case pos == 0:
					out[i].RankChange = "新上榜"
				case pos > i+1:
					out[i].RankChange = fmt.Sprintf("↑ %d", pos-i-1)
				case pos < i+1:
					out[i].RankChange = fmt.Sprintf("↓ %d", i+1-pos)
				default:
					out[i].RankChange = "持平"
				}
			}
		}
	}
	return out
}
func (s *Store) topSitesLocked(mode string, limit int, now time.Time) []Site {
	date, day := now.Format(time.DateOnly), calendarDay(now)
	type entry struct{ index, score, total int }
	rows := make([]entry, 0, len(s.data.Sites))
	for i := range s.data.Sites {
		st := &s.data.Sites[i]
		count := st.TodayClicks
		switch mode {
		case "total":
			count = st.TotalClicks
		case "month":
			count = st.MonthClicks
			if len(st.TrendDate) != 10 || st.TrendDate[:7] != date[:7] {
				count = 0
			}
		case "week", "yesterday", "growth":
			count = st.Visits.score(mode, day)
		default:
			if st.TrendDate != date {
				count = 0
			}
		}
		if count > 0 {
			rows = append(rows, entry{i, count, st.TotalClicks})
		}
	}
	sort.SliceStable(rows, func(i, j int) bool {
		if rows[i].score != rows[j].score {
			return rows[i].score > rows[j].score
		}
		return rows[i].total > rows[j].total
	})
	if limit > 0 && len(rows) > limit {
		rows = rows[:limit]
	}
	out := make([]Site, len(rows))
	for i, row := range rows {
		out[i] = siteSnapshot(s.data.Sites[row.index])
		out[i].RankCount = row.score
	}
	return out
}

type fragments struct {
	tag       string
	top, heat []byte
}
type boardCache struct {
	sync.Mutex
	entries map[string]fragments
}

func (a *App) board(mode string) (fragments, error) {
	c := &a.boards
	c.Lock()
	defer c.Unlock()
	a.store.mu.RLock()
	tag := fmt.Sprintf("W/\"%s-%s-%d-%d-%d\"", mode, time.Now().Format(time.DateOnly), a.store.version, a.store.rankVersion, boardStart)
	a.store.mu.RUnlock()
	if f := c.entries[mode]; f.tag == tag {
		return f, nil
	}
	var top, heat bytes.Buffer
	if mode == "home" {
		data := prepareHome(PageData{Blocks: homeBlocks(a.store.Settings()), Top10: a.store.TopSites("today", 10), Heat: a.store.HeatStats()})
		t := a.templates["index.html"]
		if err := t.ExecuteTemplate(&top, "liveTop", data); err != nil {
			return fragments{}, err
		}
		if err := t.ExecuteTemplate(&heat, "liveHeat", data); err != nil {
			return fragments{}, err
		}
	} else {
		data := PageData{RankMode: mode, RankedSites: a.store.TopSites(mode, 50)}
		if err := a.templates["rank.html"].ExecuteTemplate(&top, "liveBoard", data); err != nil {
			return fragments{}, err
		}
	}
	if c.entries == nil {
		c.entries = map[string]fragments{}
	}
	f := fragments{tag, top.Bytes(), heat.Bytes()}
	c.entries[mode] = f
	return f, nil
}

var boardStart = time.Now().UnixNano()

func (a *App) rankFragment(w http.ResponseWriter, r *http.Request) {
	mode := r.URL.Query().Get("type")
	if mode != "home" && !validRankMode(mode) {
		mode = "today"
	}
	f, err := a.board(mode)
	if err != nil {
		http.Error(w, "榜单暂时不可用", 500)
		return
	}
	w.Header().Set("Cache-Control", "private, no-cache")
	w.Header().Set("ETag", f.tag)
	if r.Header.Get("If-None-Match") == f.tag {
		w.WriteHeader(304)
		return
	}
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	_, _ = w.Write(f.top)
	if len(f.heat) > 0 {
		_, _ = w.Write(f.heat)
	}
}
