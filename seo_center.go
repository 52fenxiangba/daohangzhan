package main

import (
	"bytes"
	"encoding/json"
	"fmt"
	"html"
	"html/template"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"time"
	"unicode/utf8"
)

type crawlerDay struct {
	Day                 string
	Baidu, Bing, Google int
}

func (s *Store) noteBot(r *http.Request) {
	if r.Method != "GET" || !(r.URL.Path == "/" || strings.HasSuffix(r.URL.Path, ".html") || strings.HasSuffix(r.URL.Path, ".xml") || r.URL.Path == "/robots.txt") {
		return
	}
	ua := strings.ToLower(r.UserAgent())
	baidu, bing, google := strings.Contains(ua, "baiduspider"), strings.Contains(ua, "bingbot"), strings.Contains(ua, "googlebot")
	if !baidu && !bing && !google {
		return
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	day := time.Now().Format(time.DateOnly)
	if len(s.data.BotDays) == 0 || s.data.BotDays[0].Day != day {
		s.data.BotDays = cut(append([]crawlerDay{{Day: day}}, s.data.BotDays...), 30)
	}
	d := &s.data.BotDays[0]
	switch {
	case baidu:
		d.Baidu++
	case bing:
		d.Bing++
	case google:
		d.Google++
	}
	s.dirty = true
}

type seoRow struct {
	Heading, Original                     string
	Auto, HTTP, CanUndo                   bool
	Key, Path, Title, Desc, Problem, Name string
	ID                                    int
	Article                               bool
	Dead, Excluded, Thin, Duplicate       bool
}
type seoReport struct {
	Auto, HTTP                                                           int
	Rows                                                                 []seoRow
	Bots                                                                 []crawlerDay
	Total, Score, Problems, Dead, Excluded, Thin, Duplicate, Page, Pages int
	Query, Filter, Prev, Next                                            string
}

func siteTitle(st Site, cat string) string {
	return trimTitle32(fmt.Sprintf("%s - %s导航 - 技术导航站", st.Name, cat))
}

// Resolve legacy placeholder headings at display time. Never rewrite editorial data.
func siteHeading(st Site, cat string) (string, bool) {
	name := strings.TrimSpace(st.Name)
	sub := strings.TrimSpace(st.SubTitle)
	if sub != "" && sub != name+" - 精选优质站点与实用技术资源入口" && sub != name+" - 精选收录站点" {
		return sub, false
	}
	desc := strings.Join(strings.Fields(st.Desc), " ")
	if strings.HasPrefix(desc, name) {
		desc = strings.TrimLeft(strings.TrimPrefix(desc, name), " ：:|-—，,")
		desc = strings.TrimPrefix(desc, "是")
	}
	if i := strings.IndexAny(desc, "。！？；\n|"); i >= 0 {
		desc = desc[:i]
	}
	if utf8.RuneCountInString(desc) > 24 {
		if i := strings.IndexAny(desc, "，,"); i >= 0 {
			desc = desc[:i]
		}
	}
	desc = strings.TrimSpace(desc)
	if n := utf8.RuneCountInString(desc); n >= 5 && n <= 24 && !strings.ContainsAny(desc, "<>") && !strings.Contains(desc, "://") && desc != name {
		return name + " · " + desc, true
	}
	if u, err := url.Parse(st.URL); err == nil && u.Hostname() != "" {
		return name + " · " + strings.TrimPrefix(u.Hostname(), "www."), true
	}
	if cat != "" {
		return name + " · " + cat, true
	}
	return name, true
}
func articleTitle(art Article) string { return trimTitle32(art.Title + " - 技术导航站") }
func (s *Store) seoReport(q url.Values) seoReport {
	report := seoReport{Query: strings.TrimSpace(q.Get("q")), Filter: q.Get("filter")}
	var rows []seoRow
	titles, descs := map[string]int{}, map[string]int{}
	norm := func(v string) string { return strings.ToLower(strings.Join(strings.Fields(v), "")) }
	s.mu.RLock()
	report.Bots = append([]crawlerDay(nil), s.data.BotDays...)
	cats := map[int]string{}
	for _, cat := range s.data.Categories {
		cats[cat.ID] = cat.Name
	}
	add := func(row seoRow) {
		_, row.CanUndo = s.data.PreviousSEO[row.Key]
		f := s.data.SEO[row.Key]
		row.Title = first(f.Title, row.Title)
		row.Desc = first(f.Description, row.Desc)
		titles[norm(row.Title)]++
		descs[norm(row.Desc)]++
		rows = append(rows, row)
	}
	for _, st := range s.data.Sites {
		heading, auto := siteHeading(st, cats[st.CategoryID])
		add(seoRow{Heading: heading, Original: st.SubTitle, Auto: auto, HTTP: strings.HasPrefix(strings.ToLower(st.URL), "http://"), Key: fmt.Sprint("site", st.ID), ID: st.ID, Name: st.Name, Path: fmt.Sprintf("/html/ls/%d/%d.html", st.CategoryID, st.ID), Title: siteTitle(st, cats[st.CategoryID]), Desc: st.Desc, Dead: st.HealthClass() == "dead", Excluded: s.data.ExcludedSites[st.ID], Thin: utf8.RuneCountInString(norm(st.Desc)) < 20})
	}
	for _, art := range s.data.Articles {
		if art.Pending || art.Kind == 2 {
			continue
		}
		body := first(art.Content, art.ContentHTML)
		add(seoRow{Key: fmt.Sprint("article", art.ID), ID: art.ID, Article: true, Name: art.Title, Path: fmt.Sprintf("/html/update/%d/%d.html", art.Kind, art.ID), Title: articleTitle(art), Desc: art.Summary, Thin: utf8.RuneCountInString(cleanText(body)) < 100})
	}
	s.mu.RUnlock()
	report.Total = len(rows)
	for _, row := range rows {
		var issues []string
		if row.Auto {
			report.Auto++
		}
		if row.HTTP {
			report.HTTP++
			issues = append(issues, "HTTP 地址待核实")
		}
		t, d := norm(row.Title), norm(row.Desc)
		if t == "" {
			issues = append(issues, "缺标题")
		} else if titles[t] > 1 {
			row.Duplicate = true
			issues = append(issues, "标题重复")
		}
		if d == "" {
			issues = append(issues, "缺描述")
		} else if descs[d] > 1 {
			row.Duplicate = true
			issues = append(issues, "描述重复")
		}
		if utf8.RuneCountInString(row.Title) > 32 {
			issues = append(issues, "标题较长")
		}
		if utf8.RuneCountInString(row.Desc) > 200 {
			issues = append(issues, "描述较长")
		}
		if row.Thin {
			report.Thin++
			issues = append(issues, "内容偏少")
		}
		if row.Dead {
			report.Dead++
			issues = append(issues, "测活失败")
		}
		if row.Excluded {
			report.Excluded++
		}
		if row.Duplicate {
			report.Duplicate++
		}
		if len(issues) > 0 {
			report.Problems++
		}
		row.Problem = strings.Join(issues, " · ")
		switch report.Filter {
		case "auto":
			if !row.Auto {
				continue
			}
		case "http":
			if !row.HTTP {
				continue
			}
		case "issue":
			if row.Problem == "" {
				continue
			}
		case "dead":
			if !row.Dead {
				continue
			}
		case "thin":
			if !row.Thin {
				continue
			}
		case "dup":
			if !row.Duplicate {
				continue
			}
		case "excluded":
			if !row.Excluded {
				continue
			}
		}
		if strings.Contains(norm(row.Name+" "+row.Title+" "+row.Desc+" "+row.Path+" "+row.Heading), norm(report.Query)) {
			report.Rows = append(report.Rows, row)
		}
	}
	if report.Total > 0 {
		report.Score = 100 * (report.Total - report.Problems) / report.Total
	}
	report.Pages = max(1, (len(report.Rows)+39)/40)
	report.Page = min(report.Pages, max(1, num(q.Get("page"))))
	report.Rows = cut(report.Rows[(report.Page-1)*40:], 40)
	if report.Page > 1 {
		q.Set("page", strconv.Itoa(report.Page-1))
		report.Prev = "?" + q.Encode()
	}
	if report.Page < report.Pages {
		q.Set("page", strconv.Itoa(report.Page+1))
		report.Next = "?" + q.Encode()
	}
	return report
}
func (s *Store) excluded(id int) bool {
	s.mu.RLock()
	defer s.mu.RUnlock()
	return s.data.ExcludedSites[id]
}
func (a *App) seoCenter(w http.ResponseWriter, r *http.Request) {
	sess, ok := a.requireAdmin(w, r)
	if !ok {
		return
	}
	s := a.store
	if r.Method == "POST" {
		if !a.verifyAdminCSRF(w, r, sess) {
			return
		}
		id := num(r.PostFormValue("id"))
		act := r.PostFormValue("action")
		if act == "metadata" || act == "undo-meta" {
			key := r.PostFormValue("key")
			if id <= 0 || key != fmt.Sprint("site", id) && key != fmt.Sprint("article", id) {
				http.Error(w, "无效页面", 400)
				return
			}
			s.mu.Lock()
			if s.data.SEO == nil {
				s.data.SEO = map[string]SEOFields{}
			}
			prev, exists := s.data.SEO[key]
			if s.data.PreviousSEO == nil {
				s.data.PreviousSEO = map[string]SEOFields{}
			}
			backup, hasBackup := s.data.PreviousSEO[key]
			item := prev
			if act == "undo-meta" {
				if !hasBackup {
					s.mu.Unlock()
					http.Error(w, "没有可恢复的记录", 400)
					return
				}
				item = backup
				delete(s.data.PreviousSEO, key)
			} else {
				item.Title = strings.TrimSpace(r.PostFormValue("title"))
				item.Description = strings.TrimSpace(r.PostFormValue("desc"))
				if item != prev {
					s.data.PreviousSEO[key] = prev
				}
			}
			s.data.SEO[key] = item
			err := s.saveLocked()
			if err != nil {
				if hasBackup {
					s.data.PreviousSEO[key] = backup
				} else {
					delete(s.data.PreviousSEO, key)
				}
				if exists {
					s.data.SEO[key] = prev
				} else {
					delete(s.data.SEO, key)
				}
			}
			s.mu.Unlock()
			if err != nil {
				http.Error(w, "保存失败", 500)
				return
			}
		} else {
			if _, ok := s.SiteByID(id); !ok || act != "pause" && act != "resume" {
				http.Error(w, "无效站点操作", 400)
				return
			}
			s.mu.Lock()
			if s.data.ExcludedSites == nil {
				s.data.ExcludedSites = map[int]bool{}
			}
			was := s.data.ExcludedSites[id]
			if act == "pause" {
				s.data.ExcludedSites[id] = true
			} else {
				delete(s.data.ExcludedSites, id)
			}
			err := s.saveLocked()
			if err != nil {
				if was {
					s.data.ExcludedSites[id] = true
				} else {
					delete(s.data.ExcludedSites, id)
				}
			}
			s.mu.Unlock()
			if err != nil {
				http.Error(w, "保存失败", 500)
				return
			}
			_, _, _ = a.sitemap.RebuildNow(first(a.store.Settings().SitemapBaseURL, strings.TrimSuffix(canonicalURL(r), r.URL.Path)))
		}
		a.adminRedirect(w, r, "/admin/seo", "SEO 设置已更新", "")
		return
	}
	d := a.baseAdminData(r, sess, "seo", "SEO 管理中心")
	d.Report = s.seoReport(r.URL.Query())
	d.SitemapInfo = a.sitemap.Status()
	a.renderAdmin(w, "admin.html", d)
}

type listing struct {
	Total                 int
	Page, Pages           int
	Prev, Next, Canonical string
}

func listPage[T any](r *http.Request, items []T, size int, keys ...string) ([]T, listing) {
	q := url.Values{}
	for _, key := range keys {
		if v := r.URL.Query().Get(key); v != "" && !(key == "tab" && v == "all") {
			q.Set(key, v)
		}
	}
	page := 1
	if raw := r.URL.Query().Get("page"); raw != "" {
		page = num(raw)
	}
	pages := max(1, (len(items)+size-1)/size)
	if page < 1 || page > pages {
		return nil, listing{}
	}
	link := func(i int) string {
		q.Del("page")
		if i > 1 {
			q.Set("page", strconv.Itoa(i))
		}
		if len(q) == 0 {
			return r.URL.Path
		}
		return r.URL.Path + "?" + q.Encode()
	}
	l := listing{Page: page, Pages: pages, Canonical: strings.TrimSuffix(canonicalURL(r), r.URL.Path) + link(page)}
	if page > 1 {
		l.Prev = link(page - 1)
	}
	if page < pages {
		l.Next = link(page + 1)
	}
	return cut(items[(page-1)*size:], size), l
}
func (a *App) structured(page string, d *PageData) {
	if d.Listing.Page > 1 {
		suffix := fmt.Sprintf(" · 第%d页", d.Listing.Page)
		name := []rune(d.Title)
		d.Title = string(name[:min(len(name), 32-utf8.RuneCountInString(suffix))]) + suffix
	}
	var obj map[string]any
	if json.Unmarshal([]byte(d.JSONLD), &obj) != nil || obj == nil {
		return
	}
	obj["name"] = d.Title
	obj["description"] = d.Description
	obj["url"] = d.Canonical
	u, err := url.Parse(d.Canonical)
	if err != nil {
		return
	}
	base := u.Scheme + "://" + u.Host
	var crumbs []map[string]any
	add := func(name, link string) {
		crumbs = append(crumbs, map[string]any{"@type": "ListItem", "position": len(crumbs) + 1, "name": name, "item": link})
	}
	add("首页", base+"/")
	if page == "site_detail.html" {
		add(d.CurrentCategory.Name, fmt.Sprintf("%s/html/ls/%d.html", base, d.CurrentCategory.ID))
	}
	if page == "article_detail.html" {
		add("资源更新", base+"/html/update.html")
		if d.Article.ID > 0 {
			obj["@type"] = "Article"
			obj["headline"] = d.Article.Title
			if date := contentDay(d.Article.FullTime); date != "" {
				obj["datePublished"] = date
			}
		}
	}
	if page != "index.html" {
		add(d.Title, d.Canonical)
		obj = map[string]any{"@context": "https://schema.org", "@graph": []any{obj, map[string]any{"@type": "BreadcrumbList", "itemListElement": crumbs}}}
	}
	raw, _ := json.Marshal(obj)
	d.JSONLD = template.JS(raw)
}

// Use the same cached XML snapshot for the index and each 1000-URL chunk.
func (a *App) sitemapParts(w http.ResponseWriter, r *http.Request) {
	raw := a.sitemap.ServeXML(r)
	entries := bytes.Split(raw, []byte("<url>"))[1:]
	count := (len(entries) + 999) / 1000
	w.Header().Set("Content-Type", "application/xml; charset=utf-8")
	if r.URL.Path == "/sitemap-index.xml" {
		base := strings.TrimRight(a.store.Settings().SitemapBaseURL, "/")
		if base == "" {
			base = strings.TrimSuffix(canonicalURL(r), r.URL.Path)
		}
		fmt.Fprint(w, `<sitemapindex xmlns="http://www.sitemaps.org/schemas/sitemap/0.9">`)
		for i := 1; i <= count; i++ {
			fmt.Fprintf(w, "<sitemap><loc>%s/sitemap/part/%d.xml</loc></sitemap>", html.EscapeString(base), i)
		}
		fmt.Fprint(w, "</sitemapindex>")
		return
	}
	part := strings.TrimSuffix(r.PathValue("part"), ".xml")
	n := num(part)
	if n < 1 || n > count || r.PathValue("part") != strconv.Itoa(n)+".xml" {
		http.NotFound(w, r)
		return
	}
	fmt.Fprint(w, `<urlset xmlns="http://www.sitemaps.org/schemas/sitemap/0.9">`)
	for _, entry := range cut(entries[(n-1)*1000:], 1000) {
		body, _, _ := bytes.Cut(entry, []byte("</url>"))
		fmt.Fprintf(w, "<url>%s</url>", body)
	}
	fmt.Fprint(w, "</urlset>")
}
