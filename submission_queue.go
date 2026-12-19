package main

import (
	"encoding/xml"
	"fmt"
	"strings"
	"time"
)

type pushRecord struct {
	Engine, Time, Result string
	Paths                []string
	Accepted             bool
}
type pushQueue struct {
	Engine, Label, Paths      string
	Pending, Accepted, Failed int
}

// Derive pending entries from the public sitemap; hidden and removed pages
// disappear without a second queue to reconcile.
func (a *App) publicPaths() ([]string, error) {
	b, _ := a.sitemap.buildXML("")
	var doc struct {
		Paths []string `xml:"url>loc"`
	}
	err := xml.Unmarshal(b, &doc)
	return doc.Paths, err
}
func (a *App) queues() ([]pushQueue, []pushRecord) {
	paths, err := a.publicPaths()
	if err != nil {
		return nil, nil
	}
	s := a.store
	base := strings.TrimSuffix(s.Settings().SitemapBaseURL, "/")
	s.mu.RLock()
	defer s.mu.RUnlock()
	rows := []pushQueue{{Engine: "bing", Label: "IndexNow"}, {Engine: "baidu", Label: "百度"}}
	for i := range rows {
		q := &rows[i]
		var batch []string
		for _, p := range paths {
			if !strings.HasPrefix(p, "/html/ls/") && !strings.HasPrefix(p, "/html/update/") {
				continue
			}
			switch s.data.PushState[q.Engine+" "+base+p] {
			case "accepted":
				q.Accepted++
			case "failed":
				q.Failed++
			default:
				q.Pending++
				if len(batch) < 100 {
					batch = append(batch, p)
				}
			}
		}
		q.Paths = strings.Join(batch, "\n")
	}
	return rows, append([]pushRecord(nil), s.data.PushLog...)
}
func (s *Store) recordPush(engine, base string, urls []string, accepted bool, result string) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.data.PushState == nil {
		s.data.PushState = map[string]string{}
	}
	rec := pushRecord{Engine: engine, Time: time.Now().Format(time.DateTime), Result: result, Accepted: accepted}
	for _, u := range urls {
		rec.Paths = append(rec.Paths, strings.TrimPrefix(u, base))
		key := engine + " " + u
		if accepted {
			s.data.PushState[key] = "accepted"
		} else if s.data.PushState[key] != "accepted" {
			s.data.PushState[key] = "failed"
		}
	}
	s.data.PushLog = cut(append([]pushRecord{rec}, s.data.PushLog...), 30)
	if err := s.saveLocked(); err != nil {
		return fmt.Errorf("已请求推送，但记录未能持久化，请核实后再试")
	}
	return nil
}
