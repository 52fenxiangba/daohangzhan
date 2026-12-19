package main

import (
	"context"
	"crypto/rand"
	"crypto/subtle"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"html/template"
	"io"
	"log"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"sync"
	"time"
)

type adminSession struct {
	User      string
	CSRFToken string
	ExpireAt  time.Time
}

// AdminAuth 管理后台会话与 CSRF 校验。
type AdminAuth struct {
	mu       sync.Mutex
	sessions map[string]adminSession
}

func NewAdminAuth() *AdminAuth {
	return &AdminAuth{
		sessions: make(map[string]adminSession),
	}
}

func (am *AdminAuth) Create(user string) (sid string, csrf string, err error) {
	sidBytes := make([]byte, 32)
	if _, err := rand.Read(sidBytes); err != nil {
		return "", "", err
	}
	csrfBytes := make([]byte, 16)
	if _, err := rand.Read(csrfBytes); err != nil {
		return "", "", err
	}
	sid = hex.EncodeToString(sidBytes)
	csrf = hex.EncodeToString(csrfBytes)

	am.mu.Lock()
	now := time.Now()
	if len(am.sessions) > 200 {
		for k, v := range am.sessions {
			if now.After(v.ExpireAt) {
				delete(am.sessions, k)
			}
		}
	}
	am.sessions[sid] = adminSession{
		User:      user,
		CSRFToken: csrf,
		ExpireAt:  now.Add(12 * time.Hour),
	}
	am.mu.Unlock()
	return sid, csrf, nil
}

func (am *AdminAuth) Get(sid string) (adminSession, bool) {
	if sid == "" {
		return adminSession{}, false
	}
	am.mu.Lock()
	defer am.mu.Unlock()
	sess, ok := am.sessions[sid]
	if !ok {
		return adminSession{}, false
	}
	if time.Now().After(sess.ExpireAt) {
		delete(am.sessions, sid)
		return adminSession{}, false
	}
	return sess, true
}

func (am *AdminAuth) Delete(sid string) {
	if sid == "" {
		return
	}
	am.mu.Lock()
	delete(am.sessions, sid)
	am.mu.Unlock()
}

// AdminPageData 为后台管理模板渲染上下文。
type AdminPageData struct {
	Overview    overview
	Report      seoReport
	Proxy       proxyView
	Ops         OpsData
	Title       string
	AppVersion  string
	AdminBase   string
	Section     string // "dashboard" | "sites" | "categories" | "submissions" | "content" | "links" | "feedbacks" | "settings"
	AdminUser   string
	CSRFToken   string
	OKMsg       string
	ErrMsg      string
	PendingSubs int

	Stats         DashboardStats
	Settings      SiteSettings
	Categories    []Category
	CatCounts     map[int]int
	CatNames      map[int]string
	Sites         []Site
	EditSite      *Site
	FilterCat     int
	FilterSec     string
	Query         string
	Page          int
	PageOffset    int
	TotalPages    int
	TotalFiltered int

	Submissions       []Submission
	Articles          []Article
	Softwares         []SoftwareItem
	Tools             []ToolItem
	FriendLinks       []FriendLink
	Feedbacks         []Feedback
	TopSites          []Site
	CrawlSources      []CrawlSource
	EditSource        *CrawlSource
	EditChannel       *ResourceChannel
	EditArticle       *Article
	EditArticleBody   string
	CrawlLogs         []CrawlLog
	ResourceChannels  []ResourceChannel
	R2HasSecret       bool
	SitemapInfo       SitemapStatus
	GoldSpotsForm     []GoldSpotItem
	HomeBannersForm   []HomeBanner
	GoldSlotSites     []Site
	TopSlotSites      []Site
	FeaturedSlotSites []Site
	QuickSlotSites    []Site
	ActiveHomeSlot    string

	MonitorStatus     MonitorStatus
	MonitorFilter     string
	MonitorSites      []Site
	MonitorTotal      int
	MonitorPage       int
	MonitorTotalPages int
}

func (a *App) registerAdminRoutes(mux *http.ServeMux) {
	mux.HandleFunc("GET /admin/seo", a.seoCenter)
	mux.HandleFunc("POST /admin/seo", a.seoCenter)
	mux.HandleFunc("GET /admin/proxy", a.proxyAdmin)
	mux.HandleFunc("POST /admin/proxy", a.proxyAdmin)
	mux.HandleFunc("GET /admin/ops", a.ops)
	mux.HandleFunc("POST /admin/ops", a.ops)
	mux.HandleFunc("GET /admin/login", a.handleAdminLoginGet)
	mux.HandleFunc("POST /admin/login", a.handleAdminLoginPost)
	mux.HandleFunc("POST /admin/logout", a.handleAdminLogout)

	mux.HandleFunc("GET /admin", a.handleAdminDashboard)
	mux.HandleFunc("GET /admin/traffic.csv", func(w http.ResponseWriter, r *http.Request) {
		if _, ok := a.requireAdmin(w, r); !ok {
			return
		}
		w.Header().Set("Content-Type", "text/csv; charset=utf-8")
		w.Header().Set("Cache-Control", "no-store")
		w.Header().Set("Content-Disposition", `attachment; filename="traffic.csv"`)
		fmt.Fprintln(w, "\ufeff日期,页面访问,有效站点访问,搜索次数,无结果搜索")
		for _, d := range a.store.overview(time.Now()).Days {
			fmt.Fprintf(w, "%s,%d,%d,%d,%d\r\n", d.Day, d.Visits, d.Clicks, d.Searches, d.Misses)
		}
	})
	mux.HandleFunc("GET /admin/", a.handleAdminDashboard)

	mux.HandleFunc("GET /admin/sites", a.handleAdminSites)
	mux.HandleFunc("POST /admin/sites/save", a.handleAdminSitesSave)
	mux.HandleFunc("POST /admin/sites/delete", a.handleAdminSitesDelete)
	mux.HandleFunc("POST /admin/sites/batch", a.handleAdminSitesBatch)
	mux.HandleFunc("POST /admin/sites/check-one", a.handleAdminSiteCheckOne)
	mux.HandleFunc("POST /admin/sites/sort", a.handleAdminSitesSort)
	mux.HandleFunc("POST /admin/sites/move", a.handleAdminSitesMove)
	mux.HandleFunc("POST /admin/sites/reset-sort", a.handleAdminSitesResetSort)
	mux.HandleFunc("POST /admin/api/sites/reorder", a.handleAdminSitesReorderAPI)
	mux.HandleFunc("GET /admin/api/sites/search", a.handleAdminSitesSearchAPI)
	mux.HandleFunc("POST /admin/sites/refresh-icon", a.handleAdminSitesRefreshIcon)
	mux.HandleFunc("POST /admin/sites/warmup-icons", a.handleAdminSitesWarmupIcons)
	mux.HandleFunc("POST /admin/api/fetch-favicon", a.handleAdminFetchFavicon)

	mux.HandleFunc("POST /admin/home-slots/add", a.handleAdminHomeSlotsAdd)
	mux.HandleFunc("POST /admin/home-slots/remove", a.handleAdminHomeSlotsRemove)
	mux.HandleFunc("POST /admin/home-slots/move", a.handleAdminHomeSlotsMove)
	mux.HandleFunc("POST /admin/home-slots/reset-sort", a.handleAdminHomeSlotsResetSort)
	mux.HandleFunc("POST /admin/api/home-slots/reorder", a.handleAdminHomeSlotsReorderAPI)

	mux.HandleFunc("GET /admin/categories", a.handleAdminCategories)
	mux.HandleFunc("POST /admin/categories/save", a.handleAdminCategoriesSave)
	mux.HandleFunc("POST /admin/categories/move", a.handleAdminCategoriesMove)
	mux.HandleFunc("POST /admin/api/categories/reorder", a.handleAdminCategoriesReorderAPI)
	mux.HandleFunc("POST /admin/categories/delete", a.handleAdminCategoriesDelete)

	mux.HandleFunc("GET /admin/submissions", a.handleAdminSubmissions)
	mux.HandleFunc("POST /admin/submissions/approve", a.handleAdminSubmissionsApprove)
	mux.HandleFunc("POST /admin/submissions/reject", a.handleAdminSubmissionsReject)
	mux.HandleFunc("POST /admin/submissions/delete", a.handleAdminSubmissionsDelete)

	mux.HandleFunc("GET /admin/content", a.handleAdminContent)
	mux.HandleFunc("POST /admin/articles/save", a.handleAdminArticlesSave)
	mux.HandleFunc("POST /admin/articles/views", a.handleAdminArticleViewsSave)
	mux.HandleFunc("POST /admin/articles/delete", a.handleAdminArticlesDelete)
	mux.HandleFunc("POST /admin/articles/batch-delete", a.handleAdminArticlesBatchDelete)
	mux.HandleFunc("POST /admin/softwares/save", a.handleAdminSoftwaresSave)
	mux.HandleFunc("POST /admin/softwares/views", a.handleAdminSoftwareViewsSave)
	mux.HandleFunc("POST /admin/softwares/delete", a.handleAdminSoftwaresDelete)
	mux.HandleFunc("POST /admin/channels/save", a.handleAdminChannelsSave)
	mux.HandleFunc("POST /admin/channels/delete", a.handleAdminChannelsDelete)
	mux.HandleFunc("POST /admin/channels/refresh-icon", a.handleAdminChannelsRefreshIcon)

	mux.HandleFunc("GET /admin/pages", a.handleAdminPages)
	mux.HandleFunc("POST /admin/pages/promo", a.handleAdminPromoSave)
	mux.HandleFunc("POST /admin/pages/content", a.handleAdminSinglePagesSave)

	mux.HandleFunc("GET /admin/crawler", a.handleAdminCrawler)
	mux.HandleFunc("POST /admin/crawler/sources/save", a.handleAdminCrawlerSave)
	mux.HandleFunc("POST /admin/crawler/sources/toggle", a.handleAdminCrawlerToggle)
	mux.HandleFunc("POST /admin/crawler/sources/delete", a.handleAdminCrawlerDelete)
	mux.HandleFunc("POST /admin/crawler/sources/refresh-icon", a.handleAdminCrawlerRefreshIcon)
	mux.HandleFunc("POST /admin/crawler/sources/warmup-icons", a.handleAdminCrawlerWarmupIcons)
	mux.HandleFunc("POST /admin/crawler/sources/run", a.handleAdminCrawlerRunOne)
	mux.HandleFunc("POST /admin/crawler/run-all", a.handleAdminCrawlerRunAll)
	mux.HandleFunc("POST /admin/api/crawler/preview", a.handleAdminCrawlerPreview)

	mux.HandleFunc("GET /admin/links", a.handleAdminLinks)
	mux.HandleFunc("POST /admin/links/save", a.handleAdminLinksSave)
	mux.HandleFunc("POST /admin/links/delete", a.handleAdminLinksDelete)
	mux.HandleFunc("POST /admin/tools/save", a.handleAdminToolsSave)
	mux.HandleFunc("POST /admin/tools/delete", a.handleAdminToolsDelete)

	mux.HandleFunc("GET /admin/feedbacks", a.handleAdminFeedbacks)
	mux.HandleFunc("POST /admin/feedbacks/delete", a.handleAdminFeedbacksDelete)

	mux.HandleFunc("GET /admin/settings", a.handleAdminSettings)
	mux.HandleFunc("POST /admin/settings/save", a.handleAdminSettingsSave)
	mux.HandleFunc("POST /admin/settings/admin-path", a.handleAdminPathSave)
	mux.HandleFunc("POST /admin/settings/footer", a.handleAdminFooterSave)
	mux.HandleFunc("POST /admin/settings/r2", a.handleAdminR2Save)
	mux.HandleFunc("POST /admin/settings/sitemap", a.handleAdminSitemapSave)
	mux.HandleFunc("POST /admin/settings/sitemap/rebuild", a.handleAdminSitemapRebuild)
	mux.HandleFunc("POST /admin/settings/monitor", a.handleAdminMonitorSettingsSave)
	mux.HandleFunc("POST /admin/settings/password", a.handleAdminPasswordSave)
	mux.HandleFunc("POST /admin/api/r2/upload", a.handleAdminR2Upload)

	mux.HandleFunc("GET /admin/monitor", a.handleAdminMonitor)
	mux.HandleFunc("POST /admin/monitor/run", a.handleAdminMonitorRun)
	mux.HandleFunc("GET /admin/api/monitor/status", a.handleAdminMonitorStatusAPI)
}

func (a *App) adminURL(subPath string) string {
	base := a.store.AdminPath()
	sub := strings.TrimSpace(subPath)
	if sub == "" || sub == "/" || sub == "/admin" || sub == "/admin/" {
		return base
	}
	if strings.HasPrefix(sub, "/admin/") {
		sub = strings.TrimPrefix(sub, "/admin")
	} else if !strings.HasPrefix(sub, "/") {
		sub = "/" + sub
	}
	return base + sub
}

func (a *App) requireAdmin(w http.ResponseWriter, r *http.Request) (adminSession, bool) {
	c, err := r.Cookie("dhz_admin_sid")
	if err != nil {
		http.Redirect(w, r, a.adminURL("/login"), http.StatusFound)
		return adminSession{}, false
	}
	sess, ok := a.adminAuth.Get(c.Value)
	if !ok {
		http.Redirect(w, r, a.adminURL("/login"), http.StatusFound)
		return adminSession{}, false
	}
	return sess, true
}

func (a *App) verifyAdminCSRF(w http.ResponseWriter, r *http.Request, sess adminSession) bool {
	r.Body = http.MaxBytesReader(w, r.Body, 128*1024)
	if err := r.ParseForm(); err != nil {
		http.Error(w, "请求参数过大或格式无效", http.StatusBadRequest)
		return false
	}
	got := r.FormValue("csrf_token")
	if subtle.ConstantTimeCompare([]byte(got), []byte(sess.CSRFToken)) != 1 {
		http.Error(w, "CSRF 校验失败，请刷新页面后重试", http.StatusForbidden)
		return false
	}
	return true
}

func (a *App) renderAdmin(w http.ResponseWriter, tmplName string, data any) {
	t, ok := a.adminTemplates[tmplName]
	if !ok {
		http.Error(w, "后台模板不存在", http.StatusInternalServerError)
		return
	}
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	if err := t.Execute(w, data); err != nil {
		log.Printf("渲染后台模板 %s 失败: %v", tmplName, err)
	}
}

func (a *App) adminRedirect(w http.ResponseWriter, r *http.Request, target string, okMsg, errMsg string) {
	target = a.adminURL(target)
	q := url.Values{}
	if okMsg != "" {
		q.Set("ok", okMsg)
	}
	if errMsg != "" {
		q.Set("err", errMsg)
	}
	if enc := q.Encode(); enc != "" {
		if strings.Contains(target, "?") {
			target += "&" + enc
		} else {
			target += "?" + enc
		}
	}
	http.Redirect(w, r, target, http.StatusSeeOther)
}

func (a *App) baseAdminData(r *http.Request, sess adminSession, section, title string) AdminPageData {
	stats := a.store.DashboardStats()
	cats := a.store.Categories()
	catNames := make(map[int]string, len(cats))
	for _, c := range cats {
		catNames[c.ID] = c.Name
	}
	return AdminPageData{
		Title:       title,
		AppVersion:  currentVersion(),
		AdminBase:   a.store.AdminPath(),
		Section:     section,
		AdminUser:   sess.User,
		CSRFToken:   sess.CSRFToken,
		OKMsg:       r.URL.Query().Get("ok"),
		ErrMsg:      r.URL.Query().Get("err"),
		PendingSubs: stats.PendingSubs,
		Stats:       stats,
		Settings:    a.store.Settings(),
		Categories:  cats,
		CatCounts:   a.store.CategorySiteCounts(),
		CatNames:    catNames,
	}
}

func (a *App) handleAdminLoginGet(w http.ResponseWriter, r *http.Request) {
	if c, err := r.Cookie("dhz_admin_sid"); err == nil {
		if _, ok := a.adminAuth.Get(c.Value); ok {
			http.Redirect(w, r, a.adminURL(""), http.StatusFound)
			return
		}
	}
	a.renderAdmin(w, "admin_login.html", map[string]any{
		"Title":     "后台登录 - 技术导航站",
		"ErrMsg":    r.URL.Query().Get("err"),
		"AdminBase": a.store.AdminPath(),
	})
}

func (a *App) handleAdminLoginPost(w http.ResponseWriter, r *http.Request) {
	r.Body = http.MaxBytesReader(w, r.Body, 32*1024)
	if err := r.ParseForm(); err != nil {
		a.renderAdmin(w, "admin_login.html", map[string]any{"Title": "后台登录", "ErrMsg": "请求格式无效", "AdminBase": a.store.AdminPath()})
		return
	}
	user := r.FormValue("username")
	pass := r.FormValue("password")
	capInput := strings.TrimSpace(r.FormValue("captcha"))
	if !a.captcha.Verify(readCaptchaCookie(r), capInput) {
		a.renderAdmin(w, "admin_login.html", map[string]any{
			"Title":     "后台登录 - 技术导航站",
			"ErrMsg":    "验证码错误或已过期，请点击图片刷新后重新输入",
			"AdminBase": a.store.AdminPath(),
		})
		return
	}
	if !a.store.VerifyAdmin(user, pass) {
		a.renderAdmin(w, "admin_login.html", map[string]any{
			"Title":     "后台登录 - 技术导航站",
			"ErrMsg":    "账号或密码错误",
			"AdminBase": a.store.AdminPath(),
		})
		return
	}
	sid, _, err := a.adminAuth.Create(strings.TrimSpace(user))
	if err != nil {
		http.Error(w, "创建会话失败", http.StatusInternalServerError)
		return
	}
	adminBase := a.store.AdminPath()
	http.SetCookie(w, &http.Cookie{
		Name:     "dhz_admin_sid",
		Value:    sid,
		Path:     adminBase,
		HttpOnly: true,
		SameSite: http.SameSiteLaxMode,
		MaxAge:   12 * 3600,
	})
	http.Redirect(w, r, adminBase, http.StatusSeeOther)
}

func (a *App) handleAdminLogout(w http.ResponseWriter, r *http.Request) {
	sess, ok := a.requireAdmin(w, r)
	if !ok {
		return
	}
	if !a.verifyAdminCSRF(w, r, sess) {
		return
	}
	if c, err := r.Cookie("dhz_admin_sid"); err == nil {
		a.adminAuth.Delete(c.Value)
	}
	adminBase := a.store.AdminPath()
	http.SetCookie(w, &http.Cookie{
		Name:     "dhz_admin_sid",
		Value:    "",
		Path:     adminBase,
		HttpOnly: true,
		MaxAge:   -1,
	})
	http.Redirect(w, r, a.adminURL("/login"), http.StatusSeeOther)
}

func (a *App) handleAdminDashboard(w http.ResponseWriter, r *http.Request) {
	if r.URL.Path != "/admin" && r.URL.Path != "/admin/" {
		http.NotFound(w, r)
		return
	}
	sess, ok := a.requireAdmin(w, r)
	if !ok {
		return
	}
	data := a.baseAdminData(r, sess, "dashboard", "控制台概览 - 技术导航后台")
	data.TopSites = a.store.TopSites("today", 8)
	data.Overview = a.store.overview(time.Now())
	data.Submissions = a.store.Submissions()
	a.renderAdmin(w, "admin.html", data)
}

func (a *App) handleAdminSites(w http.ResponseWriter, r *http.Request) {
	sess, ok := a.requireAdmin(w, r)
	if !ok {
		return
	}
	data := a.baseAdminData(r, sess, "sites", "站点管理 - 技术导航后台")
	catID, _ := strconv.Atoi(r.URL.Query().Get("cat"))
	sec := strings.TrimSpace(r.URL.Query().Get("section"))
	q := strings.TrimSpace(r.URL.Query().Get("q"))
	const perPage = 80
	page := max(1, num(r.URL.Query().Get("page")))
	paged, totalFiltered := a.store.sitePage(catID, q, sec, page, perPage)
	totalPages := max(1, (totalFiltered+perPage-1)/perPage)
	page = min(page, totalPages)
	start := (page - 1) * perPage
	data.Sites = paged
	data.FilterCat = catID
	data.FilterSec = sec
	data.Query = q
	data.Page = page
	data.PageOffset = start
	data.TotalPages = totalPages
	data.TotalFiltered = totalFiltered
	if editID, err := strconv.Atoi(r.URL.Query().Get("edit")); err == nil && editID > 0 {
		if s, found := a.store.SiteByID(editID); found {
			data.EditSite = &s
		}
	}
	a.renderAdmin(w, "admin.html", data)
}

func (a *App) handleAdminSitesSave(w http.ResponseWriter, r *http.Request) {
	sess, ok := a.requireAdmin(w, r)
	if !ok || !a.verifyAdminCSRF(w, r, sess) {
		return
	}
	id, _ := strconv.Atoi(r.FormValue("id"))
	catID, _ := strconv.Atoi(r.FormValue("category_id"))
	if catID <= 0 {
		catID = 1
	}
	rating, _ := strconv.Atoi(r.FormValue("rating"))
	bw, _ := strconv.Atoi(r.FormValue("baidu_weight"))
	sw, _ := strconv.Atoi(r.FormValue("sogou_weight"))
	gw, _ := strconv.Atoi(r.FormValue("google_weight"))

	todayClicks, _ := strconv.Atoi(r.FormValue("today_clicks"))
	monthClicks, _ := strconv.Atoi(r.FormValue("month_clicks"))
	totalClicks, _ := strconv.Atoi(r.FormValue("total_clicks"))
	sortOrder, _ := strconv.Atoi(r.FormValue("sort_order"))
	applyClicks := r.FormValue("clicks_set") == "1"

	var homeSlots []string
	sectionVal := r.FormValue("section")
	if r.FormValue("home_slots_present") == "1" {
		homeSlots = NormalizeHomeSlots(r.Form["home_slots"])
		sectionVal = ""
	}
	site := Site{
		ID:            id,
		CategoryID:    catID,
		Name:          r.FormValue("name"),
		SubTitle:      r.FormValue("sub_title"),
		URL:           r.FormValue("url"),
		Desc:          r.FormValue("desc"),
		Section:       sectionVal,
		HomeSlots:     homeSlots,
		Highlight:     r.FormValue("highlight"),
		ShowIconInCat: r.FormValue("show_icon_in_cat") == "1",
		IconText:      strings.TrimSpace(r.FormValue("icon_text")),
		IconBg:        strings.TrimSpace(r.FormValue("icon_bg")),
		DetailImage:   r.FormValue("detail_image"),
		IconURL:       strings.TrimSpace(r.FormValue("icon_url")),
		Rating:        rating,
		Language:      strings.TrimSpace(r.FormValue("language")),
		QQ:            strings.TrimSpace(r.FormValue("qq")),
		TodayClicks:   todayClicks,
		MonthClicks:   monthClicks,
		TotalClicks:   totalClicks,
		BaiduWeight:   bw,
		SogouWeight:   sw,
		GoogleWeight:  gw,
		SortOrder:     sortOrder,
	}
	if !r.PostForm.Has("detail_image") && id > 0 {
		old, _ := a.store.SiteByID(id)
		site.DetailImage = old.DetailImage
	}
	saved, err := a.store.SaveSite(site, applyClicks)
	if err != nil {
		a.adminRedirect(w, r, "/admin/sites", "", err.Error())
		return
	}
	if id == 0 && a.monitor != nil && a.store.Settings().MonitorAutoMeta {
		go func(siteID int) {
			ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
			defer cancel()
			_, _ = a.monitor.CheckOneNow(ctx, siteID, false)
		}(saved.ID)
	}
	a.adminRedirect(w, r, "/admin/sites", "站点「"+saved.Name+"」已保存并同步前台", "")
}

func (a *App) handleAdminSitesDelete(w http.ResponseWriter, r *http.Request) {
	sess, ok := a.requireAdmin(w, r)
	if !ok || !a.verifyAdminCSRF(w, r, sess) {
		return
	}
	id, _ := strconv.Atoi(r.FormValue("id"))
	if err := a.store.DeleteSite(id); err != nil {
		a.adminRedirect(w, r, "/admin/sites", "", err.Error())
		return
	}
	a.adminRedirect(w, r, "/admin/sites", "站点已删除", "")
}

func (a *App) handleAdminSitesBatch(w http.ResponseWriter, r *http.Request) {
	sess, ok := a.requireAdmin(w, r)
	if !ok || !a.verifyAdminCSRF(w, r, sess) {
		return
	}
	var ids []int
	for _, raw := range r.Form["ids"] {
		ids = append(ids, parseIDCSV(raw)...)
	}
	action := strings.TrimSpace(r.FormValue("action"))
	ret := adminSitesReturnPath(r)
	if strings.TrimSpace(r.FormValue("return_to")) == "monitor" {
		ret = "/admin/monitor"
	}

	switch action {
	case "delete":
		n, err := a.store.DeleteSitesBatch(ids)
		if err != nil {
			a.adminRedirect(w, r, ret, "", err.Error())
			return
		}
		a.adminRedirect(w, r, ret, fmt.Sprintf("已批量删除 %d 个站点", n), "")
	case "move":
		targetCat, _ := strconv.Atoi(strings.TrimSpace(r.FormValue("target_category_id")))
		n, err := a.store.MoveSitesCategoryBatch(ids, targetCat)
		if err != nil {
			a.adminRedirect(w, r, ret, "", err.Error())
			return
		}
		a.adminRedirect(w, r, ret, fmt.Sprintf("已批量移动 %d 个站点到新分类", n), "")
	case "update":
		section := strings.TrimSpace(r.FormValue("batch_section"))
		highlight := strings.TrimSpace(r.FormValue("batch_highlight"))
		showIcon := strings.TrimSpace(r.FormValue("batch_show_icon"))
		resetSort := r.FormValue("batch_reset_sort") == "1"
		n, err := a.store.UpdateSitesBatch(ids, section, highlight, showIcon, resetSort)
		if err != nil {
			a.adminRedirect(w, r, ret, "", err.Error())
			return
		}
		a.adminRedirect(w, r, ret, fmt.Sprintf("已批量修改 %d 个站点属性", n), "")
	case "add_slot":
		slot := strings.TrimSpace(r.FormValue("batch_slot"))
		n, err := a.store.UpdateSitesHomeSlotBatch(ids, slot, true)
		if err != nil {
			a.adminRedirect(w, r, ret, "", err.Error())
			return
		}
		a.adminRedirect(w, r, ret, fmt.Sprintf("已将 %d 个站点加入首页推荐位（普通分类仍完整保留）", n), "")
	case "remove_slot":
		slot := strings.TrimSpace(r.FormValue("batch_slot"))
		n, err := a.store.UpdateSitesHomeSlotBatch(ids, slot, false)
		if err != nil {
			a.adminRedirect(w, r, ret, "", err.Error())
			return
		}
		a.adminRedirect(w, r, ret, fmt.Sprintf("已将 %d 个站点从对应首页推荐位取消显示（普通分类不受影响）", n), "")
	case "check_meta":
		if a.monitor == nil {
			a.adminRedirect(w, r, ret, "", "监控服务未初始化")
			return
		}
		n, err := a.monitor.StartBatchTask("meta_force", 0, ids)
		if err != nil {
			a.adminRedirect(w, r, ret, "", err.Error())
			return
		}
		a.adminRedirect(w, r, ret, fmt.Sprintf("已启动对 %d 个选中站点的链接检测与 SEO 重抓任务", n), "")
	default:
		a.adminRedirect(w, r, ret, "", "请选择有效的批量操作")
	}
}

func (a *App) handleAdminSiteCheckOne(w http.ResponseWriter, r *http.Request) {
	sess, ok := a.requireAdmin(w, r)
	if !ok || !a.verifyAdminCSRF(w, r, sess) {
		return
	}
	id, _ := strconv.Atoi(r.FormValue("id"))
	forceMeta := r.FormValue("force_meta") != "0"
	ret := adminSitesReturnPath(r)
	if strings.TrimSpace(r.FormValue("return_to")) == "monitor" {
		ret = "/admin/monitor"
	}
	if a.monitor == nil {
		a.adminRedirect(w, r, ret, "", "监控服务未初始化")
		return
	}
	ctx, cancel := context.WithTimeout(r.Context(), 12*time.Second)
	defer cancel()
	upd, err := a.monitor.CheckOneNow(ctx, id, forceMeta)
	if err != nil {
		a.adminRedirect(w, r, ret, "", err.Error())
		return
	}
	if upd.LinkStatus == "ok" {
		msg := fmt.Sprintf("站点 #%d 检测正常 (HTTP %d)", id, upd.HTTPStatus)
		if upd.UpdateMeta {
			msg += "，已同步更新目标站 SEO 副标题/简介"
		} else {
			msg += "，目标站无有效 SEO 标签，已保留默认内容"
		}
		a.adminRedirect(w, r, ret, msg, "")
		return
	}
	a.adminRedirect(w, r, ret, "", fmt.Sprintf("站点 #%d 检测异常：%s", id, upd.LinkError))
}

func adminSitesReturnPath(r *http.Request) string {
	q := url.Values{}
	if c, err := strconv.Atoi(strings.TrimSpace(r.FormValue("ret_cat"))); err == nil && c > 0 {
		q.Set("cat", strconv.Itoa(c))
	}
	if sec := strings.TrimSpace(r.FormValue("ret_section")); sec != "" {
		q.Set("section", sec)
	}
	if kw := strings.TrimSpace(r.FormValue("ret_q")); kw != "" {
		q.Set("q", kw)
	}
	if p, err := strconv.Atoi(strings.TrimSpace(r.FormValue("ret_page"))); err == nil && p > 1 {
		q.Set("page", strconv.Itoa(p))
	}
	if enc := q.Encode(); enc != "" {
		return "/admin/sites?" + enc
	}
	return "/admin/sites"
}

func parseIDCSV(raw string) []int {
	parts := strings.Split(raw, ",")
	out := make([]int, 0, len(parts))
	for _, p := range parts {
		if id, err := strconv.Atoi(strings.TrimSpace(p)); err == nil && id > 0 {
			out = append(out, id)
		}
	}
	return out
}

func (a *App) handleAdminSitesSort(w http.ResponseWriter, r *http.Request) {
	sess, ok := a.requireAdmin(w, r)
	if !ok || !a.verifyAdminCSRF(w, r, sess) {
		return
	}
	id, _ := strconv.Atoi(r.FormValue("id"))
	order, _ := strconv.Atoi(r.FormValue("sort_order"))
	slot := strings.TrimSpace(r.FormValue("slot"))
	if slot == "" {
		slot = strings.TrimSpace(r.FormValue("ret_section"))
	}
	ret := adminSitesReturnPath(r)
	if isValidHomeSlot(slot) {
		if err := a.store.SetSiteHomeSlotOrder(id, slot, order); err != nil {
			a.adminRedirect(w, r, ret, "", err.Error())
			return
		}
	} else if err := a.store.SetSiteSortOrder(id, order); err != nil {
		a.adminRedirect(w, r, ret, "", err.Error())
		return
	}
	msg := "已恢复默认自动排序"
	if order > 0 {
		msg = fmt.Sprintf("已锁定手动排序位 #%d 并同步前台", order)
	}
	a.adminRedirect(w, r, ret, msg, "")
}

func (a *App) handleAdminSitesMove(w http.ResponseWriter, r *http.Request) {
	sess, ok := a.requireAdmin(w, r)
	if !ok || !a.verifyAdminCSRF(w, r, sess) {
		return
	}
	id, _ := strconv.Atoi(r.FormValue("id"))
	dir := strings.TrimSpace(r.FormValue("dir"))
	catID, _ := strconv.Atoi(strings.TrimSpace(r.FormValue("ret_cat")))
	sec := strings.TrimSpace(r.FormValue("ret_section"))
	kw := strings.TrimSpace(r.FormValue("ret_q"))
	ret := adminSitesReturnPath(r)
	if isValidHomeSlot(sec) {
		if err := a.store.MoveSiteInHomeSlot(id, sec, dir); err != nil {
			a.adminRedirect(w, r, ret, "", err.Error())
			return
		}
	} else if err := a.store.MoveSiteInCategory(id, dir, catID, sec, kw); err != nil {
		a.adminRedirect(w, r, ret, "", err.Error())
		return
	}
	msg := "站点排序位置已更新"
	switch dir {
	case "pin":
		msg = "已将该站点置顶至第 1 位"
	case "reset":
		msg = "已取消手动排序位，恢复默认排序"
	}
	a.adminRedirect(w, r, ret, msg, "")
}

func (a *App) handleAdminSitesResetSort(w http.ResponseWriter, r *http.Request) {
	sess, ok := a.requireAdmin(w, r)
	if !ok || !a.verifyAdminCSRF(w, r, sess) {
		return
	}
	catID, _ := strconv.Atoi(strings.TrimSpace(r.FormValue("cat")))
	sec := strings.TrimSpace(r.FormValue("ret_section"))
	ret := adminSitesReturnPath(r)
	var n int
	var err error
	if isValidHomeSlot(sec) {
		n, err = a.store.ResetHomeSlotSort(sec)
	} else {
		n, err = a.store.ResetCategorySiteSort(catID)
	}
	if err != nil {
		a.adminRedirect(w, r, ret, "", err.Error())
		return
	}
	a.adminRedirect(w, r, ret, fmt.Sprintf("已清空 %d 个站点的手动位置，当前已恢复自动排序", n), "")
}

func (a *App) handleAdminSitesReorderAPI(w http.ResponseWriter, r *http.Request) {
	sess, ok := a.requireAdmin(w, r)
	if !ok || !a.verifyAdminCSRF(w, r, sess) {
		return
	}
	ids := parseIDCSV(r.FormValue("ids"))
	offset, _ := strconv.Atoi(strings.TrimSpace(r.FormValue("offset")))
	if offset < 0 {
		offset = 0
	}
	slot := strings.TrimSpace(r.FormValue("slot"))
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	if len(ids) == 0 {
		w.WriteHeader(http.StatusBadRequest)
		_ = json.NewEncoder(w).Encode(map[string]any{"ok": false, "error": "缺少有效的站点 ID 序列"})
		return
	}
	var err error
	if slot != "" && !isValidHomeSlot(slot) {
		writeJSON(w, http.StatusBadRequest, map[string]any{"ok": false, "error": "无效推荐位"})
		return
	}
	// 仅替换本页所选站点在原列表中的位置，避免第二页挤到第一页或覆盖其他推荐的顺序。
	if r.FormValue("page_sort") == "1" {
		var view []Site
		if slot != "" {
			view = a.store.SitesByHomeSlot(slot)
		} else {
			cat, _ := strconv.Atoi(r.FormValue("cat"))
			view = a.store.SitesByCategory(cat, "")
		}
		selected := make(map[int]bool, len(ids))
		for _, id := range ids {
			selected[id] = true
		}
		ordered := make([]int, 0, len(view))
		next := 0
		for _, st := range view {
			id := st.ID
			if selected[id] {
				id = ids[next]
				next++
			}
			ordered = append(ordered, id)
			if next == len(ids) {
				break
			}
		}
		if next != len(ids) {
			writeJSON(w, http.StatusConflict, map[string]any{"ok": false, "error": "站点列表已变化，请刷新后重试"})
			return
		}
		ids, offset = ordered, 0
	}
	if isValidHomeSlot(slot) {
		err = a.store.ReorderHomeSlotSites(slot, ids, offset)
	} else {
		err = a.store.ReorderSites(ids, offset)
	}
	if err != nil {
		w.WriteHeader(http.StatusInternalServerError)
		_ = json.NewEncoder(w).Encode(map[string]any{"ok": false, "error": err.Error()})
		return
	}
	orders := make(map[string]int, len(ids))
	for i, id := range ids {
		orders[strconv.Itoa(id)] = offset + i + 1
	}
	_ = json.NewEncoder(w).Encode(map[string]any{"ok": true, "orders": orders})
}

func (a *App) handleAdminSitesRefreshIcon(w http.ResponseWriter, r *http.Request) {
	sess, ok := a.requireAdmin(w, r)
	if !ok || !a.verifyAdminCSRF(w, r, sess) {
		return
	}
	id, _ := strconv.Atoi(r.FormValue("id"))
	site, found := a.store.SiteByID(id)
	if !found {
		a.adminRedirect(w, r, "/admin/sites", "", "站点不存在")
		return
	}
	remoteURL, _, err := a.favicon.ResolveRemoteIconURL(site.URL, true)
	if err != nil {
		_ = a.store.UpdateSiteIconURL(id, "")
		a.adminRedirect(w, r, "/admin/sites", "", "未能获取到「"+site.Name+"」的远程 ICO，前台将自动使用短字图标显示："+err.Error())
		return
	}
	if err := a.store.UpdateSiteIconURL(id, remoteURL); err != nil {
		a.adminRedirect(w, r, "/admin/sites", "", err.Error())
		return
	}
	a.adminRedirect(w, r, "/admin/sites", "已成功更新「"+site.Name+"」的远程 ICO 地址（不占本地存储）", "")
}

func (a *App) handleAdminSitesWarmupIcons(w http.ResponseWriter, r *http.Request) {
	sess, ok := a.requireAdmin(w, r)
	if !ok || !a.verifyAdminCSRF(w, r, sess) {
		return
	}
	a.WarmupSites(a.store.SitesByCategory(0, ""))
	a.adminRedirect(w, r, "/admin/sites", "已启动后台批量探测远程 ICO 任务（直接复用对方地址，抓不到自动显示短字图标）", "")
}

func (a *App) handleAdminFetchFavicon(w http.ResponseWriter, r *http.Request) {
	sess, ok := a.requireAdmin(w, r)
	if !ok || !a.verifyAdminCSRF(w, r, sess) {
		return
	}
	targetURL := strings.TrimSpace(r.FormValue("url"))
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	if !isSafeHTTPURL(targetURL) {
		w.WriteHeader(http.StatusBadRequest)
		_ = json.NewEncoder(w).Encode(map[string]any{"ok": false, "error": "请输入以 http:// 或 https:// 开头的合法网址"})
		return
	}
	remoteURL, ct, err := a.favicon.ResolveRemoteIconURL(targetURL, true)
	if err != nil {
		_ = json.NewEncoder(w).Encode(map[string]any{"ok": false, "error": "未探测到对方 ICO，将自动复用短字图标：" + err.Error()})
		return
	}
	_ = json.NewEncoder(w).Encode(map[string]any{
		"ok":           true,
		"icon_url":     remoteURL,
		"content_type": ct,
		"source":       remoteURL,
	})
}

func (a *App) handleAdminCategories(w http.ResponseWriter, r *http.Request) {
	sess, ok := a.requireAdmin(w, r)
	if !ok {
		return
	}
	data := a.baseAdminData(r, sess, "categories", "分类管理 - 技术导航后台")
	a.renderAdmin(w, "admin.html", data)
}

func (a *App) handleAdminCategoriesSave(w http.ResponseWriter, r *http.Request) {
	sess, ok := a.requireAdmin(w, r)
	if !ok || !a.verifyAdminCSRF(w, r, sess) {
		return
	}
	id, _ := strconv.Atoi(r.FormValue("id"))
	name := r.FormValue("name")
	if id > 0 {
		if err := a.store.UpdateCategory(id, name); err != nil {
			a.adminRedirect(w, r, "/admin/categories", "", err.Error())
			return
		}
		a.adminRedirect(w, r, "/admin/categories", "分类名称已更新", "")
		return
	}
	cat, err := a.store.CreateCategory(name)
	if err != nil {
		a.adminRedirect(w, r, "/admin/categories", "", err.Error())
		return
	}
	a.adminRedirect(w, r, "/admin/categories", "新增分类「"+cat.Name+"」成功", "")
}

func (a *App) handleAdminCategoriesMove(w http.ResponseWriter, r *http.Request) {
	sess, ok := a.requireAdmin(w, r)
	if !ok || !a.verifyAdminCSRF(w, r, sess) {
		return
	}
	id, _ := strconv.Atoi(r.FormValue("id"))
	dir := strings.TrimSpace(r.FormValue("dir"))
	if err := a.store.MoveCategory(id, dir); err != nil {
		a.adminRedirect(w, r, "/admin/categories", "", err.Error())
		return
	}
	a.adminRedirect(w, r, "/admin/categories", "分类排序位置已更新并同步前后台", "")
}

func (a *App) handleAdminCategoriesReorderAPI(w http.ResponseWriter, r *http.Request) {
	sess, ok := a.requireAdmin(w, r)
	if !ok || !a.verifyAdminCSRF(w, r, sess) {
		return
	}
	ids := parseIDCSV(r.FormValue("ids"))
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	if len(ids) == 0 {
		w.WriteHeader(http.StatusBadRequest)
		_ = json.NewEncoder(w).Encode(map[string]any{"ok": false, "error": "缺少有效的分类 ID 序列"})
		return
	}
	if err := a.store.ReorderCategories(ids); err != nil {
		w.WriteHeader(http.StatusInternalServerError)
		_ = json.NewEncoder(w).Encode(map[string]any{"ok": false, "error": err.Error()})
		return
	}
	_ = json.NewEncoder(w).Encode(map[string]any{"ok": true})
}

func (a *App) handleAdminCategoriesDelete(w http.ResponseWriter, r *http.Request) {
	sess, ok := a.requireAdmin(w, r)
	if !ok || !a.verifyAdminCSRF(w, r, sess) {
		return
	}
	id, _ := strconv.Atoi(r.FormValue("id"))
	if err := a.store.DeleteCategory(id); err != nil {
		a.adminRedirect(w, r, "/admin/categories", "", err.Error())
		return
	}
	a.adminRedirect(w, r, "/admin/categories", "分类已删除", "")
}

func (a *App) handleAdminSubmissions(w http.ResponseWriter, r *http.Request) {
	sess, ok := a.requireAdmin(w, r)
	if !ok {
		return
	}
	data := a.baseAdminData(r, sess, "submissions", "收录审核 - 技术导航后台")
	data.Submissions = a.store.Submissions()
	a.renderAdmin(w, "admin.html", data)
}

func (a *App) handleAdminSubmissionsApprove(w http.ResponseWriter, r *http.Request) {
	sess, ok := a.requireAdmin(w, r)
	if !ok || !a.verifyAdminCSRF(w, r, sess) {
		return
	}
	subID, _ := strconv.Atoi(r.FormValue("id"))
	catID, _ := strconv.Atoi(r.FormValue("category_id"))
	sec := r.FormValue("section")
	site, err := a.store.ApproveSubmission(subID, catID, sec)
	if err != nil {
		a.adminRedirect(w, r, "/admin/submissions", "", err.Error())
		return
	}
	a.adminRedirect(w, r, "/admin/submissions", "已通过并正式收录站点「"+site.Name+"」", "")
}

func (a *App) handleAdminSubmissionsReject(w http.ResponseWriter, r *http.Request) {
	sess, ok := a.requireAdmin(w, r)
	if !ok || !a.verifyAdminCSRF(w, r, sess) {
		return
	}
	subID, _ := strconv.Atoi(r.FormValue("id"))
	if err := a.store.RejectSubmission(subID); err != nil {
		a.adminRedirect(w, r, "/admin/submissions", "", err.Error())
		return
	}
	a.adminRedirect(w, r, "/admin/submissions", "已标记为已拒绝", "")
}

func (a *App) handleAdminSubmissionsDelete(w http.ResponseWriter, r *http.Request) {
	sess, ok := a.requireAdmin(w, r)
	if !ok || !a.verifyAdminCSRF(w, r, sess) {
		return
	}
	subID, _ := strconv.Atoi(r.FormValue("id"))
	if err := a.store.DeleteSubmission(subID); err != nil {
		a.adminRedirect(w, r, "/admin/submissions", "", err.Error())
		return
	}
	a.adminRedirect(w, r, "/admin/submissions", "申请记录已删除", "")
}

func (a *App) handleAdminContent(w http.ResponseWriter, r *http.Request) {
	sess, ok := a.requireAdmin(w, r)
	if !ok {
		return
	}
	data := a.baseAdminData(r, sess, "content", "文章与软件管理 - 技术导航后台")
	data.Articles = a.store.Articles(0)
	data.Softwares = a.store.Softwares()
	data.ResourceChannels = a.store.ResourceChannels()
	if editChID, _ := strconv.Atoi(r.URL.Query().Get("edit_ch")); editChID > 0 {
		if ch, found := a.store.ResourceChannelByID(editChID); found {
			data.EditChannel = &ch
		}
	}
	if editArtID, _ := strconv.Atoi(r.URL.Query().Get("edit_art")); editArtID > 0 {
		if art, found := a.store.ArticleByID(0, editArtID); found {
			// 编辑第三方采集文章时，若尚未缓存本地镜像正文，自动按需抓取一次供后台直接图文排版修改
			if art.ExternalURL != "" && art.ContentHTML == "" && art.Content == "" && isSafeHTTPURL(art.ExternalURL) && a.crawler != nil {
				ctx, cancel := context.WithTimeout(r.Context(), 10*time.Second)
				summary, safeHTML, ferr := a.crawler.FetchArticleLocalMirror(ctx, art, a.media)
				cancel()
				if ferr == nil && safeHTML != "" {
					if updated, saved, err2 := a.store.SaveArticleSnapshot(art.ID, summary, safeHTML); err2 == nil && saved {
						art = updated
					} else {
						art.Summary = summary
						art.ContentHTML = safeHTML
					}
				}
			}
			data.EditArticle = &art
			if art.ContentHTML != "" {
				data.EditArticleBody = art.ContentHTML
			} else if strings.TrimSpace(art.Content) != "" {
				var sb strings.Builder
				for _, line := range strings.Split(art.Content, "\n") {
					line = strings.TrimSpace(line)
					if line != "" {
						sb.WriteString("<p>")
						sb.WriteString(template.HTMLEscapeString(line))
						sb.WriteString("</p>")
					}
				}
				data.EditArticleBody = sb.String()
			}
		}
	}
	a.renderAdmin(w, "admin.html", data)
}

func (a *App) handleAdminArticlesSave(w http.ResponseWriter, r *http.Request) {
	sess, ok := a.requireAdmin(w, r)
	if !ok || !a.verifyAdminCSRF(w, r, sess) {
		return
	}
	id, _ := strconv.Atoi(r.FormValue("id"))
	kind, _ := strconv.Atoi(r.FormValue("kind"))
	views, _ := strconv.Atoi(r.FormValue("views"))
	extURL := strings.TrimSpace(r.FormValue("external_url"))
	if id > 0 {
		art, err := a.store.UpdateArticle(
			id,
			kind,
			r.FormValue("source_name"),
			r.FormValue("badge"),
			r.FormValue("title"),
			r.FormValue("summary"),
			r.FormValue("content"),
			r.FormValue("content_html"),
			extURL,
			views,
		)
		if err != nil {
			a.adminRedirect(w, r, "/admin/content?edit_art="+strconv.Itoa(id), "", err.Error())
			return
		}
		a.adminRedirect(w, r, "/admin/content", "文章「"+art.Title+"」已保存修改", "")
		return
	}
	art, err := a.store.AddArticleWithOptions(
		kind,
		r.FormValue("source_name"),
		r.FormValue("badge"),
		r.FormValue("title"),
		r.FormValue("summary"),
		r.FormValue("content"),
		r.FormValue("content_html"),
		views,
	)
	if err != nil {
		a.adminRedirect(w, r, "/admin/content", "", err.Error())
		return
	}
	if extURL != "" && isSafeHTTPURL(extURL) {
		_, _ = a.store.UpdateArticle(art.ID, art.Kind, art.SourceName, art.Badge, art.Title, art.Summary, art.Content, art.ContentHTML, extURL, art.Views)
	}
	a.adminRedirect(w, r, "/admin/content", "文章「"+art.Title+"」发布成功", "")
}

func (a *App) handleAdminArticleViewsSave(w http.ResponseWriter, r *http.Request) {
	sess, ok := a.requireAdmin(w, r)
	if !ok || !a.verifyAdminCSRF(w, r, sess) {
		return
	}
	id, _ := strconv.Atoi(r.FormValue("id"))
	views, _ := strconv.Atoi(r.FormValue("views"))
	if err := a.store.UpdateArticleViews(id, views); err != nil {
		a.adminRedirect(w, r, "/admin/content", "", err.Error())
		return
	}
	a.adminRedirect(w, r, "/admin/content", "文章点击量已更新", "")
}

func (a *App) handleAdminArticlesDelete(w http.ResponseWriter, r *http.Request) {
	sess, ok := a.requireAdmin(w, r)
	if !ok || !a.verifyAdminCSRF(w, r, sess) {
		return
	}
	id, _ := strconv.Atoi(r.FormValue("id"))
	if err := a.store.DeleteArticle(id); err != nil {
		a.adminRedirect(w, r, "/admin/content", "", err.Error())
		return
	}
	a.adminRedirect(w, r, "/admin/content", "文章已删除", "")
}

func (a *App) handleAdminArticlesBatchDelete(w http.ResponseWriter, r *http.Request) {
	sess, ok := a.requireAdmin(w, r)
	if !ok || !a.verifyAdminCSRF(w, r, sess) {
		return
	}
	var ids []int
	for _, raw := range r.Form["ids"] {
		ids = append(ids, parseIDCSV(raw)...)
	}
	deleted, err := a.store.DeleteArticlesBatch(ids)
	if err != nil {
		a.adminRedirect(w, r, "/admin/content", "", err.Error())
		return
	}
	a.adminRedirect(w, r, "/admin/content", fmt.Sprintf("已批量删除 %d 篇文章", deleted), "")
}

func (a *App) handleAdminSoftwaresSave(w http.ResponseWriter, r *http.Request) {
	sess, ok := a.requireAdmin(w, r)
	if !ok || !a.verifyAdminCSRF(w, r, sess) {
		return
	}
	sw, err := a.store.AddSoftware(
		r.FormValue("name"),
		r.FormValue("version"),
		r.FormValue("size"),
		r.FormValue("download_url"),
		r.FormValue("desc"),
		r.FormValue("icon_bg"),
		r.FormValue("channel"),
		r.FormValue("is_third_party"),
		r.FormValue("source_name"),
		r.FormValue("external_url"),
		r.FormValue("views"),
	)
	if err != nil {
		a.adminRedirect(w, r, "/admin/content", "", err.Error())
		return
	}
	a.adminRedirect(w, r, "/admin/content", "软件「"+sw.Name+"」已发布", "")
}

func (a *App) handleAdminSoftwareViewsSave(w http.ResponseWriter, r *http.Request) {
	sess, ok := a.requireAdmin(w, r)
	if !ok || !a.verifyAdminCSRF(w, r, sess) {
		return
	}
	id, _ := strconv.Atoi(r.FormValue("id"))
	views, _ := strconv.Atoi(r.FormValue("views"))
	if err := a.store.UpdateSoftwareViews(id, views); err != nil {
		a.adminRedirect(w, r, "/admin/content", "", err.Error())
		return
	}
	a.adminRedirect(w, r, "/admin/content", "软件点击量已更新", "")
}

func (a *App) handleAdminSoftwaresDelete(w http.ResponseWriter, r *http.Request) {
	sess, ok := a.requireAdmin(w, r)
	if !ok || !a.verifyAdminCSRF(w, r, sess) {
		return
	}
	id, _ := strconv.Atoi(r.FormValue("id"))
	if err := a.store.DeleteSoftware(id); err != nil {
		a.adminRedirect(w, r, "/admin/content", "", err.Error())
		return
	}
	a.adminRedirect(w, r, "/admin/content", "软件已删除", "")
}

func (a *App) handleAdminLinks(w http.ResponseWriter, r *http.Request) {
	sess, ok := a.requireAdmin(w, r)
	if !ok {
		return
	}
	data := a.baseAdminData(r, sess, "links", "友链与工具管理 - 技术导航后台")
	data.FriendLinks = a.store.FriendLinks()
	data.Tools = a.store.Tools()
	a.renderAdmin(w, "admin.html", data)
}

func (a *App) handleAdminLinksSave(w http.ResponseWriter, r *http.Request) {
	sess, ok := a.requireAdmin(w, r)
	if !ok || !a.verifyAdminCSRF(w, r, sess) {
		return
	}
	fl, err := a.store.AddFriendLink(r.FormValue("name"), r.FormValue("url"))
	if err != nil {
		a.adminRedirect(w, r, "/admin/links", "", err.Error())
		return
	}
	a.adminRedirect(w, r, "/admin/links", "友链「"+fl.Name+"」已添加", "")
}

func (a *App) handleAdminLinksDelete(w http.ResponseWriter, r *http.Request) {
	sess, ok := a.requireAdmin(w, r)
	if !ok || !a.verifyAdminCSRF(w, r, sess) {
		return
	}
	id, _ := strconv.Atoi(r.FormValue("id"))
	if err := a.store.DeleteFriendLink(id); err != nil {
		a.adminRedirect(w, r, "/admin/links", "", err.Error())
		return
	}
	a.adminRedirect(w, r, "/admin/links", "友链已删除", "")
}

func (a *App) handleAdminToolsSave(w http.ResponseWriter, r *http.Request) {
	sess, ok := a.requireAdmin(w, r)
	if !ok || !a.verifyAdminCSRF(w, r, sess) {
		return
	}
	saved, err := a.store.SaveTool(ToolItem{
		ID:        r.FormValue("id"),
		Name:      r.FormValue("name"),
		ShortName: r.FormValue("short_name"),
		URL:       r.FormValue("url"),
		IconURL:   r.FormValue("icon_url"),
		Desc:      r.FormValue("desc"),
	})
	if err != nil {
		a.adminRedirect(w, r, "/admin/links", "", err.Error())
		return
	}
	a.adminRedirect(w, r, "/admin/links", "工具「"+saved.Name+"」已保存", "")
}

func (a *App) handleAdminToolsDelete(w http.ResponseWriter, r *http.Request) {
	sess, ok := a.requireAdmin(w, r)
	if !ok || !a.verifyAdminCSRF(w, r, sess) {
		return
	}
	if err := a.store.DeleteTool(r.FormValue("id")); err != nil {
		a.adminRedirect(w, r, "/admin/links", "", err.Error())
		return
	}
	a.adminRedirect(w, r, "/admin/links", "在线工具已删除", "")
}

func (a *App) handleAdminFeedbacks(w http.ResponseWriter, r *http.Request) {
	sess, ok := a.requireAdmin(w, r)
	if !ok {
		return
	}
	data := a.baseAdminData(r, sess, "feedbacks", "意见反馈 - 技术导航后台")
	data.Feedbacks = a.store.Feedbacks()
	a.renderAdmin(w, "admin.html", data)
}

func (a *App) handleAdminFeedbacksDelete(w http.ResponseWriter, r *http.Request) {
	sess, ok := a.requireAdmin(w, r)
	if !ok || !a.verifyAdminCSRF(w, r, sess) {
		return
	}
	id, _ := strconv.Atoi(r.FormValue("id"))
	if err := a.store.DeleteFeedback(id); err != nil {
		a.adminRedirect(w, r, "/admin/feedbacks", "", err.Error())
		return
	}
	a.adminRedirect(w, r, "/admin/feedbacks", "反馈已删除", "")
}

func (a *App) handleAdminSettings(w http.ResponseWriter, r *http.Request) {
	sess, ok := a.requireAdmin(w, r)
	if !ok {
		return
	}
	data := a.baseAdminData(r, sess, "settings", "系统设置 - 技术导航后台")
	data.R2HasSecret = data.Settings.R2.SecretAccessKey != ""
	if a.sitemap != nil {
		data.SitemapInfo = a.sitemap.Status()
	}
	if a.monitor != nil {
		data.MonitorStatus = a.monitor.Status()
	}
	a.renderAdmin(w, "admin.html", data)
}

func (a *App) handleAdminMonitor(w http.ResponseWriter, r *http.Request) {
	sess, ok := a.requireAdmin(w, r)
	if !ok {
		return
	}
	data := a.baseAdminData(r, sess, "monitor", "链接存活与 SEO 元信息监控 - 技术导航后台")
	if a.monitor != nil {
		data.MonitorStatus = a.monitor.Status()
	}
	catID, _ := strconv.Atoi(r.URL.Query().Get("cat"))
	statusFilter := strings.TrimSpace(r.URL.Query().Get("status"))
	q := strings.TrimSpace(r.URL.Query().Get("q"))

	const perPage = 80
	page := max(1, num(r.URL.Query().Get("page")))
	paged, total := a.store.sitePage(catID, q, "", page, perPage, statusFilter)
	totalPages := max(1, (total+perPage-1)/perPage)
	page = min(page, totalPages)
	data.FilterCat = catID
	data.MonitorFilter = statusFilter
	data.Query = q
	data.MonitorSites = paged
	data.MonitorTotal = total
	data.MonitorPage = page
	data.MonitorTotalPages = totalPages
	a.renderAdmin(w, "admin.html", data)
}

func (a *App) handleAdminMonitorRun(w http.ResponseWriter, r *http.Request) {
	sess, ok := a.requireAdmin(w, r)
	if !ok || !a.verifyAdminCSRF(w, r, sess) {
		return
	}
	mode := strings.TrimSpace(r.FormValue("mode"))
	catID, _ := strconv.Atoi(strings.TrimSpace(r.FormValue("cat")))
	ret := "/admin/monitor"
	if strings.TrimSpace(r.FormValue("return_to")) == "settings" {
		ret = "/admin/settings"
	}
	if a.monitor == nil {
		a.adminRedirect(w, r, ret, "", "监控服务未初始化")
		return
	}
	n, err := a.monitor.StartBatchTask(mode, catID, nil)
	if err != nil {
		a.adminRedirect(w, r, ret, "", err.Error())
		return
	}
	a.adminRedirect(w, r, ret, fmt.Sprintf("已启动后台监控/抓取任务（共 %d 个站点），请稍后刷新查看结果", n), "")
}

func (a *App) handleAdminMonitorSettingsSave(w http.ResponseWriter, r *http.Request) {
	sess, ok := a.requireAdmin(w, r)
	if !ok || !a.verifyAdminCSRF(w, r, sess) {
		return
	}
	enabled := r.FormValue("monitor_enabled") == "1" || r.FormValue("monitor_enabled") == "on"
	autoMeta := r.FormValue("monitor_auto_meta") == "1" || r.FormValue("monitor_auto_meta") == "on"
	interval, _ := strconv.Atoi(strings.TrimSpace(r.FormValue("monitor_interval_min")))
	if err := a.store.UpdateMonitorSettings(enabled, interval, autoMeta); err != nil {
		a.adminRedirect(w, r, "/admin/settings", "", err.Error())
		return
	}
	a.adminRedirect(w, r, "/admin/settings", "链接监控与 SEO 抓取配置已保存", "")
}

func (a *App) handleAdminMonitorStatusAPI(w http.ResponseWriter, r *http.Request) {
	if _, ok := a.requireAdmin(w, r); !ok {
		return
	}
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	if a.monitor == nil {
		_ = json.NewEncoder(w).Encode(MonitorStatus{})
		return
	}
	_ = json.NewEncoder(w).Encode(a.monitor.Status())
}

func (a *App) handleAdminPages(w http.ResponseWriter, r *http.Request) {
	sess, ok := a.requireAdmin(w, r)
	if !ok {
		return
	}
	data := a.baseAdminData(r, sess, "pages", "运营位与单页管理 - 技术导航后台")
	data.GoldSlotSites = a.store.SitesByHomeSlot("gold")
	data.TopSlotSites = a.store.SitesByHomeSlot("top")
	data.FeaturedSlotSites = a.store.SitesByHomeSlot("featured")
	data.QuickSlotSites = a.store.SitesByHomeSlot("quick")
	activeSlot := strings.TrimSpace(r.URL.Query().Get("slot"))
	if !isValidHomeSlot(activeSlot) {
		activeSlot = "gold"
	}
	data.ActiveHomeSlot = activeSlot

	var customSpots []GoldSpotItem
	for _, sp := range data.Settings.GoldSpots {
		if sp.SiteID == 0 {
			customSpots = append(customSpots, sp)
		}
	}
	for len(customSpots) < 6 {
		customSpots = append(customSpots, GoldSpotItem{})
	}
	banners := append([]HomeBanner(nil), data.Settings.HomeBanners...)
	styles := []string{"blue", "center", "red"}
	for len(banners) < 3 {
		banners = append(banners, HomeBanner{LinkURL: "/ad.html", Style: styles[len(banners)%3]})
	}
	data.GoldSpotsForm = customSpots[:6]
	data.HomeBannersForm = banners[:3]
	a.renderAdmin(w, "admin.html", data)
}

func (a *App) handleAdminSitesSearchAPI(w http.ResponseWriter, r *http.Request) {
	if _, ok := a.requireAdmin(w, r); !ok {
		return
	}
	catID, _ := strconv.Atoi(strings.TrimSpace(r.URL.Query().Get("cat")))
	q := strings.TrimSpace(r.URL.Query().Get("q"))
	all, _ := a.store.sitePage(catID, q, "", 1, 30)
	cats := a.store.Categories()
	catNames := make(map[int]string, len(cats))
	for _, c := range cats {
		catNames[c.ID] = c.Name
	}
	type searchRow struct {
		ID           int      `json:"id"`
		Name         string   `json:"name"`
		URL          string   `json:"url"`
		CategoryName string   `json:"category_name"`
		IconURL      string   `json:"icon_url"`
		FallbackIcon string   `json:"fallback_icon"`
		HomeSlots    []string `json:"home_slots"`
	}
	items := make([]searchRow, 0, len(all))
	for _, s := range all {
		ico := fmt.Sprintf("/favicon/%d", s.ID)
		if isSafeHTTPURL(s.IconURL) {
			ico = s.IconURL
		}
		items = append(items, searchRow{
			ID:           s.ID,
			Name:         s.Name,
			URL:          s.URL,
			CategoryName: catNames[s.CategoryID],
			IconURL:      ico,
			FallbackIcon: textIconPath(firstShortLabel(s.IconText, firstShortLabel(s.Name, "站")), s.IconBg),
			HomeSlots:    s.HomeSlots,
		})
	}
	writeJSON(w, http.StatusOK, map[string]any{"ok": true, "items": items})
}

func (a *App) handleAdminHomeSlotsAdd(w http.ResponseWriter, r *http.Request) {
	sess, ok := a.requireAdmin(w, r)
	if !ok || !a.verifyAdminCSRF(w, r, sess) {
		return
	}
	slot := strings.TrimSpace(r.FormValue("slot"))
	siteID, _ := strconv.Atoi(strings.TrimSpace(r.FormValue("site_id")))
	ret := "/admin/pages?slot=" + url.QueryEscape(slot)
	if err := a.store.AddSiteToHomeSlot(siteID, slot); err != nil {
		a.adminRedirect(w, r, ret, "", err.Error())
		return
	}
	a.adminRedirect(w, r, ret, "已加入该首页推荐位（原普通分类与榜单继续保留）", "")
}

func (a *App) handleAdminHomeSlotsRemove(w http.ResponseWriter, r *http.Request) {
	sess, ok := a.requireAdmin(w, r)
	if !ok || !a.verifyAdminCSRF(w, r, sess) {
		return
	}
	slot := strings.TrimSpace(r.FormValue("slot"))
	siteID, _ := strconv.Atoi(strings.TrimSpace(r.FormValue("site_id")))
	ret := "/admin/pages?slot=" + url.QueryEscape(slot)
	if err := a.store.RemoveSiteFromHomeSlot(siteID, slot); err != nil {
		a.adminRedirect(w, r, ret, "", err.Error())
		return
	}
	a.adminRedirect(w, r, ret, "已取消在该推荐位显示（普通分类与榜单仍完整保留）", "")
}

func (a *App) handleAdminHomeSlotsMove(w http.ResponseWriter, r *http.Request) {
	sess, ok := a.requireAdmin(w, r)
	if !ok || !a.verifyAdminCSRF(w, r, sess) {
		return
	}
	slot := strings.TrimSpace(r.FormValue("slot"))
	siteID, _ := strconv.Atoi(strings.TrimSpace(r.FormValue("site_id")))
	dir := strings.TrimSpace(r.FormValue("dir"))
	ret := "/admin/pages?slot=" + url.QueryEscape(slot)
	if err := a.store.MoveSiteInHomeSlot(siteID, slot, dir); err != nil {
		a.adminRedirect(w, r, ret, "", err.Error())
		return
	}
	a.adminRedirect(w, r, ret, "推荐位排序已更新并同步首页", "")
}

func (a *App) handleAdminHomeSlotsResetSort(w http.ResponseWriter, r *http.Request) {
	sess, ok := a.requireAdmin(w, r)
	if !ok || !a.verifyAdminCSRF(w, r, sess) {
		return
	}
	slot := strings.TrimSpace(r.FormValue("slot"))
	ret := "/admin/pages?slot=" + url.QueryEscape(slot)
	n, err := a.store.ResetHomeSlotSort(slot)
	if err != nil {
		a.adminRedirect(w, r, ret, "", err.Error())
		return
	}
	a.adminRedirect(w, r, ret, fmt.Sprintf("已恢复该推荐位 %d 个站点的默认权重排序", n), "")
}

func (a *App) handleAdminHomeSlotsReorderAPI(w http.ResponseWriter, r *http.Request) {
	sess, ok := a.requireAdmin(w, r)
	if !ok || !a.verifyAdminCSRF(w, r, sess) {
		return
	}
	slot := strings.TrimSpace(r.FormValue("slot"))
	ids := parseIDCSV(r.FormValue("ids"))
	offset, _ := strconv.Atoi(strings.TrimSpace(r.FormValue("offset")))
	if offset < 0 {
		offset = 0
	}
	if !isValidHomeSlot(slot) || len(ids) == 0 {
		writeJSON(w, http.StatusBadRequest, map[string]any{"ok": false, "error": "推荐位或站点 ID 序列无效"})
		return
	}
	if err := a.store.ReorderHomeSlotSites(slot, ids, offset); err != nil {
		writeJSON(w, http.StatusInternalServerError, map[string]any{"ok": false, "error": err.Error()})
		return
	}
	orders := make(map[string]int, len(ids))
	for i, id := range ids {
		orders[strconv.Itoa(id)] = offset + i + 1
	}
	writeJSON(w, http.StatusOK, map[string]any{"ok": true, "orders": orders})
}

func (a *App) handleAdminPromoSave(w http.ResponseWriter, r *http.Request) {
	sess, ok := a.requireAdmin(w, r)
	if !ok || !a.verifyAdminCSRF(w, r, sess) {
		return
	}
	sNames := r.Form["spot_name"]
	sDescs := r.Form["spot_desc"]
	sURLs := r.Form["spot_url"]
	sIcons := r.Form["spot_icon"]
	sIDs := r.Form["spot_site_id"]
	var spots []GoldSpotItem
	for i := 0; i < len(sNames) && i < len(sURLs); i++ {
		desc := ""
		if i < len(sDescs) {
			desc = sDescs[i]
		}
		ico := ""
		if i < len(sIcons) {
			ico = sIcons[i]
		}
		sid := 0
		if i < len(sIDs) {
			sid, _ = strconv.Atoi(sIDs[i])
		}
		spots = append(spots, GoldSpotItem{
			Name:    sNames[i],
			Desc:    desc,
			URL:     sURLs[i],
			IconURL: ico,
			SiteID:  sid,
		})
	}

	bImgs := r.Form["banner_image"]
	bLinks := r.Form["banner_link"]
	bTitles := r.Form["banner_title"]
	bSubs := r.Form["banner_subtitle"]
	bTags := r.Form["banner_tag"]
	bStyles := r.Form["banner_style"]
	bNewTabs := r.Form["banner_newtab"]
	var banners []HomeBanner
	for i := 0; i < 3 && i < len(bLinks); i++ {
		get := func(arr []string) string {
			if i < len(arr) {
				return arr[i]
			}
			return ""
		}
		nt := get(bNewTabs) == "1" || get(bNewTabs) == "true"
		banners = append(banners, HomeBanner{
			ImageURL: get(bImgs),
			LinkURL:  get(bLinks),
			Title:    get(bTitles),
			SubTitle: get(bSubs),
			Tag:      get(bTags),
			Style:    get(bStyles),
			NewTab:   nt,
		})
	}

	if err := a.store.UpdateHomePromo(
		r.FormValue("gold_spot_label"),
		r.FormValue("gold_spot_action_text"),
		r.FormValue("gold_spot_action_url"),
		spots,
		banners,
	); err != nil {
		a.adminRedirect(w, r, "/admin/pages", "", err.Error())
		return
	}
	a.adminRedirect(w, r, "/admin/pages", "首页黄金推荐位与三列广告位配置已保存并生效", "")
}

func (a *App) handleAdminSinglePagesSave(w http.ResponseWriter, r *http.Request) {
	sess, ok := a.requireAdmin(w, r)
	if !ok || !a.verifyAdminCSRF(w, r, sess) {
		return
	}
	err := a.store.UpdateSinglePages(SinglePageConfig{
		BannerText:    r.FormValue("banner_text"),
		AboutHTML:     r.FormValue("about_html"),
		AdHTML:        r.FormValue("ad_html"),
		SendIntroHTML: r.FormValue("send_intro_html"),
		IdeaIntroHTML: r.FormValue("idea_intro_html"),
		RulesTitle:    r.FormValue("rules_title"),
		RulesHTML:     r.FormValue("rules_html"),
	})
	if err != nil {
		a.adminRedirect(w, r, "/admin/pages", "", err.Error())
		return
	}
	a.adminRedirect(w, r, "/admin/pages", "单页图文内容与右侧收录条件已保存并立即生效", "")
}

func (a *App) handleAdminSitemapSave(w http.ResponseWriter, r *http.Request) {
	sess, ok := a.requireAdmin(w, r)
	if !ok || !a.verifyAdminCSRF(w, r, sess) {
		return
	}
	intervalMin, _ := strconv.Atoi(r.FormValue("sitemap_interval_min"))
	if err := a.store.UpdateSitemapConfig(intervalMin, r.FormValue("sitemap_base_url")); err != nil {
		a.adminRedirect(w, r, "/admin/settings", "", err.Error())
		return
	}
	if a.sitemap != nil {
		_, _, _ = a.sitemap.RebuildNow("")
	}
	a.adminRedirect(w, r, "/admin/settings", "网站地图定时更新配置已保存并立即重建", "")
}

func (a *App) handleAdminSitemapRebuild(w http.ResponseWriter, r *http.Request) {
	sess, ok := a.requireAdmin(w, r)
	if !ok || !a.verifyAdminCSRF(w, r, sess) {
		return
	}
	if a.sitemap == nil {
		a.adminRedirect(w, r, "/admin/settings", "", "网站地图服务未初始化")
		return
	}
	cnt, _, err := a.sitemap.RebuildNow("")
	if err != nil {
		a.adminRedirect(w, r, "/admin/settings", "", err.Error())
		return
	}
	a.adminRedirect(w, r, "/admin/settings", fmt.Sprintf("网站地图已重建完成，共收录 %d 条链接", cnt), "")
}

func (a *App) handleAdminSettingsSave(w http.ResponseWriter, r *http.Request) {
	sess, ok := a.requireAdmin(w, r)
	if !ok || !a.verifyAdminCSRF(w, r, sess) {
		return
	}
	err := a.store.UpdateSettings(
		r.FormValue("site_title"),
		r.FormValue("description"),
		r.FormValue("keywords"),
		r.FormValue("contact_qq"),
		r.FormValue("icp"),
		r.FormValue("copyright"),
	)
	if err != nil {
		a.adminRedirect(w, r, "/admin/settings", "", err.Error())
		return
	}
	a.adminRedirect(w, r, "/admin/settings", "全站配置已保存并立即生效", "")
}

func (a *App) handleAdminPasswordSave(w http.ResponseWriter, r *http.Request) {
	sess, ok := a.requireAdmin(w, r)
	if !ok || !a.verifyAdminCSRF(w, r, sess) {
		return
	}
	err := a.store.UpdateAdminPassword(r.FormValue("old_password"), r.FormValue("new_password"))
	if err != nil {
		a.adminRedirect(w, r, "/admin/settings", "", err.Error())
		return
	}
	a.adminRedirect(w, r, "/admin/settings", "管理员密码已修改", "")
}

func (a *App) handleAdminPathSave(w http.ResponseWriter, r *http.Request) {
	sess, ok := a.requireAdmin(w, r)
	if !ok || !a.verifyAdminCSRF(w, r, sess) {
		return
	}
	hideFooter := r.FormValue("hide_footer") == "1" || r.FormValue("hide_footer") == "on"
	oldPath, newPath, err := a.store.UpdateAdminPath(r.FormValue("admin_path"), hideFooter)
	if err != nil {
		a.adminRedirect(w, r, "/admin/settings", "", err.Error())
		return
	}
	if oldPath != newPath {
		if c, err := r.Cookie("dhz_admin_sid"); err == nil && c.Value != "" {
			http.SetCookie(w, &http.Cookie{
				Name:     "dhz_admin_sid",
				Value:    "",
				Path:     oldPath,
				HttpOnly: true,
				MaxAge:   -1,
			})
			http.SetCookie(w, &http.Cookie{
				Name:     "dhz_admin_sid",
				Value:    c.Value,
				Path:     newPath,
				HttpOnly: true,
				SameSite: http.SameSiteLaxMode,
				MaxAge:   12 * 3600,
			})
		}
	}
	a.adminRedirect(w, r, "/admin/settings", "后台登录目录已切换为 "+newPath+"（原入口已返回 404）", "")
}

func (a *App) handleAdminFooterSave(w http.ResponseWriter, r *http.Request) {
	sess, ok := a.requireAdmin(w, r)
	if !ok || !a.verifyAdminCSRF(w, r, sess) {
		return
	}
	names := r.Form["footer_name"]
	urls := r.Form["footer_url"]
	newTabs := r.Form["footer_newtab"]
	var links []FooterLink
	for i := 0; i < len(names) && i < len(urls); i++ {
		nt := false
		if i < len(newTabs) && (newTabs[i] == "1" || newTabs[i] == "true" || newTabs[i] == "on") {
			nt = true
		}
		links = append(links, FooterLink{
			Name:   names[i],
			URL:    urls[i],
			NewTab: nt,
		})
	}
	err := a.store.UpdateFooter(
		r.FormValue("copyright"),
		r.FormValue("icp"),
		r.FormValue("icp_url"),
		r.FormValue("footer_disclaimer"),
		links,
	)
	if err != nil {
		a.adminRedirect(w, r, "/admin/settings", "", err.Error())
		return
	}
	a.adminRedirect(w, r, "/admin/settings", "底部页脚配置已保存并全站生效", "")
}

func (a *App) handleAdminR2Save(w http.ResponseWriter, r *http.Request) {
	sess, ok := a.requireAdmin(w, r)
	if !ok || !a.verifyAdminCSRF(w, r, sess) {
		return
	}
	enabled := r.FormValue("r2_enabled") == "1" || r.FormValue("r2_enabled") == "on"
	cfg := R2Config{
		DetailMode: r.FormValue("detail_mode"), BannerMode: r.FormValue("banner_mode"),
		ArticleMode: r.FormValue("article_mode"), PageMode: r.FormValue("page_mode"),
		Enabled:         enabled,
		AccountID:       r.FormValue("account_id"),
		Endpoint:        r.FormValue("endpoint"),
		Bucket:          r.FormValue("bucket"),
		AccessKeyID:     r.FormValue("access_key_id"),
		SecretAccessKey: r.FormValue("secret_access_key"),
		PublicBaseURL:   r.FormValue("public_base_url"),
		KeyPrefix:       r.FormValue("key_prefix"),
		APIToken:        r.FormValue("api_token"),
	}
	if err := a.store.UpdateR2Config(cfg); err != nil {
		a.adminRedirect(w, r, "/admin/settings", "", err.Error())
		return
	}
	a.adminRedirect(w, r, "/admin/settings", "Cloudflare R2 对象存储配置已保存", "")
}

func (a *App) handleAdminR2Upload(w http.ResponseWriter, r *http.Request) {
	// 支持后台 Session+CSRF 或 Header Bearer APIToken 两种鉴权方式
	r2Token := strings.TrimSpace(a.store.Settings().R2.APIToken)
	authBearer := strings.TrimSpace(strings.TrimPrefix(r.Header.Get("Authorization"), "Bearer"))
	authedByToken := r2Token != "" && authBearer != "" && subtle.ConstantTimeCompare([]byte(authBearer), []byte(r2Token)) == 1

	ct := strings.ToLower(r.Header.Get("Content-Type"))
	isMultipart := strings.HasPrefix(ct, "multipart/form-data")

	if !authedByToken {
		sess, ok := a.requireAdmin(w, r)
		if !ok {
			return
		}
		if isMultipart {
			r.Body = http.MaxBytesReader(w, r.Body, maxMediaUploadBytes+256*1024)
			if err := r.ParseMultipartForm(maxMediaUploadBytes); err != nil {
				writeJSON(w, http.StatusBadRequest, map[string]any{"ok": false, "error": "上传内容超过 8MB 或格式无效"})
				return
			}
			if subtle.ConstantTimeCompare([]byte(r.FormValue("csrf_token")), []byte(sess.CSRFToken)) != 1 {
				writeJSON(w, http.StatusForbidden, map[string]any{"ok": false, "error": "CSRF 校验失败"})
				return
			}
		} else {
			if !a.verifyAdminCSRF(w, r, sess) {
				return
			}
		}
	} else if isMultipart {
		r.Body = http.MaxBytesReader(w, r.Body, maxMediaUploadBytes+256*1024)
		if err := r.ParseMultipartForm(maxMediaUploadBytes); err != nil {
			writeJSON(w, http.StatusBadRequest, map[string]any{"ok": false, "error": "上传内容超过 8MB 或格式无效"})
			return
		}
	} else {
		r.Body = http.MaxBytesReader(w, r.Body, 128*1024)
		_ = r.ParseForm()
	}

	ctx, cancel := context.WithTimeout(r.Context(), 20*time.Second)
	defer cancel()

	cfg := a.store.Settings().R2
	mode := map[string]string{"detail": cfg.DetailMode, "banner": cfg.BannerMode, "article": cfg.ArticleMode, "page": cfg.PageMode}[r.FormValue("module")]
	ctx = context.WithValue(ctx, imagePolicy{}, mode)
	// 1. 远程图片 URL 自动转存
	if imgURL := strings.TrimSpace(r.FormValue("image_url")); imgURL != "" {
		res, err := a.media.MirrorImageURL(ctx, imgURL, r.FormValue("referer"))
		if err != nil {
			writeJSON(w, http.StatusBadRequest, map[string]any{"ok": false, "error": err.Error()})
			return
		}
		respMap := map[string]any{
			"ok":           true,
			"storage":      res.Storage,
			"key":          res.Key,
			"url":          res.URL,
			"size":         res.Size,
			"content_type": res.ContentType,
		}
		if res.R2Error != "" {
			respMap["r2_error"] = res.R2Error
		}
		writeJSON(w, http.StatusOK, respMap)
		return
	}

	// 2. Multipart 本地图片文件上传
	if isMultipart {
		file, _, err := r.FormFile("file")
		if err != nil {
			writeJSON(w, http.StatusBadRequest, map[string]any{"ok": false, "error": "请选择要上传的图片文件 (field=file)"})
			return
		}
		defer file.Close()
		data, err := io.ReadAll(io.LimitReader(file, maxMediaUploadBytes+1))
		if err != nil {
			writeJSON(w, http.StatusBadRequest, map[string]any{"ok": false, "error": "读取图片流失败"})
			return
		}
		res, err := a.media.UploadBytes(ctx, data, "")
		if err != nil {
			writeJSON(w, http.StatusBadRequest, map[string]any{"ok": false, "error": err.Error()})
			return
		}
		respMap := map[string]any{
			"ok":           true,
			"storage":      res.Storage,
			"key":          res.Key,
			"url":          res.URL,
			"size":         res.Size,
			"content_type": res.ContentType,
		}
		if res.R2Error != "" {
			respMap["r2_error"] = res.R2Error
		}
		writeJSON(w, http.StatusOK, respMap)
		return
	}

	writeJSON(w, http.StatusBadRequest, map[string]any{"ok": false, "error": "请提供 multipart 文件 (file) 或远程图片参数 (image_url)"})
}

func writeJSON(w http.ResponseWriter, code int, payload any) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.WriteHeader(code)
	_ = json.NewEncoder(w).Encode(payload)
}

func (a *App) handleAdminChannelsSave(w http.ResponseWriter, r *http.Request) {
	sess, ok := a.requireAdmin(w, r)
	if !ok || !a.verifyAdminCSRF(w, r, sess) {
		return
	}
	id, _ := strconv.Atoi(r.FormValue("id"))
	ch, err := a.store.SaveResourceChannel(ResourceChannel{
		ID:        id,
		Name:      r.FormValue("name"),
		Mode:      r.FormValue("mode"),
		Scope:     r.FormValue("scope"),
		Badge:     r.FormValue("badge"),
		SourceURL: r.FormValue("source_url"),
		IconURL:   strings.TrimSpace(r.FormValue("icon_url")),
	})
	if err != nil {
		a.adminRedirect(w, r, "/admin/content", "", err.Error())
		return
	}
	// 若添加第三方文章目录且填写了采集地址，仅在无同名抓取源时自动创建 auto 抓取信源
	if id == 0 && ch.Scope == "article" && ch.Mode == "third_party" && ch.SourceURL != "" {
		if _, exists := a.store.CrawlSourceByName(ch.Name); !exists {
			_, _ = a.store.SaveCrawlSource(CrawlSource{
				Name:        ch.Name,
				Kind:        "auto",
				URL:         ch.SourceURL,
				TargetKind:  3,
				Badge:       ch.Badge,
				IntervalMin: 30,
				MaxItems:    15,
				Enabled:     true,
				IconURL:     ch.IconURL,
			})
		}
	}
	if ch.IconURL == "" && isSafeHTTPURL(ch.SourceURL) {
		go func(chID int, target string) {
			if remoteURL, _, ferr := a.favicon.ResolveRemoteIconURL(target, false); ferr == nil && isSafeHTTPURL(remoteURL) {
				_ = a.store.UpdateResourceChannelIconURL(chID, remoteURL)
			}
		}(ch.ID, ch.SourceURL)
	}
	a.adminRedirect(w, r, "/admin/content", "目录「"+ch.Name+"」已保存", "")
}

func (a *App) handleAdminChannelsDelete(w http.ResponseWriter, r *http.Request) {
	sess, ok := a.requireAdmin(w, r)
	if !ok || !a.verifyAdminCSRF(w, r, sess) {
		return
	}
	id, _ := strconv.Atoi(r.FormValue("id"))
	name, pausedSource, err := a.store.DeleteResourceChannelWithInfo(id)
	if err != nil {
		a.adminRedirect(w, r, "/admin/content", "", err.Error())
		return
	}
	msg := "目录「" + name + "」已删除"
	if pausedSource {
		msg += "（已同步暂停同名自动抓取源，前后台左栏均已移除）"
	}
	a.adminRedirect(w, r, "/admin/content", msg, "")
}

func (a *App) handleAdminChannelsRefreshIcon(w http.ResponseWriter, r *http.Request) {
	sess, ok := a.requireAdmin(w, r)
	if !ok || !a.verifyAdminCSRF(w, r, sess) {
		return
	}
	id, _ := strconv.Atoi(r.FormValue("id"))
	ch, found := a.store.ResourceChannelByID(id)
	if !found {
		a.adminRedirect(w, r, "/admin/content", "", "目录不存在")
		return
	}
	targetURL := ch.SourceURL
	if targetURL == "" {
		if src, ok2 := a.store.CrawlSourceByName(ch.Name); ok2 {
			targetURL = src.URL
		}
	}
	if !isSafeHTTPURL(targetURL) {
		a.adminRedirect(w, r, "/admin/content", "", "目录「"+ch.Name+"」尚未填写采集/来源网址，无法自动抓取 ICO")
		return
	}
	remoteURL, _, err := a.favicon.ResolveRemoteIconURL(targetURL, true)
	if err != nil {
		_ = a.store.UpdateResourceChannelIconURL(id, "")
		a.adminRedirect(w, r, "/admin/content", "未能从「"+ch.Name+"」获取到远程 ICO，将自动显示短字图标", "")
		return
	}
	if err := a.store.UpdateResourceChannelIconURL(id, remoteURL); err != nil {
		a.adminRedirect(w, r, "/admin/content", "", err.Error())
		return
	}
	a.adminRedirect(w, r, "/admin/content", "已获取目录「"+ch.Name+"」的远程 ICO 地址（直接复用对方图标）", "")
}

func crawlSourceFromForm(r *http.Request) CrawlSource {
	id, _ := strconv.Atoi(r.FormValue("id"))
	targetKind, _ := strconv.Atoi(r.FormValue("target_kind"))
	intervalMin, _ := strconv.Atoi(r.FormValue("interval_min"))
	maxItems, _ := strconv.Atoi(r.FormValue("max_items"))
	enabled := r.FormValue("enabled") == "1" || r.FormValue("enabled") == "on" || r.FormValue("enabled") == "true"
	dailyOnly := r.FormValue("daily_only") == "1" || r.FormValue("daily_only") == "on" || r.FormValue("daily_only") == "true"
	return CrawlSource{ProxyRoute: r.FormValue("proxy_route"), StartAt: r.FormValue("start_at"), EndAt: r.FormValue("end_at"), Retries: num(r.FormValue("retries")), Review: r.FormValue("review") == "on", ReplaceRules: strings.TrimSpace(r.FormValue("replace_rules")), ImageMode: r.FormValue("image_mode"),
		ID:               id,
		Name:             r.FormValue("name"),
		Kind:             r.FormValue("kind"),
		URL:              r.FormValue("url"),
		TargetKind:       targetKind,
		Badge:            r.FormValue("badge"),
		IntervalMin:      intervalMin,
		MaxItems:         maxItems,
		IncludeKeywords:  r.FormValue("include_keywords"),
		ExcludeKeywords:  r.FormValue("exclude_keywords"),
		HTMLSelector:     r.FormValue("html_selector"),
		LinkPattern:      r.FormValue("link_pattern"),
		DailyOnly:        dailyOnly,
		JSONItemsPath:    r.FormValue("json_items_path"),
		JSONTitleField:   r.FormValue("json_title_field"),
		JSONLinkField:    r.FormValue("json_link_field"),
		JSONSummaryField: r.FormValue("json_summary_field"),
		Enabled:          enabled,
		IconURL:          strings.TrimSpace(r.FormValue("icon_url")),
	}
}

func (a *App) handleAdminCrawler(w http.ResponseWriter, r *http.Request) {
	sess, ok := a.requireAdmin(w, r)
	if !ok {
		return
	}
	data := a.baseAdminData(r, sess, "crawler", "资源抓取监控 (AIHOT模式) - 技术导航后台")
	data.Proxy = a.store.proxies.view("")
	data.CrawlSources = a.store.CrawlSources()
	data.CrawlLogs = a.store.CrawlLogs()
	if editID, _ := strconv.Atoi(r.URL.Query().Get("edit")); editID > 0 {
		if src, found := a.store.CrawlSourceByID(editID); found {
			data.EditSource = &src
		}
	}
	a.renderAdmin(w, "admin.html", data)
}

func (a *App) handleAdminCrawlerSave(w http.ResponseWriter, r *http.Request) {
	sess, ok := a.requireAdmin(w, r)
	if !ok || !a.verifyAdminCSRF(w, r, sess) {
		return
	}
	src, err := a.store.SaveCrawlSource(crawlSourceFromForm(r))
	if err != nil {
		a.adminRedirect(w, r, "/admin/crawler", "", err.Error())
		return
	}
	if src.IconURL == "" && isSafeHTTPURL(src.URL) {
		go func(srcID int, target string) {
			if remoteURL, _, ferr := a.favicon.forSource(src).ResolveRemoteIconURL(target, false); ferr == nil && isSafeHTTPURL(remoteURL) {
				_ = a.store.UpdateCrawlSourceIconURL(srcID, remoteURL)
			}
		}(src.ID, src.URL)
	}
	a.adminRedirect(w, r, "/admin/crawler", "资源抓取站点「"+src.Name+"」已保存", "")
}

func (a *App) handleAdminCrawlerRefreshIcon(w http.ResponseWriter, r *http.Request) {
	sess, ok := a.requireAdmin(w, r)
	if !ok || !a.verifyAdminCSRF(w, r, sess) {
		return
	}
	id, _ := strconv.Atoi(r.FormValue("id"))
	src, found := a.store.CrawlSourceByID(id)
	if !found {
		a.adminRedirect(w, r, "/admin/crawler", "", "资源抓取信源不存在")
		return
	}
	remoteURL, _, err := a.favicon.forSource(src).ResolveRemoteIconURL(src.URL, true)
	if err != nil {
		_ = a.store.UpdateCrawlSourceIconURL(id, "")
		a.adminRedirect(w, r, "/admin/crawler", "未能获取到「"+src.Name+"」的远程 ICO，将自动显示短字图标", "")
		return
	}
	if err := a.store.UpdateCrawlSourceIconURL(id, remoteURL); err != nil {
		a.adminRedirect(w, r, "/admin/crawler", "", err.Error())
		return
	}
	a.adminRedirect(w, r, "/admin/crawler", "已获取「"+src.Name+"」的远程 ICO 地址（已同步前台文章资源目录）", "")
}

func (a *App) handleAdminCrawlerWarmupIcons(w http.ResponseWriter, r *http.Request) {
	sess, ok := a.requireAdmin(w, r)
	if !ok || !a.verifyAdminCSRF(w, r, sess) {
		return
	}
	a.WarmupCrawlSources()
	a.adminRedirect(w, r, "/admin/crawler", "已启动后台批量抓取资源站 ICO 任务，稍后刷新即可查看最新图标", "")
}

func (a *App) handleAdminCrawlerToggle(w http.ResponseWriter, r *http.Request) {
	sess, ok := a.requireAdmin(w, r)
	if !ok || !a.verifyAdminCSRF(w, r, sess) {
		return
	}
	id, _ := strconv.Atoi(r.FormValue("id"))
	src, err := a.store.ToggleCrawlSource(id)
	if err != nil {
		a.adminRedirect(w, r, "/admin/crawler", "", err.Error())
		return
	}
	state := "已停用"
	if src.Enabled {
		state = "已启用定时监控"
	}
	a.adminRedirect(w, r, "/admin/crawler", "信源「"+src.Name+"」"+state, "")
}

func (a *App) handleAdminCrawlerDelete(w http.ResponseWriter, r *http.Request) {
	sess, ok := a.requireAdmin(w, r)
	if !ok || !a.verifyAdminCSRF(w, r, sess) {
		return
	}
	id, _ := strconv.Atoi(r.FormValue("id"))
	if err := a.store.DeleteCrawlSource(id); err != nil {
		a.adminRedirect(w, r, "/admin/crawler", "", err.Error())
		return
	}
	a.adminRedirect(w, r, "/admin/crawler", "资源抓取信源已删除", "")
}

func (a *App) handleAdminCrawlerRunOne(w http.ResponseWriter, r *http.Request) {
	sess, ok := a.requireAdmin(w, r)
	if !ok || !a.verifyAdminCSRF(w, r, sess) {
		return
	}
	id, _ := strconv.Atoi(r.FormValue("id"))
	ctx, cancel := context.WithTimeout(r.Context(), 20*time.Second)
	defer cancel()
	res, err := a.crawler.CrawlSourceNow(ctx, id, "手动")
	if err != nil {
		a.adminRedirect(w, r, "/admin/crawler", "", "抓取「"+res.SourceName+"」失败："+err.Error())
		return
	}
	a.adminRedirect(w, r, "/admin/crawler", fmt.Sprintf("抓取「%s」完成：获取 %d 条，新增 %d 篇，跳过 %d 条", res.SourceName, res.Fetched, res.Added, res.Skipped), "")
}

func (a *App) handleAdminCrawlerRunAll(w http.ResponseWriter, r *http.Request) {
	sess, ok := a.requireAdmin(w, r)
	if !ok || !a.verifyAdminCSRF(w, r, sess) {
		return
	}
	ctx, cancel := context.WithTimeout(r.Context(), 35*time.Second)
	defer cancel()
	totalSources, totalAdded, failed := a.crawler.CrawlAllEnabled(ctx, "手动")
	if totalSources == 0 {
		a.adminRedirect(w, r, "/admin/crawler", "", "当前没有已启用的监控信源")
		return
	}
	msg := fmt.Sprintf("批量巡检完成：运行 %d 个启用信源，新增入库 %d 篇文章（异常 %d 个）", totalSources, totalAdded, failed)
	if failed > 0 && totalAdded == 0 {
		a.adminRedirect(w, r, "/admin/crawler", "", msg)
		return
	}
	a.adminRedirect(w, r, "/admin/crawler", msg, "")
}

func (a *App) handleAdminCrawlerPreview(w http.ResponseWriter, r *http.Request) {
	sess, ok := a.requireAdmin(w, r)
	if !ok || !a.verifyAdminCSRF(w, r, sess) {
		return
	}
	src := crawlSourceFromForm(r)
	if src.Name == "" {
		src.Name = "试抓预览"
	}
	ctx, cancel := context.WithTimeout(r.Context(), 15*time.Second)
	defer cancel()

	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	items, detectedMode, err := a.crawler.PreviewSource(ctx, src)
	if err != nil {
		_ = json.NewEncoder(w).Encode(map[string]any{
			"ok":            false,
			"detected_mode": detectedMode,
			"error":         err.Error(),
		})
		return
	}
	_ = json.NewEncoder(w).Encode(map[string]any{
		"ok":            true,
		"detected_mode": detectedMode,
		"total":         len(items),
		"items":         items,
	})
}

func parseAdminTemplates() (map[string]*template.Template, error) {
	funcs := template.FuncMap{
		"add":     func(a, b int) int { return a + b },
		"hasSlot": SiteHasSlot,
		"slotOrder": func(s Site, slot string) int {
			return siteSlotOrderValue(s, slot)
		},
		"siteIconURL": func(s Site) string {
			if isSafeHTTPURL(s.IconURL) {
				return s.IconURL
			}
			return fmt.Sprintf("/favicon/%d", s.ID)
		},
		"siteFallbackIcon": func(s Site) string {
			return textIconPath(firstShortLabel(s.IconText, firstShortLabel(s.Name, "站")), s.IconBg)
		},
		"channelIconURL": func(ch ResourceChannel) string {
			if isSafeHTTPURL(ch.IconURL) {
				return ch.IconURL
			}
			if isSafeHTTPURL(ch.SourceURL) {
				return fmt.Sprintf("/channel-favicon/%d", ch.ID)
			}
			bg := "#20c4ab"
			if ch.Mode == "third_party" {
				bg = "#087ee1"
			}
			return textIconPath(firstShortLabel(ch.Name, "源"), bg)
		},
		"channelFallbackIcon": func(ch ResourceChannel) string {
			bg := "#20c4ab"
			if ch.Mode == "third_party" {
				bg = "#087ee1"
			}
			return textIconPath(firstShortLabel(ch.Name, "源"), bg)
		},
		"crawlerIconURL": func(src CrawlSource) string {
			if isSafeHTTPURL(src.IconURL) {
				return src.IconURL
			}
			if isSafeHTTPURL(src.URL) {
				return fmt.Sprintf("/crawler-favicon/%d", src.ID)
			}
			return textIconPath(firstShortLabel(src.Name, "源"), "#0ea5e9")
		},
		"crawlerFallbackIcon": func(src CrawlSource) string {
			return textIconPath(firstShortLabel(src.Name, "源"), "#0ea5e9")
		},
		"textIconURL": func(text, bg string) string {
			return textIconPath(text, bg)
		},
	}
	names := []string{"admin_login.html", "admin.html"}
	out := make(map[string]*template.Template, len(names))
	for _, n := range names {
		t, err := template.New(n).Funcs(funcs).ParseFS(embeddedFS, "templates/"+n, "templates/ops.html", "templates/proxy.html", "templates/seo.html")
		if err != nil {
			return nil, err
		}
		out[n] = t
	}
	return out, nil
}
