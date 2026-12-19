package main

import (
	"bytes"
	"net/http"
	"slices"
	"sort"
	"strings"
	"sync"
	"time"
)

type siteLookup struct {
	byCat map[int][]int
	text  []string
}

func (s *Store) buildLookup() {
	idx := &siteLookup{byCat: map[int][]int{}, text: make([]string, len(s.data.Sites))}
	all := make([]int, len(s.data.Sites))
	for i, st := range s.data.Sites {
		all[i] = i
		idx.text[i] = strings.ToLower(st.Name + " " + st.SubTitle + " " + st.Desc + " " + st.URL)
	}
	sort.SliceStable(all, func(i, j int) bool { return rankBefore(s.data.Sites[all[i]], s.data.Sites[all[j]]) })
	for _, i := range all {
		id := s.data.Sites[i].CategoryID
		if id > 0 {
			idx.byCat[id] = append(idx.byCat[id], i)
		}
	}
	idx.byCat[0] = all
	s.lookup = idx
}

// A visit changes ordering only. Keep the existing search text and move the
// affected row in the global and category indexes under Store.mu.
func (s *Store) moveVisited(i int) {
	if s.lookup == nil {
		return
	}
	item := s.data.Sites[i]
	for _, cat := range []int{0, item.CategoryID} {
		rows := s.lookup.byCat[cat]
		pos := slices.Index(rows, i)
		if pos < 0 {
			continue
		}
		for pos > 0 && rankBefore(item, s.data.Sites[rows[pos-1]]) {
			rows[pos] = rows[pos-1]
			pos--
		}
		for pos+1 < len(rows) && rankBefore(s.data.Sites[rows[pos+1]], item) {
			rows[pos] = rows[pos+1]
			pos++
		}
		rows[pos] = i
	}
}
func (s *Store) sitePage(cat int, query, slot string, page, limit int, status ...string) ([]Site, int) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.lookup == nil {
		s.buildLookup()
	}
	idx := s.lookup
	indexes := idx.byCat[max(0, cat)]
	q := strings.ToLower(strings.TrimSpace(query))
	filter := ""
	if len(status) > 0 {
		filter = status[0]
	}
	if q != "" || slot != "" || filter != "" {
		var hits []int
		for _, i := range indexes {
			st := s.data.Sites[i]
			switch filter {
			case "ok", "dead", "restricted", "limited", "timeout", "dns", "tls", "review":
				if st.HealthClass() != filter {
					continue
				}
			case "slow":
				if st.DurationMS < 3000 {
					continue
				}
			case "redirect":
				if st.RedirectHost == "" {
					continue
				}
			case "repeated":
				if st.CheckFailures < 3 {
					continue
				}
			case "unchecked":
				if st.LinkStatus != "" {
					continue
				}
			case "nometa":
				if st.MetaFetched {
					continue
				}
			}
			if (slot == "" || SiteHasSlot(st, slot)) && strings.Contains(idx.text[i], q) {
				hits = append(hits, i)
			}
		}
		indexes = hits
		if isValidHomeSlot(slot) {
			list := make([]Site, len(hits))
			for j, i := range hits {
				list[j] = s.data.Sites[i]
			}
			sortSitesBySlot(list, slot)
			start, end := pageBounds(len(list), page, limit)
			out := make([]Site, end-start)
			for j, st := range list[start:end] {
				out[j] = siteSnapshot(st)
			}
			return out, len(list)
		}
	}
	start, end := pageBounds(len(indexes), page, limit)
	out := make([]Site, 0, end-start)
	for _, i := range indexes[start:end] {
		out = append(out, siteSnapshot(s.data.Sites[i]))
	}
	return out, len(indexes)
}
func pageBounds(n, page, limit int) (int, int) {
	if limit <= 0 {
		return 0, n
	}
	page = min(max(1, page), max(1, (n+limit-1)/limit))
	start := (page - 1) * limit
	return start, min(n, start+limit)
}

type homeCache struct {
	sync.Mutex
	origin    string
	version   uint64
	until     time.Time
	body      []byte
	tag       string
	assembled []byte
}
type indexWriter struct {
	header http.Header
	bytes.Buffer
	status int
}

func (w *indexWriter) Header() http.Header  { return w.header }
func (w *indexWriter) WriteHeader(code int) { w.status = code }
func (a *App) cachedIndex(w http.ResponseWriter, r *http.Request) {
	c := &a.home
	c.Lock()

	a.store.mu.RLock()
	v := a.store.version
	a.store.mu.RUnlock()
	origin := canonicalURL(r) + time.Now().Format(time.DateOnly)
	if c.origin != origin || c.version != v || !time.Now().Before(c.until) {
		buf := &indexWriter{header: http.Header{}, status: 200}
		a.handleIndex(buf, r)
		if buf.status != 200 || !bytes.Contains(buf.Bytes(), []byte("</html>")) {
			c.Unlock()
			w.WriteHeader(buf.status)
			_, _ = w.Write(buf.Bytes())
			return
		}
		c.origin = origin
		c.version = v
		c.until = time.Now().Add(time.Minute)
		c.body = buf.Bytes()
		c.tag = ""
	}
	f, err := a.board("home")
	if err != nil {
		c.Unlock()
		http.Error(w, "首页榜单暂时不可用", 500)
		return
	}
	if c.tag != f.tag {
		body := bytes.Replace(c.body, []byte(`<template id="liveTop"></template>`), f.top, 1)
		c.assembled = bytes.Replace(body, []byte(`<template id="liveHeat"></template>`), f.heat, 1)
		c.tag = f.tag
	}
	body := c.assembled
	c.Unlock()
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	_, _ = w.Write(body)
}
