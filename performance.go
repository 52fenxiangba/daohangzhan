package main

import (
	"bytes"
	"net/http"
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
			case "ok", "dead":
				if st.LinkStatus != filter {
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
	origin  string
	version uint64
	until   time.Time
	body    []byte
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
	v := a.store.version + a.store.rankVersion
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
		c.until = time.Now().Add(10 * time.Second)
		c.body = buf.Bytes()
	}
	body := c.body
	c.Unlock()
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	_, _ = w.Write(body)
}
