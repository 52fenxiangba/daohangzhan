package main

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"mime/multipart"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"testing"
	"time"
)

func newTestApp(t *testing.T) (*App, *Store, http.Handler) {
	t.Helper()
	storePath := filepath.Join(t.TempDir(), "store.json")
	store, err := NewStore(storePath)
	if err != nil {
		t.Fatalf("NewStore 失败: %v", err)
	}
	app, err := newApp(store)
	if err != nil {
		t.Fatalf("newApp 失败: %v", err)
	}
	return app, store, app.routes()
}

func TestCoreRoutesReturn200AndNoZgotmplZ(t *testing.T) {
	_, _, handler := newTestApp(t)
	routes := []struct {
		path string
		want string
	}{
		{"/", "mobile-tabbar"},
		{"/html/ls/1.html", "flowSentinel"},
		{"/html/ls/1/3.html", "爱Q生活网"},
		{"/html/update.html", "教程标题"},
		{"/html/update/2/323.html", "QQ邮箱"},
		{"/html/update/1/601.html", "新鲜趣事"},
		{"/html/tools.html", "https://www.cfhezi.com/"},
		{"/html/rank.html", "网站实时点击擂台榜"},
		{"/about.html", "关于我们"},
		{"/ad.html", "广告合作"},
		{"/send.html", "申请收录"},
		{"/idea.html", "意见反馈"},
		{"/sitemap.xml", "<urlset"},
		{"/robots.txt", "Sitemap:"},
		{"/api/sites", `"sites"`},
		{"/api/client-ip", `"ip"`},
		{"/captcha", "<svg"},
		{"/static/css/style.css", ".toollist"},
		{"/static/css/admin.css", ".adm-sidebar"},
		{"/admin/login", "技术导航站 · 管理后台"},
	}
	for _, tc := range routes {
		req := httptest.NewRequest(http.MethodGet, tc.path, nil)
		rec := httptest.NewRecorder()
		handler.ServeHTTP(rec, req)
		if rec.Code != http.StatusOK {
			t.Errorf("GET %s 状态码=%d, 期望 200", tc.path, rec.Code)
			continue
		}
		body := rec.Body.String()
		if !strings.Contains(body, tc.want) {
			t.Errorf("GET %s 未包含预期内容 %q", tc.path, tc.want)
		}
		if strings.Contains(body, "ZgotmplZ") {
			t.Errorf("GET %s 出现 Go 模板安全过滤占位符 ZgotmplZ", tc.path)
		}
	}
}

func TestSEOHeadAndTitleConstraints(t *testing.T) {
	_, _, handler := newTestApp(t)
	checkPages := []string{"/", "/html/ls/1.html", "/html/ls/1/3.html", "/html/tools.html", "/html/update/1/601.html"}
	reTitle := regexp.MustCompile(`<title>([^<]+)</title>`)
	for _, p := range checkPages {
		req := httptest.NewRequest(http.MethodGet, p, nil)
		rec := httptest.NewRecorder()
		handler.ServeHTTP(rec, req)
		body := rec.Body.String()
		if !strings.Contains(body, `<meta name="dateUpdate"`) {
			t.Errorf("%s 缺少 dateUpdate meta", p)
		}
		m := reTitle.FindStringSubmatch(body)
		if len(m) < 2 || len([]rune(m[1])) > 32 {
			t.Errorf("%s title 长度超限或缺失: %v", p, m)
		}
		if p == "/html/tools.html" && !strings.Contains(body, `"WebApplication"`) {
			t.Errorf("工具页 JSON-LD 应为 WebApplication")
		}
	}
}

func TestGoRedirectAndClickCount(t *testing.T) {
	_, store, handler := newTestApp(t)
	before, ok := store.SiteByID(3)
	if !ok {
		t.Fatal("缺少站点 id=3")
	}

	req := httptest.NewRequest(http.MethodGet, "/go/3", nil)
	rec := httptest.NewRecorder()
	handler.ServeHTTP(rec, req)
	if rec.Code != http.StatusFound {
		t.Fatalf("/go/3 状态码=%d, 期望 302", rec.Code)
	}
	if loc := rec.Header().Get("Location"); loc != before.URL {
		t.Fatalf("Location=%q, 期望 %q", loc, before.URL)
	}

	after, _ := store.SiteByID(3)
	if after.TodayClicks != before.TodayClicks+1 || after.TotalClicks != before.TotalClicks+1 {
		t.Fatalf("点击计数未递增: before=%d/%d after=%d/%d", before.TodayClicks, before.TotalClicks, after.TodayClicks, after.TotalClicks)
	}

	req404 := httptest.NewRequest(http.MethodGet, "/go/999999", nil)
	rec404 := httptest.NewRecorder()
	handler.ServeHTTP(rec404, req404)
	if rec404.Code != http.StatusNotFound {
		t.Fatalf("/go/999999 状态码=%d, 期望 404", rec404.Code)
	}
}

func TestCategorySearch(t *testing.T) {
	_, _, handler := newTestApp(t)
	req := httptest.NewRequest(http.MethodGet, "/html/ls/0.html?q="+url.QueryEscape("爱Q"), nil)
	rec := httptest.NewRecorder()
	handler.ServeHTTP(rec, req)
	if rec.Code != http.StatusOK {
		t.Fatalf("状态码=%d, 期望 200", rec.Code)
	}
	if !strings.Contains(rec.Body.String(), "爱Q生活网") {
		t.Fatalf("搜索结果未包含 爱Q生活网")
	}
}

func TestSendSubmissionValidationAndCaptcha(t *testing.T) {
	app, store, handler := newTestApp(t)

	formBad := url.Values{
		"name":    {"测试站点"},
		"link":    {"https://example.com"},
		"remake":  {"测试备注"},
		"captcha": {"WRONG"},
	}
	reqBad := httptest.NewRequest(http.MethodPost, "/send.html", strings.NewReader(formBad.Encode()))
	reqBad.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	recBad := httptest.NewRecorder()
	handler.ServeHTTP(recBad, reqBad)
	if !strings.Contains(recBad.Body.String(), "验证码错误") || len(store.Submissions()) != 0 {
		t.Fatalf("错误验证码应被拒绝且不入库")
	}

	tok1, _, _ := app.captcha.Generate()
	app.captcha.mu.Lock()
	ans1 := app.captcha.entries[tok1].Answer
	app.captcha.mu.Unlock()
	formProto := url.Values{
		"name":    {"<script>alert(1)</script>"},
		"link":    {"javascript:alert(1)"},
		"remake":  {"xss"},
		"captcha": {ans1},
	}
	reqProto := httptest.NewRequest(http.MethodPost, "/send.html", strings.NewReader(formProto.Encode()))
	reqProto.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	reqProto.AddCookie(&http.Cookie{Name: "dhz_captcha", Value: tok1})
	recProto := httptest.NewRecorder()
	handler.ServeHTTP(recProto, reqProto)
	bodyProto := recProto.Body.String()
	if (!strings.Contains(bodyProto, "合法的 http:// 或 https://") && !strings.Contains(bodyProto, "禁止提交代码")) || len(store.Submissions()) != 0 {
		t.Fatalf("非法 URL 协议应被拒绝")
	}
	if strings.Contains(bodyProto, "<script>alert(1)</script>") {
		t.Fatalf("未对用户输入进行 HTML 转义")
	}

	tok2, _, _ := app.captcha.Generate()
	app.captcha.mu.Lock()
	ans2 := app.captcha.entries[tok2].Answer
	app.captcha.mu.Unlock()
	formOK := url.Values{
		"name":    {"开源技术测试站"},
		"link":    {"https://openorigin.link/"},
		"remake":  {"已添加友链"},
		"captcha": {strings.ToLower(ans2)},
	}
	reqOK := httptest.NewRequest(http.MethodPost, "/send.html", strings.NewReader(formOK.Encode()))
	reqOK.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	reqOK.AddCookie(&http.Cookie{Name: "dhz_captcha", Value: tok2})
	recOK := httptest.NewRecorder()
	handler.ServeHTTP(recOK, reqOK)
	if !strings.Contains(recOK.Body.String(), "收录申请已提交成功") || len(store.Submissions()) != 1 {
		t.Fatalf("合法提交应成功入库")
	}
}

func TestAdminAuthAndCRUD(t *testing.T) {
	app, store, handler := newTestApp(t)

	// 1. 未登录重定向
	reqUnauth := httptest.NewRequest(http.MethodGet, "/admin", nil)
	recUnauth := httptest.NewRecorder()
	handler.ServeHTTP(recUnauth, reqUnauth)
	if recUnauth.Code != http.StatusFound || recUnauth.Header().Get("Location") != "/admin/login" {
		t.Fatalf("未登录访问 /admin 期望 302 -> /admin/login，实际 %d -> %s", recUnauth.Code, recUnauth.Header().Get("Location"))
	}

	// 2. 缺验证码与错误密码拒绝
	reqNoCap := httptest.NewRequest(http.MethodPost, "/admin/login", strings.NewReader(url.Values{
		"username": {"admin"},
		"password": {store.InitialAdminPassword()},
	}.Encode()))
	reqNoCap.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	recNoCap := httptest.NewRecorder()
	handler.ServeHTTP(recNoCap, reqNoCap)
	if !strings.Contains(recNoCap.Body.String(), "验证码错误") {
		t.Fatalf("缺少验证码应拒绝登录")
	}

	tokBad, _, _ := app.captcha.Generate()
	ansBad := app.captcha.entries[tokBad].Answer
	reqBadLogin := httptest.NewRequest(http.MethodPost, "/admin/login", strings.NewReader(url.Values{
		"username": {"admin"},
		"password": {"wrongpass"},
		"captcha":  {ansBad},
	}.Encode()))
	reqBadLogin.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	reqBadLogin.AddCookie(&http.Cookie{Name: "dhz_captcha", Value: tokBad})
	recBadLogin := httptest.NewRecorder()
	handler.ServeHTTP(recBadLogin, reqBadLogin)
	if !strings.Contains(recBadLogin.Body.String(), "账号或密码错误") {
		t.Fatalf("错误密码应拒绝登录")
	}

	// 3. 正确登录获取 Cookie
	adminCookie := loginAdminHelper(t, app, handler, "/admin/login", "admin", store.InitialAdminPassword())

	// 4. 访问后台页面并提取 CSRF Token
	reqDash := httptest.NewRequest(http.MethodGet, "/admin", nil)
	reqDash.AddCookie(adminCookie)
	recDash := httptest.NewRecorder()
	handler.ServeHTTP(recDash, reqDash)
	if recDash.Code != http.StatusOK || !strings.Contains(recDash.Body.String(), "控制台概览") {
		t.Fatalf("登录后访问 /admin 失败: %d", recDash.Code)
	}
	reCSRF := regexp.MustCompile(`name="csrf_token"\s+value="([^"]+)"`)
	m := reCSRF.FindStringSubmatch(recDash.Body.String())
	if len(m) < 2 {
		t.Fatal("未在后台页面中找到 csrf_token")
	}
	csrf := m[1]

	// 5. 错误 CSRF 被 403 拦截
	reqBadCSRF := httptest.NewRequest(http.MethodPost, "/admin/categories/save", strings.NewReader(url.Values{
		"csrf_token": {"invalid"},
		"name":       {"非法分类"},
	}.Encode()))
	reqBadCSRF.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	reqBadCSRF.AddCookie(adminCookie)
	recBadCSRF := httptest.NewRecorder()
	handler.ServeHTTP(recBadCSRF, reqBadCSRF)
	if recBadCSRF.Code != http.StatusForbidden {
		t.Fatalf("无效 CSRF 期望 403，实际 %d", recBadCSRF.Code)
	}

	// 6. 后台新增站点并在前台验证可见
	reqAddSite := httptest.NewRequest(http.MethodPost, "/admin/sites/save", strings.NewReader(url.Values{
		"csrf_token":  {csrf},
		"category_id": {"1"},
		"name":        {"O站开源社区"},
		"url":         {"https://openorigin.link/"},
		"section":     {"top"},
		"desc":        {"开源技术交流与研究社区"},
	}.Encode()))
	reqAddSite.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	reqAddSite.AddCookie(adminCookie)
	recAddSite := httptest.NewRecorder()
	handler.ServeHTTP(recAddSite, reqAddSite)
	if recAddSite.Code != http.StatusSeeOther {
		t.Fatalf("后台新增站点失败: %d", recAddSite.Code)
	}

	reqHome := httptest.NewRequest(http.MethodGet, "/", nil)
	recHome := httptest.NewRecorder()
	handler.ServeHTTP(recHome, reqHome)
	if !strings.Contains(recHome.Body.String(), "O站开源社区") {
		t.Fatalf("后台新增站点后前台首页未同步显示")
	}

	// 7. 收录申请一键通过审核
	sub, err := store.AddSubmission("测试收录站点", "https://test-sub.example.com/", "测试申请")
	if err != nil {
		t.Fatalf("AddSubmission 失败: %v", err)
	}
	reqApprove := httptest.NewRequest(http.MethodPost, "/admin/submissions/approve", strings.NewReader(url.Values{
		"csrf_token":  {csrf},
		"id":          {strings.TrimSpace(strings.Split(url.Values{"v": {string(rune('0' + sub.ID))}}.Get("v"), "")[0])},
		"category_id": {"1"},
		"section":     {"normal"},
	}.Encode()))
	reqApprove.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	reqApprove.AddCookie(adminCookie)
	recApprove := httptest.NewRecorder()
	handler.ServeHTTP(recApprove, reqApprove)
	if recApprove.Code != http.StatusSeeOther {
		t.Fatalf("审核通过失败: %d", recApprove.Code)
	}
	subs := store.Submissions()
	if len(subs) == 0 || subs[0].Status != "已收录" {
		t.Fatalf("收录状态未更新为已收录: %+v", subs)
	}
}

type roundTripFunc func(*http.Request) (*http.Response, error)

func (f roundTripFunc) RoundTrip(r *http.Request) (*http.Response, error) { return f(r) }

func TestFaviconFetchAndSecurity(t *testing.T) {
	validPNG := []byte{0x89, 0x50, 0x4E, 0x47, 0x0D, 0x0A, 0x1A, 0x0A, 0x00, 0x00, 0x00, 0x0D}

	// 1. 生产模式 (allowPrivateIP=false) 必须拦截内网/回环地址防 SSRF
	prodFav := NewFaviconService(false)
	if _, _, _, err := prodFav.FetchForURL("http://127.0.0.1:8080/", true); err == nil {
		t.Fatalf("生产模式应拦截 127.0.0.1 回环抓取")
	}
	if _, _, _, err := prodFav.FetchForURL("http://169.254.169.254/latest/meta-data/", true); err == nil {
		t.Fatalf("生产模式应拦截云元数据链路本地 IP")
	}

	// 2. 使用内存 RoundTripper 测试三级探测与恶意 SVG 拦截（无需在沙箱中发起真实 TCP 回环连接）
	muxMock := http.NewServeMux()
	muxMock.HandleFunc("/favicon.ico", func(w http.ResponseWriter, r *http.Request) {
		switch r.Host {
		case "site-a.example.test":
			w.Header().Set("Content-Type", "image/png")
			_, _ = w.Write(validPNG)
		default:
			http.NotFound(w, r)
		}
	})
	muxMock.HandleFunc("/img/brand.png", func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "image/png")
		_, _ = w.Write(validPNG)
	})
	muxMock.HandleFunc("/", func(w http.ResponseWriter, r *http.Request) {
		switch r.Host {
		case "site-b.example.test":
			w.Header().Set("Content-Type", "text/html")
			_, _ = w.Write([]byte(`<html><head><link rel="shortcut icon" href="/img/brand.png"></head></html>`))
		case "site-c.example.test":
			w.Header().Set("Content-Type", "image/svg+xml")
			_, _ = w.Write([]byte(`<svg xmlns="http://www.w3.org/2000/svg" onload="alert(1)"><rect width="10" height="10"/></svg>`))
		default:
			http.NotFound(w, r)
		}
	})
	testFav := NewFaviconService(true)
	testFav.client = &http.Client{
		Transport: roundTripFunc(func(req *http.Request) (*http.Response, error) {
			rec := httptest.NewRecorder()
			muxMock.ServeHTTP(rec, req)
			return rec.Result(), nil
		}),
	}

	fileA, ctA, _, err := testFav.FetchForURL("https://site-a.example.test/", false)
	if err != nil || fileA != "https://site-a.example.test/favicon.ico" || ctA != "image/png" {
		t.Fatalf("A 站 /favicon.ico 抓取失败: file=%s ct=%s err=%v", fileA, ctA, err)
	}
	fileB, _, srcB, err := testFav.FetchForURL("https://site-b.example.test/", false)
	if err != nil || !strings.HasSuffix(fileB, ".png") || !strings.Contains(srcB, "/img/brand.png") {
		t.Fatalf("B 站 HTML link icon 探测失败: file=%s src=%s err=%v", fileB, srcB, err)
	}
	if _, _, _, err := testFav.FetchForURL("https://site-c.example.test/", false); err == nil {
		t.Fatalf("C 站包含 onload 的恶意 SVG 应被拦截")
	}

	// 3. 验证 /favicon/{id} 返回可用图片，且后台 /admin/api/fetch-favicon 鉴权与响应正常
	app, _, handler := newTestApp(t)
	app.favicon = testFav

	reqFav := httptest.NewRequest(http.MethodGet, "/favicon/3", nil)
	recFav := httptest.NewRecorder()
	handler.ServeHTTP(recFav, reqFav)
	if recFav.Code != http.StatusOK || !strings.Contains(recFav.Header().Get("Content-Type"), "image/") {
		t.Fatalf("GET /favicon/3 返回异常: code=%d ct=%s", recFav.Code, recFav.Header().Get("Content-Type"))
	}

	// 登录后台调用 /admin/api/fetch-favicon
	adminCookie := loginAdminHelper(t, app, handler, "/admin/login", "admin", app.store.InitialAdminPassword())

	reqDash := httptest.NewRequest(http.MethodGet, "/admin/sites", nil)
	reqDash.AddCookie(adminCookie)
	recDash := httptest.NewRecorder()
	handler.ServeHTTP(recDash, reqDash)
	m := regexp.MustCompile(`name="csrf_token"\s+value="([^"]+)"`).FindStringSubmatch(recDash.Body.String())
	if len(m) < 2 {
		t.Fatal("未找到 csrf_token")
	}

	reqAPI := httptest.NewRequest(http.MethodPost, "/admin/api/fetch-favicon", strings.NewReader(url.Values{
		"csrf_token": {m[1]},
		"url":        {"https://site-a.example.test/"},
	}.Encode()))
	reqAPI.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	reqAPI.AddCookie(adminCookie)
	recAPI := httptest.NewRecorder()
	handler.ServeHTTP(recAPI, reqAPI)
	if recAPI.Code != http.StatusOK {
		t.Fatalf("POST /admin/api/fetch-favicon 状态码=%d", recAPI.Code)
	}
	var respMap map[string]any
	if err := json.Unmarshal(recAPI.Body.Bytes(), &respMap); err != nil || respMap["ok"] != true {
		t.Fatalf("后台抓取 ICO 返回异常: %s", recAPI.Body.String())
	}
	gotPath, _ := respMap["icon_url"].(string)
	if gotPath != fileA {
		t.Fatalf("返回的 icon_url 格式异常: %q", gotPath)
	}

	// 已废弃的本地图标路由不能提供文件。
	recCache := httptest.NewRecorder()
	handler.ServeHTTP(recCache, httptest.NewRequest(http.MethodGet, "/favicon-cache/old.png", nil))
	if recCache.Code != 404 {
		t.Fatal("本地缓存路由仍可访问")
	}
}

func TestExpandedSeedAndIncrementalMigration(t *testing.T) {
	store, err := NewStore("")
	if err != nil {
		t.Fatalf("NewStore 失败: %v", err)
	}
	cats := store.Categories()
	if len(cats) < 30 {
		t.Fatalf("自动补全笔点分类后数量应 >= 30，当前=%d", len(cats))
	}
	allSites := store.SitesByCategory(0, "")
	if len(allSites) < 4800 {
		t.Fatalf("合并 bidianer 与 daohangtx 地图后全站数量不足 4800，当前=%d", len(allSites))
	}
	seenID := make(map[int]bool, len(allSites))
	for _, s := range allSites {
		if seenID[s.ID] {
			t.Fatalf("存在重复站点 ID=%d", s.ID)
		}
		seenID[s.ID] = true
		if !isSafeHTTPURL(s.URL) {
			t.Fatalf("发现非法站点 URL: %+v", s)
		}
	}
	counts := store.CategorySiteCounts()
	for _, c := range cats {
		if counts[c.ID] < 5 {
			t.Errorf("分类 %s(%d) 站点数不足 5，当前=%d", c.Name, c.ID, counts[c.ID])
		}
	}
	tools := store.Tools()
	if len(tools) != 27 {
		t.Fatalf("工具数量应为 27，当前=%d", len(tools))
	}
	for _, tl := range tools {
		if !isSafeHTTPURL(tl.URL) {
			t.Fatalf("工具 %s 链接非法: %q", tl.ID, tl.URL)
		}
		if tl.IconURL != "" && !isSafeHTTPURL(tl.IconURL) {
			t.Fatalf("非远程图标 %s", tl.IconURL)
		}
	}
	if len(store.SitesBySection("quick")) < 20 {
		t.Fatalf("热门名录速达区数量不足 20")
	}

	// 验证从旧 20 分类、12 个旧版无 URL 工具的 store.json 增量迁移时，自动升级为 27 个外链工具并补全分类站点
	legacyPath := filepath.Join(t.TempDir(), "legacy.json")
	legacyData := `{"categories":[{"id":1,"name":"资源"},{"id":20,"name":"其他"}],"sites":[{"id":3,"category_id":1,"name":"爱Q生活网","url":"https://www.iqnew.com/"}],"tools":[{"id":"phone","name":"旧工具","desc":"无外链"}]}`
	if err := os.WriteFile(legacyPath, []byte(legacyData), 0o644); err != nil {
		t.Fatalf("写入测试旧库失败: %v", err)
	}
	migrated, err := NewStore(legacyPath)
	if err != nil {
		t.Fatalf("旧库增量迁移失败: %v", err)
	}
	if len(migrated.Categories()) < 30 || len(migrated.SitesByCategory(0, "")) < 4000 || len(migrated.Tools()) != 27 {
		t.Fatalf("旧库迁移未补全分类、站点或 27 个工具: cats=%d sites=%d tools=%d", len(migrated.Categories()), len(migrated.SitesByCategory(0, "")), len(migrated.Tools()))
	}
}

func TestCrawlerAdaptersPreviewAndAdminFlow(t *testing.T) {
	// 1. 生产模式严格拦截内网/回环/云元数据地址（AIHOT SSRF 规范）
	prodApp, _, _ := newTestApp(t)
	for _, badURL := range []string{
		"http://127.0.0.1:8080/feed.xml",
		"http://169.254.169.254/latest/meta-data/",
		"http://10.0.0.5/rss",
		"http://100.100.100.200/latest/meta-data/",
	} {
		if _, err := prodApp.crawler.validateSourceURL(badURL); err == nil {
			t.Fatalf("生产模式应拦截非公网抓取目标: %s", badURL)
		}
	}

	// 2. 构建内存多类型信源（RSS 2.0 / Atom 1.0 / Web HTML / JSON API）
	muxMock := http.NewServeMux()
	muxMock.HandleFunc("/rss.xml", func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/xml")
		_, _ = w.Write([]byte(`<?xml version="1.0" encoding="UTF-8"?>
<rss version="2.0"><channel><title>测试RSS</title>
  <item><title>AI热点：Go 1.24 标准库零依赖爬虫实践</title><link>https://mock-feed.example.test/posts/go-crawler</link><description>利用 Go 标准库实现高性能定时监控。</description><pubDate>Fri, 11 Dec 2026 10:00:00 +0800</pubDate></item>
  <item><title>广告推广：跳过此条测试</title><link>https://mock-feed.example.test/posts/ad-skip</link><description>包含排除关键词的广告条目。</description></item>
</channel></rss>`))
	})
	muxMock.HandleFunc("/atom.xml", func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/atom+xml")
		_, _ = w.Write([]byte(`<?xml version="1.0" encoding="utf-8"?>
<feed xmlns="http://www.w3.org/2005/Atom">
  <entry><title>Atom 开源项目动态播报</title><link rel="alternate" href="/atom/101"/><summary>Atom 摘要测试内容</summary><updated>2026-12-11T09:00:00Z</updated></entry>
</feed>`))
	})
	muxMock.HandleFunc("/blog-with-rss.html", func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "text/html")
		_, _ = w.Write([]byte(`<html><head><link rel="alternate" type="application/rss+xml" href="/rss.xml"></head><body><h1>博客主页</h1></body></html>`))
	})
	muxMock.HandleFunc("/list.html", func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "text/html")
		_, _ = w.Write([]byte(`<html><body>
  <nav><a href="/login">登录</a></nav>
  <main class="daily-list">
    <ul>
      <li><span>今天</span><a href="/post/8801.html">全网精选福利活动线报合集第一期</a></li>
      <li><span>2020-01-01</span><a href="/post/1001.html">过期的旧活动条目应被每日过滤</a></li>
      <li><span>` + time.Now().Format("01-02") + `</span><a href="/post/8802.html">开发者效率工具与开源资源推荐清单</a></li>
    </ul>
  </main>
</body></html>`))
	})
	muxMock.HandleFunc("/api/hot.json", func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{"data":{"items":[{"headline":"AIHOT 热点聚合算法拆解","href":"https://mock-api.example.test/a/1","summary":"多源聚类与去重设计"}]}}`))
	})

	app, store, handler := newTestApp(t)
	app.crawler = NewCrawlerService(store, true)
	app.crawler.client = &http.Client{
		Transport: roundTripFunc(func(req *http.Request) (*http.Response, error) {
			rec := httptest.NewRecorder()
			muxMock.ServeHTTP(rec, req)
			res := rec.Result()
			res.Request = req
			return res, nil
		}),
	}

	// 验证 auto 模式双分支：有 RSS 自动发现 + 无 RSS 自动回退 HTML 每日更新
	autoRSSItems, mode1, err := app.crawler.PreviewSource(context.Background(), CrawlSource{Name: "自动发现RSS", Kind: "auto", URL: "https://mock.example.test/blog-with-rss.html", MaxItems: 10})
	if err != nil || mode1 != "RSS自动发现" || len(autoRSSItems) != 2 {
		t.Fatalf("auto RSS自动发现异常: mode=%s items=%+v err=%v", mode1, autoRSSItems, err)
	}
	autoHTMLItems, mode2, err := app.crawler.PreviewSource(context.Background(), CrawlSource{
		Name: "自动HTML", Kind: "auto", URL: "https://mock.example.test/list.html",
		HTMLSelector: "daily-list", LinkPattern: `/post/.*\.html$`, DailyOnly: true, MaxItems: 10,
	})
	if err != nil || mode2 != "HTML样式抓取" || len(autoHTMLItems) != 3 {
		t.Fatalf("auto HTML样式抓取异常: mode=%s items=%+v err=%v", mode2, autoHTMLItems, err)
	}
	if autoHTMLItems[0].Filtered || !autoHTMLItems[1].Filtered || autoHTMLItems[2].Filtered {
		t.Fatalf("每日更新日期过滤异常: %+v", autoHTMLItems)
	}

	atomItems, _, err := app.crawler.PreviewSource(context.Background(), CrawlSource{Name: "Atom测试", Kind: "rss", URL: "https://mock.example.test/atom.xml", MaxItems: 10})
	if err != nil || len(atomItems) != 1 || atomItems[0].URL != "https://mock.example.test/atom/101" {
		t.Fatalf("Atom 解析异常: items=%+v err=%v", atomItems, err)
	}
	jsonItems, _, err := app.crawler.PreviewSource(context.Background(), CrawlSource{
		Name: "JSON测试", Kind: "json_list", URL: "https://mock.example.test/api/hot.json",
		JSONItemsPath: "data.items", JSONTitleField: "headline", JSONLinkField: "href", MaxItems: 10,
	})
	if err != nil || len(jsonItems) != 1 || jsonItems[0].Title != "AIHOT 热点聚合算法拆解" {
		t.Fatalf("JSONList 解析异常: items=%+v err=%v", jsonItems, err)
	}

	// 3. 登录后台 -> Dry-run 预览（不落库）-> 保存信源 -> 立即抓取 -> 重复抓取去重 -> 前台直跳原文验证
	adminCookie := loginAdminHelper(t, app, handler, "/admin/login", "admin", store.InitialAdminPassword())

	reqCrawlerPage := httptest.NewRequest(http.MethodGet, "/admin/crawler", nil)
	reqCrawlerPage.AddCookie(adminCookie)
	recCrawlerPage := httptest.NewRecorder()
	handler.ServeHTTP(recCrawlerPage, reqCrawlerPage)
	if recCrawlerPage.Code != http.StatusOK {
		t.Fatalf("GET /admin/crawler 状态码=%d", recCrawlerPage.Code)
	}
	csrfMatch := regexp.MustCompile(`name="csrf_token"\s+value="([^"]+)"`).FindStringSubmatch(recCrawlerPage.Body.String())
	if len(csrfMatch) < 2 {
		t.Fatal("未在 /admin/crawler 找到 csrf_token")
	}
	csrf := csrfMatch[1]

	beforeArticles := len(store.Articles(0))
	reqPreview := httptest.NewRequest(http.MethodPost, "/admin/api/crawler/preview", strings.NewReader(url.Values{
		"csrf_token":       {csrf},
		"name":             {"AIHOT精选源"},
		"kind":             {"auto"},
		"url":              {"https://mock.example.test/rss.xml"},
		"exclude_keywords": {"广告推广"},
	}.Encode()))
	reqPreview.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	reqPreview.AddCookie(adminCookie)
	recPreview := httptest.NewRecorder()
	handler.ServeHTTP(recPreview, reqPreview)
	var prevResp struct {
		OK           bool          `json:"ok"`
		DetectedMode string        `json:"detected_mode"`
		Total        int           `json:"total"`
		Items        []CrawledItem `json:"items"`
	}
	if err := json.Unmarshal(recPreview.Body.Bytes(), &prevResp); err != nil || !prevResp.OK || prevResp.Total != 2 || prevResp.DetectedMode != "RSS直连" {
		t.Fatalf("Dry-run 预览异常: body=%s err=%v", recPreview.Body.String(), err)
	}
	if !prevResp.Items[1].Filtered || prevResp.Items[0].Filtered {
		t.Fatalf("关键词预筛结果异常: %+v", prevResp.Items)
	}
	if len(store.Articles(0)) != beforeArticles {
		t.Fatalf("Dry-run 预览不应写入文章库")
	}

	reqSave := httptest.NewRequest(http.MethodPost, "/admin/crawler/sources/save", strings.NewReader(url.Values{
		"csrf_token":       {csrf},
		"name":             {"AIHOT精选源"},
		"kind":             {"auto"},
		"target_kind":      {"3"},
		"badge":            {"AIHOT"},
		"url":              {"https://mock.example.test/rss.xml"},
		"exclude_keywords": {"广告推广"},
		"interval_min":     {"30"},
		"max_items":        {"10"},
		"enabled":          {"1"},
	}.Encode()))
	reqSave.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	reqSave.AddCookie(adminCookie)
	recSave := httptest.NewRecorder()
	handler.ServeHTTP(recSave, reqSave)
	if recSave.Code != http.StatusSeeOther {
		t.Fatalf("保存抓取信源失败: %d", recSave.Code)
	}

	sources := store.CrawlSources()
	newSrc := sources[len(sources)-1]
	if newSrc.Name != "AIHOT精选源" {
		t.Fatalf("未找到新保存的信源: %+v", newSrc)
	}

	// 首次立即抓取：应新增 1 篇（排除广告那条），且不保存正文
	log1, err := app.crawler.CrawlSourceNow(context.Background(), newSrc.ID, "手动")
	if err != nil || log1.Added != 1 || log1.Skipped != 1 {
		t.Fatalf("首次抓取结果异常: log=%+v err=%v", log1, err)
	}
	// 二次抓取：应全部指纹去重跳过
	log2, err := app.crawler.CrawlSourceNow(context.Background(), newSrc.ID, "手动")
	if err != nil || log2.Added != 0 {
		t.Fatalf("二次抓取去重失效: log=%+v err=%v", log2, err)
	}

	// 验证前台文章资源页直接输出 /article-go/{id} 且新标签打开，且文章不存正文
	reqUpdate := httptest.NewRequest(http.MethodGet, "/html/update.html?tab=all&src="+url.QueryEscape("AIHOT精选源"), nil)
	recUpdate := httptest.NewRecorder()
	handler.ServeHTTP(recUpdate, reqUpdate)
	upBody := recUpdate.Body.String()
	if recUpdate.Code != http.StatusOK || !strings.Contains(upBody, "AI热点：Go 1.24 标准库零依赖爬虫实践") || !strings.Contains(upBody, "/article-go/") || !strings.Contains(upBody, `target="_blank"`) || strings.Contains(upBody, "ZgotmplZ") {
		t.Fatalf("前台文章页联动展示异常")
	}

	artIDStr := regexp.MustCompile(`/article-go/(\d+)`).FindStringSubmatch(upBody)[1]
	reqArtGo := httptest.NewRequest(http.MethodGet, "/article-go/"+artIDStr, nil)
	recArtGo := httptest.NewRecorder()
	handler.ServeHTTP(recArtGo, reqArtGo)
	if recArtGo.Code != http.StatusFound || recArtGo.Header().Get("Location") != "https://mock-feed.example.test/posts/go-crawler" {
		t.Fatalf("/article-go 跳转原文失败: code=%d loc=%s", recArtGo.Code, recArtGo.Header().Get("Location"))
	}
	arts := store.Articles(3)
	if len(arts) == 0 || arts[0].Content != "" || arts[0].Summary != "" || arts[0].Views < 2 {
		t.Fatalf("自动抓取文章应不存储正文且点击计数应递增: %+v", arts[0])
	}
}

func TestFooterLocalTechChannelMirrorAndR2API(t *testing.T) {
	validPNG := []byte{0x89, 0x50, 0x4E, 0x47, 0x0D, 0x0A, 0x1A, 0x0A, 0x00, 0x00, 0x00, 0x0D}
	var r2PutAuth, r2PutSHA, r2PutDate string

	muxMock := http.NewServeMux()
	muxMock.HandleFunc("/article/demo.html", func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "text/html")
		_, _ = w.Write([]byte(`<html><body>
  <article>
    <h1>第三方原文标题</h1>
    <p>这是第三方站点的完整正文内容，包含配图与防盗链测试。</p>
    <img src="/pic/demo.png" onclick="alert(1)" alt="示例图">
    <script>alert('xss')</script>
  </article>
</body></html>`))
	})
	muxMock.HandleFunc("/pic/demo.png", func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "image/png")
		_, _ = w.Write(validPNG)
	})
	muxMock.HandleFunc("/my-bucket/", func(w http.ResponseWriter, r *http.Request) {
		if r.Method == http.MethodPut {
			r2PutAuth = r.Header.Get("Authorization")
			r2PutSHA = r.Header.Get("x-amz-content-sha256")
			r2PutDate = r.Header.Get("x-amz-date")
			w.WriteHeader(http.StatusOK)
			return
		}
		http.NotFound(w, r)
	})

	app, store, handler := newTestApp(t)
	rt := roundTripFunc(func(req *http.Request) (*http.Response, error) {
		rec := httptest.NewRecorder()
		muxMock.ServeHTTP(rec, req)
		res := rec.Result()
		res.Request = req
		return res, nil
	})
	app.crawler = NewCrawlerService(store, true)
	app.crawler.client = &http.Client{Transport: rt}
	app.media = NewMediaStorageService(t.TempDir(), store, true)
	app.media.client = &http.Client{Transport: rt}

	// 1. 登录后台
	adminCookie := loginAdminHelper(t, app, handler, "/admin/login", "admin", store.InitialAdminPassword())

	reqSet := httptest.NewRequest(http.MethodGet, "/admin/settings", nil)
	reqSet.AddCookie(adminCookie)
	recSet := httptest.NewRecorder()
	handler.ServeHTTP(recSet, reqSet)
	csrf := regexp.MustCompile(`name="csrf_token"\s+value="([^"]+)"`).FindStringSubmatch(recSet.Body.String())[1]

	// 2. 后台修改底部页脚并验证前台实时生效
	footerForm := url.Values{
		"csrf_token":        {csrf},
		"copyright":         {"测试导航版权 © 2026"},
		"icp":               {"京ICP备999999号"},
		"icp_url":           {"https://beian.miit.gov.cn/"},
		"footer_disclaimer": {"自定义免责声明文本"},
		"footer_name":       {"关于我们", "开放社区"},
		"footer_url":        {"/about.html", "https://openorigin.link/"},
		"footer_newtab":     {"0", "1"},
	}
	reqFooter := httptest.NewRequest(http.MethodPost, "/admin/settings/footer", strings.NewReader(footerForm.Encode()))
	reqFooter.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	reqFooter.AddCookie(adminCookie)
	recFooter := httptest.NewRecorder()
	handler.ServeHTTP(recFooter, reqFooter)
	if recFooter.Code != http.StatusSeeOther {
		t.Fatalf("保存页脚失败: %d", recFooter.Code)
	}
	reqHome := httptest.NewRequest(http.MethodGet, "/", nil)
	recHome := httptest.NewRecorder()
	handler.ServeHTTP(recHome, reqHome)
	homeBody := recHome.Body.String()
	if !strings.Contains(homeBody, "自定义免责声明文本") || !strings.Contains(homeBody, "开放社区") || !strings.Contains(homeBody, "京ICP备999999号") {
		t.Fatalf("前台未实时渲染后台修改后的页脚内容")
	}

	// 3. 技术导航 (tab=3) 仅显示后台站内发布文章，不混入第三方自动采集文章
	_, _, err := store.IngestCrawledArticles(CrawlSource{ID: 88, Name: "外部第三方源", TargetKind: 3, Badge: "第三方"}, []CrawledItem{
		{Title: "不应出现在技术导航的第三方线报", URL: "https://mock.example.test/article/demo.html", PublishedAt: "2026-12-12 03:00:00"},
	})
	if err != nil {
		t.Fatalf("入库第三方测试文章失败: %v", err)
	}
	reqTechTab := httptest.NewRequest(http.MethodGet, "/html/update.html?tab=3", nil)
	recTechTab := httptest.NewRecorder()
	handler.ServeHTTP(recTechTab, reqTechTab)
	if strings.Contains(recTechTab.Body.String(), "不应出现在技术导航的第三方线报") {
		t.Fatalf("技术导航 (tab=3) 不应混入第三方采集文章")
	}

	// 4. 保存 R2 配置并通过专用 API (Bearer APIToken + Multipart) 测试上传
	r2Form := url.Values{
		"csrf_token":        {csrf},
		"r2_enabled":        {"1"},
		"account_id":        {"acc123"},
		"endpoint":          {"https://r2.mock.test"},
		"bucket":            {"my-bucket"},
		"access_key_id":     {"AKIAEXAMPLE"},
		"secret_access_key": {"SECRETEXAMPLE"},
		"public_base_url":   {"https://cdn.example.test"},
		"key_prefix":        {"articles"},
		"api_token":         {"my-r2-secret-token"},
	}
	reqR2Save := httptest.NewRequest(http.MethodPost, "/admin/settings/r2", strings.NewReader(r2Form.Encode()))
	reqR2Save.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	reqR2Save.AddCookie(adminCookie)
	recR2Save := httptest.NewRecorder()
	handler.ServeHTTP(recR2Save, reqR2Save)
	if recR2Save.Code != http.StatusSeeOther {
		t.Fatalf("保存 R2 配置失败: %d", recR2Save.Code)
	}

	var mpBuf bytes.Buffer
	mpWriter := multipart.NewWriter(&mpBuf)
	fw, _ := mpWriter.CreateFormFile("file", "test.png")
	_, _ = fw.Write(validPNG)
	_ = mpWriter.Close()
	reqUpload := httptest.NewRequest(http.MethodPost, "/admin/api/r2/upload", &mpBuf)
	reqUpload.Header.Set("Content-Type", mpWriter.FormDataContentType())
	reqUpload.Header.Set("Authorization", "Bearer my-r2-secret-token")
	recUpload := httptest.NewRecorder()
	handler.ServeHTTP(recUpload, reqUpload)
	if recUpload.Code != http.StatusOK || !strings.Contains(recUpload.Body.String(), `"storage":"r2"`) || !strings.Contains(recUpload.Body.String(), "https://cdn.example.test/articles/") {
		t.Fatalf("R2 上传接口返回异常: code=%d body=%s", recUpload.Code, recUpload.Body.String())
	}
	if !strings.HasPrefix(r2PutAuth, "AWS4-HMAC-SHA256 Credential=AKIAEXAMPLE/") || r2PutSHA == "" || r2PutDate == "" {
		t.Fatalf("AWS Signature V4 请求头格式异常: auth=%q sha=%q date=%q", r2PutAuth, r2PutSHA, r2PutDate)
	}

	// 5. 列表「浏览」在「直达」之前，点击「浏览」站内镜像原文与图片（自动上传 R2），底部显示原文地址
	reqAll := httptest.NewRequest(http.MethodGet, "/html/update.html?tab=all", nil)
	recAll := httptest.NewRecorder()
	handler.ServeHTTP(recAll, reqAll)
	allBody := recAll.Body.String()
	idxView := strings.Index(allBody, "u-btn-view")
	idxGo := strings.Index(allBody, "u-btn-go")
	if idxView < 0 || idxGo < 0 || idxView > idxGo {
		t.Fatalf("「浏览」按钮应位于「直达」按钮之前: view=%d go=%d", idxView, idxGo)
	}

	var targetArt Article
	for _, a := range store.Articles(0) {
		if a.Title == "不应出现在技术导航的第三方线报" {
			targetArt = a
			break
		}
	}
	reqMir := httptest.NewRequest(http.MethodGet, fmt.Sprintf("/html/update/3/%d.html", targetArt.ID), nil)
	recMir := httptest.NewRecorder()
	handler.ServeHTTP(recMir, reqMir)
	mirBody := recMir.Body.String()
	if recMir.Code != http.StatusOK {
		t.Fatalf("站内浏览第三方文章失败: code=%d", recMir.Code)
	}
	if !strings.Contains(mirBody, "这是第三方站点的完整正文内容") || strings.Contains(mirBody, "alert('xss')") || !strings.Contains(mirBody, "https://cdn.example.test/articles/") || !strings.Contains(mirBody, "https://mock.example.test/article/demo.html") {
		t.Fatalf("站内原文复现或 R2 图片转存异常:\n%s", mirBody)
	}
}

func TestArticlesSortedByLatestTime(t *testing.T) {
	store, err := NewStore("")
	if err != nil {
		t.Fatalf("NewStore 失败: %v", err)
	}
	store.mu.Lock()
	store.data.Articles = []Article{
		{ID: 1, Kind: 3, Title: "旧周刊", FullTime: "2026-12-04 08:08:05"},
		{ID: 2, Kind: 3, Title: "新周刊", FullTime: "2026-12-11 07:55:00"},
		{ID: 3, Kind: 3, Title: "更早周刊", FullTime: "2026-11-27 08:10:30"},
		{ID: 4, Kind: 3, Title: "当日九点线报", FullTime: "2026-12-11 09:00:00"},
	}
	store.mu.Unlock()

	got := store.Articles(0)
	wantOrder := []string{"2026-12-11 09:00:00", "2026-12-11 07:55:00", "2026-12-04 08:08:05", "2026-11-27 08:10:30"}
	if len(got) != len(wantOrder) {
		t.Fatalf("文章数量不匹配: got=%d", len(got))
	}
	for i, w := range wantOrder {
		if got[i].FullTime != w {
			t.Fatalf("第 %d 条排序错误: got=%s want=%s", i, got[i].FullTime, w)
		}
	}
}

func TestHomeLinksPrioritizeHighWeightSites(t *testing.T) {
	store, err := NewStore("")
	if err != nil {
		t.Fatalf("NewStore 失败: %v", err)
	}
	topSites := store.SitesBySection("top")
	featSites := store.SitesBySection("featured")
	quickSites := store.SitesBySection("quick")
	if len(topSites) != 10 || len(featSites) != 15 || len(quickSites) < 20 {
		t.Fatalf("首页区块数量异常: top=%d feat=%d quick=%d", len(topSites), len(featSites), len(quickSites))
	}
	sumBR := 0
	for _, s := range topSites {
		sumBR += s.BaiduWeight
		if s.BaiduWeight < 9 {
			t.Errorf("TopSites 存在非高权重站点: %s (BR=%d)", s.Name, s.BaiduWeight)
		}
	}
	if sumBR < 90 {
		t.Fatalf("TopSites 总百度权重偏低: %d", sumBR)
	}

	// 验证分类预览默认按点击量（TotalClicks）降序排列
	cats := store.Categories()
	for _, c := range cats {
		prev := store.CategoryPreviewSites(c.ID, 5)
		for i := 1; i < len(prev); i++ {
			if prev[i].TotalClicks > prev[i-1].TotalClicks {
				t.Fatalf("分类 %s 预览未按点击量降序排列: prev[%d]=%d < prev[%d]=%d", c.Name, i-1, prev[i-1].TotalClicks, i, prev[i].TotalClicks)
			}
		}
	}
}

func TestDaohangtxToolsAndAdminCRUD(t *testing.T) {
	app, store, handler := newTestApp(t)

	// 1. 首页「免费工具」直达外链 + 图标，/html/tools.html 包含全部 27 个外链卡片与短字兜底
	reqHome := httptest.NewRequest(http.MethodGet, "/", nil)
	recHome := httptest.NewRecorder()
	handler.ServeHTTP(recHome, reqHome)
	if !strings.Contains(recHome.Body.String(), `href="https://www.cfhezi.com/"`) || !strings.Contains(recHome.Body.String(), `/tool-favicon/cfhezi`) {
		t.Fatalf("首页免费工具区块未正确渲染外链与图标")
	}

	reqTools := httptest.NewRequest(http.MethodGet, "/html/tools.html", nil)
	recTools := httptest.NewRecorder()
	handler.ServeHTTP(recTools, reqTools)
	toolsBody := recTools.Body.String()
	for _, want := range []string{"活动助手", "https://www.cfhezi.com/", "英雄联盟战绩查询", "http://lolbox.duowan.com/staticPub/v3.1/playerSearch.html", "tool-card-link"} {
		if !strings.Contains(toolsBody, want) {
			t.Fatalf("/html/tools.html 缺少预期内容: %s", want)
		}
	}

	app.favicon.allowPrivateIP = true
	app.favicon.client = &http.Client{Transport: roundTripFunc(func(req *http.Request) (*http.Response, error) { return nil, fmt.Errorf("offline") })}
	reqToolFav := httptest.NewRequest(http.MethodGet, "/tool-favicon/cfhezi", nil)
	recToolFav := httptest.NewRecorder()
	handler.ServeHTTP(recToolFav, reqToolFav)
	if recToolFav.Code != http.StatusOK || !strings.Contains(recToolFav.Header().Get("Content-Type"), "image/") {
		t.Fatalf("工具兜底图标接口异常: code=%d ct=%s", recToolFav.Code, recToolFav.Header().Get("Content-Type"))
	}

	// 2. 登录后台校验工具增改删与非法协议拦截
	adminCookie := loginAdminHelper(t, app, handler, "/admin/login", "admin", store.InitialAdminPassword())

	reqLinks := httptest.NewRequest(http.MethodGet, "/admin/links", nil)
	reqLinks.AddCookie(adminCookie)
	recLinks := httptest.NewRecorder()
	handler.ServeHTTP(recLinks, reqLinks)
	csrf := regexp.MustCompile(`name="csrf_token"\s+value="([^"]+)"`).FindStringSubmatch(recLinks.Body.String())[1]

	// 非法 javascript: 链接不得入库
	reqBad := httptest.NewRequest(http.MethodPost, "/admin/tools/save", strings.NewReader(url.Values{
		"csrf_token": {csrf},
		"name":       {"恶意工具"},
		"url":        {"javascript:alert(1)"},
	}.Encode()))
	reqBad.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	reqBad.AddCookie(adminCookie)
	handler.ServeHTTP(httptest.NewRecorder(), reqBad)
	if len(store.Tools()) != 27 {
		t.Fatalf("非法 URL 工具不应入库，当前=%d", len(store.Tools()))
	}

	// 新增合法工具并随后删除
	reqAdd := httptest.NewRequest(http.MethodPost, "/admin/tools/save", strings.NewReader(url.Values{
		"csrf_token": {csrf},
		"name":       {"O站测试工具"},
		"short_name": {"O站工具"},
		"url":        {"https://openorigin.link/tools"},
		"desc":       {"测试新增外链工具"},
	}.Encode()))
	reqAdd.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	reqAdd.AddCookie(adminCookie)
	recAdd := httptest.NewRecorder()
	handler.ServeHTTP(recAdd, reqAdd)
	if recAdd.Code != http.StatusSeeOther || len(store.Tools()) != 28 {
		t.Fatalf("后台新增工具失败: code=%d count=%d", recAdd.Code, len(store.Tools()))
	}
	added := store.Tools()[len(store.Tools())-1]

	reqDel := httptest.NewRequest(http.MethodPost, "/admin/tools/delete", strings.NewReader(url.Values{
		"csrf_token": {csrf},
		"id":         {added.ID},
	}.Encode()))
	reqDel.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	reqDel.AddCookie(adminCookie)
	recDel := httptest.NewRecorder()
	handler.ServeHTTP(recDel, reqDel)
	if recDel.Code != http.StatusSeeOther || len(store.Tools()) != 27 {
		t.Fatalf("后台删除工具失败: code=%d count=%d", recDel.Code, len(store.Tools()))
	}
}

func TestVersionAndAdminDisplay(t *testing.T) {
	v := currentVersion()
	if !strings.HasPrefix(v, "v") {
		t.Fatalf("currentVersion 格式异常: %q", v)
	}
	app, _, handler := newTestApp(t)
	adminCookie := loginAdminHelper(t, app, handler, "/admin/login", "admin", app.store.InitialAdminPassword())

	reqDash := httptest.NewRequest(http.MethodGet, "/admin", nil)
	reqDash.AddCookie(adminCookie)
	recDash := httptest.NewRecorder()
	handler.ServeHTTP(recDash, reqDash)
	if !strings.Contains(recDash.Body.String(), v) {
		t.Fatalf("后台界面未渲染当前版本号 %q", v)
	}
}

func TestMirrorImageAntiHotlink567AndR2Error(t *testing.T) {
	validPNG := []byte{0x89, 0x50, 0x4E, 0x47, 0x0D, 0x0A, 0x1A, 0x0A, 0x00, 0x00, 0x00, 0x0D}

	muxMock := http.NewServeMux()
	muxMock.HandleFunc("/img/anti.png", func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("Referer") != "https://www.coolapk.example/" {
			w.WriteHeader(567)
			return
		}
		w.Header().Set("Content-Type", "image/png")
		_, _ = w.Write(validPNG)
	})
	muxMock.HandleFunc("/bad-bucket/", func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusForbidden)
		_, _ = w.Write([]byte("AccessDenied"))
	})

	_, store, _ := newTestApp(t)
	media := NewMediaStorageService(t.TempDir(), store, true)
	media.client = &http.Client{
		Transport: roundTripFunc(func(req *http.Request) (*http.Response, error) {
			rec := httptest.NewRecorder()
			muxMock.ServeHTTP(rec, req)
			res := rec.Result()
			res.Request = req
			return res, nil
		}),
	}

	// 1. 无 Referer 返回 HTTP 567 时，自动切换根站 Referer 重试并返回成功
	res, err := media.MirrorImageURL(context.Background(), "https://static.coolapk.example/img/anti.png", "")
	if err != nil || res.Storage != "local" || !strings.HasPrefix(res.URL, "/media/") {
		t.Fatalf("防盗链 HTTP 567 自动重试失败: res=%+v err=%v", res, err)
	}

	// 2. R2 上传失败时应安全降级至 local 并透出 R2Error 供前端诊断
	if err := store.UpdateR2Config(R2Config{
		Enabled:         true,
		Endpoint:        "https://r2.mock.test",
		Bucket:          "bad-bucket",
		AccessKeyID:     "AKIA",
		SecretAccessKey: "SECRET",
		PublicBaseURL:   "https://cdn.example.test",
	}); err != nil {
		t.Fatalf("保存 R2 配置失败: %v", err)
	}
	res2, err := media.UploadBytes(context.Background(), validPNG, "image/png")
	if _, strictErr := media.UploadBytes(context.WithValue(context.Background(), imagePolicy{}, "strict"), validPNG, ""); strictErr == nil || !strings.Contains(strictErr.Error(), "未保存到本地") {
		t.Fatal(strictErr)
	}
	if local, localErr := media.UploadBytes(context.WithValue(context.Background(), imagePolicy{}, "local"), validPNG, ""); localErr != nil || local.Storage != "local" || local.R2Error != "" {
		t.Fatal(localErr)
	}
	if err != nil || res2.Storage != "local" || !strings.Contains(res2.R2Error, "403") {
		t.Fatalf("R2 失败降级或错误诊断异常: res=%+v err=%v", res2, err)
	}
}

func TestCustomAdminPathHotSwitchAndHideOld(t *testing.T) {
	app, store, handler := newTestApp(t)

	// 1. 校验非法目录名与系统保留路径
	for _, bad := range []string{"", "/", "/static", "/html", "/a/b", "/中文目录", "/x"} {
		if _, _, err := store.UpdateAdminPath(bad, false); err == nil {
			t.Fatalf("应拒绝非法或保留后台目录 %q", bad)
		}
	}

	// 2. 登录默认 /admin 后台
	adminCookie := loginAdminHelper(t, app, handler, "/admin/login", "admin", store.InitialAdminPassword())

	reqSet := httptest.NewRequest(http.MethodGet, "/admin/settings", nil)
	reqSet.AddCookie(adminCookie)
	recSet := httptest.NewRecorder()
	handler.ServeHTTP(recSet, reqSet)
	csrf := regexp.MustCompile(`name="csrf_token"\s+value="([^"]+)"`).FindStringSubmatch(recSet.Body.String())[1]

	// 3. 修改后台目录为 /panel-9527 并隐藏页脚管理后台入口
	reqSwitch := httptest.NewRequest(http.MethodPost, "/admin/settings/admin-path", strings.NewReader(url.Values{
		"csrf_token":  {csrf},
		"admin_path":  {"panel-9527"},
		"hide_footer": {"1"},
	}.Encode()))
	reqSwitch.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	reqSwitch.AddCookie(adminCookie)
	recSwitch := httptest.NewRecorder()
	handler.ServeHTTP(recSwitch, reqSwitch)
	if recSwitch.Code != http.StatusSeeOther || !strings.HasPrefix(recSwitch.Header().Get("Location"), "/panel-9527/settings") {
		t.Fatalf("切换后台目录后重定向异常: code=%d loc=%s", recSwitch.Code, recSwitch.Header().Get("Location"))
	}
	var newCookie *http.Cookie
	for _, c := range recSwitch.Result().Cookies() {
		if c.Name == "dhz_admin_sid" && c.Path == "/panel-9527" && c.Value != "" {
			newCookie = c
		}
	}
	if newCookie == nil {
		t.Fatalf("切换后台目录后未签发新路径 Cookie: %+v", recSwitch.Result().Cookies())
	}

	// 4. 原 /admin 与 /admin/login 必须全部返回 404
	for _, oldURL := range []string{"/admin", "/admin/", "/admin/login", "/admin/settings"} {
		reqOld := httptest.NewRequest(http.MethodGet, oldURL, nil)
		recOld := httptest.NewRecorder()
		handler.ServeHTTP(recOld, reqOld)
		if recOld.Code != http.StatusNotFound {
			t.Fatalf("修改后台目录后旧路径 %s 应返回 404，实际 %d", oldURL, recOld.Code)
		}
	}

	// 5. 新路径可免重登直接访问且模板不含硬编码 /admin/ 表单或接口
	reqNewSet := httptest.NewRequest(http.MethodGet, "/panel-9527/settings", nil)
	reqNewSet.AddCookie(newCookie)
	recNewSet := httptest.NewRecorder()
	handler.ServeHTTP(recNewSet, reqNewSet)
	newBody := recNewSet.Body.String()
	if recNewSet.Code != http.StatusOK || !strings.Contains(newBody, `action="/panel-9527/settings/admin-path"`) {
		t.Fatalf("新后台路径渲染异常: code=%d", recNewSet.Code)
	}
	if strings.Contains(newBody, `action="/admin/`) || strings.Contains(newBody, `href="/admin`) {
		t.Fatalf("新后台页面仍残留硬编码 /admin 链接或表单")
	}

	// 6. 验证前台页脚已移除管理后台入口且 robots.txt 不泄露新路径
	reqHome := httptest.NewRequest(http.MethodGet, "/", nil)
	recHome := httptest.NewRecorder()
	handler.ServeHTTP(recHome, reqHome)
	if strings.Contains(recHome.Body.String(), "管理后台") {
		t.Fatalf("勾选隐藏后前台页脚不应再显示管理后台入口")
	}
	reqRobots := httptest.NewRequest(http.MethodGet, "/robots.txt", nil)
	recRobots := httptest.NewRecorder()
	handler.ServeHTTP(recRobots, reqRobots)
	if strings.Contains(recRobots.Body.String(), "panel-9527") {
		t.Fatalf("robots.txt 不应泄露自定义后台目录")
	}

	// 7. 命令行 EnsureAdminPath 恢复默认路径正常
	if err := store.EnsureAdminPath("/admin"); err != nil || store.AdminPath() != "/admin" {
		t.Fatalf("EnsureAdminPath 恢复默认路径失败: err=%v path=%s", err, store.AdminPath())
	}
}

func TestPagesRichTextInitialClicks15DayTrendSitemapAndPromo(t *testing.T) {
	app, store, handler := newTestApp(t)

	// 1. 登录后台
	adminCookie := loginAdminHelper(t, app, handler, "/admin/login", "admin", store.InitialAdminPassword())

	reqPages := httptest.NewRequest(http.MethodGet, "/admin/pages", nil)
	reqPages.AddCookie(adminCookie)
	recPages := httptest.NewRecorder()
	handler.ServeHTTP(recPages, reqPages)
	if recPages.Code != http.StatusOK {
		t.Fatalf("GET /admin/pages 状态码=%d", recPages.Code)
	}
	csrf := regexp.MustCompile(`name="csrf_token"\s+value="([^"]+)"`).FindStringSubmatch(recPages.Body.String())[1]

	// 2. 运营位：黄金推荐位 + 三列图片广告位配置并验证首页渲染
	promoForm := url.Values{
		"csrf_token":            {csrf},
		"gold_spot_label":       {"精选黄金位"},
		"gold_spot_action_text": {"申请上榜"},
		"gold_spot_action_url":  {"/send.html"},
		"spot_name":             {"自定义推荐站"},
		"spot_desc":             {"自定义推荐简介"},
		"spot_url":              {"https://custom-spot.example.test/"},
		"spot_icon":             {"https://custom-spot.example.test/spot1.png"},
		"spot_site_id":          {"0"},
		"banner_image":          {"/media/ad1.png", "", "/media/ad3.png"},
		"banner_link":           {"https://ad1.example.test/", "/ad.html", "https://ad3.example.test/"},
		"banner_title":          {"广告图1", "虚位以待", "广告图3"},
		"banner_subtitle":       {"", "OPEN.TEST", ""},
		"banner_tag":            {"", "", ""},
		"banner_style":          {"blue", "center", "red"},
		"banner_newtab":         {"1", "0", "1"},
	}
	reqPromo := httptest.NewRequest(http.MethodPost, "/admin/pages/promo", strings.NewReader(promoForm.Encode()))
	reqPromo.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	reqPromo.AddCookie(adminCookie)
	recPromo := httptest.NewRecorder()
	handler.ServeHTTP(recPromo, reqPromo)
	if recPromo.Code != http.StatusSeeOther {
		t.Fatalf("保存运营位失败: %d", recPromo.Code)
	}

	reqHome := httptest.NewRequest(http.MethodGet, "/", nil)
	recHome := httptest.NewRecorder()
	handler.ServeHTTP(recHome, reqHome)
	homeBody := recHome.Body.String()
	for _, want := range []string{"精选黄金位", "自定义推荐站", "/media/ad1.png", "gg-banner-img", "https://ad1.example.test/"} {
		if !strings.Contains(homeBody, want) {
			t.Fatalf("首页未渲染后台运营位内容 %q", want)
		}
	}

	// 3. 单页与右侧「收录条件」富文本编辑 + XSS 清洗验证
	pageForm := url.Values{
		"csrf_token":      {csrf},
		"banner_text":     {"共建纯净技术导航生态"},
		"rules_title":     {"最新收录要求："},
		"rules_html":      {"<p>1、原创技术优先</p><script>alert(1)</script>"},
		"about_html":      {`<p>欢迎访问<img src="/media/about.png" onclick="alert(2)" alt="介绍图"></p>`},
		"ad_html":         {`<table><thead><tr><th>位置</th><th>价格</th></tr></thead><tbody><tr><td>通栏</td><td>888</td></tr></tbody></table>`},
		"send_intro_html": {"<p>提交后 24 小时内审核</p>"},
		"idea_intro_html": {"<p>感谢反馈死链</p>"},
	}
	reqPageSave := httptest.NewRequest(http.MethodPost, "/admin/pages/content", strings.NewReader(pageForm.Encode()))
	reqPageSave.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	reqPageSave.AddCookie(adminCookie)
	if rec := httptest.NewRecorder(); func() int { handler.ServeHTTP(rec, reqPageSave); return rec.Code }() != http.StatusSeeOther {
		t.Fatalf("保存单页配置失败")
	}
	reqAbout := httptest.NewRequest(http.MethodGet, "/about.html", nil)
	recAbout := httptest.NewRecorder()
	handler.ServeHTTP(recAbout, reqAbout)
	aboutBody := recAbout.Body.String()
	if !strings.Contains(aboutBody, "共建纯净技术导航生态") || !strings.Contains(aboutBody, "最新收录要求：") || !strings.Contains(aboutBody, `/media/about.png`) || strings.Contains(aboutBody, "alert(1)") || strings.Contains(aboutBody, "onclick") {
		t.Fatalf("单页动态渲染或 XSS 清洗异常:\n%s", aboutBody)
	}

	// 4. 文章富文本图文发布 + 初始点击量 & 软件初始点击量
	reqArt := httptest.NewRequest(http.MethodPost, "/admin/articles/save", strings.NewReader(url.Values{
		"csrf_token":   {csrf},
		"kind":         {"3"},
		"source_name":  {"技术导航"},
		"badge":        {"技术导航"},
		"title":        {"富文本带图教程测试"},
		"views":        {"666"},
		"content_html": {`<h2>第一步</h2><p>图文并茂测试<img src="/media/step1.png" alt="配图"></p><script>alert(9)</script>`},
	}.Encode()))
	reqArt.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	reqArt.AddCookie(adminCookie)
	handler.ServeHTTP(httptest.NewRecorder(), reqArt)
	arts := store.Articles(3)
	if arts[0].Title != "富文本带图教程测试" || arts[0].Views != 666 || !strings.Contains(arts[0].ContentHTML, "/media/step1.png") || strings.Contains(arts[0].ContentHTML, "<script>") {
		t.Fatalf("富文本文章或初始点击量异常: %+v", arts[0])
	}

	reqSw := httptest.NewRequest(http.MethodPost, "/admin/softwares/save", strings.NewReader(url.Values{
		"csrf_token":   {csrf},
		"name":         {"测试初始点击软件"},
		"download_url": {"https://soft.example.test/app.zip"},
		"views":        {"888"},
	}.Encode()))
	reqSw.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	reqSw.AddCookie(adminCookie)
	handler.ServeHTTP(httptest.NewRecorder(), reqSw)
	if store.Softwares()[0].Views != 888 {
		t.Fatalf("软件初始点击量未生效: %+v", store.Softwares()[0])
	}

	// 5. 站点初始点击量 + 15天趋势滚动与满宽 SVG
	reqSite := httptest.NewRequest(http.MethodPost, "/admin/sites/save", strings.NewReader(url.Values{
		"csrf_token":   {csrf},
		"category_id":  {"1"},
		"name":         {"初始点击测试站"},
		"url":          {"https://clicks.example.test/"},
		"clicks_set":   {"1"},
		"today_clicks": {"25"},
		"month_clicks": {"250"},
		"total_clicks": {"2500"},
	}.Encode()))
	reqSite.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	reqSite.AddCookie(adminCookie)
	handler.ServeHTTP(httptest.NewRecorder(), reqSite)
	created := store.SitesByCategory(1, "初始点击测试站")[0]
	if created.TodayClicks != 25 || created.MonthClicks != 250 || created.TotalClicks != 2500 {
		t.Fatalf("站点初始点击量异常: %+v", created)
	}
	created.Trend = []int{1, 2, 3, 4, 5, 6, 7, 8, 9, 10, 11, 12, 13, 14, 15, 16, 17}
	created.TrendDate = time.Now().AddDate(0, 0, -2).Format("2006-01-02")
	rollSiteTrend(&created, time.Now())
	if len(created.Trend) != 15 {
		t.Fatalf("15天趋势窗口裁剪失败: len=%d", len(created.Trend))
	}
	svg := string(buildTrendSVG(created))
	if !strings.Contains(svg, `viewBox="0 0 1100 220"`) || !strings.Contains(svg, `15日人气走势`) {
		t.Fatalf("15天满宽趋势 SVG 输出异常: %s", svg)
	}

	// 6. Sitemap 自动更新配置与立即重建
	reqSM := httptest.NewRequest(http.MethodPost, "/admin/settings/sitemap", strings.NewReader(url.Values{
		"csrf_token":           {csrf},
		"sitemap_interval_min": {"30"},
		"sitemap_base_url":     {"https://nav.example.test"},
	}.Encode()))
	reqSM.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	reqSM.AddCookie(adminCookie)
	handler.ServeHTTP(httptest.NewRecorder(), reqSM)
	reqXML := httptest.NewRequest(http.MethodGet, "/sitemap.xml", nil)
	recXML := httptest.NewRecorder()
	handler.ServeHTTP(recXML, reqXML)
	if recXML.Code != http.StatusOK || !strings.Contains(recXML.Body.String(), "https://nav.example.test/html/ls/") {
		t.Fatalf("Sitemap 重建或主域名配置未生效: code=%d", recXML.Code)
	}
}

func TestHomeUpdateInternalLinksAndManualClickSorting(t *testing.T) {
	app, store, handler := newTestApp(t)

	// 1. 首页「资源更新」与「新鲜趣事」即使含 ExternalURL，也统一输出站内详情链接
	nowFull := time.Now().Format("2006-01-02 15:04:05")
	added, _, err := store.IngestCrawledArticles(CrawlSource{
		ID:         99,
		Name:       "爱Q生活网",
		TargetKind: 3,
		Badge:      "第三方",
	}, []CrawledItem{
		{
			Title:       "测试第三方采集线报跳站内详情",
			URL:         "https://external.example.test/post/1001",
			PublishedAt: nowFull,
			HasDate:     true,
		},
	})
	if err != nil || added != 1 {
		t.Fatalf("导入采集文章失败: added=%d err=%v", added, err)
	}
	art3 := store.Articles(3)[0]
	art1, err := store.AddArticleWithOptions(1, "活动资讯", "新鲜趣事", "测试新鲜趣事跳站内详情", "趣事摘要", "趣事正文", "<p>趣事正文</p>", 5)
	if err != nil {
		t.Fatalf("保存趣事文章失败: %v", err)
	}

	reqHome := httptest.NewRequest(http.MethodGet, "/", nil)
	recHome := httptest.NewRecorder()
	handler.ServeHTTP(recHome, reqHome)
	homeBody := recHome.Body.String()
	wantArt3 := fmt.Sprintf(`href="/html/update/3/%d.html"`, art3.ID)
	wantArt1 := fmt.Sprintf(`href="/html/update/1/%d.html"`, art1.ID)
	if !strings.Contains(homeBody, wantArt3) || !strings.Contains(homeBody, wantArt1) {
		t.Fatalf("首页未渲染站内详情链接: want3=%s want1=%s", wantArt3, wantArt1)
	}
	if strings.Contains(homeBody, fmt.Sprintf("/article-go/%d", art3.ID)) || strings.Contains(homeBody, fmt.Sprintf("/article-go/%d", art1.ID)) {
		t.Fatalf("首页仍存在旧的 /article-go/ 外链直跳")
	}

	reqDetail := httptest.NewRequest(http.MethodGet, fmt.Sprintf("/html/update/3/%d.html", art3.ID), nil)
	recDetail := httptest.NewRecorder()
	handler.ServeHTTP(recDetail, reqDetail)
	if recDetail.Code != http.StatusOK || !strings.Contains(recDetail.Body.String(), "https://external.example.test/post/1001") {
		t.Fatalf("站内详情页未正常渲染原文地址: code=%d", recDetail.Code)
	}

	// 2. 分类预览与分类列表页按点击量降序排列
	catSites := store.SitesByCategory(1, "")
	if len(catSites) < 3 {
		t.Fatalf("分类 1 站点不足 3 个")
	}
	lowSite := catSites[len(catSites)-1]
	lowSite.TotalClicks = catSites[0].TotalClicks + 5000
	lowSite.MonthClicks = lowSite.TotalClicks
	if _, err := store.SaveSite(lowSite, true); err != nil {
		t.Fatalf("提升点击量失败: %v", err)
	}
	previewAfterClicks := store.CategoryPreviewSites(1, 5)
	if previewAfterClicks[0].ID != lowSite.ID {
		t.Fatalf("点击量最高站点未排到分类预览第1位: got=%d want=%d", previewAfterClicks[0].ID, lowSite.ID)
	}
	reqCat := httptest.NewRequest(http.MethodGet, "/html/ls/1.html", nil)
	recCat := httptest.NewRecorder()
	handler.ServeHTTP(recCat, reqCat)
	if recCat.Code != http.StatusOK || !strings.Contains(recCat.Body.String(), lowSite.Name) {
		t.Fatalf("分类页渲染异常: code=%d", recCat.Code)
	}

	// 3. 登录后台验证站点手动设位、置顶/上下移、拖拽 API 重排、清空恢复热度
	adminCookie := loginAdminHelper(t, app, handler, "/admin/login", "admin", store.InitialAdminPassword())

	reqSitesPage := httptest.NewRequest(http.MethodGet, "/admin/sites", nil)
	reqSitesPage.AddCookie(adminCookie)
	recSitesPage := httptest.NewRecorder()
	handler.ServeHTTP(recSitesPage, reqSitesPage)
	csrf := regexp.MustCompile(`name="csrf_token"\s+value="([^"]+)"`).FindStringSubmatch(recSitesPage.Body.String())[1]

	secondSite := previewAfterClicks[1]
	thirdSite := previewAfterClicks[2]

	// 3a. 给 thirdSite 设 sort_order=1，立即超车到分类预览与列表第1位
	reqSort := httptest.NewRequest(http.MethodPost, "/admin/sites/sort", strings.NewReader(url.Values{
		"csrf_token": {csrf},
		"id":         {fmt.Sprintf("%d", thirdSite.ID)},
		"sort_order": {"1"},
		"ret_cat":    {"1"},
	}.Encode()))
	reqSort.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	reqSort.AddCookie(adminCookie)
	handler.ServeHTTP(httptest.NewRecorder(), reqSort)
	if got := store.CategoryPreviewSites(1, 5)[0].ID; got != thirdSite.ID {
		t.Fatalf("手动设位 sort_order=1 未置顶: got=%d want=%d", got, thirdSite.ID)
	}

	// 3b. 测试 pin 置顶与 down 下移
	reqPin := httptest.NewRequest(http.MethodPost, "/admin/sites/move", strings.NewReader(url.Values{
		"csrf_token": {csrf},
		"id":         {fmt.Sprintf("%d", secondSite.ID)},
		"dir":        {"pin"},
		"ret_cat":    {"1"},
	}.Encode()))
	reqPin.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	reqPin.AddCookie(adminCookie)
	handler.ServeHTTP(httptest.NewRecorder(), reqPin)
	if got := store.SitesByCategory(1, "")[0].ID; got != secondSite.ID {
		t.Fatalf("一键置顶未生效: got=%d want=%d", got, secondSite.ID)
	}

	// 3c. 测试拖拽 API /admin/api/sites/reorder
	reqReorder := httptest.NewRequest(http.MethodPost, "/admin/api/sites/reorder", strings.NewReader(url.Values{
		"csrf_token": {csrf},
		"ids":        {fmt.Sprintf("%d,%d,%d", lowSite.ID, thirdSite.ID, secondSite.ID)},
		"offset":     {"0"},
	}.Encode()))
	reqReorder.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	reqReorder.AddCookie(adminCookie)
	recReorder := httptest.NewRecorder()
	handler.ServeHTTP(recReorder, reqReorder)
	if recReorder.Code != http.StatusOK || !strings.Contains(recReorder.Body.String(), `"ok":true`) {
		t.Fatalf("站点拖拽重排接口失败: code=%d body=%s", recReorder.Code, recReorder.Body.String())
	}
	reordered := store.CategoryPreviewSites(1, 3)
	if reordered[0].ID != lowSite.ID || reordered[1].ID != thirdSite.ID || reordered[2].ID != secondSite.ID {
		t.Fatalf("站点拖拽重排顺序未生效: %+v", []int{reordered[0].ID, reordered[1].ID, reordered[2].ID})
	}

	// 3d. 清空分类手动排序，恢复纯点击量降序
	reqReset := httptest.NewRequest(http.MethodPost, "/admin/sites/reset-sort", strings.NewReader(url.Values{
		"csrf_token": {csrf},
		"cat":        {"1"},
		"ret_cat":    {"1"},
	}.Encode()))
	reqReset.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	reqReset.AddCookie(adminCookie)
	handler.ServeHTTP(httptest.NewRecorder(), reqReset)
	afterReset := store.SitesByCategory(1, "")
	for i := 1; i < len(afterReset); i++ {
		if afterReset[i].SortOrder != 0 {
			t.Fatalf("清空手动排序后仍有 SortOrder!=0: id=%d order=%d", afterReset[i].ID, afterReset[i].SortOrder)
		}
		if afterReset[i].TotalClicks > afterReset[i-1].TotalClicks {
			t.Fatalf("恢复纯热度后未按点击量降序: %d > %d", afterReset[i].TotalClicks, afterReset[i-1].TotalClicks)
		}
	}

	// 4. 分类手动排序（置顶 / 下移 / 拖拽重排）同步前后台
	catsBefore := store.Categories()
	lastCat := catsBefore[len(catsBefore)-1]
	reqCatTop := httptest.NewRequest(http.MethodPost, "/admin/categories/move", strings.NewReader(url.Values{
		"csrf_token": {csrf},
		"id":         {fmt.Sprintf("%d", lastCat.ID)},
		"dir":        {"top"},
	}.Encode()))
	reqCatTop.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	reqCatTop.AddCookie(adminCookie)
	handler.ServeHTTP(httptest.NewRecorder(), reqCatTop)
	if store.Categories()[0].ID != lastCat.ID {
		t.Fatalf("分类置顶未生效: got=%d want=%d", store.Categories()[0].ID, lastCat.ID)
	}

	// 恢复原分类顺序通过拖拽 API
	origIDs := make([]string, 0, len(catsBefore))
	for _, c := range catsBefore {
		origIDs = append(origIDs, fmt.Sprintf("%d", c.ID))
	}
	reqCatReorder := httptest.NewRequest(http.MethodPost, "/admin/api/categories/reorder", strings.NewReader(url.Values{
		"csrf_token": {csrf},
		"ids":        {strings.Join(origIDs, ",")},
	}.Encode()))
	reqCatReorder.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	reqCatReorder.AddCookie(adminCookie)
	recCatReorder := httptest.NewRecorder()
	handler.ServeHTTP(recCatReorder, reqCatReorder)
	if recCatReorder.Code != http.StatusOK || store.Categories()[0].ID != catsBefore[0].ID {
		t.Fatalf("分类拖拽重排未生效: code=%d", recCatReorder.Code)
	}
}

func TestChannelsEditDeleteCrawlerFaviconAndNonDestructiveUpgrade(t *testing.T) {
	app, store, handler := newTestApp(t)
	app.favicon.allowPrivateIP = true

	// 1. 默认已将 5 个内置目录迁移至后台管理，且默认联系方式/域名正确
	chs := store.ResourceChannels()
	if len(chs) < 5 {
		t.Fatalf("默认内置目录数量不足 5: got=%d", len(chs))
	}
	if store.Settings().ContactQQ != "52fenxiangba@gmail.com" || store.Settings().SitemapBaseURL != "https://daohang.52fxb.com" {
		t.Fatalf("默认联系方式或主域名未更新: qq=%q base=%q", store.Settings().ContactQQ, store.Settings().SitemapBaseURL)
	}
	if !strings.Contains(store.Settings().Pages.AdHTML, "52fenxiangba@gmail.com") || !strings.Contains(store.Settings().Pages.RulesHTML, "daohang.52fxb.com") {
		t.Fatalf("默认单页或收录条件未更新联系方式/域名")
	}

	adminCookie := loginAdminHelper(t, app, handler, "/admin/login", "admin", store.InitialAdminPassword())

	reqContent := httptest.NewRequest(http.MethodGet, "/admin/content", nil)
	reqContent.AddCookie(adminCookie)
	recContent := httptest.NewRecorder()
	handler.ServeHTTP(recContent, reqContent)
	contentBody := recContent.Body.String()
	for _, name := range []string{"爱Q生活网", "小刀娱乐网", "QQ业务乐园", "QQ技术网", "QQ资源网"} {
		if !strings.Contains(contentBody, name) {
			t.Fatalf("后台目录管理缺少内置目录 %s", name)
		}
	}
	csrf := regexp.MustCompile(`name="csrf_token"\s+value="([^"]+)"`).FindStringSubmatch(contentBody)[1]

	// 2. 编辑目录改名 + 同步文章 SourceName 与前台左栏；删除目录后左栏同步消失
	targetCh := chs[1] // 小刀娱乐网
	reqEditCh := httptest.NewRequest(http.MethodPost, "/admin/channels/save", strings.NewReader(url.Values{
		"csrf_token": {csrf},
		"id":         {fmt.Sprintf("%d", targetCh.ID)},
		"name":       {"小刀改名测试"},
		"mode":       {"third_party"},
		"scope":      {"article"},
		"badge":      {"改名徽标"},
		"source_url": {"https://www.x6d.com/"},
	}.Encode()))
	reqEditCh.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	reqEditCh.AddCookie(adminCookie)
	handler.ServeHTTP(httptest.NewRecorder(), reqEditCh)

	reqUpd := httptest.NewRequest(http.MethodGet, "/html/update.html", nil)
	recUpd := httptest.NewRecorder()
	handler.ServeHTTP(recUpd, reqUpd)
	if !strings.Contains(recUpd.Body.String(), "小刀改名测试") {
		t.Fatalf("目录改名后前台左栏未同步更新")
	}

	reqDelCh := httptest.NewRequest(http.MethodPost, "/admin/channels/delete", strings.NewReader(url.Values{
		"csrf_token": {csrf},
		"id":         {fmt.Sprintf("%d", targetCh.ID)},
	}.Encode()))
	reqDelCh.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	reqDelCh.AddCookie(adminCookie)
	handler.ServeHTTP(httptest.NewRecorder(), reqDelCh)

	recUpdAfterDel := httptest.NewRecorder()
	handler.ServeHTTP(recUpdAfterDel, httptest.NewRequest(http.MethodGet, "/html/update.html", nil))
	if strings.Contains(recUpdAfterDel.Body.String(), "src=小刀改名测试") {
		t.Fatalf("删除目录后前台左栏仍残留已删除目录")
	}

	// 3. 模拟 RSS 子路径抓取源（/feed.xml 无 /favicon.ico，仅根首页带 <link rel="icon">），验证自动回退抓 ICO 与图标端点
	png1x1 := []byte{
		0x89, 0x50, 0x4e, 0x47, 0x0d, 0x0a, 0x1a, 0x0a, 0x00, 0x00, 0x00, 0x0d,
		0x49, 0x48, 0x44, 0x52, 0x00, 0x00, 0x00, 0x01, 0x00, 0x00, 0x00, 0x01,
		0x08, 0x06, 0x00, 0x00, 0x00, 0x1f, 0x15, 0xc4, 0x89, 0x00, 0x00, 0x00,
		0x0a, 0x49, 0x44, 0x41, 0x54, 0x78, 0x9c, 0x63, 0x00, 0x01, 0x00, 0x00,
		0x05, 0x00, 0x01, 0x0d, 0x0a, 0x2d, 0xb4, 0x00, 0x00, 0x00, 0x00, 0x49,
		0x45, 0x4e, 0x44, 0xae, 0x42, 0x60, 0x82,
	}
	icoMux := http.NewServeMux()
	icoMux.HandleFunc("/assets/site.png", func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "image/png")
		_, _ = w.Write(png1x1)
	})
	icoMux.HandleFunc("/feed.xml", func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/xml")
		_, _ = w.Write([]byte(`<rss><channel><title>Test</title></channel></rss>`))
	})
	icoMux.HandleFunc("/", func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/" {
			http.NotFound(w, r)
			return
		}
		w.Header().Set("Content-Type", "text/html")
		_, _ = w.Write([]byte(`<!doctype html><html><head><link rel="icon" href="/assets/site.png"></head><body>ok</body></html>`))
	})

	app.favicon.client = &http.Client{
		Transport: roundTripFunc(func(req *http.Request) (*http.Response, error) {
			rec := httptest.NewRecorder()
			icoMux.ServeHTTP(rec, req)
			return rec.Result(), nil
		}),
	}

	savedSrc, err := store.SaveCrawlSource(CrawlSource{
		Name:    "RSS回退图标测试源",
		Kind:    "rss",
		URL:     "http://127.0.0.1:9999/feed.xml",
		Badge:   "测试",
		Enabled: true,
	})
	if err != nil {
		t.Fatalf("保存测试抓取源失败: %v", err)
	}
	reqRefresh := httptest.NewRequest(http.MethodPost, "/admin/crawler/sources/refresh-icon", strings.NewReader(url.Values{
		"csrf_token": {csrf},
		"id":         {fmt.Sprintf("%d", savedSrc.ID)},
	}.Encode()))
	reqRefresh.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	reqRefresh.AddCookie(adminCookie)
	recRefresh := httptest.NewRecorder()
	handler.ServeHTTP(recRefresh, reqRefresh)
	loc, _ := url.QueryUnescape(recRefresh.Header().Get("Location"))

	updatedSrc, _ := store.CrawlSourceByID(savedSrc.ID)
	if updatedSrc.IconURL != "http://127.0.0.1:9999/assets/site.png" {
		t.Fatalf("抓取源 RSS 子路径未自动回退抓到主站 ICO: src=%+v loc=%s", updatedSrc, loc)
	}
	recFav := httptest.NewRecorder()
	handler.ServeHTTP(recFav, httptest.NewRequest(http.MethodGet, fmt.Sprintf("/crawler-favicon/%d", savedSrc.ID), nil))
	if recFav.Code != http.StatusFound || recFav.Header().Get("Location") != updatedSrc.IconURL {
		t.Fatalf("GET /crawler-favicon/%d 未重定向到远程图标: code=%d ct=%s", savedSrc.ID, recFav.Code, recFav.Header().Get("Content-Type"))
	}

	// 4. 绝不覆盖服务器已修改/新增/删除的数据（模拟存量库升级重启）
	persistPath := filepath.Join(t.TempDir(), "server_store.json")
	srvStore, err := NewStore(persistPath)
	if err != nil {
		t.Fatalf("初始化服务器库失败: %v", err)
	}
	customSite, err := srvStore.SaveSite(Site{
		CategoryID: 1,
		Name:       "服务器站长新增站点",
		URL:        "https://custom-user-added.example.test/",
		Desc:       "不可丢失",
		Section:    "top",
	})
	if err != nil {
		t.Fatalf("新增自定义站点失败: %v", err)
	}
	customCh, err := srvStore.SaveResourceChannel(ResourceChannel{
		Name:  "服务器自定义目录",
		Mode:  "local",
		Scope: "article",
		Badge: "原创",
	})
	if err != nil {
		t.Fatalf("新增自定义目录失败: %v", err)
	}
	// 删除一个默认内置目录和默认站点，验证重启后不会复活
	_ = srvStore.DeleteResourceChannel(1)
	_ = srvStore.DeleteSite(12)
	_ = srvStore.UpdateSettings("自定义导航标题", "desc", "kw", "custom@my.test", "ICP", "Copy")

	reloaded, err := NewStore(persistPath)
	if err != nil {
		t.Fatalf("重载服务器库失败: %v", err)
	}
	if _, ok := reloaded.SiteByID(customSite.ID); !ok {
		t.Fatalf("升级后站长新增站点丢失!")
	}
	if _, ok := reloaded.ResourceChannelByID(customCh.ID); !ok {
		t.Fatalf("升级后站长新增目录丢失!")
	}
	if _, ok := reloaded.ResourceChannelByID(1); ok {
		t.Fatalf("升级后已删除的默认目录不应该复活!")
	}
	if _, ok := reloaded.SiteByID(12); ok {
		t.Fatalf("升级后已删除的默认站点不应该复活!")
	}
	if reloaded.Settings().ContactQQ != "custom@my.test" {
		t.Fatalf("升级覆盖了站长自定义的联系方式: got=%q", reloaded.Settings().ContactQQ)
	}
}

func TestQQDHTXImportAndArticleEditBatchDelete(t *testing.T) {
	// 1. 验证 seed_qqdhtx.json 可正常嵌入读取且站点数与网址合法
	rawSeed, err := embeddedFS.ReadFile("seed_qqdhtx.json")
	if err != nil {
		t.Fatalf("读取嵌入 seed_qqdhtx.json 失败: %v", err)
	}
	var qqdSeed struct {
		Sites []struct {
			Name string `json:"name"`
			URL  string `json:"url"`
		} `json:"sites"`
	}
	if err := json.Unmarshal(rawSeed, &qqdSeed); err != nil {
		t.Fatalf("解析 seed_qqdhtx.json 失败: %v", err)
	}
	if len(qqdSeed.Sites) == 0 {
		t.Fatalf("seed_qqdhtx.json 站点数为 0")
	}
	for _, s := range qqdSeed.Sites {
		if !isSafeHTTPURL(s.URL) || strings.Contains(strings.ToLower(s.URL), "qqdhtx.com") {
			t.Fatalf("seed_qqdhtx.json 存在非法或站内自指链接: %+v", s)
		}
	}

	// 2. 模拟老服务器已有完整库（无 AppliedSeedPacks），重启自动无损合入 qqdhtx 站点且不覆盖已有数据
	srvPath := filepath.Join(t.TempDir(), "legacy_no_qqdhtx.json")
	baseStore, err := NewStore("")
	if err != nil {
		t.Fatalf("初始化基础库失败: %v", err)
	}
	customSite, err := baseStore.SaveSite(Site{
		CategoryID: 1,
		Name:       "老服自建站点",
		URL:        "https://keep-me-forever.example.test/",
		Desc:       "不可覆盖",
		Section:    "top",
	})
	if err != nil {
		t.Fatalf("添加自建站失败: %v", err)
	}
	_ = baseStore.UpdateSettings("老服导航", "desc", "kw", "keep@server.test", "ICP", "Copy")
	baseData := baseStore.data
	baseData.AppliedSeedPacks = nil
	// 剔除一个 qqdhtx 独有站点以便测试首次导入及后续删后不复活
	sampleURL := qqdSeed.Sites[0].URL
	sampleHost := strings.ToLower(hostFromURL(sampleURL))
	keptSites := make([]Site, 0, len(baseData.Sites))
	for _, s := range baseData.Sites {
		if strings.ToLower(hostFromURL(s.URL)) == sampleHost {
			continue
		}
		keptSites = append(keptSites, s)
	}
	baseData.Sites = keptSites
	rawSrv, _ := json.Marshal(baseData)
	if err := os.WriteFile(srvPath, rawSrv, 0o644); err != nil {
		t.Fatalf("写入老服库失败: %v", err)
	}

	upgraded, err := NewStore(srvPath)
	if err != nil {
		t.Fatalf("升级老服库失败: %v", err)
	}
	if _, ok := upgraded.SiteByID(customSite.ID); !ok || upgraded.Settings().ContactQQ != "keep@server.test" {
		t.Fatalf("增量导入覆盖了老服自建数据或联系方式")
	}
	if !hasSeedPack(upgraded.data.AppliedSeedPacks, seedPackQQDHTX) {
		t.Fatalf("AppliedSeedPacks 未记录 %s", seedPackQQDHTX)
	}
	var importedID int
	for _, s := range upgraded.SitesByCategory(0, "") {
		if strings.ToLower(hostFromURL(s.URL)) == sampleHost {
			importedID = s.ID
			break
		}
	}
	if importedID == 0 {
		t.Fatalf("老服库升级后未无损追加 qqdhtx 新站点: %s", sampleHost)
	}
	// 删除一条新导入站点，再重启应保持删除状态绝不复活
	if err := upgraded.DeleteSite(importedID); err != nil {
		t.Fatalf("删除新导入站点失败: %v", err)
	}
	reloaded, err := NewStore(srvPath)
	if err != nil {
		t.Fatalf("二次重启失败: %v", err)
	}
	if _, ok := reloaded.SiteByID(importedID); ok {
		t.Fatalf("已删除的新导入站点在重启后复活")
	}

	// 3. 登录后台验证「编辑第三方与站内已发布文章」和「批量删除已发布文章」
	app, store, handler := newTestApp(t)
	adminCookie := loginAdminHelper(t, app, handler, "/admin/login", "admin", store.InitialAdminPassword())

	reqContent := httptest.NewRequest(http.MethodGet, "/admin/content", nil)
	reqContent.AddCookie(adminCookie)
	recContent := httptest.NewRecorder()
	handler.ServeHTTP(recContent, reqContent)
	csrf := regexp.MustCompile(`name="csrf_token"\s+value="([^"]+)"`).FindStringSubmatch(recContent.Body.String())[1]

	// 准备一篇第三方采集文章与两篇站内文章
	_, _, err = store.IngestCrawledArticles(CrawlSource{
		ID: 88, Name: "爱Q生活网", TargetKind: 3, Badge: "第三方",
	}, []CrawledItem{{
		Title:       "第三方原文章标题",
		URL:         "https://third-edit.example.test/post/1",
		PublishedAt: time.Now().Format("2006-01-02 15:04:05"),
		HasDate:     true,
	}})
	if err != nil {
		t.Fatalf("注入第三方文章失败: %v", err)
	}
	thirdArt := store.Articles(3)[0]
	local1, _ := store.AddArticleWithOptions(3, "技术导航", "技术导航", "站内测试文章1", "摘要1", "正文1", "<p>正文1</p>", 10)
	local2, _ := store.AddArticleWithOptions(3, "技术导航", "技术导航", "站内测试文章2", "摘要2", "正文2", "<p>正文2</p>", 20)

	// 打开编辑页验证回填
	reqEditView := httptest.NewRequest(http.MethodGet, fmt.Sprintf("/admin/content?edit_art=%d", thirdArt.ID), nil)
	reqEditView.AddCookie(adminCookie)
	recEditView := httptest.NewRecorder()
	handler.ServeHTTP(recEditView, reqEditView)
	if recEditView.Code != http.StatusOK || !strings.Contains(recEditView.Body.String(), "第三方原文章标题") {
		t.Fatalf("编辑第三方文章页面未正确回填: code=%d", recEditView.Code)
	}

	// 保存编辑第三方文章（保留原 ID、修改标题/排版正文/外链/点击量）
	reqEditSave := httptest.NewRequest(http.MethodPost, "/admin/articles/save", strings.NewReader(url.Values{
		"csrf_token":   {csrf},
		"id":           {fmt.Sprintf("%d", thirdArt.ID)},
		"kind":         {"3"},
		"source_name":  {"爱Q生活网"},
		"badge":        {"精选编辑"},
		"title":        {"第三方文章已被后台修改"},
		"summary":      {"更新后的摘要"},
		"views":        {"666"},
		"external_url": {"https://third-edit.example.test/post/updated"},
		"content_html": {"<h2>修改后小标题</h2><p>修改后正文内容</p>"},
	}.Encode()))
	reqEditSave.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	reqEditSave.AddCookie(adminCookie)
	handler.ServeHTTP(httptest.NewRecorder(), reqEditSave)

	updatedArt, ok := store.ArticleByID(3, thirdArt.ID)
	if !ok || updatedArt.Title != "第三方文章已被后台修改" || updatedArt.Views != 666 || !strings.Contains(updatedArt.ContentHTML, "修改后小标题") {
		t.Fatalf("编辑第三方文章未保存成功: %+v", updatedArt)
	}

	// 批量删除 local1 与 local2，保留 thirdArt
	reqBatchDel := httptest.NewRequest(http.MethodPost, "/admin/articles/batch-delete", strings.NewReader(url.Values{
		"csrf_token": {csrf},
		"ids":        {fmt.Sprintf("%d,%d", local1.ID, local2.ID)},
	}.Encode()))
	reqBatchDel.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	reqBatchDel.AddCookie(adminCookie)
	handler.ServeHTTP(httptest.NewRecorder(), reqBatchDel)

	if _, ok := store.ArticleByID(0, local1.ID); ok {
		t.Fatalf("批量删除后 local1 仍存在")
	}
	if _, ok := store.ArticleByID(0, local2.ID); ok {
		t.Fatalf("批量删除后 local2 仍存在")
	}
	if _, ok := store.ArticleByID(0, thirdArt.ID); !ok {
		t.Fatalf("批量删除误删了未选中的 thirdArt")
	}
}

func loginAdminHelper(t *testing.T, app *App, handler http.Handler, loginPath, user, pass string) *http.Cookie {
	t.Helper()
	tok, _, err := app.captcha.Generate()
	if err != nil {
		t.Fatalf("生成登录验证码失败: %v", err)
	}
	ans := app.captcha.entries[tok].Answer
	reqLogin := httptest.NewRequest(http.MethodPost, loginPath, strings.NewReader(url.Values{
		"username": {user},
		"password": {pass},
		"captcha":  {ans},
	}.Encode()))
	reqLogin.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	reqLogin.AddCookie(&http.Cookie{Name: "dhz_captcha", Value: tok})
	recLogin := httptest.NewRecorder()
	handler.ServeHTTP(recLogin, reqLogin)
	if recLogin.Code != http.StatusSeeOther || len(recLogin.Result().Cookies()) == 0 {
		t.Fatalf("后台登录失败 %s: code=%d cookies=%d", loginPath, recLogin.Code, len(recLogin.Result().Cookies()))
	}
	return recLogin.Result().Cookies()[0]
}

func TestSecurityCaptchaActivitySitesBatchAndMonitor(t *testing.T) {
	app, store, handler := newTestApp(t)
	app.monitor.allowPrivateIP = true

	// 1. 申请收录与意见反馈严格拦截代码/脚本，仅允许纯文字与合法 http/https 链接
	for _, payload := range []string{
		`<script>alert(1)</script>`,
		`<img src=x onerror=alert(1)>`,
		`javascript:alert(1)`,
		`<?php system('id'); ?>`,
		`{{.Settings.AdminPassSHA}}`,
	} {
		tok1, _, _ := app.captcha.Generate()
		ans1 := app.captcha.entries[tok1].Answer
		reqSend := httptest.NewRequest(http.MethodPost, "/send.html", strings.NewReader(url.Values{
			"name":    {"合法站点"},
			"link":    {"https://safe.example.test/"},
			"remake":  {payload},
			"captcha": {ans1},
		}.Encode()))
		reqSend.Header.Set("Content-Type", "application/x-www-form-urlencoded")
		reqSend.AddCookie(&http.Cookie{Name: "dhz_captcha", Value: tok1})
		recSend := httptest.NewRecorder()
		handler.ServeHTTP(recSend, reqSend)
		if !strings.Contains(recSend.Body.String(), "禁止") {
			t.Fatalf("申请收录未拦截恶意载荷 %q", payload)
		}

		tok2, _, _ := app.captcha.Generate()
		ans2 := app.captcha.entries[tok2].Answer
		reqIdea := httptest.NewRequest(http.MethodPost, "/idea.html", strings.NewReader(url.Values{
			"contact": {"user@test.com"},
			"content": {payload},
			"captcha": {ans2},
		}.Encode()))
		reqIdea.Header.Set("Content-Type", "application/x-www-form-urlencoded")
		reqIdea.AddCookie(&http.Cookie{Name: "dhz_captcha", Value: tok2})
		recIdea := httptest.NewRecorder()
		handler.ServeHTTP(recIdea, reqIdea)
		if !strings.Contains(recIdea.Body.String(), "禁止") {
			t.Fatalf("意见反馈未拦截恶意载荷 %q", payload)
		}
	}
	if len(store.Submissions()) != 0 || len(store.Feedbacks()) != 0 {
		t.Fatalf("恶意载荷不应落库: subs=%d fbs=%d", len(store.Submissions()), len(store.Feedbacks()))
	}

	// 正常纯文字 + URL 提交应通过
	tokOK, _, _ := app.captcha.Generate()
	ansOK := app.captcha.entries[tokOK].Answer
	reqSendOK := httptest.NewRequest(http.MethodPost, "/send.html", strings.NewReader(url.Values{
		"name":    {"纯净技术博客"},
		"link":    {"https://clean-blog.example.test/"},
		"remake":  {"欢迎收录，详见 https://clean-blog.example.test/about"},
		"captcha": {ansOK},
	}.Encode()))
	reqSendOK.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	reqSendOK.AddCookie(&http.Cookie{Name: "dhz_captcha", Value: tokOK})
	recSendOK := httptest.NewRecorder()
	handler.ServeHTTP(recSendOK, reqSendOK)
	if !strings.Contains(recSendOK.Body.String(), "收录申请已提交成功") {
		t.Fatalf("合法纯文字与链接提交失败")
	}

	// 2. 登录后台验证「活动资讯网」可在后台目录管理且删除后前台左栏消失
	adminCookie := loginAdminHelper(t, app, handler, "/admin/login", "admin", store.InitialAdminPassword())
	reqContent := httptest.NewRequest(http.MethodGet, "/admin/content", nil)
	reqContent.AddCookie(adminCookie)
	recContent := httptest.NewRecorder()
	handler.ServeHTTP(recContent, reqContent)
	if !strings.Contains(recContent.Body.String(), "活动资讯网") {
		t.Fatalf("后台目录管理未列出「活动资讯网」")
	}
	csrf := regexp.MustCompile(`name="csrf_token"\s+value="([^"]+)"`).FindStringSubmatch(recContent.Body.String())[1]

	var actID int
	for _, ch := range store.ResourceChannels() {
		if ch.Name == "活动资讯网" {
			actID = ch.ID
			break
		}
	}
	if actID == 0 {
		t.Fatalf("store.ResourceChannels() 缺少「活动资讯网」")
	}
	reqDelAct := httptest.NewRequest(http.MethodPost, "/admin/channels/delete", strings.NewReader(url.Values{
		"csrf_token": {csrf},
		"id":         {fmt.Sprintf("%d", actID)},
	}.Encode()))
	reqDelAct.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	reqDelAct.AddCookie(adminCookie)
	handler.ServeHTTP(httptest.NewRecorder(), reqDelAct)
	recUpd := httptest.NewRecorder()
	handler.ServeHTTP(recUpd, httptest.NewRequest(http.MethodGet, "/html/update.html", nil))
	if strings.Contains(recUpd.Body.String(), "src=活动资讯网") {
		t.Fatalf("删除「活动资讯网」后前台左栏仍显示")
	}

	// 3. 站点批量移动分类、批量修改属性、批量删除
	s1, _ := store.SaveSite(Site{CategoryID: 1, Name: "批量测1", URL: "https://b1.example.test/", Desc: "d1"})
	s2, _ := store.SaveSite(Site{CategoryID: 1, Name: "批量测2", URL: "https://b2.example.test/", Desc: "d2"})
	sKeep, _ := store.SaveSite(Site{CategoryID: 1, Name: "批量保留", URL: "https://bkeep.example.test/", Desc: "dk"})

	reqMove := httptest.NewRequest(http.MethodPost, "/admin/sites/batch", strings.NewReader(url.Values{
		"csrf_token":         {csrf},
		"action":             {"move"},
		"ids":                {fmt.Sprintf("%d,%d", s1.ID, s2.ID)},
		"target_category_id": {"2"},
	}.Encode()))
	reqMove.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	reqMove.AddCookie(adminCookie)
	handler.ServeHTTP(httptest.NewRecorder(), reqMove)
	if got1, _ := store.SiteByID(s1.ID); got1.CategoryID != 2 {
		t.Fatalf("批量移动分类未生效: got=%d", got1.CategoryID)
	}

	reqUpdAttr := httptest.NewRequest(http.MethodPost, "/admin/sites/batch", strings.NewReader(url.Values{
		"csrf_token":      {csrf},
		"action":          {"update"},
		"ids":             {fmt.Sprintf("%d,%d", s1.ID, s2.ID)},
		"batch_highlight": {"red"},
		"batch_show_icon": {"1"},
	}.Encode()))
	reqUpdAttr.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	reqUpdAttr.AddCookie(adminCookie)
	handler.ServeHTTP(httptest.NewRecorder(), reqUpdAttr)
	if got2, _ := store.SiteByID(s2.ID); got2.Highlight != "red" || !got2.ShowIconInCat {
		t.Fatalf("批量修改属性未生效: %+v", got2)
	}

	reqDelBatch := httptest.NewRequest(http.MethodPost, "/admin/sites/batch", strings.NewReader(url.Values{
		"csrf_token": {csrf},
		"action":     {"delete"},
		"ids":        {fmt.Sprintf("%d,%d", s1.ID, s2.ID)},
	}.Encode()))
	reqDelBatch.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	reqDelBatch.AddCookie(adminCookie)
	handler.ServeHTTP(httptest.NewRecorder(), reqDelBatch)
	if _, ok := store.SiteByID(s1.ID); ok {
		t.Fatalf("批量删除未删除 s1")
	}
	if _, ok := store.SiteByID(sKeep.ID); !ok {
		t.Fatalf("批量删除误删 sKeep")
	}

	// 4. 链接存活检测 + 单次 SEO 副标题/简介抓取（无则保留默认，仅抓一次；手动强制重抓可更新）
	metaTitle := "目标站真实SEO副标题"
	mockMux := http.NewServeMux()
	mockMux.HandleFunc("/ok-meta", func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "text/html; charset=utf-8")
		_, _ = fmt.Fprintf(w, `<!doctype html><html><head><title>%s</title><meta name="description" content="目标站真实SEO简介说明"></head><body>ok</body></html>`, metaTitle)
	})
	mockMux.HandleFunc("/ok-empty", func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "text/html; charset=utf-8")
		_, _ = w.Write([]byte(`<html><body>no title or meta</body></html>`))
	})
	mockMux.HandleFunc("/dead-404", func(w http.ResponseWriter, r *http.Request) {
		http.NotFound(w, r)
	})
	app.monitor.client = &http.Client{
		Transport: roundTripFunc(func(req *http.Request) (*http.Response, error) {
			rec := httptest.NewRecorder()
			mockMux.ServeHTTP(rec, req)
			return rec.Result(), nil
		}),
	}

	mOK, _ := store.SaveSite(Site{CategoryID: 1, Name: "有SEO站", URL: "http://127.0.0.1:9888/ok-meta", SubTitle: "默认副标题", Desc: "默认简介"})
	mEmpty, _ := store.SaveSite(Site{CategoryID: 1, Name: "无SEO站", URL: "http://127.0.0.1:9888/ok-empty", SubTitle: "保留默认副标题", Desc: "保留默认简介"})
	mDead, _ := store.SaveSite(Site{CategoryID: 1, Name: "死链站", URL: "http://127.0.0.1:9888/dead-404", Desc: "死链测试"})

	// 首次单次检测：mOK 更新 SEO 且标记 MetaFetched；mEmpty 保留默认且标记 MetaFetched；mDead 标为 dead
	_, _ = app.monitor.CheckOneNow(context.Background(), mOK.ID, false)
	_, _ = app.monitor.CheckOneNow(context.Background(), mEmpty.ID, false)
	_, _ = app.monitor.CheckOneNow(context.Background(), mDead.ID, false)

	gotOK, _ := store.SiteByID(mOK.ID)
	if gotOK.LinkStatus != "ok" || gotOK.SubTitle != "目标站真实SEO副标题" || gotOK.Desc != "目标站真实SEO简介说明" || !gotOK.MetaFetched {
		t.Fatalf("有SEO站首次抓取异常: %+v", gotOK)
	}
	gotEmpty, _ := store.SiteByID(mEmpty.ID)
	if gotEmpty.LinkStatus != "ok" || gotEmpty.SubTitle != "保留默认副标题" || gotEmpty.Desc != "保留默认简介" || !gotEmpty.MetaFetched {
		t.Fatalf("无SEO站未保留默认文案或未标记 MetaFetched: %+v", gotEmpty)
	}
	gotDead, _ := store.SiteByID(mDead.ID)
	if gotDead.LinkStatus != "dead" || gotDead.HTTPStatus != 404 {
		t.Fatalf("死链站状态未标记为 dead/404: %+v", gotDead)
	}

	// 修改源站标题后，非强制补抓（meta_missing）不应重复覆盖已抓取过的 mOK
	metaTitle = "更新后的新SEO标题"
	if _, err := app.monitor.StartBatchTask("meta_missing", 0, []int{mOK.ID}); err == nil {
		t.Fatalf("已抓取过的站点不应再被 meta_missing 重复抓取")
	}
	// 手动强制重新抓取更新（check-one force_meta=1）必须更新到最新 SEO 标题
	reqForce := httptest.NewRequest(http.MethodPost, "/admin/sites/check-one", strings.NewReader(url.Values{
		"csrf_token": {csrf},
		"id":         {fmt.Sprintf("%d", mOK.ID)},
		"force_meta": {"1"},
	}.Encode()))
	reqForce.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	reqForce.AddCookie(adminCookie)
	handler.ServeHTTP(httptest.NewRecorder(), reqForce)

	gotForce, _ := store.SiteByID(mOK.ID)
	if gotForce.SubTitle != "更新后的新SEO标题" {
		t.Fatalf("手动强制重抓未更新 SEO 副标题: got=%q", gotForce.SubTitle)
	}
}

func TestHomeSlotIndependence(t *testing.T) {
	_, store, _ := newTestApp(t)
	top := store.SitesByHomeSlot("top")
	gold := store.SitesByHomeSlot("gold")
	if len(gold) != 6 || len(top) != 10 {
		t.Fatal("初始推荐位迁移异常")
	}
	a, b := gold[0], gold[1]
	check := func(err error) {
		t.Helper()
		if err != nil {
			t.Fatal(err)
		}
	}
	check(store.AddSiteToHomeSlot(a.ID, "quick"))
	check(store.ReorderHomeSlotSites("gold", []int{b.ID, a.ID}, 0))
	if store.SitesByHomeSlot("gold")[0].ID != b.ID || store.SitesByHomeSlot("top")[0].ID != top[0].ID {
		t.Fatal("推荐位串序")
	}
	check(store.RemoveSiteFromHomeSlot(a.ID, "gold"))
	if store.ReorderHomeSlotSites("gold", []int{b.ID, a.ID}, 0) == nil {
		t.Fatal("过期排序不得恢复已移出的站点")
	}
	st, _ := store.SiteByID(a.ID)
	if SiteHasSlot(st, "gold") || !SiteHasSlot(st, "quick") || !SiteHasSlot(st, "top") {
		t.Fatal("取消推荐影响其他位置")
	}
	_, err := store.UpdateSitesHomeSlotBatch([]int{a.ID}, "all", false)
	check(err)
	store, err = NewStore(store.filePath)
	check(err)
	st, _ = store.SiteByID(a.ID)
	if len(st.HomeSlots) > 0 || st.Section != "normal" || st.SortOrder != a.SortOrder || st.CategoryID != a.CategoryID {
		t.Fatal("取消推荐后重启丢失原分类或恢复了推荐")
	}
	for _, list := range [][]Site{store.SitesByCategory(a.CategoryID, ""), store.TopSites("total", 10000)} {
		found := false
		for _, site := range list {
			if site.ID == a.ID {
				found = true
			}
		}
		if !found {
			t.Fatal("站点从分类或排行榜消失")
		}
	}
}

func TestRandomInitialAdminPasswordAndPreservation(t *testing.T) {
	dir := t.TempDir()
	dbJSON := filepath.Join(dir, "store.json")

	s1, err := openStorage(dbJSON, "sqlite")
	if err != nil {
		t.Fatalf("首次初始化 SQLite 失败: %v", err)
	}
	pw1 := s1.InitialAdminPassword()
	if len(pw1) != 32 {
		t.Fatalf("首次随机管理员密码长度应为 32，实际=%d", len(pw1))
	}
	if s1.VerifyAdmin("admin", "admin123") {
		t.Fatal("不应再接受硬编码默认密码 admin123")
	}
	if !s1.VerifyAdmin("admin", pw1) {
		t.Fatal("首次生成的随机强密码应能通过登录校验")
	}
	_ = s1.closeStorage()

	// 再次打开已有 SQLite 不得覆盖密码，且不再返回 InitialAdminPassword
	s1Reopen, err := openStorage(dbJSON, "sqlite")
	if err != nil {
		t.Fatalf("重开 SQLite 失败: %v", err)
	}
	if s1Reopen.InitialAdminPassword() != "" {
		t.Fatalf("重开已有库不应再生成初始密码: %q", s1Reopen.InitialAdminPassword())
	}
	if !s1Reopen.VerifyAdmin("admin", pw1) {
		t.Fatal("重开后原密码应保持不变")
	}

	// 写入模拟 admin-init.key 后修改密码，应自动清理该文件
	keyPath := filepath.Join(dir, "admin-init.key")
	if err := os.WriteFile(keyPath, []byte(pw1+"\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := s1Reopen.UpdateAdminPassword(pw1, "NewStrongPass!2026"); err != nil {
		t.Fatalf("修改管理员密码失败: %v", err)
	}
	if _, err := os.Stat(keyPath); !os.IsNotExist(err) {
		t.Fatalf("修改密码后应自动清理 admin-init.key")
	}
	if !s1Reopen.VerifyAdmin("admin", "NewStrongPass!2026") {
		t.Fatal("修改后的新密码校验失败")
	}
	_ = s1Reopen.closeStorage()

	// 验证第二个全新实例生成的密码不同
	s2, err := NewStore("")
	if err != nil {
		t.Fatal(err)
	}
	if pw2 := s2.InitialAdminPassword(); len(pw2) != 32 || pw2 == pw1 {
		t.Fatalf("第二次随机密码异常: %q vs %q", pw2, pw1)
	}
}

func TestMigrateLegacyTypoEmail(t *testing.T) {
	dir := t.TempDir()
	jsonPath := filepath.Join(dir, "store.json")

	baseStore, err := NewStore("")
	if err != nil {
		t.Fatal(err)
	}
	data := baseStore.data
	data.SchemaVersion = 2
	data.Settings.ContactQQ = "52fenxiangba@gamil.com"
	data.Settings.Pages.AdHTML = "<p>联系: <strong>52fenxiangba@gamil.com</strong></p>"
	if len(data.Sites) > 1 {
		data.Sites[0].QQ = "52fenxiangba@gamil.com"
		data.Sites[1].QQ = "custom@other.test"
	}
	raw, err := json.Marshal(data)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(jsonPath, raw, 0o600); err != nil {
		t.Fatal(err)
	}

	migrated, err := openStorage(jsonPath, "sqlite")
	if err != nil {
		t.Fatalf("迁移旧版库失败: %v", err)
	}
	defer migrated.closeStorage()

	if migrated.data.SchemaVersion != currentSchemaVersion {
		t.Fatalf("SchemaVersion 应升级到 %d，实际=%d", currentSchemaVersion, migrated.data.SchemaVersion)
	}
	if migrated.Settings().ContactQQ != "52fenxiangba@gmail.com" {
		t.Fatalf("ContactQQ 未迁移: %q", migrated.Settings().ContactQQ)
	}
	if strings.Contains(migrated.Settings().Pages.AdHTML, "gamil.com") || !strings.Contains(migrated.Settings().Pages.AdHTML, "52fenxiangba@gmail.com") {
		t.Fatalf("AdHTML 未迁移: %q", migrated.Settings().Pages.AdHTML)
	}
	if s0 := migrated.SitesByCategory(0, "")[0]; s0.QQ == "52fenxiangba@gamil.com" {
		t.Fatalf("站点旧邮箱未迁移: %q", s0.QQ)
	}
	var customKept bool
	for _, st := range migrated.SitesByCategory(0, "") {
		if st.QQ == "custom@other.test" {
			customKept = true
			break
		}
	}
	if !customKept {
		t.Fatal("自定义站点联系邮箱不应被覆盖")
	}
}
