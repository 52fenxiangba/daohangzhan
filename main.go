package main

import (
	"context"
	"crypto/rand"
	"embed"
	"encoding/hex"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"html/template"
	"io/fs"
	"log"
	"math/big"
	"net"
	"net/http"
	"net/url"
	"os"
	"os/signal"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"sync"
	"syscall"
	"time"
)

//go:embed templates/*.html static/css/* static/js/* seed_bidianer.json seed_daohangtx.json seed_qqdhtx.json VERSION
var embeddedFS embed.FS

// buildVersion 允许在编译时通过 -ldflags "-X main.buildVersion=vX.Y.Z" 注入版本号。
var buildVersion = ""

func currentVersion() string {
	v := strings.TrimSpace(buildVersion)
	if v == "" {
		if raw, err := embeddedFS.ReadFile("VERSION"); err == nil {
			v = strings.TrimSpace(string(raw))
		}
	}
	v = strings.TrimPrefix(v, "\ufeff")
	if v == "" {
		return "v1.0.0"
	}
	if !strings.HasPrefix(v, "v") && !strings.HasPrefix(v, "V") {
		return "v" + v
	}
	return v
}

// CategoryRow 封装首页分类索引的一行数据。
type CategoryRow struct {
	Category Category
	Sites    []Site
	Divider  bool
}

// PageData 为所有前台页面共享的模板渲染上下文。
type PageData struct {
	Listing     listing
	HotWords    []string
	Blocks      []HomeBlock
	BlockTitle  string
	Title       string
	Description string
	Keywords    string
	DateUpdate  string
	Canonical   string
	ActiveNav   string // "home" | "category" | "update" | "tools" | "rank" | "page"
	HeroHeader  bool
	Year        int
	JSONLD      template.JS
	Settings    SiteSettings

	// 首页数据
	GoldSpots     []GoldSpotItem
	HomeBanners   []HomeBanner
	TopSites      []Site
	FeaturedSites []Site
	QuickSites    []Site
	Softwares     []SoftwareItem
	UpdateNews    []Article
	FunArticles   []Article
	HomeTools     []ToolItem
	Tools         []ToolItem
	Top10         []Site
	Heat          HeatStats
	CategoryRows  []CategoryRow
	FriendLinks   []FriendLink

	// 分类/详情页数据
	Categories      []Category
	CatCounts       map[int]int
	TotalSiteCount  int
	CurrentCategory Category
	Sites           []Site
	Query           string
	Site            Site
	SimilarSites    []Site

	// 更新/工具/排行
	Tab                string
	SourceFilter       string
	SoftFilter         string
	Articles           []Article
	DynamicSources     []ArticleSourceNav
	CustomChannels     []ResourceChannel
	ActiveCrawlSources int
	TotalArticles      int
	Article            Article
	Software           SoftwareItem
	DetailKind         string // "article" | "software"
	ActiveTool         string
	RankMode           string
	RankedSites        []Site

	// 单页 & 表单状态
	PageKey    string // "about" | "ad" | "send" | "idea"
	FormName   string
	FormLink   string
	FormRemark string
	FormError  string
	FormOK     string
}

type captchaEntry struct {
	Answer   string
	ExpireAt time.Time
}

// CaptchaManager 管理基于内存和 HttpOnly Cookie 的一次性 SVG 验证码。
type CaptchaManager struct {
	mu      sync.Mutex
	entries map[string]captchaEntry
}

func NewCaptchaManager() *CaptchaManager {
	return &CaptchaManager{
		entries: make(map[string]captchaEntry),
	}
}

func (cm *CaptchaManager) Generate() (token string, svg []byte, err error) {
	const chars = "23456789ABCDEFGHJKLMNPQRSTUVWXYZ"
	codeBuf := make([]byte, 4)
	for i := range codeBuf {
		n, err := rand.Int(rand.Reader, big.NewInt(int64(len(chars))))
		if err != nil {
			return "", nil, err
		}
		codeBuf[i] = chars[n.Int64()]
	}
	code := string(codeBuf)

	tokBytes := make([]byte, 16)
	if _, err := rand.Read(tokBytes); err != nil {
		return "", nil, err
	}
	token = hex.EncodeToString(tokBytes)

	cm.mu.Lock()
	now := time.Now()
	if len(cm.entries) >= 1000 {
		for k, v := range cm.entries {
			if now.After(v.ExpireAt) {
				delete(cm.entries, k)
			}
		}
		if len(cm.entries) >= 1000 {
			cm.entries = make(map[string]captchaEntry)
		}
	}
	cm.entries[token] = captchaEntry{
		Answer:   code,
		ExpireAt: now.Add(10 * time.Minute),
	}
	cm.mu.Unlock()

	svg = renderCaptchaSVG(code)
	return token, svg, nil
}

func (cm *CaptchaManager) Verify(token, input string) bool {
	if token == "" || strings.TrimSpace(input) == "" {
		return false
	}
	cm.mu.Lock()
	entry, ok := cm.entries[token]
	if ok {
		delete(cm.entries, token)
	}
	cm.mu.Unlock()
	if !ok || time.Now().After(entry.ExpireAt) {
		return false
	}
	return strings.EqualFold(entry.Answer, strings.TrimSpace(input))
}

func renderCaptchaSVG(code string) []byte {
	palette := []string{"#087ee1", "#20c4ab", "#ff7352", "#722ed1"}
	var b strings.Builder
	b.WriteString(`<svg xmlns="http://www.w3.org/2000/svg" width="116" height="38" viewBox="0 0 116 38">`)
	b.WriteString(`<rect width="116" height="38" rx="4" fill="#f3fbf9"/>`)
	for i := 0; i < 4; i++ {
		x1 := randRange(0, 35)
		y1 := randRange(4, 34)
		x2 := randRange(75, 116)
		y2 := randRange(4, 34)
		col := palette[i%len(palette)]
		fmt.Fprintf(&b, `<line x1="%d" y1="%d" x2="%d" y2="%d" stroke="%s" stroke-width="1.2" stroke-opacity="0.35"/>`, x1, y1, x2, y2, col)
	}
	for i := 0; i < 14; i++ {
		cx := randRange(6, 110)
		cy := randRange(5, 33)
		fmt.Fprintf(&b, `<circle cx="%d" cy="%d" r="1.2" fill="#20c4ab" fill-opacity="0.35"/>`, cx, cy)
	}
	for i, ch := range code {
		x := 16 + i*23 + randRange(-2, 2)
		y := 26 + randRange(-3, 3)
		rot := randRange(-14, 14)
		col := palette[i%len(palette)]
		fmt.Fprintf(&b, `<text x="%d" y="%d" font-family="Consolas,Arial,sans-serif" font-size="22" font-weight="700" fill="%s" transform="rotate(%d %d %d)">%c</text>`, x, y, col, rot, x, y, ch)
	}
	b.WriteString(`</svg>`)
	return []byte(b.String())
}

func randRange(min, max int) int {
	if max <= min {
		return min
	}
	n, err := rand.Int(rand.Reader, big.NewInt(int64(max-min+1)))
	if err != nil {
		return min
	}
	return min + int(n.Int64())
}

type App struct {
	home           homeCache
	boards         boardCache
	store          *Store
	captcha        *CaptchaManager
	adminAuth      *AdminAuth
	favicon        *FaviconService
	crawler        *CrawlerService
	media          *MediaStorageService
	sitemap        *SitemapService
	monitor        *SiteMonitorService
	templates      map[string]*template.Template
	adminTemplates map[string]*template.Template
}

func newApp(store *Store) (*App, error) {
	funcMap := template.FuncMap{
		"add": func(a, b int) int { return a + b },
		"mod": func(a, b int) int {
			if b == 0 {
				return 0
			}
			return a % b
		},
		"stars": func(n int) []int {
			if n < 1 {
				n = 5
			}
			res := make([]int, n)
			for i := range res {
				res[i] = i + 1
			}
			return res
		},
		"siteDetailURL": func(s Site) string {
			return fmt.Sprintf("/html/ls/%d/%d.html", s.CategoryID, s.ID)
		},
		"siteGoURL": func(s Site) string {
			return fmt.Sprintf("/go/%d", s.ID)
		},
		"siteIconURL": func(s Site) string {
			if isSafeHTTPURL(s.IconURL) {
				return s.IconURL
			}
			return fmt.Sprintf("/favicon/%d", s.ID)
		},
		"siteFallbackIcon": func(s Site) string {
			lbl := firstShortLabel(s.IconText, firstShortLabel(s.Name, "站"))
			return textIconPath(lbl, s.IconBg)
		},
		"textIconURL": func(text, bg string) string {
			return textIconPath(text, bg)
		},
		"hasSlot": func(s Site, slot string) bool {
			return SiteHasSlot(s, slot)
		},
		"hostOf": hostFromURL,
		"nl2br": func(s string) template.HTML {
			escaped := template.HTMLEscapeString(s)
			return template.HTML(strings.ReplaceAll(escaped, "\n", "<br>"))
		},
		"safeHTML": func(s string) template.HTML {
			return template.HTML(s)
		},
		"trendSVG": buildTrendSVG,
		"toolIcon": renderToolSVG,
		"softIcon": renderSoftSVG,
	}

	pages := []string{
		"index.html",
		"category.html",
		"site_detail.html",
		"update.html",
		"article_detail.html",
		"tools.html",
		"rank.html",
		"page.html",
	}
	tmpls := make(map[string]*template.Template, len(pages))
	for _, p := range pages {
		t, err := template.New("layout.html").Funcs(funcMap).ParseFS(embeddedFS, "templates/layout.html", "templates/"+p)
		if err != nil {
			return nil, fmt.Errorf("解析模板 %s 失败: %w", p, err)
		}
		tmpls[p] = t
	}

	adminTmpls, err := parseAdminTemplates()
	if err != nil {
		return nil, fmt.Errorf("解析后台模板失败: %w", err)
	}

	mediaDir := filepath.Join("data", "media")
	sitemapPath := filepath.Join("data", "sitemap.xml")
	if store.filePath != "" {
		mediaDir = filepath.Join(filepath.Dir(store.filePath), "media")
		sitemapPath = filepath.Join(filepath.Dir(store.filePath), "sitemap.xml")
	}
	if e := store.proxies.load(store.filePath); e != nil {
		return nil, e
	}
	fav := NewFaviconService(false)
	fav.store = store
	return &App{
		store:          store,
		captcha:        NewCaptchaManager(),
		adminAuth:      NewAdminAuth(),
		favicon:        fav,
		crawler:        NewCrawlerService(store, false),
		media:          NewMediaStorageService(mediaDir, store, false),
		sitemap:        NewSitemapService(store, sitemapPath),
		monitor:        NewSiteMonitorService(store, false),
		templates:      tmpls,
		adminTemplates: adminTmpls,
	}, nil
}

func (a *App) routes() http.Handler {
	mux := http.NewServeMux()
	staticSub, _ := fs.Sub(embeddedFS, "static")
	mux.Handle("GET /static/", http.StripPrefix("/static/", http.FileServer(http.FS(staticSub))))

	mux.HandleFunc("GET /{$}", a.cachedIndex)
	mux.HandleFunc("GET /api/site-suggest", func(w http.ResponseWriter, r *http.Request) {
		q := strings.TrimSpace(r.URL.Query().Get("q"))
		names := []string{}
		if q != "" && len(q) <= 144 {
			sites, _ := a.store.sitePage(0, q, "", 1, 8)
			for _, st := range sites {
				names = append(names, st.Name)
			}
		}
		w.Header().Set("Cache-Control", "private, max-age=30")
		writeJSON(w, 200, map[string]any{"names": names})
	})
	mux.HandleFunc("GET /html/ls/", a.handleLS)
	mux.HandleFunc("GET /go/{id}", a.handleGo)
	mux.HandleFunc("GET /article-go/{id}", a.handleArticleGo)
	mux.HandleFunc("GET /html/update.html", a.handleUpdateList)
	mux.HandleFunc("GET /html/update/", a.handleUpdateDetail)
	mux.HandleFunc("GET /html/tools.html", a.handleTools)
	mux.HandleFunc("GET /api/ranking", a.rankFragment)
	mux.HandleFunc("GET /html/rank.html", a.handleRank)
	mux.HandleFunc("GET /about.html", a.handleAbout)
	mux.HandleFunc("GET /ad.html", a.handleAd)
	mux.HandleFunc("GET /send.html", a.handleSendGet)
	mux.HandleFunc("POST /send.html", a.handleSendPost)
	mux.HandleFunc("GET /idea.html", a.handleIdeaGet)
	mux.HandleFunc("POST /idea.html", a.handleIdeaPost)
	mux.HandleFunc("GET /captcha", a.handleCaptcha)
	mux.HandleFunc("GET /sitemap-index.xml", a.sitemapParts)
	mux.HandleFunc("GET /sitemap/part/{part}", a.sitemapParts)
	mux.HandleFunc("GET /sitemap.xml", a.handleSitemap)
	mux.HandleFunc("GET /robots.txt", a.handleRobots)
	mux.HandleFunc("GET /api/sites", a.handleAPISites)
	mux.HandleFunc("GET /api/client-ip", a.handleAPIClientIP)
	mux.HandleFunc("GET /favicon/{id}", a.handleSiteFavicon)
	mux.HandleFunc("GET /icon-text", a.handleTextIcon)
	mux.HandleFunc("GET /tool-favicon/{id}", a.handleToolFavicon)
	mux.HandleFunc("GET /channel-favicon/{id}", a.handleChannelFavicon)
	mux.HandleFunc("GET /crawler-favicon/{id}", a.handleCrawlerFavicon)
	mux.HandleFunc("GET /favicon-cache/{file}", a.handleFaviconCache)
	mux.HandleFunc("GET /media/{file}", a.handleMediaCache)

	a.registerAdminRoutes(mux)
	a.growthRoutes(mux)

	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		adminBase := a.store.AdminPath()
		if adminBase != "/admin" {
			p := r.URL.Path
			if p == "/admin" || strings.HasPrefix(p, "/admin/") {
				http.NotFound(w, r)
				return
			}
			if p == adminBase || strings.HasPrefix(p, adminBase+"/") {
				r2 := r.Clone(r.Context())
				u2 := *r.URL
				u2.Path = "/admin" + strings.TrimPrefix(p, adminBase)
				if u2.RawPath != "" && strings.HasPrefix(u2.RawPath, adminBase) {
					u2.RawPath = "/admin" + strings.TrimPrefix(u2.RawPath, adminBase)
				}
				r2.URL = &u2
				a.dispatch(mux, w, r2)
				return
			}
		}
		a.dispatch(mux, w, r)
	})
}

func (a *App) render(w http.ResponseWriter, page string, data PageData) {
	t, ok := a.templates[page]
	if !ok {
		http.Error(w, "模板不存在", http.StatusInternalServerError)
		return
	}
	var key string
	switch page {
	case "index.html":
		key = "home"
		data.HotWords = a.store.hotWords()
	case "article_detail.html":
		if data.Article.ID > 0 {
			key = fmt.Sprint("article", data.Article.ID)
		}
	case "site_detail.html":
		key = fmt.Sprint("site", data.Site.ID)
	}
	if key != "" {
		seo := a.store.seo(key)
		data.Title = first(seo.Title, data.Title)
		data.Description = first(seo.Description, data.Description)
		data.Keywords = first(seo.Keywords, data.Keywords)
	}
	if page == "index.html" {
		data = prepareHome(data)
	}
	a.structured(page, &data)
	if data.Year == 0 {
		data.Year = time.Now().Year()
	}
	if data.DateUpdate == "" {
		data.DateUpdate = time.Now().Format("2006-01-02")
	}
	if data.Settings.SiteTitle == "" {
		data.Settings = a.store.Settings()
	}
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	if err := t.ExecuteTemplate(w, "layout.html", data); err != nil {
		log.Printf("渲染 %s 失败: %v", page, err)
	}
}

func canonicalURL(r *http.Request) string {
	scheme := "http"
	if r.TLS != nil || strings.EqualFold(r.Header.Get("X-Forwarded-Proto"), "https") {
		scheme = "https"
	}
	host := r.Host
	if host == "" {
		host = defaultSiteHost
	}
	return scheme + "://" + host + r.URL.Path
}

func (a *App) buildJSONLD(schemaType, title, desc, urlStr string) template.JS {
	if schemaType == "" {
		schemaType = "WebPage"
	}
	obj := map[string]any{
		"@context":    "https://schema.org",
		"@type":       schemaType,
		"name":        title,
		"description": desc,
		"url":         urlStr,
	}
	if schemaType == "WebApplication" {
		obj["applicationCategory"] = "UtilitiesApplication"
		obj["operatingSystem"] = "All"
	}
	raw, _ := json.Marshal(obj)
	return template.JS(raw)
}

func trimTitle32(s string) string {
	runes := []rune(strings.TrimSpace(s))
	if len(runes) <= 32 {
		return string(runes)
	}
	return string(runes[:31]) + "…"
}

func (a *App) handleIndex(w http.ResponseWriter, r *http.Request) {
	cats := a.store.publicCategories()
	rows := make([]CategoryRow, 0, len(cats))
	for idx, c := range cats {
		rows = append(rows, CategoryRow{
			Category: c,
			Sites:    a.store.CategoryPreviewSites(c.ID, 5),
			Divider:  idx > 0 && idx%5 == 0,
		})
	}
	settings := a.store.Settings()
	allTools := a.store.Tools()
	homeTools := allTools
	if len(homeTools) > 8 {
		homeTools = homeTools[:8]
	}
	updateNews := a.store.Articles(3)
	if len(updateNews) > 10 {
		updateNews = updateNews[:10]
	}
	funArticles := a.store.Articles(1)
	if len(funArticles) > 6 {
		funArticles = funArticles[:6]
	}
	topSites := a.store.SitesByHomeSlot("top")
	goldSites := a.store.SitesByHomeSlot("gold")
	goldSpots := make([]GoldSpotItem, 0, len(goldSites)+len(settings.GoldSpots))
	for _, s := range goldSites {
		ico := fmt.Sprintf("/favicon/%d", s.ID)
		if isSafeHTTPURL(s.IconURL) {
			ico = s.IconURL
		}
		goldSpots = append(goldSpots, GoldSpotItem{
			Name:     s.Name,
			Desc:     s.Desc,
			URL:      fmt.Sprintf("/html/ls/%d/%d.html", s.CategoryID, s.ID),
			IconURL:  ico,
			IconText: firstShortLabel(s.IconText, firstShortLabel(s.Name, "站")),
			IconBg:   s.IconBg,
			SiteID:   s.ID,
		})
	}
	for _, sp := range settings.GoldSpots {
		if sp.SiteID > 0 {
			continue
		}
		if sp.IconText == "" {
			sp.IconText = firstShortLabel(sp.Name, "推")
		}
		if sp.IconBg == "" {
			sp.IconBg = "#20c4ab"
		}
		goldSpots = append(goldSpots, sp)
	}
	homeBanners := settings.HomeBanners
	quickSites := a.store.SitesByHomeSlot("quick")

	can := canonicalURL(r)
	a.render(w, "index.html", PageData{Blocks: homeBlocks(settings),
		Title:         trimTitle32(settings.SiteTitle),
		Description:   settings.Description,
		Keywords:      settings.Keywords,
		Canonical:     can,
		ActiveNav:     "home",
		HeroHeader:    true,
		JSONLD:        a.buildJSONLD("WebSite", settings.SiteTitle, settings.Description, can),
		Settings:      settings,
		GoldSpots:     goldSpots,
		HomeBanners:   homeBanners,
		TopSites:      topSites,
		FeaturedSites: a.store.SitesByHomeSlot("featured"),
		QuickSites:    quickSites,
		Softwares:     a.store.Softwares(),
		UpdateNews:    updateNews,
		FunArticles:   funArticles,
		HomeTools:     homeTools,
		Tools:         allTools,
		CategoryRows:  rows,
		FriendLinks:   a.store.FriendLinks(),
	})
}

func (a *App) handleLS(w http.ResponseWriter, r *http.Request) {
	rest := strings.TrimPrefix(r.URL.Path, "/html/ls/")
	if !strings.HasSuffix(rest, ".html") {
		http.NotFound(w, r)
		return
	}
	trimmed := strings.TrimSuffix(rest, ".html")
	parts := strings.Split(trimmed, "/")

	switch len(parts) {
	case 1:
		catID, err := strconv.Atoi(parts[0])
		if err != nil || catID < 0 {
			http.NotFound(w, r)
			return
		}
		cur := Category{ID: 0, Name: "全部"}
		if catID > 0 {
			c, ok := a.store.CategoryByID(catID)
			if !ok || !a.store.visible(catID) {
				http.NotFound(w, r)
				return
			}
			cur = c
		}
		q := strings.TrimSpace(r.URL.Query().Get("q"))
		title := fmt.Sprintf("%s分类导航 - 技术导航站", cur.Name)
		desc := fmt.Sprintf("技术导航站%s分类精选站点目录，汇集高质量常用网址与实用资源。", cur.Name)
		matches := a.store.SitesByCategory(catID, q)
		sites, pager := listPage(r, matches, 60, "q")
		pager.Total = len(matches)
		var tools []ToolItem
		var articles []Article
		if q != "" && pager.Page == 1 && catID == 0 {
			term := strings.ToLower(q)
			for _, t := range a.store.Tools() {
				if isSafeHTTPURL(t.URL) && strings.Contains(strings.ToLower(t.Name+" "+t.ShortName+" "+t.Desc), term) {
					tools = append(tools, t)
				}
				if len(tools) >= 6 {
					break
				}
			}
			for _, art := range a.store.Articles(0) {
				if art.Kind != 2 && strings.Contains(strings.ToLower(art.Title), term) {
					articles = append(articles, art)
				}
				if len(articles) >= 6 {
					break
				}
			}
		}
		if q != "" && pager.Page == 1 && r.Method == "GET" {
			kind := "search"
			if len(matches)+len(tools)+len(articles) == 0 {
				kind = "miss"
			}
			a.store.track(kind, q, 0)
		}
		if pager.Page == 0 {
			http.NotFound(w, r)
			return
		}
		if q != "" {
			w.Header().Set("X-Robots-Tag", "noindex, follow")
		}
		can := pager.Canonical
		catCounts := a.store.CategorySiteCounts()
		totalCount := 0
		for _, n := range catCounts {
			totalCount += n
		}
		a.render(w, "category.html", PageData{
			Tools: tools, Articles: articles,
			Title: first(cur.SEOTitle, trimTitle32(title)), Description: first(cur.SEODescription, desc), Keywords: first(cur.SEOKeywords, cur.Name+",网址分类,技术导航站"),
			Canonical:       can,
			ActiveNav:       "category",
			JSONLD:          a.buildJSONLD("WebPage", title, desc, can),
			Categories:      a.store.publicCategories(),
			CatCounts:       catCounts,
			TotalSiteCount:  totalCount,
			CurrentCategory: cur,
			Sites:           sites,
			Listing:         pager,
			Query:           q,
		})
	case 2:
		catID, err1 := strconv.Atoi(parts[0])
		siteID, err2 := strconv.Atoi(parts[1])
		if err1 != nil || err2 != nil {
			http.NotFound(w, r)
			return
		}
		site, ok := a.store.SiteByID(siteID)
		if !ok {
			http.NotFound(w, r)
			return
		}
		if catID != site.CategoryID {
			http.Redirect(w, r, fmt.Sprintf("/html/ls/%d/%d.html", site.CategoryID, site.ID), http.StatusMovedPermanently)
			return
		}
		w.Header().Set("Cache-Control", "no-store")
		site = a.recordVisit(r, site)
		if site.TrendDate != time.Now().Format(time.DateOnly) {
			rollSiteTrend(&site, time.Now())
		}
		cat, _ := a.store.CategoryByID(site.CategoryID)
		var similar []Site
		for _, item := range a.store.SitesByCategory(site.CategoryID, "") {
			if item.ID != site.ID {
				similar = append(similar, item)
				if len(similar) >= 6 {
					break
				}
			}
		}
		if a.store.excluded(site.ID) {
			w.Header().Set("X-Robots-Tag", "noindex, follow")
		}
		title := siteTitle(site, cat.Name)
		site.SubTitle, _ = siteHeading(site, cat.Name)
		can := canonicalURL(r)
		a.render(w, "site_detail.html", PageData{
			Title:           title,
			Description:     site.Desc,
			Keywords:        site.Name + "," + cat.Name + ",技术导航站",
			Canonical:       can,
			ActiveNav:       "category",
			JSONLD:          a.buildJSONLD("WebPage", title, site.Desc, can),
			CurrentCategory: cat,
			Site:            site,
			SimilarSites:    similar,
		})
	default:
		http.NotFound(w, r)
	}
}

func (a *App) handleGo(w http.ResponseWriter, r *http.Request) {
	id, err := strconv.Atoi(r.PathValue("id"))
	if err != nil || id <= 0 {
		http.NotFound(w, r)
		return
	}
	site, ok := a.store.SiteByID(id)
	if !ok {
		http.NotFound(w, r)
		return
	}
	if !isSafeHTTPURL(site.URL) {
		http.Error(w, "目标链接不安全", http.StatusBadRequest)
		return
	}
	w.Header().Set("Cache-Control", "no-store")
	a.recordVisit(r, site)
	http.Redirect(w, r, site.URL, http.StatusFound)
}

func (a *App) handleUpdateList(w http.ResponseWriter, r *http.Request) {
	tab := r.URL.Query().Get("tab")
	if tab != "1" && tab != "2" && tab != "3" {
		tab = "all"
	}
	src := strings.TrimSpace(r.URL.Query().Get("src"))
	softCh := strings.TrimSpace(r.URL.Query().Get("ch"))
	var articles []Article
	switch tab {
	case "3":
		// 「技术导航」栏目仅显示后台手动发布的站内文章，不混入第三方自动采集站点
		articles = a.store.LocalArticles()
	case "1":
		articles = a.store.Articles(1)
	case "2":
		articles = nil
	default:
		tab = "all"
		articles = a.store.Articles(0)
	}
	if src != "" && tab != "2" && tab != "3" {
		var filtered []Article
		for _, art := range articles {
			if art.SourceName == src || art.Badge == src {
				filtered = append(filtered, art)
			}
		}
		articles = filtered
	}
	softwares := a.store.Softwares()
	if tab == "2" && softCh != "" {
		var sf []SoftwareItem
		for _, sw := range softwares {
			switch softCh {
			case "local":
				if !sw.IsThirdParty {
					sf = append(sf, sw)
				}
			case "third":
				if sw.IsThirdParty {
					sf = append(sf, sw)
				}
			default:
				if sw.Channel == softCh || sw.SourceName == softCh {
					sf = append(sf, sw)
				}
			}
		}
		softwares = sf
	}

	var softChannels []ResourceChannel
	for _, ch := range a.store.ResourceChannels() {
		if ch.Scope == "software" {
			softChannels = append(softChannels, ch)
		}
	}

	title := "文章资源与软件更新 - 技术导航站"
	desc := "汇总最新技术教程、实用软件更新与活动资讯动态。"
	var pager listing
	if tab == "2" {
		softwares, pager = listPage(r, softwares, 50, "tab", "ch")
		title = "实用软件更新 - 技术导航站"
	} else {
		articles, pager = listPage(r, articles, 50, "tab", "src")
	}
	if pager.Page == 0 {
		http.NotFound(w, r)
		return
	}
	if tab == "3" {
		title = "技术导航文章 - 技术导航站"
	} else if tab == "1" {
		title = "新鲜趣事 - 技术导航站"
	}
	if tab == "2" && softCh != "" {
		title = trimTitle32(softCh + " - " + title)
	} else if tab != "2" && src != "" {
		title = trimTitle32(src + " - " + title)
	}
	can := pager.Canonical
	stats := a.store.DashboardStats()
	a.render(w, "update.html", PageData{
		Title:              title,
		Description:        desc,
		Keywords:           "文章资源,软件更新,技术教程,活动线报",
		Canonical:          can,
		ActiveNav:          "update",
		JSONLD:             a.buildJSONLD("WebPage", title, desc, can),
		Listing:            pager,
		Tab:                tab,
		SourceFilter:       src,
		SoftFilter:         softCh,
		Articles:           articles,
		DynamicSources:     a.store.DynamicArticleSources(),
		CustomChannels:     softChannels,
		ActiveCrawlSources: stats.ActiveCrawlSources,
		TotalArticles:      stats.ArticleCount,
		Softwares:          softwares,
	})
}

func (a *App) handleUpdateDetail(w http.ResponseWriter, r *http.Request) {
	rest := strings.TrimPrefix(r.URL.Path, "/html/update/")
	if !strings.HasSuffix(rest, ".html") {
		http.NotFound(w, r)
		return
	}
	parts := strings.Split(strings.TrimSuffix(rest, ".html"), "/")
	if len(parts) != 2 {
		http.NotFound(w, r)
		return
	}
	kind, err1 := strconv.Atoi(parts[0])
	id, err2 := strconv.Atoi(parts[1])
	if err1 != nil || err2 != nil {
		http.NotFound(w, r)
		return
	}

	can := canonicalURL(r)
	if kind == 2 {
		soft, ok := a.store.SoftwareByID(id)
		if !ok {
			http.NotFound(w, r)
			return
		}
		title := trimTitle32(soft.Name + " 下载与更新 - 技术导航站")
		a.render(w, "article_detail.html", PageData{
			Title:       title,
			Description: soft.Desc,
			Keywords:    soft.Name + ",实用软件,技术导航站",
			Canonical:   can,
			ActiveNav:   "update",
			JSONLD:      a.buildJSONLD("SoftwareApplication", title, soft.Desc, can),
			DateUpdate:  contentDay(soft.FullTime),
			DetailKind:  "software",
			Software:    soft,
		})
		return
	}

	art, ok := a.store.ArticleByID(kind, id)
	if !ok || art.Pending {
		http.NotFound(w, r)
		return
	}
	// 点击「浏览」进入站内详情：若为第三方文章且尚无本地镜像正文，按需抓取正文并将图片自动上传至 R2/本地
	if art.ExternalURL != "" && art.ContentHTML == "" && art.Content == "" && isSafeHTTPURL(art.ExternalURL) {
		ctx, cancel := context.WithTimeout(r.Context(), 18*time.Second)
		summary, safeHTML, err := a.crawler.FetchArticleLocalMirror(ctx, art, a.media)
		cancel()
		if err == nil && safeHTML != "" {
			if updated, saved, err2 := a.store.SaveArticleSnapshot(art.ID, summary, safeHTML); err2 == nil && saved {
				art = updated
			} else {
				art.Summary = summary
				art.ContentHTML = safeHTML
			}
		} else {
			art.ContentHTML = `<p>暂未能从第三方站点完整提取图文内容，请点击下方原文地址查看原网页。</p>`
		}
	}
	_, _, _ = a.store.RecordArticleClick(art.ID)
	title := articleTitle(art)
	a.render(w, "article_detail.html", PageData{
		Title:       title,
		Description: art.Summary,
		Keywords:    art.Badge + ",技术导航站",
		Canonical:   can,
		ActiveNav:   "update",
		JSONLD:      a.buildJSONLD("WebPage", title, art.Summary, can),
		DateUpdate:  contentDay(art.FullTime),
		DetailKind:  "article",
		Article:     art,
	})
}

func (a *App) handleArticleGo(w http.ResponseWriter, r *http.Request) {
	id, err := strconv.Atoi(r.PathValue("id"))
	if err != nil || id <= 0 {
		http.NotFound(w, r)
		return
	}
	art, ok := a.store.ArticleByID(0, id)
	if !ok || art.Pending {
		http.NotFound(w, r)
		return
	}
	if updated, ok2, err := a.store.RecordArticleClick(id); err == nil && ok2 {
		art = updated
	}
	if isSafeHTTPURL(art.ExternalURL) {
		http.Redirect(w, r, art.ExternalURL, http.StatusFound)
		return
	}
	http.Redirect(w, r, fmt.Sprintf("/html/update/%d/%d.html", art.Kind, art.ID), http.StatusFound)
}

func (a *App) handleMediaCache(w http.ResponseWriter, r *http.Request) {
	file := strings.TrimSpace(r.PathValue("file"))
	if !reSafeMediaFile.MatchString(file) {
		http.NotFound(w, r)
		return
	}
	target := filepath.Join(a.media.mediaDir, file)
	if _, err := os.Stat(target); err != nil {
		http.NotFound(w, r)
		return
	}
	w.Header().Set("Cache-Control", "public, max-age=2592000")
	w.Header().Set("X-Content-Type-Options", "nosniff")
	http.ServeFile(w, r, target)
}

func (a *App) handleTools(w http.ResponseWriter, r *http.Request) {
	tools := a.store.Tools()
	title := "在线工具 - 技术导航站"
	desc := "精选 27 款实用在线工具，包含活动助手、网址压缩、在线PS、影视解析、权重查询、临时邮箱、二维码生成、IP查询、翻译与MD5加解密等。"
	can := canonicalURL(r)
	a.render(w, "tools.html", PageData{
		Title:       title,
		Description: desc,
		Keywords:    "在线工具,活动助手,网址压缩,在线PS,权重查询,临时邮箱,二维码生成,IP地址查询,MD5加密解密",
		Canonical:   can,
		ActiveNav:   "tools",
		JSONLD:      a.buildJSONLD("WebApplication", title, desc, can),
		Tools:       tools,
	})
}

func (a *App) handleRank(w http.ResponseWriter, r *http.Request) {
	mode := r.URL.Query().Get("type")
	if !validRankMode(mode) {
		mode = "today"
	}
	w.Header().Set("Cache-Control", "no-store")
	title := "网站实时点击擂台榜 - 技术导航站"
	desc := "查看今日、昨日、近七天、本月、累计访问和近七天增长榜。"
	can := canonicalURL(r)
	if mode != "today" {
		can += "?type=" + mode
	}
	a.render(w, "rank.html", PageData{
		Title:       title,
		Description: desc,
		Keywords:    "网站排行榜,热门导航,技术导航站",
		Canonical:   can,
		ActiveNav:   "rank",
		HeroHeader:  true,
		JSONLD:      a.buildJSONLD("WebPage", title, desc, can),
		RankMode:    mode,
		RankedSites: a.store.TopSites(mode, 50),
	})
}

func (a *App) handleAbout(w http.ResponseWriter, r *http.Request) {
	title := "关于我们 - 技术导航站"
	desc := "了解技术导航站的平台定位、收录理念与服务愿景。"
	can := canonicalURL(r)
	a.render(w, "page.html", PageData{
		Title:       title,
		Description: desc,
		Keywords:    "关于我们,技术导航站",
		Canonical:   can,
		ActiveNav:   "page",
		HeroHeader:  true,
		JSONLD:      a.buildJSONLD("WebPage", title, desc, can),
		PageKey:     "about",
	})
}

func (a *App) handleAd(w http.ResponseWriter, r *http.Request) {
	title := "广告合作 - 技术导航站"
	desc := "技术导航站首页文字推荐位、横幅广告位投放说明与联系方式。"
	can := canonicalURL(r)
	a.render(w, "page.html", PageData{
		Title:       title,
		Description: desc,
		Keywords:    "广告合作,商务合作,技术导航站",
		Canonical:   can,
		ActiveNav:   "page",
		HeroHeader:  true,
		JSONLD:      a.buildJSONLD("WebPage", title, desc, can),
		PageKey:     "ad",
	})
}

func (a *App) handleSendGet(w http.ResponseWriter, r *http.Request) {
	a.renderSendPage(w, r, PageData{})
}

func (a *App) handleSendPost(w http.ResponseWriter, r *http.Request) {
	r.Body = http.MaxBytesReader(w, r.Body, 64*1024)
	if err := r.ParseForm(); err != nil {
		a.renderSendPage(w, r, PageData{FormError: "提交内容过大或格式异常，请重试。"})
		return
	}
	name := strings.TrimSpace(r.FormValue("name"))
	link := strings.TrimSpace(r.FormValue("link"))
	remark := strings.TrimSpace(r.FormValue("remake"))
	capInput := strings.TrimSpace(r.FormValue("captcha"))

	data := PageData{
		FormName:   name,
		FormLink:   link,
		FormRemark: remark,
	}

	if name == "" || len([]rune(name)) > 60 {
		data.FormError = "请填写 1~60 字以内的网站标题名称。"
		a.renderSendPage(w, r, data)
		return
	}
	if !isSafeHTTPURL(link) || validateSafeSubmitURL(link) != nil {
		data.FormError = "仅支持输入合法的 http:// 或 https:// 网站链接，禁止提交代码或脚本内容。"
		a.renderSendPage(w, r, data)
		return
	}
	if err := validatePlainTextOrURL(name); err != nil {
		data.FormError = err.Error()
		a.renderSendPage(w, r, data)
		return
	}
	if err := validatePlainTextOrURL(remark); err != nil {
		data.FormError = err.Error()
		a.renderSendPage(w, r, data)
		return
	}
	if len([]rune(remark)) > 500 {
		data.FormError = "给站长的留言请控制在 500 字以内。"
		a.renderSendPage(w, r, data)
		return
	}
	tok := readCaptchaCookie(r)
	if !a.captcha.Verify(tok, capInput) {
		data.FormError = "验证码错误或已过期，请点击验证码图片刷新后重新输入。"
		a.renderSendPage(w, r, data)
		return
	}

	sub, err := a.store.AddSubmission(name, link, remark)
	if err != nil {
		data.FormError = "保存申请失败，请稍后重试。"
		a.renderSendPage(w, r, data)
		return
	}
	go a.checkBacklink(sub)
	a.renderSendPage(w, r, PageData{
		FormOK: fmt.Sprintf("收录申请已提交成功（编号 #%d），站长可在后台一键审核收录！", sub.ID),
	})
}

func (a *App) renderSendPage(w http.ResponseWriter, r *http.Request, data PageData) {
	title := "申请收录 - 技术导航站"
	desc := "免费提交优质网站加入技术导航站收录审核。"
	can := canonicalURL(r)
	data.Title = title
	data.Description = desc
	data.Keywords = "申请收录,网站提交,技术导航站"
	data.Canonical = can
	data.ActiveNav = "page"
	data.HeroHeader = true
	data.JSONLD = a.buildJSONLD("WebPage", title, desc, can)
	data.PageKey = "send"
	a.render(w, "page.html", data)
}

func (a *App) handleIdeaGet(w http.ResponseWriter, r *http.Request) {
	var data PageData
	if id := num(r.URL.Query().Get("site")); id > 0 {
		if st, ok := a.store.SiteByID(id); ok {
			data.FormRemark = fmt.Sprintf("站点纠错 #%d %s\n问题说明：", id, truncateRunes(st.Name, 60))
			w.Header().Set("X-Robots-Tag", "noindex, follow")
		}
	}
	a.renderIdeaPage(w, r, data)
}

func (a *App) handleIdeaPost(w http.ResponseWriter, r *http.Request) {
	r.Body = http.MaxBytesReader(w, r.Body, 64*1024)
	if err := r.ParseForm(); err != nil {
		a.renderIdeaPage(w, r, PageData{FormError: "提交内容过大或格式异常。"})
		return
	}
	contact := strings.TrimSpace(r.FormValue("contact"))
	content := strings.TrimSpace(r.FormValue("content"))
	capInput := strings.TrimSpace(r.FormValue("captcha"))

	data := PageData{
		FormName:   contact,
		FormRemark: content,
	}
	if len([]rune(contact)) > 80 {
		data.FormError = "联系方式请控制在 80 字以内。"
		a.renderIdeaPage(w, r, data)
		return
	}
	if err := validatePlainTextOrURL(contact); err != nil {
		data.FormError = err.Error()
		a.renderIdeaPage(w, r, data)
		return
	}
	if content == "" || len([]rune(content)) > 500 {
		data.FormError = "请填写 1~500 字以内的意见或建议。"
		a.renderIdeaPage(w, r, data)
		return
	}
	if err := validatePlainTextOrURL(content); err != nil {
		data.FormError = err.Error()
		a.renderIdeaPage(w, r, data)
		return
	}
	tok := readCaptchaCookie(r)
	if !a.captcha.Verify(tok, capInput) {
		data.FormError = "验证码错误或已过期，请点击图片刷新后重填。"
		a.renderIdeaPage(w, r, data)
		return
	}
	fb, err := a.store.AddFeedback(contact, content)
	if err != nil {
		data.FormError = "反馈保存失败，请稍后重试。"
		a.renderIdeaPage(w, r, data)
		return
	}
	a.renderIdeaPage(w, r, PageData{
		FormOK: fmt.Sprintf("感谢您的建议！反馈已收到（编号 #%d）。", fb.ID),
	})
}

func (a *App) renderIdeaPage(w http.ResponseWriter, r *http.Request, data PageData) {
	title := "意见反馈 - 技术导航站"
	desc := "向技术导航站提交产品建议、死链反馈与改进意见。"
	can := canonicalURL(r)
	data.Title = title
	data.Description = desc
	data.Keywords = "意见反馈,技术导航站"
	data.Canonical = can
	data.ActiveNav = "page"
	data.HeroHeader = true
	data.JSONLD = a.buildJSONLD("WebPage", title, desc, can)
	data.PageKey = "idea"
	a.render(w, "page.html", data)
}

func (a *App) handleCaptcha(w http.ResponseWriter, r *http.Request) {
	token, svg, err := a.captcha.Generate()
	if err != nil {
		http.Error(w, "生成验证码失败", http.StatusInternalServerError)
		return
	}
	http.SetCookie(w, &http.Cookie{
		Name:     "dhz_captcha",
		Value:    token,
		Path:     "/",
		HttpOnly: true,
		SameSite: http.SameSiteLaxMode,
		MaxAge:   600,
	})
	w.Header().Set("Content-Type", "image/svg+xml; charset=utf-8")
	w.Header().Set("Cache-Control", "no-store, no-cache, must-revalidate")
	_, _ = w.Write(svg)
}

func readCaptchaCookie(r *http.Request) string {
	c, err := r.Cookie("dhz_captcha")
	if err != nil {
		return ""
	}
	return c.Value
}

func (a *App) handleSitemap(w http.ResponseWriter, r *http.Request) {
	raw := a.sitemap.ServeXML(r)
	w.Header().Set("Content-Type", "application/xml; charset=utf-8")
	_, _ = w.Write(raw)
}

func (a *App) handleRobots(w http.ResponseWriter, r *http.Request) {
	scheme := "http"
	if r.TLS != nil || strings.EqualFold(r.Header.Get("X-Forwarded-Proto"), "https") {
		scheme = "https"
	}
	host := r.Host
	if host == "" {
		host = defaultSiteHost
	}
	body := fmt.Sprintf("User-agent: *\nDisallow: /admin\nDisallow: /api/\nDisallow: /favicon/\nDisallow: /tool-favicon/\nDisallow: /channel-favicon/\nDisallow: /crawler-favicon/\nDisallow: /favicon-cache/\nDisallow: /go/\nDisallow: /captcha\nSitemap: %s://%s/sitemap.xml\n", scheme, host)
	body += fmt.Sprintf("Sitemap: %s://%s/sitemap-index.xml\n", scheme, host)
	for _, cat := range a.store.publicCategories() {
		body += fmt.Sprintf("Sitemap: %s://%s/sitemap/category/%d.xml\n", scheme, host, cat.ID)
	}
	w.Header().Set("Content-Type", "text/plain; charset=utf-8")
	_, _ = w.Write([]byte(body))
}

func (a *App) handleAPISites(w http.ResponseWriter, r *http.Request) {
	catID := 0
	if raw := r.URL.Query().Get("cat"); raw != "" {
		if parsed, err := strconv.Atoi(raw); err == nil && parsed >= 0 {
			catID = parsed
		}
	}
	q := r.URL.Query().Get("q")
	list := a.store.SitesByCategory(catID, q)
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	_ = json.NewEncoder(w).Encode(map[string]any{
		"count": len(list),
		"sites": list,
	})
}

func (a *App) handleAPIClientIP(w http.ResponseWriter, r *http.Request) {
	ip := clientIP(r)
	netType := "公网地址"
	parsed := net.ParseIP(ip)
	if parsed != nil {
		if parsed.IsLoopback() {
			netType = "本地回环 (Loopback)"
		} else if parsed.IsPrivate() {
			netType = "局域网私有网段"
		}
	}
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	_ = json.NewEncoder(w).Encode(map[string]string{
		"ip":           ip,
		"network_type": netType,
		"user_agent":   r.UserAgent(),
		"server_time":  time.Now().Format("2006-01-02 15:04:05"),
	})
}

func clientIP(r *http.Request) string {
	if xff := r.Header.Get("X-Forwarded-For"); xff != "" {
		first := strings.TrimSpace(strings.Split(xff, ",")[0])
		if net.ParseIP(first) != nil {
			return first
		}
	}
	host, _, err := net.SplitHostPort(r.RemoteAddr)
	if err == nil {
		return host
	}
	return r.RemoteAddr
}

var (
	reDangerousCodePattern = regexp.MustCompile(`(?is)<\s*/?\s*[a-z!?%]+|\b(?:javascript|vbscript)\s*:|data\s*:\s*(?:text/html|image/svg\+xml)|\bon[a-z]+\s*=|\{\{|\}\}|\$\{|\beval\s*\(|\balert\s*\(|document\.cookie|window\.location`)
	reUnsafeURLChars       = regexp.MustCompile(`[\s<>"'` + "`" + `(){}\\\[\];]`)
)

func validatePlainTextOrURL(raw string) error {
	if raw == "" {
		return nil
	}
	if strings.ContainsAny(raw, "<>") {
		return errors.New("仅支持输入纯文字和 http/https 链接，禁止提交 HTML 标签、脚本或可执行代码内容。")
	}
	for _, r := range raw {
		if r < 0x20 && r != '\r' && r != '\n' && r != '\t' {
			return errors.New("输入内容包含非法控制字符，请仅输入纯文字或合法链接。")
		}
	}
	if reDangerousCodePattern.MatchString(raw) {
		return errors.New("仅支持输入纯文字和 http/https 链接，禁止提交脚本、模板语法或可执行代码内容。")
	}
	return nil
}

func validateSafeSubmitURL(raw string) error {
	s := strings.TrimSpace(raw)
	if len([]rune(s)) > 200 || !isSafeHTTPURL(s) || reUnsafeURLChars.MatchString(s) {
		return errors.New("仅支持输入合法的 http:// 或 https:// 网站链接，禁止包含特殊代码字符。")
	}
	return nil
}

func isSafeHTTPURL(raw string) bool {
	u, err := url.Parse(strings.TrimSpace(raw))
	if err != nil {
		return false
	}
	if u.Scheme != "http" && u.Scheme != "https" {
		return false
	}
	return u.Host != "" && !strings.ContainsAny(u.Host, " \t\r\n")
}

func buildTrendSVG(site Site) template.HTML {
	points := site.Trend
	if len(points) == 0 {
		points = []int{0, 0, 0, 0, 0, 0, site.TodayClicks}
	}
	if len(points) > maxTrendDays {
		points = points[len(points)-maxTrendDays:]
	}
	const w, h = 1100, 220
	const padL, padR, padT, padB = 36, 28, 26, 32
	maxVal := 1
	for _, p := range points {
		if p > maxVal {
			maxVal = p
		}
	}
	maxVal = maxVal + 1
	n := len(points)
	var coords []string
	var areaCoords []string
	var dots strings.Builder
	var labels strings.Builder

	baseDate := time.Now()
	if site.TrendDate != "" {
		if parsed, err := time.ParseInLocation("2006-01-02", site.TrendDate, time.Local); err == nil {
			baseDate = parsed
		}
	}

	areaCoords = append(areaCoords, fmt.Sprintf("%d,%d", padL, h-padB))
	for i, v := range points {
		x := padL
		if n > 1 {
			x = padL + i*(w-padL-padR)/(n-1)
		}
		y := h - padB - (v*(h-padT-padB))/maxVal
		coords = append(coords, fmt.Sprintf("%d,%d", x, y))
		areaCoords = append(areaCoords, fmt.Sprintf("%d,%d", x, y))
		fmt.Fprintf(&dots, `<circle cx="%d" cy="%d" r="4.5" fill="#fff" stroke="#20c4ab" stroke-width="2.5"/>`, x, y)
		fmt.Fprintf(&dots, `<text x="%d" y="%d" text-anchor="middle" font-size="12" fill="#475569">%d</text>`, x, y-10, v)
		dayLabel := baseDate.AddDate(0, 0, -(n - 1 - i)).Format("01-02")
		if i == n-1 {
			dayLabel = "今日"
		}
		fmt.Fprintf(&labels, `<text x="%d" y="%d" text-anchor="middle" font-size="12" fill="#94a3b8">%s</text>`, x, h-9, dayLabel)
	}
	areaCoords = append(areaCoords, fmt.Sprintf("%d,%d", w-padR, h-padB))

	svg := fmt.Sprintf(
		`<svg viewBox="0 0 %d %d" class="trend-svg" role="img" aria-label="%d日人气走势">`+
			`<defs><linearGradient id="trendGrad" x1="0" y1="0" x2="0" y2="1">`+
			`<stop offset="0%%" stop-color="#20c4ab" stop-opacity="0.28"/>`+
			`<stop offset="100%%" stop-color="#20c4ab" stop-opacity="0.02"/>`+
			`</linearGradient></defs>`+
			`<line x1="%d" y1="%d" x2="%d" y2="%d" stroke="#f0f0f0" stroke-width="1"/>`+
			`<line x1="%d" y1="%d" x2="%d" y2="%d" stroke="#f0f0f0" stroke-width="1" stroke-dasharray="4 4"/>`+
			`<polygon points="%s" fill="url(#trendGrad)"/>`+
			`<polyline points="%s" fill="none" stroke="#20c4ab" stroke-width="2.8" stroke-linecap="round" stroke-linejoin="round"/>`+
			`%s%s</svg>`,
		w, h, n,
		padL, h-padB, w-padR, h-padB,
		padL, (padT+h-padB)/2, w-padR, (padT+h-padB)/2,
		strings.Join(areaCoords, " "),
		strings.Join(coords, " "),
		dots.String(),
		labels.String(),
	)
	return template.HTML(svg)
}

func renderToolSVG(iconType string) template.HTML {
	icons := map[string]string{
		"phone":  `<svg viewBox="0 0 24 24" fill="none" stroke="#fff" stroke-width="2.1" stroke-linecap="round" stroke-linejoin="round"><path d="M22 16.92v3a2 2 0 0 1-2.18 2 19.79 19.79 0 0 1-8.63-3.07 19.5 19.5 0 0 1-6-6 19.79 19.79 0 0 1-3.07-8.67A2 2 0 0 1 4.11 2h3a2 2 0 0 1 2 1.72 12.84 12.84 0 0 0 .7 2.81 2 2 0 0 1-.45 2.11L8.09 9.91a16 16 0 0 0 6 6l1.27-1.27a2 2 0 0 1 2.11-.45 12.84 12.84 0 0 0 2.81.7A2 2 0 0 1 22 16.92z"/></svg>`,
		"ping":   `<svg viewBox="0 0 24 24" fill="none" stroke="#fff" stroke-width="2.1" stroke-linecap="round" stroke-linejoin="round"><path d="M4.5 16.5c-1.5 1.26-2 5-2 5s3.74-.5 5-2c.71-.84.7-2.13-.09-2.91a2.18 2.18 0 0 0-2.91-.09z"/><path d="M12 15l-3-3a22 22 0 0 1 2-3.95A12.88 12.88 0 0 1 22 2c0 2.72-.78 7.5-6 11a22.35 22.35 0 0 1-4 2z"/></svg>`,
		"image":  `<svg viewBox="0 0 24 24" fill="none" stroke="#fff" stroke-width="2.1" stroke-linecap="round" stroke-linejoin="round"><rect x="3" y="3" width="18" height="18" rx="4"/><text x="12" y="16" text-anchor="middle" fill="#fff" stroke="none" font-size="11" font-weight="700">秀</text></svg>`,
		"whois":  `<svg viewBox="0 0 24 24" fill="none" stroke="#1e40af" stroke-width="1.9" stroke-linecap="round" stroke-linejoin="round"><circle cx="12" cy="12" r="9"/><path d="M3.6 9h16.8M3.6 15h16.8"/><path d="M12 3a14 14 0 0 1 0 18 14 14 0 0 1 0-18z"/></svg>`,
		"avatar": `<svg viewBox="0 0 24 24" fill="none"><ellipse cx="12" cy="12" rx="6.5" ry="7.5" fill="#1e293b"/><ellipse cx="12" cy="13.5" rx="4.2" ry="5" fill="#fff"/><circle cx="10" cy="9" r="1" fill="#fff"/><circle cx="14" cy="9" r="1" fill="#fff"/><polygon points="9.6,10.8 14.4,10.8 12,12.6" fill="#f59e0b"/><rect x="7.5" y="11.6" width="9" height="1.8" rx="0.9" fill="#ef4444"/><circle cx="16.8" cy="16.8" r="3" fill="#ef4444"/></svg>`,
		"base64": `<svg viewBox="0 0 24 24" fill="none" stroke="#fff" stroke-width="1.8"><circle cx="8" cy="13" r="3.2"/><circle cx="16" cy="13" r="3.2"/><path d="M11.2 13h1.6M4.8 12.5 6 7M19.2 12.5 18 7"/></svg>`,
		"ip":     `<svg viewBox="0 0 24 24"><text x="12" y="16.5" text-anchor="middle" fill="#f97316" font-family="Arial,sans-serif" font-size="13" font-weight="800">IP</text></svg>`,
		"qrcode": `<svg viewBox="0 0 24 24" fill="none" stroke="#fff" stroke-width="2" stroke-linecap="round" stroke-linejoin="round"><rect x="3" y="3" width="7" height="7"/><rect x="14" y="3" width="7" height="7"/><rect x="3" y="14" width="7" height="7"/><path d="M14 14h3v3h-3zM17 17h4v4h-4zM14 20h1"/></svg>`,
		"rank":   `<svg viewBox="0 0 24 24"><circle cx="7.5" cy="8.5" r="2" fill="#2563eb"/><circle cx="12" cy="6.5" r="2" fill="#2563eb"/><circle cx="16.5" cy="8.5" r="2" fill="#2563eb"/><path d="M7.5 14.5c0-2.5 2-4 4.5-4s4.5 1.5 4.5 4c0 1.8-1.3 3-4.5 3s-4.5-1.2-4.5-3z" fill="#2563eb"/><text x="12" y="16" text-anchor="middle" fill="#fff" font-size="6.5" font-weight="700">du</text></svg>`,
		"hash":   `<svg viewBox="0 0 24 24" fill="none" stroke="#fff" stroke-width="2.1" stroke-linecap="round" stroke-linejoin="round"><line x1="4" y1="9" x2="20" y2="9"/><line x1="4" y1="15" x2="20" y2="15"/><line x1="10" y1="3" x2="8" y2="21"/><line x1="16" y1="3" x2="14" y2="21"/></svg>`,
		"json":   `<svg viewBox="0 0 24 24" fill="none" stroke="#fff" stroke-width="2" stroke-linecap="round" stroke-linejoin="round"><path d="M8 4C6 4 5 5 5 7v3c0 1.2-.8 2-2 2 1.2 0 2 .8 2 2v3c0 2 1 3 3 3"/><path d="M16 4c2 0 3 1 3 3v3c0 1.2.8 2 2 2-1.2 0-2 .8-2 2v3c0 2-1 3-3 3"/></svg>`,
		"codec":  `<svg viewBox="0 0 24 24" fill="none" stroke="#fff" stroke-width="2" stroke-linecap="round" stroke-linejoin="round"><circle cx="12" cy="12" r="9"/><polyline points="12 7 12 12 15.5 14"/></svg>`,
	}
	if s, ok := icons[iconType]; ok {
		return template.HTML(s)
	}
	return template.HTML(icons["base64"])
}

func renderSoftSVG(iconType string) template.HTML {
	icons := map[string]string{
		"mail":  `<svg viewBox="0 0 24 24" fill="none" stroke="#fff" stroke-width="2"><rect x="3" y="5" width="18" height="14" rx="2"/><path d="m3 7 9 6 9-6"/></svg>`,
		"bili":  `<svg viewBox="0 0 24 24" fill="none" stroke="#fff" stroke-width="2"><rect x="3" y="6" width="18" height="13" rx="3"/><path d="m8 3 2 3M16 3l-2 3M8.5 11.5v2M15.5 11.5v2"/></svg>`,
		"steam": `<svg viewBox="0 0 24 24" fill="none" stroke="#fff" stroke-width="2"><circle cx="15" cy="9" r="3.5"/><circle cx="8" cy="16" r="2.5"/><path d="M10.2 14.2 13 11.2M4 13l2.4 1.6"/></svg>`,
		"douyu": `<svg viewBox="0 0 24 24" fill="none" stroke="#fff" stroke-width="2"><path d="M5 12c0-4 3.2-7 7-7s7 3 7 7-3.2 7-7 7c-2.3 0-4.4-1.1-5.6-2.8L4 17l1-5z"/></svg>`,
		"music": `<svg viewBox="0 0 24 24" fill="none" stroke="#fff" stroke-width="2"><path d="M9 18V5l10-2v13"/><circle cx="6.5" cy="18" r="2.5"/><circle cx="16.5" cy="16" r="2.5"/></svg>`,
		"iqiyi": `<svg viewBox="0 0 24 24" fill="none" stroke="#fff" stroke-width="2"><rect x="3" y="5" width="18" height="14" rx="3"/><polygon points="10,9 16,12 10,15" fill="#fff" stroke="none"/></svg>`,
	}
	if s, ok := icons[iconType]; ok {
		return template.HTML(s)
	}
	return template.HTML(icons["mail"])
}

func main() {
	addr := flag.String("addr", "127.0.0.1:8080", "HTTP 服务监听地址")
	dataFile := flag.String("data", "data/store.json", "持久化数据文件路径")
	adminUser := flag.String("admin-user", "", "初始化/重置后台管理员账号")
	adminPass := flag.String("admin-pass", "", "初始化/重置后台管理员密码")
	adminPath := flag.String("admin-path", "", "自定义后台登录入口目录（例如 /console-8899）")
	storage := flag.String("storage", "sqlite", "存储模式 sqlite 或 json")
	export := flag.String("export-json", "", "导出到新 JSON 文件后退出")
	flag.Parse()

	store, err := openStorage(*dataFile, *storage)
	if err != nil {
		log.Fatalf("初始化数据存储失败: %v", err)
	}
	if *export != "" {
		if err := store.exportJSON(*export); err != nil {
			log.Fatal(err)
		}
		if err := store.closeStorage(); err != nil {
			log.Fatal(err)
		}
		return
	}
	if err := store.EnsureAdminCredentials(*adminUser, *adminPass); err != nil {
		log.Fatalf("更新管理员凭据失败: %v", err)
	}
	if pw := store.InitialAdminPassword(); pw != "" {
		keyPath := filepath.Join(filepath.Dir(*dataFile), "admin-init.key")
		if err := os.MkdirAll(filepath.Dir(keyPath), 0o700); err != nil {
			log.Fatalf("创建初始密码目录失败: %v", err)
		}
		if err := os.WriteFile(keyPath, []byte(pw+"\n"), 0o600); err != nil {
			log.Fatalf("写入初始管理员密码失败: %v", err)
		}
		log.Printf("首次初始化已生成随机管理员强密码，账号: %s，密码已保存至: %s（登录修改密码后将自动清理）", store.Settings().AdminUser, keyPath)
	}
	if err := store.EnsureAdminPath(*adminPath); err != nil {
		log.Fatalf("设置自定义后台目录失败: %v", err)
	}
	app, err := newApp(store)
	if err != nil {
		log.Fatalf("初始化应用失败: %v", err)
	}

	crawlCtx, crawlCancel := context.WithCancel(context.Background())
	defer crawlCancel()
	app.crawler.Start(crawlCtx)
	app.sitemap.Start(crawlCtx)
	app.monitor.Start(crawlCtx)
	store.proxies.start(crawlCtx)
	go store.autoBackup(crawlCtx)
	go store.maintenance(crawlCtx)

	srv := &http.Server{
		Addr:              *addr,
		Handler:           app.routes(),
		ReadHeaderTimeout: 10 * time.Second,
	}

	go func() {
		log.Printf("技术导航站已启动: http://%s （管理后台: http://%s%s）", *addr, *addr, store.AdminPath())
		if err := srv.ListenAndServe(); err != nil && err != http.ErrServerClosed {
			log.Fatalf("服务运行异常: %v", err)
		}
	}()

	stop := make(chan os.Signal, 1)
	signal.Notify(stop, syscall.SIGINT, syscall.SIGTERM)
	<-stop
	crawlCancel()
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	_ = srv.Shutdown(ctx)
	store.proxies.flush()
	if err := store.closeStorage(); err != nil {
		log.Print(err)
	}
}
