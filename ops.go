package main

import (
	"context"
	"encoding/csv"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
	"time"
)

type HomeBlock struct {
	Key, Label, Group, Title string
	Limit                    int
	Off                      bool
}

func first(a, b string) string {
	if a != "" {
		return a
	}
	return b
}
func num(s string) int { n, _ := strconv.Atoi(s); return n }
func homeBlocks(cfg SiteSettings) []HomeBlock {
	defaults := []HomeBlock{{Key: "gold", Label: "黄金推荐位", Group: "主体"}, {Key: "ads", Label: "横幅广告", Group: "主体"}, {Key: "top", Label: "第一推荐区", Group: "主体"}, {Key: "featured", Label: "第二精选区", Group: "主体"}, {Key: "quick", Label: "热门名录速达", Group: "主体"}, {Key: "soft", Label: "实用软件", Group: "主体"}, {Key: "columns", Label: "双栏内容", Group: "主体"}, {Key: "friends", Label: "友情链接", Group: "主体"}, {Key: "updates", Label: "资源更新", Group: "左栏"}, {Key: "tools", Label: "免费工具", Group: "左栏"}, {Key: "rank", Label: "今日榜单", Group: "左栏"}, {Key: "heat", Label: "热度指数", Group: "左栏"}, {Key: "cats", Label: "分类", Group: "右栏"}, {Key: "fun", Label: "新鲜趣事", Group: "右栏"}}
	out := []HomeBlock{}
	seen := map[string]bool{}
	for _, b := range append(append([]HomeBlock{}, cfg.Blocks...), defaults...) {
		for _, d := range defaults {
			if d.Key == b.Key && !seen[b.Key] {
				b.Group = d.Group
				b.Label = d.Label
				out = append(out, b)
				seen[b.Key] = true
			}
		}
	}
	return out
}
func (p PageData) ForBlock(b HomeBlock) PageData { p.BlockTitle = b.Title; return p }
func cut[T any](v []T, n int) []T {
	if n > 0 && n < len(v) {
		return v[:n]
	}
	return v
}
func prepareHome(p PageData) PageData {
	for _, b := range p.Blocks {
		switch b.Key {
		case "gold":
			p.GoldSpots = cut(p.GoldSpots, b.Limit)
		case "ads":
			p.HomeBanners = cut(p.HomeBanners, b.Limit)
		case "top":
			p.TopSites = cut(p.TopSites, b.Limit)
		case "featured":
			p.FeaturedSites = cut(p.FeaturedSites, b.Limit)
		case "quick":
			p.QuickSites = cut(p.QuickSites, b.Limit)
		case "soft":
			p.Softwares = cut(p.Softwares, b.Limit)
		case "friends":
			p.FriendLinks = cut(p.FriendLinks, b.Limit)
		case "updates":
			p.UpdateNews = cut(p.UpdateNews, b.Limit)
		case "tools":
			p.HomeTools = cut(p.HomeTools, b.Limit)
		case "rank":
			p.Top10 = cut(p.Top10, b.Limit)
		case "cats":
			p.CategoryRows = cut(p.CategoryRows, b.Limit)
		case "fun":
			p.FunArticles = cut(p.FunArticles, b.Limit)
		}
	}
	return p
}

func (s *Store) publicCategories() []Category {
	cats := s.Categories()
	var result []Category
	for _, c := range cats {
		if c.Hidden || c.ParentID != 0 {
			continue
		}
		result = append(result, c)
		for _, child := range cats {
			if child.ParentID == c.ID && !child.Hidden {
				child.Name = "↳ " + child.Name
				result = append(result, child)
			}
		}
	}
	return result
}
func (s *Store) visible(id int) bool {
	for _, c := range s.publicCategories() {
		if c.ID == id {
			return true
		}
	}
	return false
}

type OpsData struct {
	Queues                     []pushQueue
	PushLog                    []pushRecord
	Storage                    string
	Traffic                    []Traffic
	Terms                      []Term
	Words                      string
	HasKey, HasToken           bool
	SEO                        map[string]SEOFields
	Daily                      []DailyCrawl
	Editorial                  []Article
	Blocks                     []HomeBlock
	Trash, Duplicates, Matches []Site
	Audit, Backups             []string
	Query                      string
	Slots                      map[string][]Site
}

func domain(raw string) string {
	u, e := url.Parse(raw)
	if e != nil {
		return ""
	}
	return strings.TrimSuffix(strings.TrimPrefix(strings.ToLower(u.Hostname()), "www."), ".")
}
func (a *App) dispatch(mux *http.ServeMux, w http.ResponseWriter, r *http.Request) {
	a.store.noteBot(r)
	if r.Method == "POST" && strings.HasPrefix(r.URL.Path, "/admin/") {
		if c, e := r.Cookie("dhz_admin_sid"); e == nil {
			if sess, ok := a.adminAuth.Get(c.Value); ok {
				defer func() {
					if r.PostForm.Get("csrf_token") != sess.CSRFToken {
						return
					}
					path := r.URL.Path + " " + r.PostForm.Get("action") + " " + r.PostForm.Get("id") + " " + r.PostForm.Get("ids")
					if len(path) > 240 {
						path = path[:240]
					}
					s := a.store
					s.mu.Lock()
					defer s.mu.Unlock()
					s.data.Audit = cut(append([]string{time.Now().Format(time.DateTime) + " · " + sess.User + " · " + path}, s.data.Audit...), 500)
					s.dirty = true
				}()
			}
		}
	}
	if r.Method == "GET" && !strings.HasPrefix(r.URL.Path, "/admin") && (r.URL.Path == "/" || strings.HasSuffix(r.URL.Path, ".html")) {
		a.store.track("visit", "", 0)
	}
	mux.ServeHTTP(w, r)
}
func (s *Store) snapshotDir() string { return filepath.Join(filepath.Dir(s.filePath), "snapshots") }
func (s *Store) snapshotLocked(reason string) error {
	if s.filePath == "" {
		return errors.New("当前未配置数据文件")
	}
	dir := s.snapshotDir()
	if e := os.MkdirAll(dir, 0700); e != nil {
		return e
	}
	raw, e := json.Marshal(s.data)
	if e != nil {
		return e
	}
	file := filepath.Join(dir, time.Now().Format("20060102-150405.000000000")+"-"+reason+".json")
	if e = os.WriteFile(file+".tmp", raw, 0600); e != nil {
		return e
	}
	return os.Rename(file+".tmp", file)
}
func (s *Store) backups() []string {
	files, _ := os.ReadDir(s.snapshotDir())
	var out []string
	for _, f := range files {
		if f.Type().IsRegular() && strings.HasSuffix(f.Name(), ".json") {
			out = append(out, f.Name())
		}
	}
	sort.Sort(sort.Reverse(sort.StringSlice(out)))
	return out
}
func (s *Store) autoBackup(ctx context.Context) {
	tick := time.NewTicker(time.Hour)
	defer tick.Stop()
	for {
		s.mu.Lock()
		today := time.Now().Format(time.DateOnly)
		if s.data.LastBackup != today && s.snapshotLocked("daily") == nil {
			s.data.LastBackup = today
			_ = s.saveLocked()
			n := 0
			for _, file := range s.backups() {
				if strings.HasSuffix(file, "-daily.json") {
					n++
					if n > 30 {
						_ = os.Remove(filepath.Join(s.snapshotDir(), file))
					}
				}
			}
		}
		s.mu.Unlock()
		select {
		case <-ctx.Done():
			return
		case <-tick.C:
		}
	}
}
func (a *App) ops(w http.ResponseWriter, r *http.Request) {
	sess, ok := a.requireAdmin(w, r)
	if !ok {
		return
	}
	s := a.store
	if r.Method == "POST" {
		if !a.verifyAdminCSRF(w, r, sess) {
			return
		}
		msg, err := a.applyOps(r)
		failure := ""
		if err != nil {
			failure = err.Error()
			msg = ""
		}
		a.adminRedirect(w, r, "/admin/ops?view="+url.QueryEscape(r.FormValue("view"))+"&q="+url.QueryEscape(r.FormValue("q")), msg, failure)
		return
	}
	d := a.baseAdminData(r, sess, "ops", "运营中心")
	o := OpsData{Blocks: homeBlocks(d.Settings), Backups: s.backups(), Query: r.URL.Query().Get("q"), Slots: map[string][]Site{}}
	for _, slot := range homeSlotOrder {
		o.Slots[slot] = s.SitesByHomeSlot(slot)
	}
	s.mu.RLock()
	o.Traffic = append([]Traffic(nil), s.data.Traffic...)
	o.Words = strings.Join(s.data.HotWords, " ")
	o.HasKey = s.data.IndexKey != ""
	o.HasToken = s.data.BaiduToken != ""
	o.SEO = map[string]SEOFields{}
	for k, v := range s.data.SEO {
		o.SEO[k] = v
	}
	o.Daily = append([]DailyCrawl(nil), s.data.Daily...)
	for _, art := range s.data.Articles {
		if o.Query == "" || strings.Contains(strings.ToLower(art.Title), strings.ToLower(o.Query)) {
			o.Editorial = append(o.Editorial, art)
		}
	}
	sort.SliceStable(o.Editorial, func(i, j int) bool { return o.Editorial[i].Pending && !o.Editorial[j].Pending })
	o.Trash = append([]Site(nil), s.data.Trash...)
	o.Audit = append([]string(nil), s.data.Audit...)
	counts := map[string]int{}
	for _, st := range s.data.Sites {
		counts[domain(st.URL)]++
	}
	for _, st := range s.data.Sites {
		if counts[domain(st.URL)] > 1 {
			o.Duplicates = append(o.Duplicates, st)
		}
	}
	s.mu.RUnlock()
	sort.Slice(o.Duplicates, func(i, j int) bool { return domain(o.Duplicates[i].URL) < domain(o.Duplicates[j].URL) })
	o.Matches, _ = s.sitePage(0, o.Query, "", 1, 80)
	o.Storage = "JSON"
	if s.backend != nil {
		o.Storage = "SQLite"
	}
	o.Terms = s.terms()
	o.Queues, o.PushLog = a.queues()
	d.Ops = o
	a.renderAdmin(w, "admin.html", d)
}
func (a *App) applyOps(r *http.Request) (string, error) {
	f := r.FormValue
	s := a.store
	act := f("action")
	id := num(f("id"))
	cat := num(f("cat"))
	if act == "push" {
		return a.pushURLs(r)
	}
	if act == "editorial" {
		return a.articleActions(r)
	}
	if act == "github_sites" {
		return s.importProjects()
	}
	if act == "import" {
		return a.importSites(r, cat)
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	validCat := func(id int) bool {
		for _, c := range s.data.Categories {
			if c.ID == id {
				return true
			}
		}
		return false
	}
	bad := errors.New("操作参数无效，请刷新后重试")
	switch act {
	case "seo", "keys", "words", "expiry":
		return "已更新", s.growthSave(r)
	case "snapshot":
		return "已生成快照", s.snapshotLocked("manual")
	case "restore":
		if f("confirm") != "恢复" {
			return "", errors.New("请输入恢复确认")
		}
		for _, file := range s.backups() {
			if file != f("file") {
				continue
			}
			raw, e := os.ReadFile(filepath.Join(s.snapshotDir(), file))
			if e != nil {
				return "", e
			}
			var next StoreData
			if json.Unmarshal(raw, &next) != nil || next.Settings.SiteTitle == "" || len(next.Categories) == 0 {
				return "", bad
			}
			if e = s.snapshotLocked("before-restore"); e != nil {
				return "", e
			}
			old := s.data
			next.Settings.AdminUser = old.Settings.AdminUser
			next.Settings.AdminPassSHA = old.Settings.AdminPassSHA
			next.Settings.AdminSalt = old.Settings.AdminSalt
			next.Settings.AdminPath = old.Settings.AdminPath
			next.Audit = old.Audit
			s.data = next
			s.migrateDefaultsLocked()
			if e = s.saveLocked(); e != nil {
				s.data = old
				return "", e
			}
			return "已恢复，保留当前登录信息、后台路径与操作日志", nil
		}
		return "", bad
	case "undelete":
		for i, t := range s.data.Trash {
			if t.ID == id {
				for _, st := range s.data.Sites {
					if st.ID == id || st.URL == t.URL {
						return "", errors.New("站点已存在")
					}
				}
				if !validCat(t.CategoryID) {
					return "", bad
				}
				s.data.Sites = append(s.data.Sites, t)
				s.data.Trash = append(s.data.Trash[:i], s.data.Trash[i+1:]...)
				return "已还原", s.saveLocked()
			}
		}
		return "", bad
	case "layout":
		blocks := homeBlocks(s.data.Settings)
		order := r.Form["key"]
		if len(order) != len(blocks) {
			return "", bad
		}
		out := []HomeBlock{}
		seen := map[string]bool{}
		for _, k := range order {
			for _, b := range blocks {
				if b.Key == k && !seen[k] {
					seen[k] = true
					b.Off = f(k+"_off") != ""
					b.Title = strings.TrimSpace(f(k + "_title"))
					b.Limit = num(f(k + "_limit"))
					if b.Limit < 0 || b.Limit > 500 {
						return "", bad
					}
					out = append(out, b)
				}
			}
		}
		if len(out) != len(blocks) {
			return "", bad
		}
		s.data.Settings.Blocks = out
	case "category":
		parent := num(f("parent"))
		if !validCat(id) || id == parent || parent < 0 || parent > 0 && !validCat(parent) {
			return "", bad
		}
		for _, c := range s.data.Categories {
			if parent > 0 && (c.ID == parent && c.ParentID != 0 || c.ParentID == id) {
				return "", errors.New("仅支持两级分类，不能循环嵌套")
			}
		}
		for i := range s.data.Categories {
			c := &s.data.Categories[i]
			if c.ID == id {
				c.ParentID = parent
				c.Hidden = f("hidden") != ""
				c.SEOTitle = f("title")
				c.SEODescription = f("desc")
				c.SEOKeywords = f("keywords")
			}
		}
	case "quick", "batch":
		selected := map[int]bool{}
		for _, v := range r.Form["selected"] {
			selected[num(v)] = true
		}
		if act == "quick" {
			selected = map[int]bool{id: true}
			if strings.TrimSpace(f("name")) == "" {
				return "", bad
			}
		}
		if len(selected) == 0 || cat != 0 && !validCat(cat) {
			return "", bad
		}
		weight := num(f("weight"))
		if weight < 0 || weight > 10 {
			return "", bad
		}
		for i := range s.data.Sites {
			st := &s.data.Sites[i]
			if !selected[st.ID] {
				continue
			}
			if act == "quick" {
				st.Name = strings.TrimSpace(f("name"))
				st.Desc = f("desc")
			}
			if cat > 0 {
				st.CategoryID = cat
			}
			if f("weight") != "" {
				st.BaiduWeight = weight
			}
			switch f("color") {
			case "red", "pink":
				st.Highlight = f("color")
			case "clear":
				st.Highlight = ""
			}
			switch f("show") {
			case "yes":
				st.ShowIconInCat = true
			case "no":
				st.ShowIconInCat = false
			}
		}
	default:
		return "", bad
	}
	return "已保存", s.saveLocked()
}
func (a *App) importSites(r *http.Request, cat int) (string, error) {
	if _, ok := a.store.CategoryByID(cat); !ok {
		return "", errors.New("请选择分类")
	}
	reader := csv.NewReader(strings.NewReader(strings.TrimPrefix(r.FormValue("lines"), "\ufeff")))
	reader.FieldsPerRecord = -1
	reader.TrimLeadingSpace = true
	rows, e := reader.ReadAll()
	if e != nil || len(rows) == 0 || len(rows) > 300 {
		return "", errors.New("请提供 1 至 300 行 TXT 或 CSV 数据")
	}
	s := a.store
	s.mu.Lock()
	known := map[string]bool{}
	maxID := 0
	for _, st := range s.data.Sites {
		known[domain(st.URL)] = true
		maxID = max(maxID, st.ID)
	}
	for _, st := range s.data.Trash {
		maxID = max(maxID, st.ID)
	}
	var added []Site
	var ids []int
	for _, row := range rows {
		raw := strings.TrimSpace(row[0])
		if !strings.Contains(raw, "://") {
			raw = "https://" + raw
		}
		host := domain(raw)
		if !isSafeHTTPURL(raw) || known[host] || host == "" || !strings.Contains(host, ".") {
			continue
		}
		known[host] = true
		name, desc := host, ""
		if len(row) > 1 {
			name = first(strings.TrimSpace(row[1]), host)
		}
		if len(row) > 2 {
			desc = row[2]
		}
		maxID++
		ids = append(ids, maxID)
		added = append(added, Site{ID: maxID, Name: name, URL: raw, Desc: desc, CategoryID: cat, Section: "normal", IconBg: "#20c4ab", Rating: 5, ShowIconInCat: true, AddedAt: time.Now().Format("2006年01月02日")})
	}
	before := len(s.data.Sites)
	s.data.Sites = append(s.data.Sites, added...)
	e = s.saveLocked()
	if e != nil {
		s.data.Sites = s.data.Sites[:before]
	}
	s.mu.Unlock()
	if e == nil && len(ids) > 0 {
		go a.enrichImports(added)
	}
	return fmt.Sprintf("导入 %d，跳过重复或无效行 %d，后台补全资料", len(added), len(rows)-len(added)), e
}
func (a *App) enrichImports(list []Site) {
	for _, st := range list {
		ctx, cancel := context.WithTimeout(context.Background(), 12*time.Second)
		u := a.monitor.InspectSite(ctx, st, true, true)
		cancel()
		icon, _, _ := a.favicon.ResolveRemoteIconURL(st.URL, false)
		s := a.store
		s.mu.Lock()
		for i := range s.data.Sites {
			p := &s.data.Sites[i]
			if p.ID != st.ID || p.URL != st.URL {
				continue
			}
			if p.IconURL == "" && isSafeHTTPURL(icon) {
				p.IconURL = icon
			}
			if p.Name == domain(st.URL) && u.SubTitle != "" {
				p.Name = u.SubTitle
			}
			if p.Desc == "" {
				p.Desc = u.Desc
			}
			if p.SubTitle == "" {
				p.SubTitle = u.SubTitle
			}
			_ = s.saveLocked()
			break
		}
		s.mu.Unlock()
	}
}
