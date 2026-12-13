package main

import (
	"fmt"
	"net"
	"net/http"
	"strings"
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
	hits  map[string][]time.Time
	sweep time.Time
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

func (a *App) rankFragment(w http.ResponseWriter, r *http.Request) {
	mode := r.URL.Query().Get("type")
	if mode != "month" && mode != "total" && mode != "home" {
		mode = "today"
	}
	a.store.mu.RLock()
	tag := fmt.Sprintf("W/\"%s-%s-%d-%d\"", mode, time.Now().Format(time.DateOnly), a.store.version, a.store.rankVersion)
	a.store.mu.RUnlock()
	w.Header().Set("Cache-Control", "private, no-cache")
	w.Header().Set("ETag", tag)
	if r.Header.Get("If-None-Match") == tag {
		w.WriteHeader(304)
		return
	}
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	if mode == "home" {
		settings := a.store.Settings()
		data := prepareHome(PageData{Blocks: homeBlocks(settings), Top10: a.store.TopSites("today", 10), Heat: a.store.HeatStats()})
		for _, name := range []string{"liveTop", "liveHeat"} {
			_ = a.templates["index.html"].ExecuteTemplate(w, name, data)
		}
		return
	}
	_ = a.templates["rank.html"].ExecuteTemplate(w, "liveBoard", PageData{RankMode: mode, RankedSites: a.store.TopSites(mode, 50)})
}
