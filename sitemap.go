package main

import (
	"context"
	"encoding/xml"
	"fmt"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"
)

// SitemapStatus 汇总站点地图定时更新状态。
type SitemapStatus struct {
	URLCount    int
	IntervalMin int
	BaseURL     string
	LastUpdated string
	NextUpdate  string
}

// SitemapService 负责按后台配置的周期自动重建并缓存 sitemap.xml。
type SitemapService struct {
	store    *Store
	filePath string

	mu          sync.RWMutex
	xmlBytes    []byte
	cachedBase  string
	urlCount    int
	lastUpdated time.Time
	nextUpdate  time.Time
}

func NewSitemapService(store *Store, filePath string) *SitemapService {
	return &SitemapService{
		store:    store,
		filePath: filePath,
	}
}

func (sm *SitemapService) Start(ctx context.Context) {
	if sm == nil || sm.store == nil {
		return
	}
	go func() {
		_, _, _ = sm.RebuildNow("")
		for {
			intervalMin := sm.store.Settings().SitemapIntervalMin
			if intervalMin < 5 {
				intervalMin = 60
			}
			d := time.Duration(intervalMin) * time.Minute
			sm.mu.Lock()
			sm.nextUpdate = time.Now().Add(d)
			sm.mu.Unlock()

			timer := time.NewTimer(d)
			select {
			case <-ctx.Done():
				timer.Stop()
				return
			case <-timer.C:
				_, _, _ = sm.RebuildNow("")
			}
		}
	}()
}

func (sm *SitemapService) resolveBase(override string) string {
	b := strings.TrimRight(strings.TrimSpace(override), "/")
	if b != "" {
		return b
	}
	if cfgBase := strings.TrimRight(strings.TrimSpace(sm.store.Settings().SitemapBaseURL), "/"); cfgBase != "" {
		return cfgBase
	}
	return defaultSiteBaseURL
}

func (sm *SitemapService) buildXML(base string) ([]byte, int) {
	type urlItem struct {
		Loc        string `xml:"loc"`
		LastMod    string `xml:"lastmod,omitempty"`
		ChangeFreq string `xml:"changefreq,omitempty"`
		Priority   string `xml:"priority,omitempty"`
	}
	type urlSet struct {
		XMLName xml.Name  `xml:"urlset"`
		Xmlns   string    `xml:"xmlns,attr"`
		URLs    []urlItem `xml:"url"`
	}

	today := time.Now().Format("2006-01-02")
	items := []urlItem{
		{Loc: base + "/", LastMod: today, ChangeFreq: "hourly", Priority: "1.0"},
		{Loc: base + "/html/update.html", LastMod: today, ChangeFreq: "hourly", Priority: "0.9"},
		{Loc: base + "/html/tools.html", LastMod: today, ChangeFreq: "weekly", Priority: "0.8"},
		{Loc: base + "/html/rank.html", LastMod: today, ChangeFreq: "hourly", Priority: "0.8"},
		{Loc: base + "/about.html", LastMod: today, ChangeFreq: "monthly", Priority: "0.5"},
		{Loc: base + "/ad.html", LastMod: today, ChangeFreq: "monthly", Priority: "0.5"},
		{Loc: base + "/send.html", LastMod: today, ChangeFreq: "monthly", Priority: "0.5"},
		{Loc: base + "/idea.html", LastMod: today, ChangeFreq: "monthly", Priority: "0.5"},
	}
	for _, c := range sm.store.publicCategories() {
		items = append(items, urlItem{
			Loc:        fmt.Sprintf("%s/html/ls/%d.html", base, c.ID),
			LastMod:    today,
			ChangeFreq: "daily",
			Priority:   "0.8",
		})
	}
	for _, s := range sm.store.SitesByCategory(0, "") {
		items = append(items, urlItem{
			Loc:        fmt.Sprintf("%s/html/ls/%d/%d.html", base, s.CategoryID, s.ID),
			LastMod:    today,
			ChangeFreq: "weekly",
			Priority:   "0.7",
		})
	}
	for _, a := range sm.store.Articles(0) {
		if a.ExternalURL != "" {
			continue
		}
		lm := today
		if len(a.FullTime) >= 10 {
			lm = a.FullTime[:10]
		}
		items = append(items, urlItem{
			Loc:        fmt.Sprintf("%s/html/update/%d/%d.html", base, a.Kind, a.ID),
			LastMod:    lm,
			ChangeFreq: "weekly",
			Priority:   "0.6",
		})
	}
	for _, sw := range sm.store.Softwares() {
		lm := today
		if len(sw.FullTime) >= 10 {
			lm = sw.FullTime[:10]
		}
		items = append(items, urlItem{
			Loc:        fmt.Sprintf("%s/html/update/2/%d.html", base, sw.ID),
			LastMod:    lm,
			ChangeFreq: "weekly",
			Priority:   "0.6",
		})
	}

	rawBody, _ := xml.Marshal(urlSet{
		Xmlns: "http://www.sitemaps.org/schemas/sitemap/0.9",
		URLs:  items,
	})
	full := append([]byte(xml.Header), rawBody...)
	return full, len(items)
}

func (sm *SitemapService) RebuildNow(baseOverride string) (int, time.Time, error) {
	base := sm.resolveBase(baseOverride)
	raw, count := sm.buildXML(base)
	now := time.Now()

	if sm.filePath != "" {
		if err := os.MkdirAll(filepath.Dir(sm.filePath), 0o755); err == nil {
			tmp := sm.filePath + ".tmp"
			if err := os.WriteFile(tmp, raw, 0o644); err == nil {
				_ = os.Rename(tmp, sm.filePath)
			}
		}
	}

	intervalMin := sm.store.Settings().SitemapIntervalMin
	if intervalMin < 5 {
		intervalMin = 60
	}
	sm.mu.Lock()
	sm.xmlBytes = raw
	sm.cachedBase = base
	sm.urlCount = count
	sm.lastUpdated = now
	sm.nextUpdate = now.Add(time.Duration(intervalMin) * time.Minute)
	sm.mu.Unlock()
	return count, now, nil
}

func (sm *SitemapService) ServeXML(r *http.Request) []byte {
	cfgBase := strings.TrimRight(strings.TrimSpace(sm.store.Settings().SitemapBaseURL), "/")
	reqBase := cfgBase
	if reqBase == "" {
		scheme := "http"
		if r.TLS != nil || strings.EqualFold(r.Header.Get("X-Forwarded-Proto"), "https") {
			scheme = "https"
		}
		host := r.Host
		if host == "" {
			host = "127.0.0.1:8080"
		}
		reqBase = scheme + "://" + host
	}

	sm.mu.RLock()
	if len(sm.xmlBytes) > 0 && sm.cachedBase == reqBase {
		out := sm.xmlBytes
		sm.mu.RUnlock()
		return out
	}
	sm.mu.RUnlock()

	_, _, _ = sm.RebuildNow(reqBase)
	sm.mu.RLock()
	out := sm.xmlBytes
	sm.mu.RUnlock()
	return out
}

func (sm *SitemapService) Status() SitemapStatus {
	settings := sm.store.Settings()
	interval := settings.SitemapIntervalMin
	if interval < 5 {
		interval = 60
	}
	sm.mu.RLock()
	defer sm.mu.RUnlock()
	lastStr := "待生成"
	if !sm.lastUpdated.IsZero() {
		lastStr = sm.lastUpdated.Format("2006-01-02 15:04:05")
	}
	nextStr := "待调度"
	if !sm.nextUpdate.IsZero() {
		nextStr = sm.nextUpdate.Format("2006-01-02 15:04:05")
	}
	return SitemapStatus{
		URLCount:    sm.urlCount,
		IntervalMin: interval,
		BaseURL:     settings.SitemapBaseURL,
		LastUpdated: lastStr,
		NextUpdate:  nextStr,
	}
}
