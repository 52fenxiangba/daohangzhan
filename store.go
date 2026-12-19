package main

import (
	"crypto/rand"
	"crypto/sha256"
	"crypto/subtle"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"maps"
	"net/url"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strings"
	"sync"
	"time"
)

const (
	currentSchemaVersion    = 3
	seedPackQQDHTX          = "qqdhtx-20261212"
	seedPackActivityChannel = "activity-channel-20261212"
	seedPackHomeSlots       = "home-slots-v1"
	seedPackRemoteIcons     = "remote-icons-v1"
	defaultContactInfo      = "52fenxiangba@gmail.com"
	legacyTypoContactInfo   = "52fenxiangba@gamil.com"
	defaultSiteHost         = "daohang.52fxb.com"
	defaultSiteBaseURL      = "https://daohang.52fxb.com"
)

// Category 表示导航站点的一级分类。
type Category struct {
	ParentID                              int
	Hidden                                bool
	SEOTitle, SEODescription, SEOKeywords string
	ID                                    int    `json:"id"`
	Name                                  string `json:"name"`
}

// Site 表示被收录的单个网址导航条目。
type Site struct {
	DetailImage   string           `json:"detail_image,omitempty"`
	Expires       map[string]int64 `json:"slot_expiries,omitempty"`
	ID            int              `json:"id"`
	CategoryID    int              `json:"category_id"`
	Name          string           `json:"name"`
	SubTitle      string           `json:"sub_title"`
	URL           string           `json:"url"`
	Desc          string           `json:"desc"`
	Section       string           `json:"section"` // 兼容旧字段："top" | "featured" | "quick" | "normal"
	HomeSlots     []string         `json:"home_slots,omitempty"`
	SlotOrders    map[string]int   `json:"slot_orders,omitempty"`
	Highlight     string           `json:"highlight"` // "" | "red" | "pink"
	ShowIconInCat bool             `json:"show_icon_in_cat"`
	IconText      string           `json:"icon_text"`
	IconBg        string           `json:"icon_bg"`
	IconURL       string           `json:"icon_url,omitempty"`
	Rating        int              `json:"rating"`
	Language      string           `json:"language"`
	QQ            string           `json:"qq"`
	AddedAt       string           `json:"added_at"`
	TodayClicks   int              `json:"today_clicks"`
	MonthClicks   int              `json:"month_clicks"`
	TotalClicks   int              `json:"total_clicks"`
	BaiduWeight   int              `json:"baidu_weight"`
	SogouWeight   int              `json:"sogou_weight"`
	GoogleWeight  int              `json:"google_weight"`
	Trend         []int            `json:"trend"`
	TrendDate     string           `json:"trend_date,omitempty"`
	Visits        *visitHistory    `json:"visit_history,omitempty"`
	RankCount     int              `json:"-"`
	RankChange    string           `json:"-"`
	SortOrder     int              `json:"sort_order,omitempty"` // 0=按点击热度自动排序，>0=手动排序位（1最前，升序）
	LineResults   string           `json:"line_results,omitempty"`
	LinkStatus    string           `json:"link_status,omitempty"` // ""=未检测 | "ok" | "dead"
	DurationMS    int64            `json:"check_ms,omitempty"`
	RedirectHost  string           `json:"redirect_host,omitempty"`
	CheckFailures int              `json:"check_failures,omitempty"`
	HTTPStatus    int              `json:"http_status,omitempty"`
	LastCheckedAt string           `json:"last_checked_at,omitempty"`
	LinkError     string           `json:"link_error,omitempty"`
	MetaFetched   bool             `json:"meta_fetched,omitempty"`
}

// SiteMonitorUpdate 表示单个站点的存活检测与 SEO 元信息抓取回写结果。
type SiteMonitorUpdate struct {
	DurationMS               int64
	CheckedURL, RedirectHost string
	LineResults              string
	SiteID                   int
	LinkStatus               string
	HTTPStatus               int
	LastCheckedAt            string
	LinkError                string
	UpdateMeta               bool
	MarkMetaFetched          bool
	SubTitle                 string
	Desc                     string
}

// SoftwareItem 表示首页「实用软件」展示项（支持站内软件与第三方软件目录）。
type SoftwareItem struct {
	ID           int    `json:"id"`
	Name         string `json:"name"`
	Date         string `json:"date"`
	FullTime     string `json:"full_time"`
	IconBg       string `json:"icon_bg"`
	IconType     string `json:"icon_type"`
	Version      string `json:"version"`
	Size         string `json:"size"`
	Desc         string `json:"desc"`
	DownloadURL  string `json:"download_url"`
	Views        int    `json:"views"`
	Channel      string `json:"channel,omitempty"`
	IsThirdParty bool   `json:"is_third_party,omitempty"`
	SourceName   string `json:"source_name,omitempty"`
	ContentHTML  string `json:"content_html,omitempty"`
	ExternalURL  string `json:"external_url,omitempty"`
}

// Article 表示资源更新列表或新鲜趣事图文。
type Article struct {
	Pending, Pinned, Hot, Recommended bool
	CheckStatus                       string
	ID                                int    `json:"id"`
	Kind                              int    `json:"kind"` // 1=新鲜趣事/活动资讯, 2=实用软件文章, 3=第三方资源线报
	Badge                             string `json:"badge"`
	SourceName                        string `json:"source_name"`
	Title                             string `json:"title"`
	Date                              string `json:"date"`
	FullTime                          string `json:"full_time"`
	IsNew                             bool   `json:"is_new"`
	URL                               string `json:"url"`
	CoverClass                        string `json:"cover_class"`
	CoverLabel                        string `json:"cover_label"`
	Summary                           string `json:"summary"`
	Content                           string `json:"content"`
	ContentHTML                       string `json:"content_html,omitempty"`
	Views                             int    `json:"views"`
	SourceID                          int    `json:"source_id,omitempty"`
	ExternalURL                       string `json:"external_url,omitempty"`
	Fingerprint                       string `json:"fingerprint,omitempty"`
	AutoCrawled                       bool   `json:"auto_crawled,omitempty"`
}

// FooterLink 表示页脚可配置的导航链接。
type FooterLink struct {
	Name   string `json:"name"`
	URL    string `json:"url"`
	NewTab bool   `json:"new_tab,omitempty"`
}

// R2Config 保存 Cloudflare R2 对象存储与上传接口凭据。
type R2Config struct {
	DetailMode      string `json:"detail_mode,omitempty"`
	BannerMode      string `json:"banner_mode,omitempty"`
	ArticleMode     string `json:"article_mode,omitempty"`
	PageMode        string `json:"page_mode,omitempty"`
	Enabled         bool   `json:"enabled"`
	AccountID       string `json:"account_id,omitempty"`
	Endpoint        string `json:"endpoint,omitempty"`
	Bucket          string `json:"bucket,omitempty"`
	AccessKeyID     string `json:"access_key_id,omitempty"`
	SecretAccessKey string `json:"secret_access_key,omitempty"`
	PublicBaseURL   string `json:"public_base_url,omitempty"`
	KeyPrefix       string `json:"key_prefix,omitempty"`
	APIToken        string `json:"api_token,omitempty"`
}

// ResourceChannel 表示后台可配置的「站内目录」与「第三方目录」。
type ResourceChannel struct {
	ID        int    `json:"id"`
	Name      string `json:"name"`
	Mode      string `json:"mode"`  // "local" | "third_party"
	Scope     string `json:"scope"` // "article" | "software"
	Badge     string `json:"badge"`
	SourceURL string `json:"source_url,omitempty"`
	IconURL   string `json:"icon_url,omitempty"`
}

// CrawlSource 表示参考 AIHOT 模式的文章资源自动抓取信源配置与监控状态。
type CrawlSource struct {
	ProxyRoute                              string `json:"proxy_route,omitempty"`
	StartAt, EndAt, ReplaceRules, ImageMode string
	Retries                                 int
	Review                                  bool
	ID                                      int    `json:"id"`
	Name                                    string `json:"name"`
	Kind                                    string `json:"kind"` // "auto" | "rss" | "web_list" | "json_list"
	URL                                     string `json:"url"`
	TargetKind                              int    `json:"target_kind"` // 3=资源更新线报 | 1=活动资讯
	Badge                                   string `json:"badge"`
	IntervalMin                             int    `json:"interval_min"`
	MaxItems                                int    `json:"max_items"`
	IncludeKeywords                         string `json:"include_keywords,omitempty"`
	ExcludeKeywords                         string `json:"exclude_keywords,omitempty"`
	HTMLSelector                            string `json:"html_selector,omitempty"`
	LinkPattern                             string `json:"link_pattern,omitempty"`
	DailyOnly                               bool   `json:"daily_only,omitempty"`
	JSONItemsPath                           string `json:"json_items_path,omitempty"`
	JSONTitleField                          string `json:"json_title_field,omitempty"`
	JSONLinkField                           string `json:"json_link_field,omitempty"`
	JSONSummaryField                        string `json:"json_summary_field,omitempty"`
	Enabled                                 bool   `json:"enabled"`
	IconURL                                 string `json:"icon_url,omitempty"`

	// 监控与健康状态
	DetectedMode     string `json:"detected_mode,omitempty"`
	LastCrawlAt      string `json:"last_crawl_at,omitempty"`
	NextCrawlAt      string `json:"next_crawl_at,omitempty"`
	LastStatus       string `json:"last_status,omitempty"` // "待抓取" | "正常" | "异常"
	LastError        string `json:"last_error,omitempty"`
	LastFetched      int    `json:"last_fetched"`
	LastAdded        int    `json:"last_added"`
	TotalAdded       int    `json:"total_added"`
	ConsecutiveFails int    `json:"consecutive_fails"`
}

// CrawlLog 记录每次手动或定时自动抓取的执行轨迹。
type CrawlLog struct {
	Time       string `json:"time"`
	Trigger    string `json:"trigger"` // "定时" | "手动"
	SourceID   int    `json:"source_id"`
	SourceName string `json:"source_name"`
	Kind       string `json:"kind"`
	Status     string `json:"status"` // "正常" | "异常"
	Fetched    int    `json:"fetched"`
	Added      int    `json:"added"`
	Skipped    int    `json:"skipped"`
	DurationMs int64  `json:"duration_ms"`
	Message    string `json:"message,omitempty"`
}

// CrawledItem 表示适配器解析出的单条候选抓取内容（仅保留标题与原文链接，不加载正文）。
type CrawledItem struct {
	Title       string `json:"title"`
	URL         string `json:"url"`
	PublishedAt string `json:"published_at"`
	HasDate     bool   `json:"has_date,omitempty"`
	Fingerprint string `json:"fingerprint"`
	Duplicate   bool   `json:"duplicate"`
	Filtered    bool   `json:"filtered"`
	FilterNote  string `json:"filter_note,omitempty"`
}

// ArticleSourceNav 表示前台文章资源页左侧动态来源导航项。
type ArticleSourceNav struct {
	Name     string
	Mode     string // "local" | "third_party"
	Count    int
	SiteID   int
	IconURL  string
	IconText string
	IconBg   string
}

// ToolItem 表示免费在线工具项。
type ToolItem struct {
	ID        string `json:"id"`
	Name      string `json:"name"`
	ShortName string `json:"short_name"`
	URL       string `json:"url,omitempty"`
	IconURL   string `json:"icon_url,omitempty"`
	Desc      string `json:"desc"`
	IconClass string `json:"icon_class,omitempty"`
	IconType  string `json:"icon_type,omitempty"`
}

// FriendLink 表示页底友情链接。
type FriendLink struct {
	ID   int    `json:"id"`
	Name string `json:"name"`
	URL  string `json:"url"`
}

// Submission 表示用户通过 /send.html 提交的网站收录申请。
type Submission struct {
	Backlink  string
	ID        int    `json:"id"`
	Name      string `json:"name"`
	Link      string `json:"link"`
	Remark    string `json:"remark"`
	CreatedAt string `json:"created_at"`
	Status    string `json:"status"`
}

// Feedback 表示用户通过 /idea.html 提交的意见反馈。
type Feedback struct {
	ID        int    `json:"id"`
	Contact   string `json:"contact"`
	Content   string `json:"content"`
	CreatedAt string `json:"created_at"`
}

// SinglePageConfig 保存「关于我们 / 广告合作 / 申请收录 / 意见反馈」单页与右侧收录条件配置。
type SinglePageConfig struct {
	BannerText    string `json:"banner_text,omitempty"`
	AboutHTML     string `json:"about_html,omitempty"`
	AdHTML        string `json:"ad_html,omitempty"`
	SendIntroHTML string `json:"send_intro_html,omitempty"`
	IdeaIntroHTML string `json:"idea_intro_html,omitempty"`
	RulesTitle    string `json:"rules_title,omitempty"`
	RulesHTML     string `json:"rules_html,omitempty"`
}

// GoldSpotItem 表示首页「黄金推荐位」单条配置。
type GoldSpotItem struct {
	Name     string `json:"name"`
	Desc     string `json:"desc"`
	URL      string `json:"url"`
	IconURL  string `json:"icon_url,omitempty"`
	IconText string `json:"icon_text,omitempty"`
	IconBg   string `json:"icon_bg,omitempty"`
	SiteID   int    `json:"site_id,omitempty"`
}

// HomeBanner 表示首页顶部三列广告横幅单项配置。
type HomeBanner struct {
	ImageURL string `json:"image_url,omitempty"`
	LinkURL  string `json:"link_url"`
	Title    string `json:"title"`
	SubTitle string `json:"sub_title,omitempty"`
	Tag      string `json:"tag,omitempty"`
	Style    string `json:"style,omitempty"` // "blue" | "center" | "red"
	NewTab   bool   `json:"new_tab,omitempty"`
}

// SiteSettings 保存站长可在后台修改的全站配置、页脚、R2存储、运营位、单页、Sitemap 与管理员凭据哈希。
type SiteSettings struct {
	Blocks             []HomeBlock
	SiteTitle          string           `json:"site_title"`
	Description        string           `json:"description"`
	Keywords           string           `json:"keywords"`
	ContactQQ          string           `json:"contact_qq"`
	ICP                string           `json:"icp"`
	ICPURL             string           `json:"icp_url,omitempty"`
	Copyright          string           `json:"copyright"`
	FooterDisclaimer   string           `json:"footer_disclaimer,omitempty"`
	FooterLinks        []FooterLink     `json:"footer_links,omitempty"`
	R2                 R2Config         `json:"r2,omitempty"`
	Pages              SinglePageConfig `json:"pages,omitempty"`
	GoldSpotLabel      string           `json:"gold_spot_label,omitempty"`
	GoldSpotActionText string           `json:"gold_spot_action_text,omitempty"`
	GoldSpotActionURL  string           `json:"gold_spot_action_url,omitempty"`
	GoldSpots          []GoldSpotItem   `json:"gold_spots,omitempty"`
	HomeBanners        []HomeBanner     `json:"home_banners,omitempty"`
	SitemapIntervalMin int              `json:"sitemap_interval_min,omitempty"`
	SitemapBaseURL     string           `json:"sitemap_base_url,omitempty"`
	MonitorEnabled     bool             `json:"monitor_enabled,omitempty"`
	MonitorIntervalMin int              `json:"monitor_interval_min,omitempty"`
	MonitorAutoMeta    bool             `json:"monitor_auto_meta,omitempty"`
	AdminUser          string           `json:"admin_user"`
	AdminSalt          string           `json:"admin_salt"`
	AdminPassSHA       string           `json:"admin_pass_sha"`
	AdminPath          string           `json:"admin_path,omitempty"`
}

// HeatStats 表示首页左栏「热度指数」聚合数据。
type HeatStats struct {
	TodaySites    int
	TodayClicks   int
	MonthSites    int
	MonthClicks   int
	TotalSites    int
	TotalClicks   string
	PopularSiteID int
	PopularCatID  int
	PopularName   string
}

// DashboardStats 汇总后台仪表盘统计指标。
type DashboardStats struct {
	ReviewCount        int
	VisitRejections    uint64
	SiteCount          int
	CategoryCount      int
	ArticleCount       int
	SoftwareCount      int
	ToolCount          int
	FriendLinkCount    int
	PendingSubs        int
	FeedbackCount      int
	CrawlSourceCount   int
	ActiveCrawlSources int
	FailedCrawlSources int
	AutoArticleCount   int
	DeadSiteCount      int
	CheckedSiteCount   int
	MetaFetchedCount   int
	TodayClicks        int
	TotalClicks        string
}

// StoreData 为 JSON 文件持久化的完整数据结构。
type StoreData struct {
	PushState            map[string]string `json:"push_state,omitempty"`
	PushLog              []pushRecord      `json:"push_log,omitempty"`
	BotDays              []crawlerDay
	ExcludedSites        map[int]bool
	IndexKey, BaiduToken string
	Traffic              []Traffic
	Searches             map[string]int
	Unmatched            map[string]int `json:"unmatched,omitempty"`
	SEO                  map[string]SEOFields
	PreviousSEO          map[string]SEOFields `json:"previous_seo,omitempty"`
	HotWords             []string
	Daily                []DailyCrawl
	Trash                []Site
	Audit                []string
	LastBackup           string
	SchemaVersion        int               `json:"schema_version,omitempty"`
	Settings             SiteSettings      `json:"settings"`
	Categories           []Category        `json:"categories"`
	Sites                []Site            `json:"sites"`
	Softwares            []SoftwareItem    `json:"softwares"`
	Articles             []Article         `json:"articles"`
	Tools                []ToolItem        `json:"tools"`
	FriendLinks          []FriendLink      `json:"friend_links"`
	Submissions          []Submission      `json:"submissions"`
	Feedbacks            []Feedback        `json:"feedbacks"`
	CrawlSources         []CrawlSource     `json:"crawl_sources,omitempty"`
	CrawlLogs            []CrawlLog        `json:"crawl_logs,omitempty"`
	ResourceChannels     []ResourceChannel `json:"resource_channels,omitempty"`
	ChannelsInitialized  bool              `json:"channels_initialized,omitempty"`
	AppliedSeedPacks     []string          `json:"applied_seed_packs,omitempty"`
	BaseToday            int               `json:"base_today"`
	BaseMonth            int               `json:"base_month"`
	BaseTotal            int               `json:"base_total"`
}

// Store 管理导航站的内存索引与 持久化存储。
// 单进程独占数据目录，开启多个实例前须改用共享事务存储。
type Store struct {
	visits        visitWindow
	rankVersion   uint64
	proxies       proxyManager
	changedSites  map[int]bool
	backend       *sqliteStore
	version       uint64
	lookup        *siteLookup
	dirty         bool
	mu            sync.RWMutex
	filePath      string
	initAdminPass string
	data          StoreData
}

// NewStore 加载或初始化默认种子数据文件，并兼容补全旧版数据字段。
func NewStore(filePath string) (*Store, error) {
	s := &Store{filePath: filePath}
	if filePath != "" {
		raw, err := os.ReadFile(filePath)
		if err == nil {
			if err := json.Unmarshal(raw, &s.data); err != nil {
				return nil, fmt.Errorf("解析数据文件失败: %w", err)
			}
			if s.migrateDefaultsLocked() {
				if err := s.saveLocked(); err != nil {
					return nil, err
				}
			}
			return s, nil
		}
		if !errors.Is(err, os.ErrNotExist) {
			return nil, fmt.Errorf("读取数据文件失败: %w", err)
		}
	}
	s.data = defaultSeedData()
	s.migrateDefaultsLocked()
	if filePath != "" {
		if err := s.saveLocked(); err != nil {
			return nil, err
		}
	}
	return s, nil
}

// migrateDefaultsLocked 补全从旧版 store.json 升级时缺少的字段（后台凭据、第 9 个工具、封面 CSS 类等）。
func (s *Store) migrateDefaultsLocked() bool {
	changed := false
	seed := defaultSeedData()
	if s.data.Settings.SiteTitle == "" {
		s.data.Settings.SiteTitle = seed.Settings.SiteTitle
		s.data.Settings.Description = seed.Settings.Description
		s.data.Settings.Keywords = seed.Settings.Keywords
		s.data.Settings.ContactQQ = seed.Settings.ContactQQ
		s.data.Settings.ICP = seed.Settings.ICP
		s.data.Settings.Copyright = seed.Settings.Copyright
		changed = true
	}
	if s.data.Settings.AdminUser == "" {
		s.data.Settings.AdminUser = seed.Settings.AdminUser
		changed = true
	}
	if s.data.Settings.AdminPassSHA == "" || s.data.Settings.AdminSalt == "" {
		pass := generateStrongPassword()
		salt, hash := hashPassword(pass)
		s.data.Settings.AdminSalt = salt
		s.data.Settings.AdminPassSHA = hash
		s.initAdminPass = pass
		changed = true
	}
	if s.data.Settings.FooterDisclaimer == "" {
		s.data.Settings.FooterDisclaimer = seed.Settings.FooterDisclaimer
		changed = true
	}
	if s.data.Settings.FooterLinks == nil {
		s.data.Settings.FooterLinks = seed.Settings.FooterLinks
		changed = true
	}
	if _, err := normalizeAdminPath(s.data.Settings.AdminPath); s.data.Settings.AdminPath == "" || err != nil {
		s.data.Settings.AdminPath = "/admin"
		changed = true
	}
	if s.data.Settings.Pages.BannerText == "" {
		s.data.Settings.Pages.BannerText = seed.Settings.Pages.BannerText
		changed = true
	}
	if s.data.Settings.Pages.AboutHTML == "" {
		s.data.Settings.Pages.AboutHTML = seed.Settings.Pages.AboutHTML
		changed = true
	}
	if s.data.Settings.Pages.AdHTML == "" {
		s.data.Settings.Pages.AdHTML = seed.Settings.Pages.AdHTML
		changed = true
	}
	if s.data.Settings.Pages.RulesTitle == "" {
		s.data.Settings.Pages.RulesTitle = seed.Settings.Pages.RulesTitle
		changed = true
	}
	if s.data.Settings.Pages.RulesHTML == "" {
		s.data.Settings.Pages.RulesHTML = seed.Settings.Pages.RulesHTML
		changed = true
	}
	if s.data.Settings.GoldSpotLabel == "" {
		s.data.Settings.GoldSpotLabel = seed.Settings.GoldSpotLabel
		s.data.Settings.GoldSpotActionText = seed.Settings.GoldSpotActionText
		s.data.Settings.GoldSpotActionURL = seed.Settings.GoldSpotActionURL
		changed = true
	}
	if len(s.data.Settings.HomeBanners) == 0 {
		s.data.Settings.HomeBanners = seed.Settings.HomeBanners
		changed = true
	}
	if s.data.Settings.SitemapIntervalMin <= 0 {
		s.data.Settings.SitemapIntervalMin = seed.Settings.SitemapIntervalMin
		changed = true
	}
	if s.data.Settings.MonitorIntervalMin <= 0 {
		s.data.Settings.MonitorIntervalMin = 360
		s.data.Settings.MonitorAutoMeta = true
		changed = true
	}

	// 仅在首次从极旧版本（无 SchemaVersion 且站点数 < 500）升级时执行种子扩容；
	// 已上线运行的服务器绝对保留用户已增删改的站点、分类、工具、文章与抓取源，绝不覆盖或复活已删除项。
	isLegacyPreExpansion := s.data.SchemaVersion == 0 && len(s.data.Sites) < 500
	if isLegacyPreExpansion {
		hasToolURL := false
		for _, t := range s.data.Tools {
			if strings.TrimSpace(t.URL) != "" {
				hasToolURL = true
				break
			}
		}
		if len(s.data.Tools) == 0 || !hasToolURL {
			s.data.Tools = seed.Tools
			changed = true
		} else {
			for i := range s.data.Tools {
				if strings.TrimSpace(s.data.Tools[i].ShortName) == "" {
					runes := []rune(strings.TrimSpace(s.data.Tools[i].Name))
					if len(runes) > 4 {
						runes = runes[:4]
					}
					s.data.Tools[i].ShortName = string(runes)
					changed = true
				}
			}
		}

		// 无损增量合并缺失分类（保留已有分类与 ID）
		existingCatByName := make(map[string]int, len(s.data.Categories))
		maxCatID := 0
		for _, c := range s.data.Categories {
			if c.ID > maxCatID {
				maxCatID = c.ID
			}
			existingCatByName[c.Name] = c.ID
		}
		seedCatNameByID := make(map[int]string, len(seed.Categories))
		for _, sc := range seed.Categories {
			seedCatNameByID[sc.ID] = sc.Name
			if _, exists := existingCatByName[sc.Name]; !exists {
				maxCatID++
				s.data.Categories = append(s.data.Categories, Category{ID: maxCatID, Name: sc.Name})
				existingCatByName[sc.Name] = maxCatID
				changed = true
			}
		}

		// 无损增量合并扩容站点：按规范化域名去重，保留已有站点及点击统计
		existingHosts := make(map[string]bool, len(s.data.Sites))
		maxSiteID := 0
		for _, site := range s.data.Sites {
			if site.ID > maxSiteID {
				maxSiteID = site.ID
			}
			existingHosts[strings.ToLower(hostFromURL(site.URL))] = true
		}
		for _, cand := range seed.Sites {
			h := strings.ToLower(hostFromURL(cand.URL))
			if h == "" || existingHosts[h] {
				continue
			}
			if cname, ok := seedCatNameByID[cand.CategoryID]; ok {
				if targetID, ok2 := existingCatByName[cname]; ok2 {
					cand.CategoryID = targetID
				}
			}
			existingHosts[h] = true
			maxSiteID++
			cand.ID = maxSiteID
			s.data.Sites = append(s.data.Sites, cand)
			changed = true
		}
		if len(s.data.CrawlSources) == 0 {
			s.data.CrawlSources = seed.CrawlSources
			changed = true
		}
		if calibrateSiteWeights(s.data.Sites) {
			changed = true
		}
		if promoteHighWeightHomeSections(s.data.Sites) {
			changed = true
		}
	}

	for i := range s.data.Articles {
		if s.data.Articles[i].Kind == 1 && s.data.Articles[i].CoverClass == "" {
			s.data.Articles[i].CoverClass = fmt.Sprintf("cover-bg-%d", (i%6)+1)
			changed = true
		}
		if s.data.Articles[i].SourceName == "" {
			if s.data.Articles[i].Kind == 3 {
				s.data.Articles[i].SourceName = "爱Q生活网"
			} else {
				s.data.Articles[i].SourceName = s.data.Articles[i].Badge
			}
			changed = true
		}
	}
	for i := range s.data.FriendLinks {
		if s.data.FriendLinks[i].ID == 0 {
			s.data.FriendLinks[i].ID = i + 1
			changed = true
		}
	}
	if !s.data.ChannelsInitialized {
		existingCh := make(map[string]bool, len(s.data.ResourceChannels))
		maxChID := 0
		for _, ch := range s.data.ResourceChannels {
			if ch.ID > maxChID {
				maxChID = ch.ID
			}
			existingCh[ch.Name] = true
		}
		for _, def := range defaultResourceChannels() {
			if existingCh[def.Name] {
				continue
			}
			maxChID++
			def.ID = maxChID
			s.data.ResourceChannels = append(s.data.ResourceChannels, def)
			existingCh[def.Name] = true
		}
		s.data.ChannelsInitialized = true
		changed = true
	}
	// 一次性增量种子包无损导入：按域名去重仅追加新增站点，绝不修改或复活服务器已增删改的数据
	if !hasSeedPack(s.data.AppliedSeedPacks, seedPackQQDHTX) {
		mergeSeedFile("seed_qqdhtx.json", &s.data.Categories, &s.data.Sites)
		s.data.AppliedSeedPacks = append(s.data.AppliedSeedPacks, seedPackQQDHTX)
		changed = true
	}
	// 一次性无损迁入「活动资讯网」至后台目录管理，删除后重启绝不复活
	if !hasSeedPack(s.data.AppliedSeedPacks, seedPackActivityChannel) {
		hasAct := false
		maxChID := 0
		for _, ch := range s.data.ResourceChannels {
			if ch.ID > maxChID {
				maxChID = ch.ID
			}
			if ch.Name == "活动资讯网" {
				hasAct = true
			}
		}
		if !hasAct {
			actCh := ResourceChannel{
				ID:    maxChID + 1,
				Name:  "活动资讯网",
				Mode:  "local",
				Scope: "article",
				Badge: "新鲜趣事",
			}
			s.data.ResourceChannels = append([]ResourceChannel{actCh}, s.data.ResourceChannels...)
		}
		s.data.AppliedSeedPacks = append(s.data.AppliedSeedPacks, seedPackActivityChannel)
		changed = true
	}

	// 一次性无损迁移旧版单选 Section 与黄金推荐位为多选 HomeSlots（不移出普通分类；取消后重启绝不复活）
	if !hasSeedPack(s.data.AppliedSeedPacks, seedPackHomeSlots) {
		idxByID := make(map[int]int, len(s.data.Sites))
		for i := range s.data.Sites {
			idxByID[s.data.Sites[i].ID] = i
			sec := strings.TrimSpace(s.data.Sites[i].Section)
			if isValidHomeSlot(sec) && len(s.data.Sites[i].HomeSlots) == 0 {
				s.data.Sites[i].HomeSlots = append(s.data.Sites[i].HomeSlots, sec)
			}
			s.data.Sites[i].HomeSlots = NormalizeHomeSlots(s.data.Sites[i].HomeSlots)
		}
		var customGold []GoldSpotItem
		goldAssigned := 0
		for ord, sp := range s.data.Settings.GoldSpots {
			if sp.SiteID > 0 {
				if idx, ok := idxByID[sp.SiteID]; ok {
					if !SiteHasSlot(s.data.Sites[idx], "gold") {
						s.data.Sites[idx].HomeSlots = NormalizeHomeSlots(append(s.data.Sites[idx].HomeSlots, "gold"))
					}
					if s.data.Sites[idx].SlotOrders == nil {
						s.data.Sites[idx].SlotOrders = make(map[string]int)
					}
					s.data.Sites[idx].SlotOrders["gold"] = ord + 1
					goldAssigned++
				}
				continue
			}
			customGold = append(customGold, sp)
		}
		if goldAssigned == 0 && len(customGold) == 0 {
			var topCands []Site
			for _, st := range s.data.Sites {
				if SiteHasSlot(st, "top") {
					topCands = append(topCands, st)
				}
			}
			sortSitesByAuthority(topCands)
			for i := 0; i < len(topCands) && i < 6; i++ {
				if idx, ok := idxByID[topCands[i].ID]; ok {
					s.data.Sites[idx].HomeSlots = NormalizeHomeSlots(append(s.data.Sites[idx].HomeSlots, "gold"))
					if s.data.Sites[idx].SlotOrders == nil {
						s.data.Sites[idx].SlotOrders = make(map[string]int)
					}
					s.data.Sites[idx].SlotOrders["gold"] = i + 1
				}
			}
		}
		s.data.Settings.GoldSpots = customGold
		s.data.AppliedSeedPacks = append(s.data.AppliedSeedPacks, seedPackHomeSlots)
		changed = true
	}

	// 一次性无损清理历史本地 /favicon-cache 与目录/抓取源遗留串图路径，改为纯远程 URL
	for i, tool := range s.data.Tools {
		if !isValidManagedIconURL(tool.IconURL) {
			s.data.Tools[i].IconURL = ""
			changed = true
		}
	}
	for i, spot := range s.data.Settings.GoldSpots {
		if spot.IconURL != "" && !isSafeHTTPURL(spot.IconURL) {
			s.data.Settings.GoldSpots[i].IconURL = ""
			changed = true
		}
	}
	if !hasSeedPack(s.data.AppliedSeedPacks, seedPackRemoteIcons) {
		for i := range s.data.Sites {
			if !isSafeHTTPURL(s.data.Sites[i].IconURL) {
				s.data.Sites[i].IconURL = ""
			}
		}
		for i := range s.data.ResourceChannels {
			if !isSafeHTTPURL(s.data.ResourceChannels[i].IconURL) {
				s.data.ResourceChannels[i].IconURL = ""
			}
		}
		for i := range s.data.CrawlSources {
			if !isSafeHTTPURL(s.data.CrawlSources[i].IconURL) {
				s.data.CrawlSources[i].IconURL = ""
			}
		}
		srcIconByName := make(map[string]string, len(s.data.CrawlSources))
		for _, src := range s.data.CrawlSources {
			if isSafeHTTPURL(src.IconURL) {
				srcIconByName[src.Name] = src.IconURL
			}
		}
		for i := range s.data.ResourceChannels {
			if s.data.ResourceChannels[i].IconURL == "" {
				if u, ok := srcIconByName[s.data.ResourceChannels[i].Name]; ok {
					s.data.ResourceChannels[i].IconURL = u
				}
			}
		}
		s.data.AppliedSeedPacks = append(s.data.AppliedSeedPacks, seedPackRemoteIcons)
		changed = true
	}

	// 一次性无损字段升级：仅当仍为旧默认占位值时更新联系方式与默认域名，用户自定义修改保持不变
	if s.data.SchemaVersion < 2 {
		if s.data.Settings.ContactQQ == "" {
			s.data.Settings.ContactQQ = defaultContactInfo
		}
		if s.data.Settings.SitemapBaseURL == "" {
			s.data.Settings.SitemapBaseURL = defaultSiteBaseURL
		}
		if strings.Contains(s.data.Settings.Pages.RulesHTML, "www.daohangzhan.com") {
			s.data.Settings.Pages.RulesHTML = strings.ReplaceAll(s.data.Settings.Pages.RulesHTML, "www.daohangzhan.com", defaultSiteHost)
		}
		for i := range s.data.Settings.HomeBanners {
			if strings.EqualFold(s.data.Settings.HomeBanners[i].SubTitle, "WWW.DAOHANGZHAN.COM") {
				s.data.Settings.HomeBanners[i].SubTitle = strings.ToUpper(defaultSiteHost)
			}
		}
		for i := range s.data.Sites {
			if s.data.Sites[i].QQ == "" {
				s.data.Sites[i].QQ = defaultContactInfo
			}
		}
		s.data.SchemaVersion = 2
		changed = true
	}
	if s.data.SchemaVersion < currentSchemaVersion {
		if strings.EqualFold(strings.TrimSpace(s.data.Settings.ContactQQ), legacyTypoContactInfo) {
			s.data.Settings.ContactQQ = defaultContactInfo
		}
		s.data.Settings.Pages.AboutHTML = strings.ReplaceAll(s.data.Settings.Pages.AboutHTML, legacyTypoContactInfo, defaultContactInfo)
		s.data.Settings.Pages.AdHTML = strings.ReplaceAll(s.data.Settings.Pages.AdHTML, legacyTypoContactInfo, defaultContactInfo)
		s.data.Settings.Pages.RulesHTML = strings.ReplaceAll(s.data.Settings.Pages.RulesHTML, legacyTypoContactInfo, defaultContactInfo)
		s.data.Settings.FooterDisclaimer = strings.ReplaceAll(s.data.Settings.FooterDisclaimer, legacyTypoContactInfo, defaultContactInfo)
		for i := range s.data.Sites {
			if strings.EqualFold(strings.TrimSpace(s.data.Sites[i].QQ), legacyTypoContactInfo) {
				s.data.Sites[i].QQ = defaultContactInfo
			}
		}
		s.data.SchemaVersion = currentSchemaVersion
		changed = true
	}
	return changed
}

// EnsureAdminCredentials 允许启动命令行参数覆盖或初始化管理员账号密码。
func (s *Store) EnsureAdminCredentials(user, pass string) error {
	if strings.TrimSpace(user) == "" && strings.TrimSpace(pass) == "" {
		return nil
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	if strings.TrimSpace(user) != "" {
		s.data.Settings.AdminUser = strings.TrimSpace(user)
	}
	if strings.TrimSpace(pass) != "" {
		salt, hash := hashPassword(pass)
		s.data.Settings.AdminSalt = salt
		s.data.Settings.AdminPassSHA = hash
		s.initAdminPass = ""
	}
	if err := s.saveLocked(); err != nil {
		return err
	}
	if strings.TrimSpace(pass) != "" {
		s.cleanupInitKeyFile()
	}
	return nil
}

var reSafeAdminPath = regexp.MustCompile(`^/[a-zA-Z0-9][a-zA-Z0-9_-]{1,39}$`)

func normalizeAdminPath(raw string) (string, error) {
	p := strings.TrimSpace(raw)
	p = strings.TrimRight(p, "/")
	if p == "" {
		return "", errors.New("后台目录不能为空")
	}
	if !strings.HasPrefix(p, "/") {
		p = "/" + p
	}
	if !reSafeAdminPath.MatchString(p) {
		return "", errors.New("后台目录仅支持 2~40 位字母、数字、下划线或短横线，且不能包含多级斜杠")
	}
	lower := strings.ToLower(p)
	reserved := map[string]bool{
		"/static": true, "/html": true, "/go": true, "/article-go": true,
		"/api": true, "/favicon": true, "/favicon-cache": true, "/tool-favicon": true,
		"/channel-favicon": true, "/crawler-favicon": true,
		"/media": true, "/captcha": true, "/about.html": true, "/ad.html": true,
		"/send.html": true, "/idea.html": true, "/sitemap.xml": true, "/robots.txt": true,
	}
	if reserved[lower] {
		return "", errors.New("该目录为系统保留路径，请更换其他名称")
	}
	return p, nil
}

func (s *Store) AdminPath() string {
	s.mu.RLock()
	defer s.mu.RUnlock()
	if p, err := normalizeAdminPath(s.data.Settings.AdminPath); err == nil {
		return p
	}
	return "/admin"
}

func (s *Store) UpdateAdminPath(raw string, hideFooterEntry bool) (string, string, error) {
	newPath, err := normalizeAdminPath(raw)
	if err != nil {
		return "", "", err
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	oldPath := "/admin"
	if p, err2 := normalizeAdminPath(s.data.Settings.AdminPath); err2 == nil {
		oldPath = p
	}
	s.data.Settings.AdminPath = newPath
	if hideFooterEntry {
		var kept []FooterLink
		for _, fl := range s.data.Settings.FooterLinks {
			u := strings.TrimRight(strings.TrimSpace(fl.URL), "/")
			if u == oldPath || u == "/admin" {
				continue
			}
			kept = append(kept, fl)
		}
		s.data.Settings.FooterLinks = kept
	}
	return oldPath, newPath, s.saveLocked()
}

func (s *Store) EnsureAdminPath(raw string) error {
	if strings.TrimSpace(raw) == "" {
		return nil
	}
	_, _, err := s.UpdateAdminPath(raw, false)
	return err
}

// InitialAdminPassword 返回首次初始化时生成的随机管理员密码（仅当本次启动新建凭据时非空）。
func (s *Store) InitialAdminPassword() string {
	s.mu.RLock()
	defer s.mu.RUnlock()
	return s.initAdminPass
}

func (s *Store) cleanupInitKeyFile() {
	if s.filePath == "" {
		return
	}
	_ = os.Remove(filepath.Join(filepath.Dir(s.filePath), "admin-init.key"))
}

func generateStrongPassword() string {
	b := make([]byte, 16)
	_, _ = rand.Read(b)
	return hex.EncodeToString(b)
}

func hashPassword(pass string) (salt string, hash string) {
	b := make([]byte, 16)
	_, _ = rand.Read(b)
	salt = hex.EncodeToString(b)
	sum := sha256.Sum256([]byte(salt + ":" + pass))
	return salt, hex.EncodeToString(sum[:])
}

func verifyPassword(salt, expectedHex, input string) bool {
	if salt == "" || expectedHex == "" {
		return false
	}
	sum := sha256.Sum256([]byte(salt + ":" + input))
	got := hex.EncodeToString(sum[:])
	return subtle.ConstantTimeCompare([]byte(got), []byte(expectedHex)) == 1
}

// VerifyAdmin 校验后台登录账号和密码。
func (s *Store) VerifyAdmin(user, pass string) bool {
	s.mu.RLock()
	defer s.mu.RUnlock()
	if subtle.ConstantTimeCompare([]byte(strings.TrimSpace(user)), []byte(s.data.Settings.AdminUser)) != 1 {
		return false
	}
	return verifyPassword(s.data.Settings.AdminSalt, s.data.Settings.AdminPassSHA, pass)
}

func (s *Store) UpdateAdminPassword(oldPass, newPass string) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	if !verifyPassword(s.data.Settings.AdminSalt, s.data.Settings.AdminPassSHA, oldPass) {
		return errors.New("原密码不正确")
	}
	if len(newPass) < 6 {
		return errors.New("新密码长度不能少于 6 位")
	}
	salt, hash := hashPassword(newPass)
	s.data.Settings.AdminSalt = salt
	s.data.Settings.AdminPassSHA = hash
	s.initAdminPass = ""
	if err := s.saveLocked(); err != nil {
		return err
	}
	s.cleanupInitKeyFile()
	return nil
}

func (s *Store) Settings() SiteSettings {
	s.mu.RLock()
	defer s.mu.RUnlock()
	return s.data.Settings
}

func (s *Store) UpdateSettings(siteTitle, desc, keywords, contactQQ, icp, copyright string) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	if strings.TrimSpace(siteTitle) != "" {
		s.data.Settings.SiteTitle = strings.TrimSpace(siteTitle)
	}
	s.data.Settings.Description = strings.TrimSpace(desc)
	s.data.Settings.Keywords = strings.TrimSpace(keywords)
	s.data.Settings.ContactQQ = strings.TrimSpace(contactQQ)
	s.data.Settings.ICP = strings.TrimSpace(icp)
	s.data.Settings.Copyright = strings.TrimSpace(copyright)
	return s.saveLocked()
}

func (s *Store) UpdateFooter(copyright, icp, icpURL, disclaimer string, links []FooterLink) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.data.Settings.Copyright = strings.TrimSpace(copyright)
	s.data.Settings.ICP = strings.TrimSpace(icp)
	u := strings.TrimSpace(icpURL)
	if u != "" && !isSafeHTTPURL(u) {
		return errors.New("ICP 备案链接须为合法 http/https 网址")
	}
	s.data.Settings.ICPURL = u
	s.data.Settings.FooterDisclaimer = strings.TrimSpace(disclaimer)
	var clean []FooterLink
	for _, l := range links {
		name := strings.TrimSpace(l.Name)
		target := strings.TrimSpace(l.URL)
		if name == "" || target == "" {
			continue
		}
		if !strings.HasPrefix(target, "/") && !isSafeHTTPURL(target) {
			return fmt.Errorf("页脚链接「%s」地址不合法，须以 / 开头或为 http/https", name)
		}
		clean = append(clean, FooterLink{Name: name, URL: target, NewTab: l.NewTab})
	}
	s.data.Settings.FooterLinks = clean
	return s.saveLocked()
}

func (s *Store) UpdateR2Config(cfg R2Config) error {
	for _, mode := range []string{cfg.DetailMode, cfg.BannerMode, cfg.ArticleMode, cfg.PageMode} {
		if mode != "" && mode != "local" && mode != "strict" {
			return errors.New("无效图片存储方式")
		}
		if mode == "strict" && !cfg.Enabled {
			return errors.New("仅 R2 模式需要先启用 R2，或将模块改为跟随全局")
		}
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	old := s.data.Settings.R2
	cfg.AccountID = strings.TrimSpace(cfg.AccountID)
	cfg.Endpoint = strings.TrimSpace(cfg.Endpoint)
	cfg.Bucket = strings.TrimSpace(cfg.Bucket)
	cfg.AccessKeyID = strings.TrimSpace(cfg.AccessKeyID)
	cfg.SecretAccessKey = strings.TrimSpace(cfg.SecretAccessKey)
	if cfg.SecretAccessKey == "" {
		cfg.SecretAccessKey = old.SecretAccessKey
	}
	cfg.PublicBaseURL = strings.TrimSpace(cfg.PublicBaseURL)
	cfg.KeyPrefix = strings.TrimSpace(cfg.KeyPrefix)
	cfg.APIToken = strings.TrimSpace(cfg.APIToken)
	if cfg.APIToken == "" {
		cfg.APIToken = old.APIToken
	}
	if cfg.Enabled {
		if (cfg.Endpoint == "" && cfg.AccountID == "") || cfg.Bucket == "" || cfg.AccessKeyID == "" || cfg.SecretAccessKey == "" || !isSafeHTTPURL(cfg.PublicBaseURL) {
			return errors.New("启用 Cloudflare R2 时，请完整填写 Account ID/Endpoint、Bucket、AccessKeyID、SecretAccessKey 与合法 PublicBaseURL")
		}
	}
	s.data.Settings.R2 = cfg
	if err := s.saveLocked(); err != nil {
		s.data.Settings.R2 = old
		return err
	}
	return nil
}

func (s *Store) UpdateSinglePages(cfg SinglePageConfig) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	if bt := strings.TrimSpace(cfg.BannerText); bt != "" {
		s.data.Settings.Pages.BannerText = bt
	}
	if rt := strings.TrimSpace(cfg.RulesTitle); rt != "" {
		s.data.Settings.Pages.RulesTitle = rt
	}
	s.data.Settings.Pages.AboutHTML = sanitizeRichHTML(cfg.AboutHTML)
	s.data.Settings.Pages.AdHTML = sanitizeRichHTML(cfg.AdHTML)
	s.data.Settings.Pages.SendIntroHTML = sanitizeRichHTML(cfg.SendIntroHTML)
	s.data.Settings.Pages.IdeaIntroHTML = sanitizeRichHTML(cfg.IdeaIntroHTML)
	s.data.Settings.Pages.RulesHTML = sanitizeRichHTML(cfg.RulesHTML)
	return s.saveLocked()
}

func isSafeAssetOrHTTPURL(raw string) bool {
	if raw == "" {
		return true
	}
	return strings.HasPrefix(raw, "/media/") ||
		strings.HasPrefix(raw, "/static/") ||
		isSafeHTTPURL(raw)
}

func (s *Store) UpdateHomePromo(label, actionText, actionURL string, spots []GoldSpotItem, banners []HomeBanner) error {
	label = strings.TrimSpace(label)
	if label == "" {
		label = "黄金推荐位"
	}
	actionText = strings.TrimSpace(actionText)
	if actionText == "" {
		actionText = "我也想出现在这里"
	}
	actionURL = strings.TrimSpace(actionURL)
	if actionURL == "" {
		actionURL = "/send.html"
	}
	if !strings.HasPrefix(actionURL, "/") && !isSafeHTTPURL(actionURL) {
		return errors.New("黄金推荐位按钮链接须以 / 开头或为合法 http/https")
	}

	var cleanSpots []GoldSpotItem
	for _, sp := range spots {
		name := strings.TrimSpace(sp.Name)
		u := strings.TrimSpace(sp.URL)
		if name == "" && u == "" {
			continue
		}
		if name == "" || (!strings.HasPrefix(u, "/") && !isSafeHTTPURL(u)) {
			return fmt.Errorf("黄金推荐位「%s」名称与跳转链接不能为空且须合法", name)
		}
		ico := strings.TrimSpace(sp.IconURL)
		if ico != "" && !isSafeHTTPURL(ico) {
			return fmt.Errorf("黄金推荐位「%s」图标地址不合法", name)
		}
		cleanSpots = append(cleanSpots, GoldSpotItem{
			Name:    name,
			Desc:    strings.TrimSpace(sp.Desc),
			URL:     u,
			IconURL: ico,
			SiteID:  sp.SiteID,
		})
	}

	var cleanBanners []HomeBanner
	for i, b := range banners {
		img := strings.TrimSpace(b.ImageURL)
		link := strings.TrimSpace(b.LinkURL)
		title := strings.TrimSpace(b.Title)
		if !isSafeAssetOrHTTPURL(img) {
			return fmt.Errorf("第 %d 个广告位图片地址不合法", i+1)
		}
		if link == "" {
			link = "/ad.html"
		}
		if !strings.HasPrefix(link, "/") && !isSafeHTTPURL(link) {
			return fmt.Errorf("第 %d 个广告位跳转链接不合法", i+1)
		}
		st := strings.TrimSpace(b.Style)
		if st != "blue" && st != "center" && st != "red" {
			st = []string{"blue", "center", "red"}[i%3]
		}
		cleanBanners = append(cleanBanners, HomeBanner{
			ImageURL: img,
			LinkURL:  link,
			Title:    title,
			SubTitle: strings.TrimSpace(b.SubTitle),
			Tag:      strings.TrimSpace(b.Tag),
			Style:    st,
			NewTab:   b.NewTab,
		})
	}

	s.mu.Lock()
	defer s.mu.Unlock()
	s.data.Settings.GoldSpotLabel = label
	s.data.Settings.GoldSpotActionText = actionText
	s.data.Settings.GoldSpotActionURL = actionURL
	s.data.Settings.GoldSpots = cleanSpots
	if len(cleanBanners) > 0 {
		s.data.Settings.HomeBanners = cleanBanners
	}
	return s.saveLocked()
}

func (s *Store) UpdateSitemapConfig(intervalMin int, baseURL string) error {
	if intervalMin < 5 {
		intervalMin = 5
	}
	if intervalMin > 10080 {
		intervalMin = 10080
	}
	baseURL = strings.TrimRight(strings.TrimSpace(baseURL), "/")
	if baseURL != "" && !isSafeHTTPURL(baseURL) {
		return errors.New("站点地图主域名须为合法 http/https 地址（例如 https://www.example.com）")
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	s.data.Settings.SitemapIntervalMin = intervalMin
	s.data.Settings.SitemapBaseURL = baseURL
	return s.saveLocked()
}

// saveLocked 将当前内存状态提交到当前存储后端，调用方须持有写锁。
func (s *Store) saveLocked() error {
	s.lookup = nil
	s.version++
	if s.backend != nil {
		return s.persistSQLite(false, false)
	}
	if s.filePath == "" {
		return nil
	}
	if err := os.MkdirAll(filepath.Dir(s.filePath), 0o755); err != nil {
		return err
	}
	raw, err := json.MarshalIndent(s.data, "", "  ")
	if err != nil {
		return err
	}
	tmp := s.filePath + ".tmp"
	if err := os.WriteFile(tmp, raw, 0o644); err != nil {
		return err
	}
	return os.Rename(tmp, s.filePath)
}

func (s *Store) DashboardStats() DashboardStats {
	heat := s.HeatStats()
	s.mu.RLock()
	defer s.mu.RUnlock()
	pending := 0
	for _, sub := range s.data.Submissions {
		if sub.Status == "待审核" {
			pending++
		}
	}
	activeCrawl, failedCrawl := 0, 0
	for _, src := range s.data.CrawlSources {
		if src.Enabled {
			activeCrawl++
		}
		if src.LastStatus == "异常" {
			failedCrawl++
		}
	}
	autoArticles := 0
	for _, art := range s.data.Articles {
		if art.AutoCrawled {
			autoArticles++
		}
	}
	deadSites, checkedSites, metaFetched, review := 0, 0, 0, 0
	for _, site := range s.data.Sites {
		if site.HealthClass() == "dead" {
			deadSites++
		} else if site.LinkStatus != "" && site.LinkStatus != "ok" {
			review++
		}
		if site.LinkStatus != "" {
			checkedSites++
		}
		if site.MetaFetched {
			metaFetched++
		}
	}
	return DashboardStats{
		ReviewCount:        review,
		VisitRejections:    s.visits.rejected,
		SiteCount:          len(s.data.Sites),
		CategoryCount:      len(s.data.Categories),
		ArticleCount:       len(s.data.Articles),
		SoftwareCount:      len(s.data.Softwares),
		ToolCount:          len(s.data.Tools),
		FriendLinkCount:    len(s.data.FriendLinks),
		PendingSubs:        pending,
		FeedbackCount:      len(s.data.Feedbacks),
		CrawlSourceCount:   len(s.data.CrawlSources),
		ActiveCrawlSources: activeCrawl,
		FailedCrawlSources: failedCrawl,
		AutoArticleCount:   autoArticles,
		DeadSiteCount:      deadSites,
		CheckedSiteCount:   checkedSites,
		MetaFetchedCount:   metaFetched,
		TodayClicks:        heat.TodayClicks,
		TotalClicks:        heat.TotalClicks,
	}
}

func (s *Store) Categories() []Category {
	s.mu.RLock()
	defer s.mu.RUnlock()
	out := make([]Category, len(s.data.Categories))
	copy(out, s.data.Categories)
	return out
}

func (s *Store) CategorySiteCounts() map[int]int {
	s.mu.RLock()
	defer s.mu.RUnlock()
	counts := make(map[int]int, len(s.data.Categories))
	for _, site := range s.data.Sites {
		counts[site.CategoryID]++
	}
	return counts
}

func (s *Store) CategoryByID(id int) (Category, bool) {
	s.mu.RLock()
	defer s.mu.RUnlock()
	for _, c := range s.data.Categories {
		if c.ID == id {
			return c, true
		}
	}
	return Category{}, false
}

func (s *Store) CreateCategory(name string) (Category, error) {
	name = strings.TrimSpace(name)
	if name == "" {
		return Category{}, errors.New("分类名称不能为空")
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	maxID := 0
	for _, c := range s.data.Categories {
		if c.ID > maxID {
			maxID = c.ID
		}
	}
	cat := Category{ID: maxID + 1, Name: name}
	s.data.Categories = append(s.data.Categories, cat)
	return cat, s.saveLocked()
}

func (s *Store) UpdateCategory(id int, name string) error {
	name = strings.TrimSpace(name)
	if name == "" {
		return errors.New("分类名称不能为空")
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	for i := range s.data.Categories {
		if s.data.Categories[i].ID == id {
			s.data.Categories[i].Name = name
			return s.saveLocked()
		}
	}
	return errors.New("分类不存在")
}

func (s *Store) DeleteCategory(id int) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	for _, c := range s.data.Categories {
		if c.ParentID == id {
			return errors.New("请先移走子分类")
		}
	}
	for _, t := range s.data.Trash {
		if t.CategoryID == id {
			return errors.New("该分类仍有回收站记录")
		}
	}
	for _, site := range s.data.Sites {
		if site.CategoryID == id {
			return errors.New("该分类下仍有收录站点，请先迁移或删除站点后再删分类")
		}
	}
	idx := -1
	for i, c := range s.data.Categories {
		if c.ID == id {
			idx = i
			break
		}
	}
	if idx == -1 {
		return errors.New("分类不存在")
	}
	s.data.Categories = append(s.data.Categories[:idx], s.data.Categories[idx+1:]...)
	return s.saveLocked()
}

func compareManualOrder(a, b Site) (decided bool, less bool) {
	if (a.SortOrder > 0) != (b.SortOrder > 0) {
		return true, a.SortOrder > 0
	}
	if a.SortOrder > 0 && b.SortOrder > 0 && a.SortOrder != b.SortOrder {
		return true, a.SortOrder < b.SortOrder
	}
	return false, false
}

func sortSitesByAuthority(list []Site) {
	sort.SliceStable(list, func(i, j int) bool {
		if ok, less := compareManualOrder(list[i], list[j]); ok {
			return less
		}
		si := siteAuthorityScore(list[i])
		sj := siteAuthorityScore(list[j])
		if si != sj {
			return si > sj
		}
		return list[i].TotalClicks > list[j].TotalClicks
	})
}

func sortSitesByRankAndClicks(list []Site) {
	sort.SliceStable(list, func(i, j int) bool { return rankBefore(list[i], list[j]) })
}
func rankBefore(a, b Site) bool {
	if ok, less := compareManualOrder(a, b); ok {
		return less
	}
	if a.TotalClicks != b.TotalClicks {
		return a.TotalClicks > b.TotalClicks
	}
	if a.MonthClicks != b.MonthClicks {
		return a.MonthClicks > b.MonthClicks
	}
	if a.TodayClicks != b.TodayClicks {
		return a.TodayClicks > b.TodayClicks
	}
	si := siteAuthorityScore(a)
	sj := siteAuthorityScore(b)
	if si != sj {
		return si > sj
	}
	return a.ID < b.ID
}

var homeSlotOrder = []string{"gold", "top", "featured", "quick"}

func isValidHomeSlot(slot string) bool {
	switch slot {
	case "gold", "top", "featured", "quick":
		return true
	}
	return false
}

func NormalizeHomeSlots(slots []string) []string {
	if len(slots) == 0 {
		return nil
	}
	set := make(map[string]bool, len(slots))
	for _, s := range slots {
		v := strings.TrimSpace(s)
		if isValidHomeSlot(v) {
			set[v] = true
		}
	}
	if len(set) == 0 {
		return nil
	}
	out := make([]string, 0, len(set))
	for _, slot := range homeSlotOrder {
		if set[slot] {
			out = append(out, slot)
		}
	}
	return out
}

func SiteHasSlot(site Site, slot string) bool {
	if until := site.Expires[slot]; until > 0 && until <= time.Now().Unix() {
		return false
	}
	if slot == "normal" {
		return len(site.HomeSlots) == 0
	}
	for _, s := range site.HomeSlots {
		if s == slot {
			return true
		}
	}
	return false
}

func syncLegacySection(site *Site) {
	site.HomeSlots = NormalizeHomeSlots(site.HomeSlots)
	for key := range site.Expires {
		if !SiteHasSlot(*site, key) {
			delete(site.Expires, key)
		}
	}
	for _, pref := range []string{"top", "featured", "quick"} {
		if SiteHasSlot(*site, pref) {
			site.Section = pref
			return
		}
	}
	if SiteHasSlot(*site, "gold") {
		site.Section = "gold"
		return
	}
	site.Section = "normal"
}

func siteSlotOrderValue(site Site, slot string) int {
	if site.SlotOrders != nil {
		if ord, ok := site.SlotOrders[slot]; ok && ord > 0 {
			return ord
		}
	}
	return 0
}

func sortSitesBySlot(list []Site, slot string) {
	sort.SliceStable(list, func(i, j int) bool {
		oi := siteSlotOrderValue(list[i], slot)
		oj := siteSlotOrderValue(list[j], slot)
		if (oi > 0) != (oj > 0) {
			return oi > 0
		}
		if oi > 0 && oj > 0 && oi != oj {
			return oi < oj
		}
		si := siteAuthorityScore(list[i])
		sj := siteAuthorityScore(list[j])
		if si != sj {
			return si > sj
		}
		if list[i].TotalClicks != list[j].TotalClicks {
			return list[i].TotalClicks > list[j].TotalClicks
		}
		return list[i].ID < list[j].ID
	})
}

// 站点列表会在解锁后渲染，排序映射和推荐位切片不能与写入方共享。
func siteSnapshot(item Site) Site {
	currentCounts(&item, time.Now().Format(time.DateOnly))
	item.Trend = append([]int(nil), item.Trend...)
	item.Expires = maps.Clone(item.Expires)
	item.SlotOrders = maps.Clone(item.SlotOrders)
	item.HomeSlots = append([]string(nil), item.HomeSlots...)
	return item
}

func (s *Store) SitesByHomeSlot(slot string) []Site {
	if !isValidHomeSlot(slot) {
		return nil
	}
	s.mu.RLock()
	defer s.mu.RUnlock()
	var out []Site
	for _, item := range s.data.Sites {
		if SiteHasSlot(item, slot) {
			out = append(out, siteSnapshot(item))
		}
	}
	sortSitesBySlot(out, slot)
	return out
}

func (s *Store) SitesBySection(section string) []Site {
	if isValidHomeSlot(section) {
		return s.SitesByHomeSlot(section)
	}
	s.mu.RLock()
	defer s.mu.RUnlock()
	var out []Site
	for _, item := range s.data.Sites {
		if section == "normal" {
			if SiteHasSlot(item, "normal") {
				out = append(out, siteSnapshot(item))
			}
		} else if item.Section == section {
			out = append(out, siteSnapshot(item))
		}
	}
	sortSitesByAuthority(out)
	return out
}

func (s *Store) SitesByCategory(catID int, q string) []Site {
	list, _ := s.sitePage(catID, q, "", 0, 0)
	return list
}
func (s *Store) CategoryPreviewSites(catID, limit int) []Site {
	list, _ := s.sitePage(catID, "", "", 0, limit)
	return list
}

func (s *Store) SiteByID(id int) (Site, bool) {
	s.mu.RLock()
	defer s.mu.RUnlock()
	for _, item := range s.data.Sites {
		if item.ID == id {
			return siteSnapshot(item), true
		}
	}
	return Site{}, false
}

const maxTrendDays = 15

func rollSiteTrend(site *Site, now time.Time) {
	todayStr := now.Format("2006-01-02")
	base := make([]int, len(site.Trend))
	copy(base, site.Trend)
	if len(base) == 0 {
		base = []int{maxInt(0, site.TodayClicks)}
	}
	if site.TrendDate != "" && site.TrendDate != todayStr {
		if prevT, err := time.ParseInLocation("2006-01-02", site.TrendDate, time.Local); err == nil {
			todayMidnight, _ := time.ParseInLocation("2006-01-02", todayStr, time.Local)
			days := int(todayMidnight.Sub(prevT).Hours() / 24)
			if days > 0 {
				if days >= maxTrendDays {
					base = make([]int, maxTrendDays)
				} else {
					for d := 0; d < days; d++ {
						base = append(base, 0)
					}
				}
			}
		}
	}
	if len(base) > maxTrendDays {
		base = base[len(base)-maxTrendDays:]
	}
	if len(base) > 0 {
		base[len(base)-1] = maxInt(0, site.TodayClicks)
	}
	site.Trend = base
	site.TrendDate = todayStr
}

func (s *Store) SaveSite(site Site, applyClicks ...bool) (Site, error) {
	site.DetailImage = strings.TrimSpace(site.DetailImage)
	if site.DetailImage != "" && !isSafeAssetOrHTTPURL(site.DetailImage) {
		return Site{}, errors.New("详情图片地址无效")
	}
	site.Name = strings.TrimSpace(site.Name)
	site.URL = strings.TrimSpace(site.URL)
	site.Desc = strings.TrimSpace(site.Desc)
	if site.Name == "" || !isSafeHTTPURL(site.URL) {
		return Site{}, errors.New("站点名称不能为空，且网址必须为合法 http/https 地址")
	}
	if len(site.HomeSlots) > 0 {
		syncLegacySection(&site)
	} else if isValidHomeSlot(site.Section) {
		site.HomeSlots = []string{site.Section}
	} else {
		site.Section = "normal"
		site.HomeSlots = nil
	}
	if site.Highlight != "red" && site.Highlight != "pink" {
		site.Highlight = ""
	}
	if site.IconText == "" {
		runes := []rune(site.Name)
		site.IconText = string(runes[:1])
	}
	if !isSafeHexColor(site.IconBg) {
		site.IconBg = "#20c4ab"
	}
	site.IconURL = strings.TrimSpace(site.IconURL)
	if site.IconURL != "" && !isSafeHTTPURL(site.IconURL) {
		site.IconURL = ""
	}
	if site.Rating < 1 || site.Rating > 5 {
		site.Rating = 5
	}
	if site.Language == "" {
		site.Language = "简体中文"
	}
	if site.SubTitle == "" {
		site.SubTitle = site.Name + " - 精选优质站点与实用技术资源入口"
	}
	if site.SortOrder < 0 {
		site.SortOrder = 0
	}

	overrideClicks := len(applyClicks) > 0 && applyClicks[0]
	now := time.Now()

	s.mu.Lock()
	defer s.mu.Unlock()
	if site.ID > 0 {
		for i := range s.data.Sites {
			if s.data.Sites[i].ID == site.ID {
				old := s.data.Sites[i]
				if site.URL != old.URL && site.IconURL == old.IconURL {
					site.IconURL = ""
				}
				site.Expires = maps.Clone(old.Expires)
				for k := range site.Expires {
					if !SiteHasSlot(site, k) {
						delete(site.Expires, k)
					}
				}
				site.AddedAt = old.AddedAt
				site.Visits = old.Visits
				if overrideClicks {
					if site.TodayClicks < 0 {
						site.TodayClicks = 0
					}
					if site.MonthClicks < site.TodayClicks {
						site.MonthClicks = site.TodayClicks
					}
					if site.TotalClicks < site.MonthClicks {
						site.TotalClicks = site.MonthClicks
					}
					site.Trend = old.Trend
					site.TrendDate = old.TrendDate
					rollSiteTrend(&site, now)
				} else {
					site.TodayClicks = old.TodayClicks
					site.MonthClicks = old.MonthClicks
					site.TotalClicks = old.TotalClicks
					site.Trend = old.Trend
					site.TrendDate = old.TrendDate
				}
				if site.QQ == "" {
					site.QQ = old.QQ
				}
				if len(old.SlotOrders) > 0 {
					keptOrders := make(map[string]int, len(old.SlotOrders))
					for k, v := range old.SlotOrders {
						if SiteHasSlot(site, k) && v > 0 {
							keptOrders[k] = v
						}
					}
					if len(keptOrders) > 0 {
						site.SlotOrders = keptOrders
					}
				}
				if strings.TrimSpace(site.URL) == strings.TrimSpace(old.URL) {
					site.LineResults = old.LineResults
					site.DurationMS, site.RedirectHost, site.CheckFailures = old.DurationMS, old.RedirectHost, old.CheckFailures
					site.LinkStatus = old.LinkStatus
					site.HTTPStatus = old.HTTPStatus
					site.LastCheckedAt = old.LastCheckedAt
					site.LinkError = old.LinkError
					site.MetaFetched = old.MetaFetched
					if site.SubTitle != old.SubTitle || site.Desc != old.Desc {
						site.MetaFetched = true
					}
				}
				s.data.Sites[i] = site
				return site, s.saveLocked()
			}
		}
		return Site{}, errors.New("要更新的站点不存在")
	}

	maxID := 0
	for _, item := range s.data.Sites {
		if item.ID > maxID {
			maxID = item.ID
		}
	}
	for _, t := range s.data.Trash {
		maxID = max(maxID, t.ID)
	}
	site.ID = maxID + 1
	site.AddedAt = now.Format("2006年01月02日")
	if site.QQ == "" {
		site.QQ = s.data.Settings.ContactQQ
	}
	if site.TodayClicks < 0 {
		site.TodayClicks = 0
	}
	if site.MonthClicks < site.TodayClicks {
		site.MonthClicks = site.TodayClicks
	}
	if site.TotalClicks < site.MonthClicks {
		site.TotalClicks = site.MonthClicks
	}
	site.Trend = []int{0, 0, 0, 0, 0, 0, site.TodayClicks}
	site.TrendDate = now.Format("2006-01-02")
	s.data.Sites = append([]Site{site}, s.data.Sites...)
	return site, s.saveLocked()
}

func (s *Store) DeleteSite(id int) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	for i, item := range s.data.Sites {
		if item.ID == id {
			s.data.Trash = append(s.data.Trash, item)
			s.data.Sites = append(s.data.Sites[:i], s.data.Sites[i+1:]...)
			return s.saveLocked()
		}
	}
	return errors.New("站点不存在")
}

func (s *Store) DeleteSitesBatch(ids []int) (int, error) {
	if len(ids) == 0 {
		return 0, errors.New("请先勾选要删除的站点")
	}
	delSet := make(map[int]bool, len(ids))
	for _, id := range ids {
		if id > 0 {
			delSet[id] = true
		}
	}
	if len(delSet) == 0 {
		return 0, errors.New("未选中有效站点")
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	kept := make([]Site, 0, len(s.data.Sites))
	deleted := 0
	for _, item := range s.data.Sites {
		if delSet[item.ID] {
			s.data.Trash = append(s.data.Trash, item)
			deleted++
			continue
		}
		kept = append(kept, item)
	}
	if deleted == 0 {
		return 0, errors.New("选中的站点不存在")
	}
	s.data.Sites = kept
	return deleted, s.saveLocked()
}

func (s *Store) MoveSitesCategoryBatch(ids []int, targetCatID int) (int, error) {
	if len(ids) == 0 {
		return 0, errors.New("请先勾选要移动的站点")
	}
	if targetCatID <= 0 {
		return 0, errors.New("请选择有效的目标分类")
	}
	idSet := make(map[int]bool, len(ids))
	for _, id := range ids {
		if id > 0 {
			idSet[id] = true
		}
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	catOK := false
	for _, c := range s.data.Categories {
		if c.ID == targetCatID {
			catOK = true
			break
		}
	}
	if !catOK {
		return 0, errors.New("目标分类不存在")
	}
	moved := 0
	for i := range s.data.Sites {
		if idSet[s.data.Sites[i].ID] {
			s.data.Sites[i].CategoryID = targetCatID
			moved++
		}
	}
	if moved == 0 {
		return 0, errors.New("未匹配到任何有效站点")
	}
	return moved, s.saveLocked()
}

func (s *Store) UpdateSitesBatch(ids []int, section, highlight, showIconMode string, resetSort bool) (int, error) {
	if len(ids) == 0 {
		return 0, errors.New("请先勾选要修改的站点")
	}
	idSet := make(map[int]bool, len(ids))
	for _, id := range ids {
		if id > 0 {
			idSet[id] = true
		}
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	updated := 0
	for i := range s.data.Sites {
		if !idSet[s.data.Sites[i].ID] {
			continue
		}
		if section == "normal" {
			s.data.Sites[i].HomeSlots = nil
			s.data.Sites[i].Expires = nil
			s.data.Sites[i].SlotOrders = nil
			s.data.Sites[i].Section = "normal"
		} else if isValidHomeSlot(section) {
			if !SiteHasSlot(s.data.Sites[i], section) {
				s.data.Sites[i].HomeSlots = append(s.data.Sites[i].HomeSlots, section)
			}
			syncLegacySection(&s.data.Sites[i])
		}
		switch highlight {
		case "none":
			s.data.Sites[i].Highlight = ""
		case "red", "pink":
			s.data.Sites[i].Highlight = highlight
		}
		switch showIconMode {
		case "1":
			s.data.Sites[i].ShowIconInCat = true
		case "0":
			s.data.Sites[i].ShowIconInCat = false
		}
		if resetSort {
			s.data.Sites[i].SortOrder = 0
		}
		updated++
	}
	if updated == 0 {
		return 0, errors.New("未匹配到任何有效站点")
	}
	return updated, s.saveLocked()
}

func (s *Store) UpdateSitesHomeSlotBatch(ids []int, slot string, add bool) (int, error) {
	if len(ids) == 0 {
		return 0, errors.New("请先勾选要操作的站点")
	}
	if slot != "all" && !isValidHomeSlot(slot) {
		return 0, errors.New("无效的首页推荐位")
	}
	if add && slot == "all" {
		return 0, errors.New("请选择具体的推荐位")
	}
	idSet := make(map[int]bool, len(ids))
	for _, id := range ids {
		if id > 0 {
			idSet[id] = true
		}
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	updated := 0
	for i := range s.data.Sites {
		if !idSet[s.data.Sites[i].ID] {
			continue
		}
		if add {
			if !SiteHasSlot(s.data.Sites[i], slot) {
				s.data.Sites[i].HomeSlots = append(s.data.Sites[i].HomeSlots, slot)
			}
		} else if slot == "all" {
			s.data.Sites[i].HomeSlots = nil
			s.data.Sites[i].SlotOrders = nil
		} else {
			var next []string
			for _, sl := range s.data.Sites[i].HomeSlots {
				if sl != slot {
					next = append(next, sl)
				}
			}
			s.data.Sites[i].HomeSlots = next
			if s.data.Sites[i].SlotOrders != nil {
				delete(s.data.Sites[i].SlotOrders, slot)
			}
		}
		syncLegacySection(&s.data.Sites[i])
		updated++
	}
	if updated == 0 {
		return 0, errors.New("未匹配到任何有效站点")
	}
	return updated, s.saveLocked()
}

func (s *Store) AddSiteToHomeSlot(siteID int, slot string) error {
	if !isValidHomeSlot(slot) {
		return errors.New("无效的首页推荐位")
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	maxOrd := 0
	targetIdx := -1
	for i := range s.data.Sites {
		if s.data.Sites[i].ID == siteID {
			targetIdx = i
		}
		if SiteHasSlot(s.data.Sites[i], slot) {
			if ord := siteSlotOrderValue(s.data.Sites[i], slot); ord > maxOrd {
				maxOrd = ord
			}
		}
	}
	if targetIdx < 0 {
		return errors.New("站点不存在")
	}
	if !SiteHasSlot(s.data.Sites[targetIdx], slot) {
		s.data.Sites[targetIdx].HomeSlots = append(s.data.Sites[targetIdx].HomeSlots, slot)
	}
	if maxOrd > 0 && siteSlotOrderValue(s.data.Sites[targetIdx], slot) == 0 {
		if s.data.Sites[targetIdx].SlotOrders == nil {
			s.data.Sites[targetIdx].SlotOrders = make(map[string]int)
		}
		s.data.Sites[targetIdx].SlotOrders[slot] = maxOrd + 1
	}
	syncLegacySection(&s.data.Sites[targetIdx])
	return s.saveLocked()
}

func (s *Store) RemoveSiteFromHomeSlot(siteID int, slot string) error {
	if !isValidHomeSlot(slot) {
		return errors.New("无效的首页推荐位")
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	for i := range s.data.Sites {
		if s.data.Sites[i].ID == siteID {
			var next []string
			for _, sl := range s.data.Sites[i].HomeSlots {
				if sl != slot {
					next = append(next, sl)
				}
			}
			s.data.Sites[i].HomeSlots = next
			if s.data.Sites[i].SlotOrders != nil {
				delete(s.data.Sites[i].SlotOrders, slot)
			}
			syncLegacySection(&s.data.Sites[i])
			return s.saveLocked()
		}
	}
	return errors.New("站点不存在")
}

func (s *Store) SetSiteHomeSlotOrder(siteID int, slot string, order int) error {
	if !isValidHomeSlot(slot) {
		return errors.New("无效的首页推荐位")
	}
	if order < 0 {
		order = 0
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	for i := range s.data.Sites {
		if s.data.Sites[i].ID == siteID {
			if !SiteHasSlot(s.data.Sites[i], slot) {
				return errors.New("该站点未挂载到此推荐位")
			}
			if s.data.Sites[i].SlotOrders == nil {
				s.data.Sites[i].SlotOrders = make(map[string]int)
			}
			if order == 0 {
				delete(s.data.Sites[i].SlotOrders, slot)
			} else {
				s.data.Sites[i].SlotOrders[slot] = order
			}
			return s.saveLocked()
		}
	}
	return errors.New("站点不存在")
}

func (s *Store) ReorderHomeSlotSites(slot string, ids []int, offset int) error {
	if !isValidHomeSlot(slot) {
		return errors.New("无效的首页推荐位")
	}
	if offset < 0 {
		offset = 0
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	idxByID := make(map[int]int, len(s.data.Sites))
	for i, item := range s.data.Sites {
		idxByID[item.ID] = i
	}
	seen := make(map[int]bool, len(ids))
	for _, id := range ids {
		i, ok := idxByID[id]
		if !ok || seen[id] || !SiteHasSlot(s.data.Sites[i], slot) {
			return errors.New("推荐位已变化，请刷新后重新排序")
		}
		seen[id] = true
	}
	for n, id := range ids {
		st := &s.data.Sites[idxByID[id]]
		if st.SlotOrders == nil {
			st.SlotOrders = make(map[string]int)
		}
		st.SlotOrders[slot] = offset + n + 1
	}
	return s.saveLocked()
}

func (s *Store) MoveSiteInHomeSlot(siteID int, slot, dir string) error {
	if !isValidHomeSlot(slot) {
		return errors.New("无效的首页推荐位")
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	targetIdx := -1
	for i := range s.data.Sites {
		if s.data.Sites[i].ID == siteID {
			targetIdx = i
			break
		}
	}
	if targetIdx < 0 {
		return errors.New("站点不存在")
	}
	if !SiteHasSlot(s.data.Sites[targetIdx], slot) {
		return errors.New("该站点未挂载到此推荐位")
	}
	if dir == "reset" {
		if s.data.Sites[targetIdx].SlotOrders != nil {
			delete(s.data.Sites[targetIdx].SlotOrders, slot)
		}
		return s.saveLocked()
	}
	if dir == "pin" {
		hasOrderOne := false
		for i := range s.data.Sites {
			if SiteHasSlot(s.data.Sites[i], slot) && s.data.Sites[i].ID != siteID && siteSlotOrderValue(s.data.Sites[i], slot) == 1 {
				hasOrderOne = true
				break
			}
		}
		if hasOrderOne {
			for i := range s.data.Sites {
				if SiteHasSlot(s.data.Sites[i], slot) && s.data.Sites[i].ID != siteID && siteSlotOrderValue(s.data.Sites[i], slot) > 0 {
					s.data.Sites[i].SlotOrders[slot]++
				}
			}
		}
		if s.data.Sites[targetIdx].SlotOrders == nil {
			s.data.Sites[targetIdx].SlotOrders = make(map[string]int)
		}
		s.data.Sites[targetIdx].SlotOrders[slot] = 1
		return s.saveLocked()
	}
	if dir != "up" && dir != "down" {
		return errors.New("不支持的移动方向")
	}
	var view []Site
	for _, item := range s.data.Sites {
		if SiteHasSlot(item, slot) {
			view = append(view, item)
		}
	}
	sortSitesBySlot(view, slot)
	pos := -1
	for i := range view {
		if view[i].ID == siteID {
			pos = i
			break
		}
	}
	if pos < 0 {
		return errors.New("当前推荐位中未找到该站点")
	}
	swapPos := pos - 1
	if dir == "down" {
		swapPos = pos + 1
	}
	if swapPos < 0 || swapPos >= len(view) {
		return nil
	}
	view[pos], view[swapPos] = view[swapPos], view[pos]
	limit := pos
	if swapPos > limit {
		limit = swapPos
	}
	idxByID := make(map[int]int, len(s.data.Sites))
	for i, item := range s.data.Sites {
		idxByID[item.ID] = i
	}
	for k := 0; k <= limit; k++ {
		if si, ok := idxByID[view[k].ID]; ok {
			if s.data.Sites[si].SlotOrders == nil {
				s.data.Sites[si].SlotOrders = make(map[string]int)
			}
			s.data.Sites[si].SlotOrders[slot] = k + 1
		}
	}
	return s.saveLocked()
}

func (s *Store) ResetHomeSlotSort(slot string) (int, error) {
	if !isValidHomeSlot(slot) {
		return 0, errors.New("无效的首页推荐位")
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	count := 0
	for i := range s.data.Sites {
		if s.data.Sites[i].SlotOrders != nil && s.data.Sites[i].SlotOrders[slot] > 0 {
			delete(s.data.Sites[i].SlotOrders, slot)
			count++
		}
	}
	if count == 0 {
		return 0, nil
	}
	return count, s.saveLocked()
}

func (s *Store) UpdateMonitorSettings(enabled bool, intervalMin int, autoMeta bool) error {
	if intervalMin < 15 {
		intervalMin = 15
	}
	if intervalMin > 10080 {
		intervalMin = 10080
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	s.data.Settings.MonitorEnabled = enabled
	s.data.Settings.MonitorIntervalMin = intervalMin
	s.data.Settings.MonitorAutoMeta = autoMeta
	return s.saveLocked()
}

func (s *Store) ApplySiteMonitorResults(updates []SiteMonitorUpdate) (int, error) {
	if len(updates) == 0 {
		return 0, nil
	}
	byID := make(map[int]SiteMonitorUpdate, len(updates))
	for _, u := range updates {
		byID[u.SiteID] = u
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	metaChanged := 0
	for i := range s.data.Sites {
		u, ok := byID[s.data.Sites[i].ID]
		if !ok || u.CheckedURL != "" && u.CheckedURL != s.data.Sites[i].URL {
			continue
		}
		if u.LinkStatus != "" {
			st := &s.data.Sites[i]
			st.DurationMS, st.RedirectHost = u.DurationMS, u.RedirectHost
			if u.LinkStatus == "ok" {
				st.CheckFailures = 0
			} else {
				st.CheckFailures++
			}
			s.data.Sites[i].LineResults = u.LineResults
			s.data.Sites[i].LinkStatus = u.LinkStatus
			s.data.Sites[i].HTTPStatus = u.HTTPStatus
			s.data.Sites[i].LastCheckedAt = u.LastCheckedAt
			s.data.Sites[i].LinkError = u.LinkError
		}
		if u.MarkMetaFetched {
			s.data.Sites[i].MetaFetched = true
		}
		if u.UpdateMeta {
			if t := strings.TrimSpace(u.SubTitle); t != "" {
				s.data.Sites[i].SubTitle = t
				metaChanged++
			}
			if d := strings.TrimSpace(u.Desc); d != "" {
				s.data.Sites[i].Desc = d
			}
		}
	}
	return metaChanged, s.saveLocked()
}

func (s *Store) SetSiteSortOrder(id int, order int) error {
	if order < 0 {
		order = 0
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	for i := range s.data.Sites {
		if s.data.Sites[i].ID == id {
			s.data.Sites[i].SortOrder = order
			return s.saveLocked()
		}
	}
	return errors.New("站点不存在")
}

func (s *Store) MoveSiteInCategory(id int, dir string, catID int, section string, query string) error {
	s.mu.Lock()
	defer s.mu.Unlock()

	targetIdx := -1
	for i := range s.data.Sites {
		if s.data.Sites[i].ID == id {
			targetIdx = i
			break
		}
	}
	if targetIdx < 0 {
		return errors.New("站点不存在")
	}

	if dir == "reset" {
		s.data.Sites[targetIdx].SortOrder = 0
		return s.saveLocked()
	}

	effectiveCatID := catID
	if effectiveCatID <= 0 && section == "" && strings.TrimSpace(query) == "" {
		effectiveCatID = s.data.Sites[targetIdx].CategoryID
	}

	if dir == "pin" {
		hasOrderOne := false
		for i := range s.data.Sites {
			if effectiveCatID > 0 && s.data.Sites[i].CategoryID != effectiveCatID {
				continue
			}
			if s.data.Sites[i].ID != id && s.data.Sites[i].SortOrder == 1 {
				hasOrderOne = true
				break
			}
		}
		if hasOrderOne {
			for i := range s.data.Sites {
				if effectiveCatID > 0 && s.data.Sites[i].CategoryID != effectiveCatID {
					continue
				}
				if s.data.Sites[i].ID != id && s.data.Sites[i].SortOrder > 0 {
					s.data.Sites[i].SortOrder++
				}
			}
		}
		s.data.Sites[targetIdx].SortOrder = 1
		return s.saveLocked()
	}

	if dir != "up" && dir != "down" {
		return errors.New("不支持的移动方向")
	}

	q := strings.ToLower(strings.TrimSpace(query))
	sec := strings.TrimSpace(section)
	var view []Site
	for _, item := range s.data.Sites {
		if effectiveCatID > 0 && item.CategoryID != effectiveCatID {
			continue
		}
		if sec != "" && !SiteHasSlot(item, sec) {
			continue
		}
		if q != "" {
			haystack := strings.ToLower(item.Name + " " + item.SubTitle + " " + item.Desc + " " + item.URL)
			if !strings.Contains(haystack, q) {
				continue
			}
		}
		view = append(view, item)
	}
	sortSitesByRankAndClicks(view)

	pos := -1
	for i := range view {
		if view[i].ID == id {
			pos = i
			break
		}
	}
	if pos < 0 {
		return errors.New("当前列表中未找到该站点")
	}
	swapPos := pos - 1
	if dir == "down" {
		swapPos = pos + 1
	}
	if swapPos < 0 || swapPos >= len(view) {
		return nil
	}
	view[pos], view[swapPos] = view[swapPos], view[pos]
	limit := pos
	if swapPos > limit {
		limit = swapPos
	}
	idxByID := make(map[int]int, len(s.data.Sites))
	for i, item := range s.data.Sites {
		idxByID[item.ID] = i
	}
	for k := 0; k <= limit; k++ {
		if si, ok := idxByID[view[k].ID]; ok {
			s.data.Sites[si].SortOrder = k + 1
		}
	}
	return s.saveLocked()
}

func (s *Store) ReorderSites(ids []int, offset int) error {
	if offset < 0 {
		offset = 0
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	idxByID := make(map[int]int, len(s.data.Sites))
	for i, item := range s.data.Sites {
		idxByID[item.ID] = i
	}
	rank := 1
	seen := make(map[int]bool, len(ids))
	for _, id := range ids {
		if id <= 0 || seen[id] {
			continue
		}
		seen[id] = true
		if si, ok := idxByID[id]; ok {
			s.data.Sites[si].SortOrder = offset + rank
			rank++
		}
	}
	return s.saveLocked()
}

func (s *Store) ResetCategorySiteSort(catID int) (int, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	count := 0
	for i := range s.data.Sites {
		if catID > 0 && s.data.Sites[i].CategoryID != catID {
			continue
		}
		if s.data.Sites[i].SortOrder > 0 {
			s.data.Sites[i].SortOrder = 0
			count++
		}
	}
	if count == 0 {
		return 0, nil
	}
	return count, s.saveLocked()
}

func (s *Store) MoveCategory(id int, dir string) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	idx := -1
	for i, c := range s.data.Categories {
		if c.ID == id {
			idx = i
			break
		}
	}
	if idx < 0 {
		return errors.New("分类不存在")
	}
	switch dir {
	case "top":
		if idx == 0 {
			return nil
		}
		cat := s.data.Categories[idx]
		copy(s.data.Categories[1:idx+1], s.data.Categories[0:idx])
		s.data.Categories[0] = cat
	case "up":
		if idx == 0 {
			return nil
		}
		s.data.Categories[idx], s.data.Categories[idx-1] = s.data.Categories[idx-1], s.data.Categories[idx]
	case "down":
		if idx >= len(s.data.Categories)-1 {
			return nil
		}
		s.data.Categories[idx], s.data.Categories[idx+1] = s.data.Categories[idx+1], s.data.Categories[idx]
	default:
		return errors.New("不支持的移动方向")
	}
	return s.saveLocked()
}

func (s *Store) ReorderCategories(ids []int) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	byID := make(map[int]Category, len(s.data.Categories))
	for _, c := range s.data.Categories {
		byID[c.ID] = c
	}
	out := make([]Category, 0, len(s.data.Categories))
	seen := make(map[int]bool, len(s.data.Categories))
	for _, id := range ids {
		if seen[id] {
			continue
		}
		if c, ok := byID[id]; ok {
			out = append(out, c)
			seen[id] = true
		}
	}
	for _, c := range s.data.Categories {
		if !seen[c.ID] {
			out = append(out, c)
		}
	}
	s.data.Categories = out
	return s.saveLocked()
}

func (s *Store) UpdateSiteIconURL(id int, iconURL string) error {
	iconURL = strings.TrimSpace(iconURL)
	if iconURL != "" && !isSafeHTTPURL(iconURL) {
		iconURL = ""
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	for i := range s.data.Sites {
		if s.data.Sites[i].ID == id {
			s.data.Sites[i].IconURL = iconURL
			return s.saveLocked()
		}
	}
	return errors.New("站点不存在")
}

func (s *Store) UpdateSiteIconURLsBatch(updates map[int]string) error {
	if len(updates) == 0 {
		return nil
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	changed := false
	for i := range s.data.Sites {
		if u, ok := updates[s.data.Sites[i].ID]; ok {
			u = strings.TrimSpace(u)
			if isSafeHTTPURL(u) && s.data.Sites[i].IconURL != u {
				s.data.Sites[i].IconURL = u
				changed = true
			}
		}
	}
	if !changed {
		return nil
	}
	return s.saveLocked()
}

func (s *Store) RecordSiteClick(id int) (Site, bool, error) { return s.recordSiteVisit(id, "") }
func (s *Store) recordSiteVisit(id int, ip string) (Site, bool, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	now := time.Now()
	for i := range s.data.Sites {
		if s.data.Sites[i].ID == id {
			if ip != "" && !s.visits.allow(ip, now) {
				return Site{}, false, nil
			}
			currentCounts(&s.data.Sites[i], now.Format(time.DateOnly))
			s.rankVersion++
			s.data.Sites[i].TodayClicks++
			s.data.Sites[i].MonthClicks++
			s.data.Sites[i].TotalClicks++
			s.data.Sites[i].Visits = s.data.Sites[i].Visits.add(calendarDay(now))
			rollSiteTrend(&s.data.Sites[i], now)
			s.markSite(id)
			s.moveVisited(i)
			return siteSnapshot(s.data.Sites[i]), true, nil
		}
	}
	return Site{}, false, nil
}

func (s *Store) HeatStats() HeatStats {
	s.mu.RLock()
	defer s.mu.RUnlock()
	day := time.Now().Format(time.DateOnly)
	var todayClicks, monthClicks, totalClicks, todaySites, monthSites, totalSites int
	var popular Site
	for _, item := range s.data.Sites {
		currentCounts(&item, day)
		if item.MonthClicks > 0 {
			monthSites++
		}
		if item.TotalClicks > 0 {
			totalSites++
		}
		if item.TodayClicks > 0 {
			todaySites++
		}
		todayClicks += item.TodayClicks
		monthClicks += item.MonthClicks
		totalClicks += item.TotalClicks
		if item.TodayClicks > popular.TodayClicks || item.TodayClicks > 0 && (item.TodayClicks == popular.TodayClicks && item.TotalClicks > popular.TotalClicks) {
			popular = item
		}
	}
	totalStr := fmt.Sprintf("%d", totalClicks)

	return HeatStats{
		TodaySites:    todaySites,
		TodayClicks:   todayClicks,
		MonthSites:    monthSites,
		MonthClicks:   monthClicks,
		TotalSites:    totalSites,
		TotalClicks:   totalStr,
		PopularSiteID: popular.ID,
		PopularCatID:  popular.CategoryID,
		PopularName:   popular.Name,
	}
}

func (s *Store) Softwares() []SoftwareItem {
	s.mu.RLock()
	defer s.mu.RUnlock()
	out := make([]SoftwareItem, len(s.data.Softwares))
	copy(out, s.data.Softwares)
	return out
}

func (s *Store) SoftwareByID(id int) (SoftwareItem, bool) {
	s.mu.RLock()
	defer s.mu.RUnlock()
	for _, item := range s.data.Softwares {
		if item.ID == id {
			return item, true
		}
	}
	return SoftwareItem{}, false
}

func (s *Store) AddSoftware(name, version, size, downloadURL, desc, iconBg string, extra ...string) (SoftwareItem, error) {
	name = strings.TrimSpace(name)
	if name == "" || !isSafeHTTPURL(downloadURL) {
		return SoftwareItem{}, errors.New("软件名不能为空，下载地址必须为合法 http/https")
	}
	if !isSafeHexColor(iconBg) {
		iconBg = "#20c4ab"
	}
	var channel, sourceName, externalURL string
	var isThird bool
	views := 1
	if len(extra) > 0 {
		channel = strings.TrimSpace(extra[0])
	}
	if len(extra) > 1 {
		isThird = extra[1] == "1" || extra[1] == "third_party" || extra[1] == "true"
	}
	if len(extra) > 2 {
		sourceName = strings.TrimSpace(extra[2])
	}
	if len(extra) > 3 && isSafeHTTPURL(extra[3]) {
		externalURL = strings.TrimSpace(extra[3])
	}
	if len(extra) > 4 {
		var parsed int
		if _, err := fmt.Sscanf(strings.TrimSpace(extra[4]), "%d", &parsed); err == nil && parsed > 0 {
			views = parsed
		}
	}

	s.mu.Lock()
	defer s.mu.Unlock()
	maxID := 323
	for _, item := range s.data.Softwares {
		if item.ID > maxID {
			maxID = item.ID
		}
	}
	now := time.Now()
	sw := SoftwareItem{
		ID:           maxID + 1,
		Name:         name,
		Date:         now.Format("01-02"),
		FullTime:     now.Format("2006-01-02 15:04:05"),
		IconBg:       iconBg,
		IconType:     "mail",
		Version:      strings.TrimSpace(version),
		Size:         strings.TrimSpace(size),
		Desc:         strings.TrimSpace(desc),
		DownloadURL:  strings.TrimSpace(downloadURL),
		Views:        views,
		Channel:      channel,
		IsThirdParty: isThird,
		SourceName:   sourceName,
		ExternalURL:  externalURL,
	}
	s.data.Softwares = append([]SoftwareItem{sw}, s.data.Softwares...)
	return sw, s.saveLocked()
}

func (s *Store) UpdateSoftwareViews(id, views int) error {
	if views < 0 {
		views = 0
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	for i := range s.data.Softwares {
		if s.data.Softwares[i].ID == id {
			s.data.Softwares[i].Views = views
			return s.saveLocked()
		}
	}
	return errors.New("软件不存在")
}

func (s *Store) DeleteSoftware(id int) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	for i, item := range s.data.Softwares {
		if item.ID == id {
			s.data.Softwares = append(s.data.Softwares[:i], s.data.Softwares[i+1:]...)
			return s.saveLocked()
		}
	}
	return errors.New("软件不存在")
}

func parseArticleSortTime(raw string) time.Time {
	raw = strings.TrimSpace(raw)
	for _, layout := range []string{"2006-01-02 15:04:05", "2006-01-02T15:04:05", "2006-01-02"} {
		if t, err := time.ParseInLocation(layout, raw, time.Local); err == nil {
			return t
		}
	}
	return time.Time{}
}

func sortArticlesByNewest(list []Article) {
	sort.SliceStable(list, func(i, j int) bool {
		if list[i].Pinned != list[j].Pinned {
			return list[i].Pinned
		}
		if list[i].Recommended != list[j].Recommended {
			return list[i].Recommended
		}
		ti := parseArticleSortTime(list[i].FullTime)
		tj := parseArticleSortTime(list[j].FullTime)
		if !ti.Equal(tj) {
			return ti.After(tj)
		}
		return list[i].ID > list[j].ID
	})
}

func (s *Store) Articles(kind int) []Article {
	s.mu.RLock()
	defer s.mu.RUnlock()
	var out []Article
	for _, item := range s.data.Articles {
		if item.Pending || kind > 0 && item.Kind != kind {
			continue
		}
		out = append(out, item)
	}
	sortArticlesByNewest(out)
	return out
}

// LocalArticles 仅返回后台手动发布至「技术导航」或站内目录的文章（直接站内看内容，不混入第三方文章）。
func (s *Store) LocalArticles() []Article {
	s.mu.RLock()
	defer s.mu.RUnlock()
	localCh := map[string]bool{
		"技术导航": true,
	}
	for _, ch := range s.data.ResourceChannels {
		if ch.Scope == "article" && ch.Mode == "local" && ch.Name != "" {
			localCh[ch.Name] = true
		}
	}
	var out []Article
	for _, item := range s.data.Articles {
		if item.Pending || item.AutoCrawled || item.ExternalURL != "" {
			continue
		}
		if localCh[item.SourceName] || localCh[item.Badge] {
			out = append(out, item)
		}
	}
	sortArticlesByNewest(out)
	return out
}

func (s *Store) SaveArticleSnapshot(id int, summary, contentHTML string) (Article, bool, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	for i := range s.data.Articles {
		if s.data.Articles[i].ID == id {
			if strings.TrimSpace(summary) != "" {
				s.data.Articles[i].Summary = strings.TrimSpace(summary)
			}
			s.data.Articles[i].ContentHTML = contentHTML
			err := s.saveLocked()
			return s.data.Articles[i], true, err
		}
	}
	return Article{}, false, nil
}

func isValidManagedIconURL(raw string) bool {
	if raw == "" {
		return true
	}
	return isSafeHTTPURL(raw)
}

func (s *Store) ResourceChannels() []ResourceChannel {
	s.mu.RLock()
	defer s.mu.RUnlock()
	out := make([]ResourceChannel, len(s.data.ResourceChannels))
	copy(out, s.data.ResourceChannels)
	return out
}

func (s *Store) ResourceChannelByID(id int) (ResourceChannel, bool) {
	s.mu.RLock()
	defer s.mu.RUnlock()
	for _, ch := range s.data.ResourceChannels {
		if ch.ID == id {
			return ch, true
		}
	}
	return ResourceChannel{}, false
}

func (s *Store) SaveResourceChannel(ch ResourceChannel) (ResourceChannel, error) {
	ch.Name = strings.TrimSpace(ch.Name)
	ch.Badge = strings.TrimSpace(ch.Badge)
	ch.SourceURL = strings.TrimSpace(ch.SourceURL)
	ch.IconURL = strings.TrimSpace(ch.IconURL)
	if ch.Name == "" {
		return ResourceChannel{}, errors.New("目录名称不能为空")
	}
	if ch.Mode != "third_party" {
		ch.Mode = "local"
	}
	if ch.Scope != "software" {
		ch.Scope = "article"
	}
	if ch.Badge == "" {
		ch.Badge = ch.Name
	}
	if ch.SourceURL != "" && !isSafeHTTPURL(ch.SourceURL) {
		return ResourceChannel{}, errors.New("第三方目录采集地址须为合法 http/https")
	}
	if !isValidManagedIconURL(ch.IconURL) {
		ch.IconURL = ""
	}

	s.mu.Lock()
	defer s.mu.Unlock()
	s.data.ChannelsInitialized = true
	maxID := 0
	for i := range s.data.ResourceChannels {
		if s.data.ResourceChannels[i].ID > maxID {
			maxID = s.data.ResourceChannels[i].ID
		}
		if s.data.ResourceChannels[i].ID == ch.ID && ch.ID > 0 {
			old := s.data.ResourceChannels[i]
			if strings.TrimSpace(old.SourceURL) != ch.SourceURL && ch.IconURL == old.IconURL {
				ch.IconURL = ""
			}
			s.data.ResourceChannels[i] = ch
			if old.Name != ch.Name {
				for j := range s.data.Articles {
					if s.data.Articles[j].SourceName == old.Name {
						s.data.Articles[j].SourceName = ch.Name
					}
				}
				for j := range s.data.CrawlSources {
					if s.data.CrawlSources[j].Name == old.Name {
						s.data.CrawlSources[j].Name = ch.Name
					}
				}
			}
			for j := range s.data.CrawlSources {
				if s.data.CrawlSources[j].Name == ch.Name {
					if ch.IconURL != "" {
						s.data.CrawlSources[j].IconURL = ch.IconURL
					} else if strings.TrimSpace(old.SourceURL) != ch.SourceURL {
						s.data.CrawlSources[j].IconURL = ""
					}
				}
			}
			return ch, s.saveLocked()
		}
	}
	ch.ID = maxID + 1
	s.data.ResourceChannels = append(s.data.ResourceChannels, ch)
	return ch, s.saveLocked()
}

func (s *Store) UpdateResourceChannelIconURL(id int, iconURL string) error {
	iconURL = strings.TrimSpace(iconURL)
	if !isValidManagedIconURL(iconURL) {
		return errors.New("图标地址无效，仅支持合法 http/https 远程图标地址")
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	for i := range s.data.ResourceChannels {
		if s.data.ResourceChannels[i].ID == id {
			s.data.ResourceChannels[i].IconURL = iconURL
			chName := s.data.ResourceChannels[i].Name
			for j := range s.data.CrawlSources {
				if s.data.CrawlSources[j].Name == chName {
					s.data.CrawlSources[j].IconURL = iconURL
				}
			}
			return s.saveLocked()
		}
	}
	return errors.New("目录不存在")
}

func (s *Store) DeleteResourceChannel(id int) error {
	_, _, err := s.DeleteResourceChannelWithInfo(id)
	return err
}

func (s *Store) DeleteResourceChannelWithInfo(id int) (string, bool, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	for i, ch := range s.data.ResourceChannels {
		if ch.ID == id {
			name := ch.Name
			s.data.ResourceChannels = append(s.data.ResourceChannels[:i], s.data.ResourceChannels[i+1:]...)
			s.data.ChannelsInitialized = true
			pausedSource := false
			for j := range s.data.CrawlSources {
				if s.data.CrawlSources[j].Name == name && s.data.CrawlSources[j].Enabled {
					s.data.CrawlSources[j].Enabled = false
					s.data.CrawlSources[j].NextCrawlAt = ""
					pausedSource = true
				}
			}
			return name, pausedSource, s.saveLocked()
		}
	}
	return "", false, errors.New("目录不存在")
}

func (s *Store) ArticleByID(kind, id int) (Article, bool) {
	s.mu.RLock()
	defer s.mu.RUnlock()
	for _, item := range s.data.Articles {
		if item.ID == id && (kind == 0 || item.Kind == kind) {
			return item, true
		}
	}
	return Article{}, false
}

func (s *Store) AddArticle(kind int, sourceName, badge, title, summary, content string) (Article, error) {
	return s.AddArticleWithOptions(kind, sourceName, badge, title, summary, content, "", 1)
}

func (s *Store) AddArticleWithOptions(kind int, sourceName, badge, title, summary, content, contentHTML string, views int) (Article, error) {
	title = strings.TrimSpace(title)
	if title == "" {
		return Article{}, errors.New("文章标题不能为空")
	}
	if kind != 1 && kind != 3 {
		kind = 3
	}
	if strings.TrimSpace(badge) == "" {
		badge = "第三方"
		if kind == 1 {
			badge = "新鲜趣事"
		}
	}
	if strings.TrimSpace(sourceName) == "" {
		sourceName = "技术导航"
	}
	if views < 1 {
		views = 1
	}
	safeHTML := sanitizeRichHTML(contentHTML)
	plainContent := strings.TrimSpace(content)
	if plainContent == "" && safeHTML != "" {
		plainContent = cleanText(safeHTML)
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	maxID := 606
	for _, item := range s.data.Articles {
		if item.ID > maxID {
			maxID = item.ID
		}
	}
	now := time.Now()
	art := Article{
		ID:          maxID + 1,
		Kind:        kind,
		Badge:       strings.TrimSpace(badge),
		SourceName:  strings.TrimSpace(sourceName),
		Title:       title,
		Date:        now.Format("01/02"),
		FullTime:    now.Format("2006-01-02 15:04:05"),
		IsNew:       true,
		CoverClass:  fmt.Sprintf("cover-bg-%d", (maxID%6)+1),
		CoverLabel:  strings.TrimSpace(badge),
		Summary:     strings.TrimSpace(summary),
		Content:     plainContent,
		ContentHTML: safeHTML,
		Views:       views,
	}
	s.data.Articles = append([]Article{art}, s.data.Articles...)
	return art, s.saveLocked()
}

func (s *Store) UpdateArticleViews(id, views int) error {
	if views < 0 {
		views = 0
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	for i := range s.data.Articles {
		if s.data.Articles[i].ID == id {
			s.data.Articles[i].Views = views
			return s.saveLocked()
		}
	}
	return errors.New("文章不存在")
}

func hasSeedPack(list []string, name string) bool {
	for _, item := range list {
		if item == name {
			return true
		}
	}
	return false
}

func (s *Store) UpdateArticle(id, kind int, sourceName, badge, title, summary, content, contentHTML, externalURL string, views int) (Article, error) {
	title = strings.TrimSpace(title)
	if title == "" {
		return Article{}, errors.New("文章标题不能为空")
	}
	if kind != 1 && kind != 3 {
		kind = 3
	}
	badge = strings.TrimSpace(badge)
	if badge == "" {
		badge = "第三方"
		if kind == 1 {
			badge = "新鲜趣事"
		}
	}
	sourceName = strings.TrimSpace(sourceName)
	if sourceName == "" {
		sourceName = "技术导航"
	}
	externalURL = strings.TrimSpace(externalURL)
	if externalURL != "" && !isSafeHTTPURL(externalURL) {
		return Article{}, errors.New("原文链接必须为合法 http/https 地址（站内文章请留空）")
	}
	if views < 0 {
		views = 0
	}
	safeHTML := sanitizeRichHTML(contentHTML)
	plainContent := strings.TrimSpace(content)
	if plainContent == "" && safeHTML != "" {
		plainContent = cleanText(safeHTML)
	}

	s.mu.Lock()
	defer s.mu.Unlock()
	for i := range s.data.Articles {
		if s.data.Articles[i].ID == id {
			art := s.data.Articles[i]
			art.Kind = kind
			art.SourceName = sourceName
			art.Badge = badge
			art.CoverLabel = badge
			art.Title = title
			art.Summary = strings.TrimSpace(summary)
			art.Content = plainContent
			art.ContentHTML = safeHTML
			art.ExternalURL = externalURL
			art.Views = views
			s.data.Articles[i] = art
			return art, s.saveLocked()
		}
	}
	return Article{}, errors.New("要编辑的文章不存在")
}

func (s *Store) DeleteArticle(id int) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	for i, item := range s.data.Articles {
		if item.ID == id {
			s.data.Articles = append(s.data.Articles[:i], s.data.Articles[i+1:]...)
			return s.saveLocked()
		}
	}
	return errors.New("文章不存在")
}

func (s *Store) DeleteArticlesBatch(ids []int) (int, error) {
	if len(ids) == 0 {
		return 0, errors.New("请先勾选要删除的文章")
	}
	delSet := make(map[int]bool, len(ids))
	for _, id := range ids {
		if id > 0 {
			delSet[id] = true
		}
	}
	if len(delSet) == 0 {
		return 0, errors.New("未找到有效的文章 ID")
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	kept := make([]Article, 0, len(s.data.Articles))
	deleted := 0
	for _, item := range s.data.Articles {
		if delSet[item.ID] {
			deleted++
			continue
		}
		kept = append(kept, item)
	}
	if deleted == 0 {
		return 0, errors.New("选中的文章不存在或已被删除")
	}
	s.data.Articles = kept
	return deleted, s.saveLocked()
}

func (s *Store) CrawlSources() []CrawlSource {
	s.mu.RLock()
	defer s.mu.RUnlock()
	out := make([]CrawlSource, len(s.data.CrawlSources))
	copy(out, s.data.CrawlSources)
	return out
}

func (s *Store) CrawlSourceByID(id int) (CrawlSource, bool) {
	s.mu.RLock()
	defer s.mu.RUnlock()
	for _, src := range s.data.CrawlSources {
		if src.ID == id {
			return src, true
		}
	}
	return CrawlSource{}, false
}

func (s *Store) CrawlSourceByName(name string) (CrawlSource, bool) {
	name = strings.TrimSpace(name)
	s.mu.RLock()
	defer s.mu.RUnlock()
	for _, src := range s.data.CrawlSources {
		if src.Name == name {
			return src, true
		}
	}
	return CrawlSource{}, false
}

func (s *Store) UpdateCrawlSourceIconURL(id int, iconURL string) error {
	iconURL = strings.TrimSpace(iconURL)
	if !isValidManagedIconURL(iconURL) {
		return errors.New("图标地址无效，仅支持合法 http/https 远程图标地址")
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	for i := range s.data.CrawlSources {
		if s.data.CrawlSources[i].ID == id {
			s.data.CrawlSources[i].IconURL = iconURL
			srcName := s.data.CrawlSources[i].Name
			for j := range s.data.ResourceChannels {
				if s.data.ResourceChannels[j].Name == srcName {
					s.data.ResourceChannels[j].IconURL = iconURL
				}
			}
			return s.saveLocked()
		}
	}
	return errors.New("资源抓取信源不存在")
}

func (s *Store) CrawlLogs() []CrawlLog {
	s.mu.RLock()
	defer s.mu.RUnlock()
	out := make([]CrawlLog, len(s.data.CrawlLogs))
	copy(out, s.data.CrawlLogs)
	return out
}

func (s *Store) SaveCrawlSource(src CrawlSource) (CrawlSource, error) {
	src.Name = strings.TrimSpace(src.Name)
	src.URL = strings.TrimSpace(src.URL)
	src.Kind = strings.TrimSpace(src.Kind)
	src.Badge = strings.TrimSpace(src.Badge)
	src.IncludeKeywords = strings.TrimSpace(src.IncludeKeywords)
	src.ExcludeKeywords = strings.TrimSpace(src.ExcludeKeywords)
	src.HTMLSelector = strings.TrimSpace(src.HTMLSelector)
	src.LinkPattern = strings.TrimSpace(src.LinkPattern)
	src.JSONItemsPath = strings.TrimSpace(src.JSONItemsPath)
	src.JSONTitleField = strings.TrimSpace(src.JSONTitleField)
	src.JSONLinkField = strings.TrimSpace(src.JSONLinkField)
	src.JSONSummaryField = strings.TrimSpace(src.JSONSummaryField)
	src.IconURL = strings.TrimSpace(src.IconURL)
	if !isValidManagedIconURL(src.IconURL) {
		src.IconURL = ""
	}

	if src.Name == "" {
		return CrawlSource{}, errors.New("资源站点名称不能为空")
	}
	if !isSafeHTTPURL(src.URL) {
		return CrawlSource{}, errors.New("抓取地址必须是合法 http/https 网址")
	}
	switch src.Kind {
	case "auto", "rss", "web_list", "json_list":
	default:
		src.Kind = "auto"
	}
	if src.TargetKind != 1 && src.TargetKind != 3 {
		src.TargetKind = 3
	}
	if src.Badge == "" {
		if src.TargetKind == 1 {
			src.Badge = "活动资讯"
		} else {
			src.Badge = "第三方"
		}
	}
	if src.Retries < 0 || src.Retries > 3 || len(src.ReplaceRules) > 4096 {
		return CrawlSource{}, errors.New("重试最多 3 次，替换规则最多 4096 字节")
	}
	if src.StartAt != "" || src.EndAt != "" {
		for _, v := range []string{src.StartAt, src.EndAt} {
			if t, err := time.Parse("15:04", v); err != nil || t.Format("15:04") != v {
				return CrawlSource{}, errors.New("请同时填写有效的起止时间")
			}
		}
	}
	if src.IntervalMin < 5 {
		src.IntervalMin = 30
	}
	if src.IntervalMin > 1440 {
		src.IntervalMin = 1440
	}
	if src.MaxItems < 1 {
		src.MaxItems = 15
	}
	if src.MaxItems > 50 {
		src.MaxItems = 50
	}

	s.mu.Lock()
	defer s.mu.Unlock()
	if !s.proxyConfig().valid("source", src.ProxyRoute) {
		return CrawlSource{}, errors.New("代理节点不可用")
	}
	now := time.Now()
	if src.ID > 0 {
		for i := range s.data.CrawlSources {
			if s.data.CrawlSources[i].ID == src.ID {
				old := s.data.CrawlSources[i]
				if strings.TrimSpace(old.URL) != src.URL && src.IconURL == old.IconURL {
					src.IconURL = ""
				}
				src.DetectedMode = old.DetectedMode
				src.LastCrawlAt = old.LastCrawlAt
				src.LastStatus = old.LastStatus
				src.LastError = old.LastError
				src.LastFetched = old.LastFetched
				src.LastAdded = old.LastAdded
				src.TotalAdded = old.TotalAdded
				src.ConsecutiveFails = old.ConsecutiveFails
				if src.Enabled {
					src.NextCrawlAt = now.Add(time.Duration(src.IntervalMin) * time.Minute).Format("2006-01-02 15:04:05")
				} else {
					src.NextCrawlAt = ""
				}
				s.data.CrawlSources[i] = src
				for j := range s.data.ResourceChannels {
					if s.data.ResourceChannels[j].Name == old.Name {
						s.data.ResourceChannels[j].Name = src.Name
						if src.IconURL != "" {
							s.data.ResourceChannels[j].IconURL = src.IconURL
						} else if strings.TrimSpace(old.URL) != src.URL {
							s.data.ResourceChannels[j].IconURL = ""
						}
					}
				}
				return src, s.saveLocked()
			}
		}
		return CrawlSource{}, errors.New("资源抓取信源不存在")
	}

	maxID := 0
	for _, item := range s.data.CrawlSources {
		if item.ID > maxID {
			maxID = item.ID
		}
	}
	src.ID = maxID + 1
	src.LastStatus = "待抓取"
	if src.Enabled {
		src.NextCrawlAt = now.Format("2006-01-02 15:04:05")
	}
	s.data.CrawlSources = append(s.data.CrawlSources, src)
	return src, s.saveLocked()
}

func (s *Store) ToggleCrawlSource(id int) (CrawlSource, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	for i := range s.data.CrawlSources {
		if s.data.CrawlSources[i].ID == id {
			s.data.CrawlSources[i].Enabled = !s.data.CrawlSources[i].Enabled
			if s.data.CrawlSources[i].Enabled {
				s.data.CrawlSources[i].NextCrawlAt = time.Now().Format("2006-01-02 15:04:05")
			} else {
				s.data.CrawlSources[i].NextCrawlAt = ""
			}
			return s.data.CrawlSources[i], s.saveLocked()
		}
	}
	return CrawlSource{}, errors.New("资源抓取信源不存在")
}

func (s *Store) DeleteCrawlSource(id int) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	for i, item := range s.data.CrawlSources {
		if item.ID == id {
			s.data.CrawlSources = append(s.data.CrawlSources[:i], s.data.CrawlSources[i+1:]...)
			return s.saveLocked()
		}
	}
	return errors.New("资源抓取信源不存在")
}

func (s *Store) ExistingArticleFingerprints() map[string]bool {
	s.mu.RLock()
	defer s.mu.RUnlock()
	fps := make(map[string]bool, len(s.data.Articles)*2)
	for _, art := range s.data.Articles {
		if art.Fingerprint != "" {
			fps[art.Fingerprint] = true
		}
		if art.ExternalURL != "" {
			fps[articleFingerprint(art.ExternalURL, art.SourceName, art.Title)] = true
		}
		fps[articleFingerprint("", "", art.Title)] = true
	}
	return fps
}

func (s *Store) IngestCrawledArticles(src CrawlSource, items []CrawledItem) (added int, skipped int, err error) {
	s.mu.Lock()
	defer s.mu.Unlock()

	fps := make(map[string]bool, len(s.data.Articles)*2)
	maxID := 606
	for _, art := range s.data.Articles {
		if art.ID > maxID {
			maxID = art.ID
		}
		if art.Fingerprint != "" {
			fps[art.Fingerprint] = true
		}
		if art.ExternalURL != "" {
			fps[articleFingerprint(art.ExternalURL, art.SourceName, art.Title)] = true
		}
		fps[articleFingerprint("", "", art.Title)] = true
	}

	now := time.Now()
	todayStr := now.Format("2006-01-02")
	var newArticles []Article

	for _, item := range items {
		if item.Filtered {
			skipped++
			continue
		}
		fp := item.Fingerprint
		if fp == "" {
			fp = articleFingerprint(item.URL, src.Name, item.Title)
		}
		item.Title = src.rewrite(item.Title)
		if item.Title == "" {
			skipped++
			continue
		}
		titleFP := articleFingerprint("", "", item.Title)
		if fps[fp] || fps[titleFP] {
			skipped++
			continue
		}
		fps[fp] = true
		fps[titleFP] = true
		maxID++

		pubTime := item.PublishedAt
		dateShort := now.Format("01/02")
		if pubTime == "" {
			pubTime = now.Format("2006-01-02 15:04:05")
		} else if len(pubTime) >= 10 {
			if tParsed, err := time.Parse("2006-01-02", pubTime[:10]); err == nil {
				dateShort = tParsed.Format("01/02")
			}
		}
		isNew := strings.HasPrefix(pubTime, todayStr)

		badge := strings.TrimSpace(src.Badge)
		if badge == "" {
			badge = "第三方"
			if src.TargetKind == 1 {
				badge = "新鲜趣事"
			}
		}

		art := Article{
			ID:          maxID,
			Kind:        src.TargetKind,
			Badge:       badge,
			SourceName:  src.Name,
			Title:       item.Title,
			Date:        dateShort,
			FullTime:    pubTime,
			IsNew:       isNew,
			CoverClass:  fmt.Sprintf("cover-bg-%d", (maxID%6)+1),
			CoverLabel:  badge,
			Summary:     "",
			Content:     "",
			Views:       1,
			SourceID:    src.ID,
			ExternalURL: item.URL,
			Fingerprint: fp,
			AutoCrawled: true, Pending: src.Review,
		}
		newArticles = append(newArticles, art)
		added++
	}

	if len(newArticles) > 0 {
		s.data.Articles = append(newArticles, s.data.Articles...)
		sortArticlesByNewest(s.data.Articles)
		if len(s.data.Articles) > 500 {
			s.data.Articles = s.data.Articles[:500]
		}
		if err := s.saveLocked(); err != nil {
			return 0, skipped, err
		}
	}
	return added, skipped, nil
}

func (s *Store) RecordArticleClick(id int) (Article, bool, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	for i := range s.data.Articles {
		if s.data.Articles[i].ID == id {
			s.data.Articles[i].Views++
			s.dirty = true
			return s.data.Articles[i], true, nil
		}
	}
	return Article{}, false, nil
}

func (s *Store) RecordCrawlResult(id int, trigger, detectedMode string, fetched, added, skipped int, durationMs int64, crawlErr error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	now := time.Now()
	nowStr := now.Format("2006-01-02 15:04:05")

	srcName := fmt.Sprintf("信源#%d", id)
	srcKind := "auto"
	status := "正常"
	msg := fmt.Sprintf("抓取 %d 条，新增 %d 篇，跳过 %d 条", fetched, added, skipped)
	if detectedMode != "" {
		msg = "[" + detectedMode + "] " + msg
	}
	if crawlErr != nil {
		status = "异常"
		msg = crawlErr.Error()
	}

	for i := range s.data.CrawlSources {
		if s.data.CrawlSources[i].ID == id {
			srcName = s.data.CrawlSources[i].Name
			srcKind = s.data.CrawlSources[i].Kind
			if detectedMode != "" {
				s.data.CrawlSources[i].DetectedMode = detectedMode
			}
			s.data.CrawlSources[i].LastCrawlAt = nowStr
			s.data.CrawlSources[i].LastStatus = status
			s.data.CrawlSources[i].LastFetched = fetched
			s.data.CrawlSources[i].LastAdded = added
			s.data.CrawlSources[i].TotalAdded += added
			if crawlErr != nil {
				s.data.CrawlSources[i].LastError = crawlErr.Error()
				s.data.CrawlSources[i].ConsecutiveFails++
			} else {
				s.data.CrawlSources[i].LastError = ""
				s.data.CrawlSources[i].ConsecutiveFails = 0
			}
			if s.data.CrawlSources[i].Enabled {
				interval := s.data.CrawlSources[i].IntervalMin
				if interval < 5 {
					interval = 30
				}
				s.data.CrawlSources[i].NextCrawlAt = now.Add(time.Duration(interval) * time.Minute).Format("2006-01-02 15:04:05")
			}
			break
		}
	}

	entry := CrawlLog{
		Time:       nowStr,
		Trigger:    trigger,
		SourceID:   id,
		SourceName: srcName,
		Kind:       srcKind,
		Status:     status,
		Fetched:    fetched,
		Added:      added,
		Skipped:    skipped,
		DurationMs: durationMs,
		Message:    msg,
	}
	day := now.Format(time.DateOnly)
	if len(s.data.Daily) == 0 || s.data.Daily[0].Date != day {
		s.data.Daily = cut(append([]DailyCrawl{{Date: day}}, s.data.Daily...), 30)
	}
	stat := &s.data.Daily[0]
	stat.Runs++
	stat.Added += added
	if crawlErr == nil {
		stat.OK++
	}
	s.data.CrawlLogs = append([]CrawlLog{entry}, s.data.CrawlLogs...)
	if len(s.data.CrawlLogs) > 40 {
		s.data.CrawlLogs = s.data.CrawlLogs[:40]
	}
	_ = s.saveLocked()
}

func (s *Store) DynamicArticleSources() []ArticleSourceNav {
	s.mu.RLock()
	defer s.mu.RUnlock()

	fixed := map[string]bool{
		"技术导航": true,
		"新鲜趣事": true,
	}

	counts := make(map[string]int)
	for _, art := range s.data.Articles {
		if art.SourceName != "" {
			counts[art.SourceName]++
		}
	}

	srcByName := make(map[string]CrawlSource, len(s.data.CrawlSources))
	for _, src := range s.data.CrawlSources {
		srcByName[src.Name] = src
	}

	out := make([]ArticleSourceNav, 0, len(s.data.ResourceChannels)+len(s.data.CrawlSources))
	seen := make(map[string]bool)

	for _, ch := range s.data.ResourceChannels {
		if ch.Scope == "article" && ch.Name != "" && !fixed[ch.Name] && !seen[ch.Name] {
			seen[ch.Name] = true
			bg := "#20c4ab"
			if ch.Mode == "third_party" {
				bg = "#087ee1"
			}
			iconURL := ""
			if isSafeHTTPURL(ch.IconURL) {
				iconURL = ch.IconURL
			} else if src, ok := srcByName[ch.Name]; ok && isSafeHTTPURL(src.IconURL) {
				iconURL = src.IconURL
			} else if isSafeHTTPURL(ch.SourceURL) || (ok && isSafeHTTPURL(src.URL)) {
				iconURL = fmt.Sprintf("/channel-favicon/%d", ch.ID)
			} else {
				iconURL = textIconPath(ch.Name, bg)
			}
			out = append(out, ArticleSourceNav{
				Name:     ch.Name,
				Mode:     ch.Mode,
				Count:    counts[ch.Name],
				IconURL:  iconURL,
				IconText: firstShortLabel(ch.Name, "源"),
				IconBg:   bg,
			})
		}
	}
	for _, src := range s.data.CrawlSources {
		if src.Enabled && src.Name != "" && !fixed[src.Name] && !seen[src.Name] {
			seen[src.Name] = true
			iconURL := ""
			if isSafeHTTPURL(src.IconURL) {
				iconURL = src.IconURL
			} else if isSafeHTTPURL(src.URL) {
				iconURL = fmt.Sprintf("/crawler-favicon/%d", src.ID)
			} else {
				iconURL = textIconPath(src.Name, "#0ea5e9")
			}
			out = append(out, ArticleSourceNav{
				Name:     src.Name,
				Mode:     "third_party",
				Count:    counts[src.Name],
				IconURL:  iconURL,
				IconText: firstShortLabel(src.Name, "源"),
				IconBg:   "#0ea5e9",
			})
		}
	}
	return out
}

func defaultResourceChannels() []ResourceChannel {
	return []ResourceChannel{
		{ID: 1, Name: "活动资讯网", Mode: "local", Scope: "article", Badge: "新鲜趣事"},
		{ID: 2, Name: "爱Q生活网", Mode: "third_party", Scope: "article", Badge: "第三方", SourceURL: "https://www.iqnew.com/"},
		{ID: 3, Name: "小刀娱乐网", Mode: "third_party", Scope: "article", Badge: "第三方", SourceURL: "https://www.x6d.com/"},
		{ID: 4, Name: "QQ业务乐园", Mode: "third_party", Scope: "article", Badge: "第三方", SourceURL: "https://www.qqyewu.com/"},
		{ID: 5, Name: "QQ技术网", Mode: "third_party", Scope: "article", Badge: "第三方", SourceURL: "https://www.qqjishu.com/"},
		{ID: 6, Name: "QQ资源网", Mode: "third_party", Scope: "article", Badge: "第三方", SourceURL: "https://www.qqziyuan.com/"},
	}
}

func defaultCrawlSources() []CrawlSource {
	return []CrawlSource{
		{
			ID:          1,
			Name:        "爱Q生活网",
			Kind:        "auto",
			URL:         "https://www.iqnew.com/",
			TargetKind:  3,
			Badge:       "第三方",
			IntervalMin: 30,
			MaxItems:    15,
			LinkPattern: `/activity/|/mall/|/qqnews/|/post/|\.html$`,
			DailyOnly:   true,
			Enabled:     true,
			LastStatus:  "待抓取",
			NextCrawlAt: time.Now().Format("2006-01-02 15:04:05"),
		},
		{
			ID:          2,
			Name:        "阮一峰的网络日志",
			Kind:        "auto",
			URL:         "https://www.ruanyifeng.com/blog/",
			TargetKind:  3,
			Badge:       "技术周刊",
			IntervalMin: 60,
			MaxItems:    10,
			DailyOnly:   false,
			Enabled:     true,
			LastStatus:  "待抓取",
			NextCrawlAt: time.Now().Format("2006-01-02 15:04:05"),
		},
		{
			ID:               3,
			Name:             "Hacker News 热门技术",
			Kind:             "json_list",
			URL:              "https://hn.algolia.com/api/v1/search?tags=front_page",
			TargetKind:       3,
			Badge:            "AIHOT",
			IntervalMin:      30,
			MaxItems:         12,
			JSONItemsPath:    "hits",
			JSONTitleField:   "title",
			JSONLinkField:    "url",
			JSONSummaryField: "author",
			Enabled:          false,
			LastStatus:       "待抓取",
		},
		{
			ID:          4,
			Name:        "GitHub Blog 开源动态",
			Kind:        "auto",
			URL:         "https://github.blog/",
			TargetKind:  3,
			Badge:       "开源",
			IntervalMin: 120,
			MaxItems:    10,
			Enabled:     false,
			LastStatus:  "待抓取",
		},
	}
}

func (s *Store) Tools() []ToolItem {
	s.mu.RLock()
	defer s.mu.RUnlock()
	out := make([]ToolItem, len(s.data.Tools))
	copy(out, s.data.Tools)
	return out
}

func (s *Store) ToolByID(id string) (ToolItem, bool) {
	id = strings.TrimSpace(id)
	s.mu.RLock()
	defer s.mu.RUnlock()
	for _, item := range s.data.Tools {
		if item.ID == id {
			return item, true
		}
	}
	return ToolItem{}, false
}

func (s *Store) SaveTool(item ToolItem) (ToolItem, error) {
	item.ID = strings.TrimSpace(item.ID)
	item.Name = strings.TrimSpace(item.Name)
	item.ShortName = strings.TrimSpace(item.ShortName)
	item.URL = strings.TrimSpace(item.URL)
	item.IconURL = strings.TrimSpace(item.IconURL)
	item.Desc = strings.TrimSpace(item.Desc)
	if item.Name == "" || !isSafeHTTPURL(item.URL) {
		return ToolItem{}, errors.New("工具名称不能为空，且目标链接须为合法 http/https 地址")
	}
	if !isValidManagedIconURL(item.IconURL) {
		return ToolItem{}, errors.New("图标地址须为合法 http/https 地址")
	}
	if item.ShortName == "" {
		runes := []rune(item.Name)
		if len(runes) > 4 {
			runes = runes[:4]
		}
		item.ShortName = string(runes)
	}

	s.mu.Lock()
	defer s.mu.Unlock()
	if item.ID != "" {
		for i := range s.data.Tools {
			if s.data.Tools[i].ID == item.ID {
				old := s.data.Tools[i]
				if item.IconClass == "" {
					item.IconClass = old.IconClass
				}
				if item.IconType == "" {
					item.IconType = old.IconType
				}
				s.data.Tools[i] = item
				return item, s.saveLocked()
			}
		}
	}

	b := make([]byte, 4)
	_, _ = rand.Read(b)
	item.ID = "tool-" + hex.EncodeToString(b)
	s.data.Tools = append(s.data.Tools, item)
	return item, s.saveLocked()
}

func (s *Store) DeleteTool(id string) error {
	id = strings.TrimSpace(id)
	s.mu.Lock()
	defer s.mu.Unlock()
	for i, item := range s.data.Tools {
		if item.ID == id {
			s.data.Tools = append(s.data.Tools[:i], s.data.Tools[i+1:]...)
			return s.saveLocked()
		}
	}
	return errors.New("工具不存在")
}

func (s *Store) FriendLinks() []FriendLink {
	s.mu.RLock()
	defer s.mu.RUnlock()
	out := make([]FriendLink, len(s.data.FriendLinks))
	copy(out, s.data.FriendLinks)
	return out
}

func (s *Store) AddFriendLink(name, link string) (FriendLink, error) {
	name = strings.TrimSpace(name)
	link = strings.TrimSpace(link)
	if name == "" || (link != "/" && !isSafeHTTPURL(link)) {
		return FriendLink{}, errors.New("友链名称不能为空，链接须为合法 http/https 或 /")
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	maxID := 0
	for _, item := range s.data.FriendLinks {
		if item.ID > maxID {
			maxID = item.ID
		}
	}
	fl := FriendLink{ID: maxID + 1, Name: name, URL: link}
	s.data.FriendLinks = append(s.data.FriendLinks, fl)
	return fl, s.saveLocked()
}

func (s *Store) DeleteFriendLink(id int) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	for i, item := range s.data.FriendLinks {
		if item.ID == id {
			s.data.FriendLinks = append(s.data.FriendLinks[:i], s.data.FriendLinks[i+1:]...)
			return s.saveLocked()
		}
	}
	return errors.New("友链不存在")
}

func (s *Store) AddSubmission(name, link, remark string) (Submission, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	maxID := 0
	for _, item := range s.data.Submissions {
		if item.ID > maxID {
			maxID = item.ID
		}
	}
	sub := Submission{
		ID:        maxID + 1,
		Name:      name,
		Link:      link,
		Remark:    remark,
		CreatedAt: time.Now().Format("2006-01-02 15:04:05"),
		Status:    "待审核",
	}
	s.data.Submissions = append([]Submission{sub}, s.data.Submissions...)
	if err := s.saveLocked(); err != nil {
		return Submission{}, err
	}
	return sub, nil
}

func (s *Store) Submissions() []Submission {
	s.mu.RLock()
	defer s.mu.RUnlock()
	out := make([]Submission, len(s.data.Submissions))
	copy(out, s.data.Submissions)
	return out
}

// ApproveSubmission 将待审核申请一键收录进正式站点库。
func (s *Store) ApproveSubmission(subID, catID int, section string) (Site, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	subIdx := -1
	for i, sub := range s.data.Submissions {
		if sub.ID == subID {
			subIdx = i
			break
		}
	}
	if subIdx == -1 {
		return Site{}, errors.New("收录申请不存在")
	}
	catExists := false
	for _, c := range s.data.Categories {
		if c.ID == catID {
			catExists = true
			break
		}
	}
	if !catExists && len(s.data.Categories) > 0 {
		catID = s.data.Categories[0].ID
	}
	if section != "top" && section != "featured" && section != "quick" {
		section = "normal"
	}

	sub := s.data.Submissions[subIdx]
	maxSiteID := 0
	for _, item := range s.data.Sites {
		if item.ID > maxSiteID {
			maxSiteID = item.ID
		}
	}
	for _, t := range s.data.Trash {
		maxSiteID = max(maxSiteID, t.ID)
	}
	runes := []rune(sub.Name)
	iconText := "站"
	if len(runes) > 0 {
		iconText = string(runes[:1])
	}
	desc := sub.Remark
	if desc == "" {
		desc = sub.Name + "，优质收录站点。"
	}
	var homeSlots []string
	if isValidHomeSlot(section) {
		homeSlots = []string{section}
	} else {
		section = "normal"
	}
	newSite := Site{
		ID:           maxSiteID + 1,
		CategoryID:   catID,
		Name:         sub.Name,
		SubTitle:     sub.Name + " - 精选收录站点",
		URL:          sub.Link,
		Desc:         desc,
		Section:      section,
		HomeSlots:    homeSlots,
		IconText:     iconText,
		IconBg:       "#20c4ab",
		Rating:       5,
		Language:     "简体中文",
		QQ:           s.data.Settings.ContactQQ,
		AddedAt:      time.Now().Format("2006年01月02日"),
		TrendDate:    time.Now().Format(time.DateOnly),
		BaiduWeight:  1,
		SogouWeight:  0,
		GoogleWeight: 0,
		Trend:        []int{0, 0, 0, 0, 0, 0, 0},
	}
	s.data.Sites = append([]Site{newSite}, s.data.Sites...)
	s.data.Submissions[subIdx].Status = "已收录"
	return newSite, s.saveLocked()
}

func (s *Store) RejectSubmission(subID int) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	for i := range s.data.Submissions {
		if s.data.Submissions[i].ID == subID {
			s.data.Submissions[i].Status = "已拒绝"
			return s.saveLocked()
		}
	}
	return errors.New("申请记录不存在")
}

func (s *Store) DeleteSubmission(subID int) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	for i, item := range s.data.Submissions {
		if item.ID == subID {
			s.data.Submissions = append(s.data.Submissions[:i], s.data.Submissions[i+1:]...)
			return s.saveLocked()
		}
	}
	return errors.New("申请记录不存在")
}

func (s *Store) AddFeedback(contact, content string) (Feedback, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	maxID := 0
	for _, item := range s.data.Feedbacks {
		if item.ID > maxID {
			maxID = item.ID
		}
	}
	fb := Feedback{
		ID:        maxID + 1,
		Contact:   contact,
		Content:   content,
		CreatedAt: time.Now().Format("2006-01-02 15:04:05"),
	}
	s.data.Feedbacks = append([]Feedback{fb}, s.data.Feedbacks...)
	if err := s.saveLocked(); err != nil {
		return Feedback{}, err
	}
	return fb, nil
}

func (s *Store) Feedbacks() []Feedback {
	s.mu.RLock()
	defer s.mu.RUnlock()
	out := make([]Feedback, len(s.data.Feedbacks))
	copy(out, s.data.Feedbacks)
	return out
}

func (s *Store) DeleteFeedback(id int) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	for i, item := range s.data.Feedbacks {
		if item.ID == id {
			s.data.Feedbacks = append(s.data.Feedbacks[:i], s.data.Feedbacks[i+1:]...)
			return s.saveLocked()
		}
	}
	return errors.New("反馈记录不存在")
}

func isSafeHexColor(v string) bool {
	if len(v) != 7 || v[0] != '#' {
		return false
	}
	for i := 1; i < 7; i++ {
		c := v[i]
		if !((c >= '0' && c <= '9') || (c >= 'a' && c <= 'f') || (c >= 'A' && c <= 'F')) {
			return false
		}
	}
	return true
}

func hostFromURL(raw string) string {
	u, err := url.Parse(raw)
	if err != nil || u.Host == "" {
		return raw
	}
	return strings.ToUpper(u.Host)
}

func maxInt(a, b int) int {
	if a > b {
		return a
	}
	return b
}

func mkSite(id, catID int, name, urlStr, desc, section, iconText, iconBg string, today, month, total int) Site {
	return Site{
		ID:           id,
		CategoryID:   catID,
		Name:         name,
		SubTitle:     name + " - 精选优质站点与实用技术资源入口",
		URL:          urlStr,
		Desc:         desc,
		Section:      section,
		IconText:     iconText,
		IconBg:       iconBg,
		Rating:       5,
		Language:     "简体中文",
		QQ:           defaultContactInfo,
		AddedAt:      "2026年08月31日",
		TodayClicks:  today,
		MonthClicks:  month,
		TotalClicks:  total,
		BaiduWeight:  1,
		SogouWeight:  0,
		GoogleWeight: 0,
		Trend:        []int{maxInt(1, today/2), maxInt(1, today-1), today + 2, maxInt(1, today-2), today + 1, today + 3, maxInt(1, today)},
	}
}

func defaultSeedData() StoreData {
	settings := SiteSettings{
		SiteTitle:        "技术导航站 - 学习技术,就来技术导航站！",
		Description:      "国内首屈一指的技术教程、活动导航分类平台，本站累计收录数千优质站点，一站式查阅全面权威的技术文章、实用工具与干货教程。",
		Keywords:         "技术导航,导航站,技术导航站,QQ技术网,实用工具,AIGC导航,站长工具",
		ContactQQ:        defaultContactInfo,
		ICP:              "苏ICP备88888号",
		Copyright:        "技术导航 @All rights Reserved",
		FooterDisclaimer: "本站收录的网站若侵害到您的利益，请联系我们删除处理",
		FooterLinks: []FooterLink{
			{Name: "关于我们", URL: "/about.html"},
			{Name: "广告合作", URL: "/ad.html"},
			{Name: "申请收录", URL: "/send.html"},
			{Name: "意见反馈", URL: "/idea.html"},
			{Name: "站点地图", URL: "/sitemap.xml"},
			{Name: "站长统计", URL: "/html/rank.html"},
			{Name: "管理后台", URL: "/admin"},
		},
		Pages: SinglePageConfig{
			BannerText: "AI时代引领行业未来",
			AboutHTML:  `<p>技术导航站致力于为开发者、站长与互联网效率爱好者提供纯净、可靠、即搜即达的网址导航服务。</p><p>站点涵盖资源、权益、个性、导航、下载、新闻、论坛、设计、AIGC、直播、学习、游戏、购物、IDC、站长、影视、小说、动漫、音乐与其他共 20 个大类，并内置常用站长及效率在线工具。</p><p>欢迎优质站点通过「申请收录」提交审核，共同维护清爽高效的互联网索引环境。</p>`,
			AdHTML:     `<p>技术导航站长期聚焦技术教程、站长工具与效率资源导航，支持首页品牌展示与精准流量推荐合作。</p><table class="ad-price-table"><thead><tr><th>展示位置</th><th>规格说明</th><th>月度参考价</th></tr></thead><tbody><tr><td>首页头部横幅位</td><td>三列通栏图片展示，支持跳转统计</td><td>500 元/月</td></tr><tr><td>首页第一推荐区（1-2排）</td><td>含图标、站名与两行简介（10席）</td><td>400 元/月</td></tr><tr><td>首页精选区（3-5排）</td><td>独立灰底卡片推荐（15席）</td><td>300 元/月</td></tr><tr><td>分类目录置顶位</td><td>对应分类顶部优先展示</td><td>200 元/月</td></tr></tbody></table><p>商务洽谈请联系站长：<strong>` + defaultContactInfo + `</strong>（请注明来意与目标站点域名）。</p>`,
			RulesTitle: "收录条件：",
			RulesHTML:  `<p>1、百度权重1以上，日流量300IP以上</p><p>2、正规网站，不违反法律的</p><p>3、已将导航站(` + defaultSiteHost + `)添加友链的</p><p>4、不能是新网站，网站内容也不能不完善</p>`,
		},
		GoldSpotLabel:      "黄金推荐位",
		GoldSpotActionText: "我也想出现在这里",
		GoldSpotActionURL:  "/send.html",
		HomeBanners: []HomeBanner{
			{LinkURL: "/go/4", Title: "QQ技术网", SubTitle: "WWW.QQJISHU.COM", Tag: "十年老站 · 每日更新免费活动资源线报", Style: "blue", NewTab: true},
			{LinkURL: "/ad.html", Title: "优质广告位，诚邀投放", SubTitle: strings.ToUpper(defaultSiteHost), Style: "center", NewTab: false},
			{LinkURL: "/go/5", Title: "QQ资源网", SubTitle: "WWW.QQZIYUAN.COM", Tag: "正式回归 · 每日更新免费活动资源线报", Style: "red", NewTab: true},
		},
		SitemapIntervalMin: 60,
		SitemapBaseURL:     defaultSiteBaseURL,
		MonitorEnabled:     false,
		MonitorIntervalMin: 360,
		MonitorAutoMeta:    true,
		AdminUser:          "admin",
		AdminSalt:          "",
		AdminPassSHA:       "",
		AdminPath:          "/admin",
	}

	categories := []Category{
		{ID: 1, Name: "资源"}, {ID: 2, Name: "权益"}, {ID: 3, Name: "个性"}, {ID: 4, Name: "导航"}, {ID: 5, Name: "下载"},
		{ID: 6, Name: "新闻"}, {ID: 7, Name: "论坛"}, {ID: 8, Name: "设计"}, {ID: 9, Name: "AIGC"}, {ID: 10, Name: "直播"},
		{ID: 11, Name: "学习"}, {ID: 12, Name: "游戏"}, {ID: 13, Name: "购物"}, {ID: 14, Name: "IDC"}, {ID: 15, Name: "站长"},
		{ID: 16, Name: "影视"}, {ID: 17, Name: "小说"}, {ID: 18, Name: "动漫"}, {ID: 19, Name: "音乐"}, {ID: 20, Name: "其他"},
	}

	sites := []Site{
		// ===== 头部第一推荐区（10 个站点）=====
		func() Site {
			s := mkSite(3, 1, "爱Q生活网", "https://www.iqnew.com/", "爱Q生活网提供最新QQ活动、QQ技巧、QQ软件，努力打造为一个最全QQ活动网，还有电脑技巧以及其他日常信息。", "top", "爱Q", "#ff7a45", 4, 43, 4788)
			s.SubTitle = "爱Q生活网 - 亮亮'blog - 关注最新QQ活动动态,掌握QQ第一资讯"
			s.Highlight = "red"
			s.ShowIconInCat = true
			return s
		}(),
		mkSite(4, 1, "QQ技术网", "https://www.qqjishu.com/", "QQ技术网免费为大家提供原创最新的QQ技巧大全和QQ实用软件教程，每日持续更新。", "top", "技", "#1890ff", 3, 39, 3620),
		mkSite(5, 1, "QQ资源网", "https://www.qqziyuan.com/", "QQ资源网专注优质免费活动线报，提供最新QQ软件，努力打造全国最优质分享平台！", "top", "资", "#2f54eb", 2, 35, 3190),
		mkSite(6, 20, "免费工具", "https://www.jsdhtx.com/", "技术导航天下工具网，是一个非常Nice的工具箱，包含站长工具、实用在线工具与便捷小应用。", "top", "工", "#f5222d", 2, 31, 2980),
		mkSite(7, 14, "树叶云", "https://www.shuyeidc.com/", "树叶云云服务器，提供高性价比稳定云计算服务与弹性主机方案。", "top", "叶", "#52c41a", 2, 27, 2540),
		mkSite(8, 1, "小刀娱乐网", "https://www.x6d.com/", "小刀娱乐网专注活动线报、绿色软件、源码资源与教程分享，持续更新实用干货。", "top", "刀", "#eb2f96", 3, 40, 3910),
		mkSite(9, 15, "爱站网", "https://www.aizhan.com/", "爱站网站长工具提供网站收录查询、站长查询以及百度权重值查询等多个站长工具。", "top", "爱", "#13c2c2", 2, 28, 2810),
		mkSite(10, 15, "站长工具", "https://tool.chinaz.com/", "站长工具是站长的必备工具，经常上站长工具可以了解SEO数据变化与网站综合状态。", "top", "站", "#2b7de9", 2, 33, 3100),
		mkSite(11, 2, "商战网络", "https://www.qqkami.com/", "商战网络是一家专业高品质的权益综合服务平台，旨在提供安全、高效的数字权益服务。", "top", "SZ", "#fa541c", 1, 22, 1890),
		mkSite(12, 1, "QQ业务乐园", "https://www.qqyewu.com/", "提供QQ最新资讯、活动教程、个性化装扮以及热门实用业务攻略。", "top", "乐", "#faad14", 1, 20, 1740),

		// ===== 头部第二推荐区（15 个站点）=====
		mkSite(21, 14, "阿里云", "https://www.aliyun.com/", "阿里巴巴集团旗下全球领先的云计算及人工智能科技公司，提供弹性计算与云安全服务。", "featured", "云", "#ff6a00", 2, 26, 2290),
		mkSite(22, 8, "稿定设计", "https://www.gaoding.com/", "海量设计模板加持，不会PS也能轻松搞定设计，支持在线海报、简历与新媒体配图。", "featured", "稿", "#2b6eff", 1, 18, 1650),
		func() Site {
			s := mkSite(23, 7, "知乎", "https://www.zhihu.com/", "中文互联网高质量的问答社区和创作者聚集的原创内容平台，分享专业知识与经验。", "featured", "知", "#0066ff", 2, 29, 2640)
			s.ShowIconInCat = true
			return s
		}(),
		mkSite(24, 20, "懂车帝", "https://www.dongchedi.com/", "汽车资讯平台，懂车更懂你，提供真实车主口碑、车型参数与行情评测。", "featured", "车", "#fadb14", 1, 16, 1420),
		mkSite(25, 6, "快资讯", "https://www.360kuai.com/", "全资讯类内容平台，追踪每日热点，聚焦前沿资讯、新闻头条与生活百态。", "featured", "快", "#ff4d4f", 1, 17, 1510),
		func() Site {
			s := mkSite(26, 10, "小红书", "https://www.xiaohongshu.com/", "2 亿人的生活经验，都在小红书，发现真实种草笔记与生活方式分享。", "featured", "红", "#ff2442", 2, 24, 2180)
			s.Highlight = "red"
			return s
		}(),
		mkSite(27, 9, "豆包AI", "https://www.doubao.com/", "新一代智能对话与创作助手，支持写作、代码、问答与多模态生成体验。", "featured", "豆", "#3b82f6", 3, 31, 2430),
		mkSite(28, 18, "腾讯动漫", "https://ac.qq.com/", "腾讯动漫官方网站，海量正版国漫、日漫、动画在线免费阅读与追番。", "featured", "漫", "#ff8c1a", 1, 15, 1380),
		func() Site {
			s := mkSite(29, 16, "哔哩哔哩", "https://www.bilibili.com/", "国内知名的视频弹幕网站，这里有及时的动漫新番、硬核技术教程与优质UP主内容。", "featured", "B", "#fb7299", 3, 36, 3310)
			s.Highlight = "pink"
			s.ShowIconInCat = true
			return s
		}(),
		mkSite(30, 19, "网易云音乐", "https://music.163.com/", "专注于发现与分享的音乐产品，依托专业音乐人、DJ 与好友推荐打造好歌单。", "featured", "云", "#d43c33", 2, 21, 1950),
		mkSite(31, 12, "4399小游戏", "https://www.4399.com/", "4399小游戏大全包含连连看、双人小游戏与热门 H5 在线小游戏，即点即玩。", "featured", "43", "#73d13d", 1, 19, 1820),
		func() Site {
			s := mkSite(32, 10, "抖音直播", "https://www.douyin.com/", "帮助大众用户表达自我、记录美好生活的短视频与高清直播分享平台。", "featured", "抖", "#1f1f1f", 2, 25, 2240)
			s.ShowIconInCat = true
			return s
		}(),
		mkSite(33, 6, "今日头条", "https://www.toutiao.com/", "通用信息平台，致力于连接人与信息，让优质丰富的资讯精准高效分发。", "featured", "头", "#e62129", 1, 18, 1690),
		mkSite(34, 16, "腾讯视频", "https://v.qq.com/", "提供最新热门电视剧、电影、综艺、动漫、纪录片等高清正版视频内容。", "featured", "腾", "#ff9900", 1, 20, 1840),
		mkSite(35, 19, "QQ音乐", "https://y.qq.com/", "腾讯公司推出的网络音乐服务产品，海量正版音乐在线试听与无损品质播放。", "featured", "Q", "#31c27c", 1, 19, 1760),

		// ===== 榜单核心站点与 20 大分类完整索引站点 =====
		mkSite(192, 1, "小雨资源网", "https://www.xiaoyuziyuan.com/", "小雨资源网每天为大家更新各种实用技术教程、最新活动资讯、网络趣事与实用软件资源。", "normal", "雨", "#20c4ab", 11, 146, 5120),
		mkSite(193, 1, "DVD资源网", "https://www.dvdziyuan.com/", "聚焦精选软件与常用技术文档分享，分类清晰、访问快捷。", "normal", "D", "#1890ff", 8, 98, 3890),
		mkSite(140, 1, "小高网", "https://www.xiaogaowang.com/", "实用软件、技术经验与活动线报每日汇总分享。", "normal", "高", "#fa8c16", 5, 76, 2940),
		mkSite(200, 1, "678辅助网", "https://www.678fuzhu.com/", "集合实用桌面效率工具与系统优化教程。", "normal", "67", "#722ed1", 4, 64, 2410),
		mkSite(213, 1, "技术爱好者", "https://www.jishuaih.com/", "面向极客与开发者的技术文章、建站教程与工具分享社区。", "normal", "JS", "#13c2c2", 4, 59, 2320),
		mkSite(210, 1, "爱收集资源网", "https://www.aishouji.com/", "爱收集资源网每天更新大量原创技术教程、线报活动、实用软件等精品内容。", "normal", "集", "#eb2f96", 3, 52, 2110),
		mkSite(211, 1, "黑域基地", "https://www.hybase.com/", "黑域基地是一个只收录良心软件的栖息之地，提供最新纯净软件与优秀实用工具。", "normal", "黑", "#334155", 3, 48, 1980),

		// 2 权益
		mkSite(121, 2, "蜜蜂汇云", "https://www.mifenghuiyun.com/", "数字权益与生活优惠聚合服务平台。", "normal", "蜂", "#faad14", 2, 31, 1480),
		mkSite(123, 2, "闲赚侠", "https://www.xianzhuanxia.com/", "优惠券与实用任务权益信息聚合站点。", "normal", "侠", "#fa541c", 2, 29, 1360),
		mkSite(124, 2, "客客帮", "https://www.kekebang.com/", "面向站长与商家的线上权益协作与推广平台。", "normal", "客", "#1890ff", 2, 26, 1290),
		mkSite(122, 2, "小皮权益", "https://www.xiaopiquanyi.com/", "提供多品类会员卡券与数字权益直充查询。", "normal", "皮", "#20c4ab", 3, 47, 2080),
		mkSite(125, 2, "乐辰数卡", "https://www.lechenshuka.com/", "数字卡密与生活权益货源对接平台。", "normal", "乐", "#52c41a", 1, 22, 1180),

		// 3 个性
		mkSite(212, 3, "美桌网", "https://www.win4000.com/", "高清壁纸、电脑桌面、头像与精选视觉图库。", "normal", "美", "#ff7a45", 3, 44, 2050),
		mkSite(214, 3, "周公解梦", "https://www.zgjm.org/", "传统文化梦境解析与生活百科查询站点。", "normal", "梦", "#722ed1", 1, 19, 1120),
		mkSite(215, 3, "梦幻炎黄", "https://www.mhyh.com/", "个性签名、网名与头像专题创意站点。", "normal", "炎", "#fa8c16", 1, 17, 1040),
		mkSite(216, 3, "堆糖社区", "https://www.duitang.com/", "美好生活研究所，汇聚海量高清头像、壁纸与手工灵感。", "normal", "堆", "#ff4d4f", 2, 28, 1610),
		mkSite(217, 3, "爱Q个性网", "https://www.iqgexing.com/", "QQ个性签名、头像、分组与空间装扮素材汇总。", "normal", "个", "#13c2c2", 1, 21, 1230),

		// 4 导航
		mkSite(255, 4, "百宝导航网", "https://www.baibaodh.com/", "精选全网常用网站、效率工具与资源入口导航。", "normal", "百", "#20c4ab", 6, 68, 2860),
		mkSite(253, 4, "卡券货源网", "https://www.kaquanhuoyuan.com/", "权益卡券与数字渠道精选导航索引。", "normal", "卡", "#fa541c", 3, 49, 2150),
		mkSite(256, 4, "卡券集市", "https://www.kaquanjishi.com/", "聚合各类数字生活服务与优惠导航入口。", "normal", "市", "#1890ff", 2, 27, 1340),
		mkSite(257, 4, "西瓜导航", "https://www.xiguadh.com/", "清爽简约的综合网址与娱乐工具导航。", "normal", "瓜", "#52c41a", 1, 23, 1210),
		mkSite(258, 4, "极光导航", "https://www.jiguangdh.com/", "面向极客与互联网从业者的精选书签导航。", "normal", "极", "#722ed1", 1, 25, 1280),

		// 5 下载
		mkSite(301, 5, "刀客源码", "https://www.dkewl.com/", "网站源码、主题模板与建站素材下载分享站。", "normal", "源", "#1890ff", 2, 34, 1790),
		mkSite(302, 5, "西西软件园", "https://www.cr173.com/", "老牌电脑软件、移动应用与教程综合下载站。", "normal", "西", "#20c4ab", 2, 32, 1740),
		mkSite(303, 5, "当游网", "https://www.3h3.com/", "单机游戏补丁、工具与应用软件下载平台。", "normal", "当", "#fa8c16", 1, 21, 1260),
		mkSite(304, 5, "起点软件园", "https://www.cncrk.com/", "绿色软件、系统工具与装机必备软件下载。", "normal", "起", "#52c41a", 1, 19, 1180),
		mkSite(305, 5, "360软件", "https://baoku.360.cn/", "360软件宝库，安全检测的正版桌面软件下载中心。", "normal", "36", "#18b566", 1, 22, 1320),

		// 6 新闻
		mkSite(311, 6, "网易新闻", "https://news.163.com/", "有态度的新闻门户，覆盖科技、财经、体育与社会热点。", "normal", "网", "#d9363e", 2, 26, 1590),
		mkSite(312, 6, "环球网", "https://www.huanqiu.com/", "全球视野的国际新闻与深度时政资讯平台。", "normal", "环", "#1d39c4", 1, 20, 1290),
		mkSite(313, 6, "中华网", "https://www.china.com/", "综合新闻资讯门户，涵盖军事、科技与财经报道。", "normal", "华", "#cf1322", 1, 18, 1180),
		mkSite(314, 6, "央广网", "https://www.cnr.cn/", "权威声音媒体新闻门户，实时发布国内外权威资讯。", "normal", "央", "#c41d7f", 1, 19, 1220),

		// 7 论坛
		mkSite(321, 7, "大佬论坛", "https://www.dalao.net/", "站长交流、建站运维与互联网技术分享论坛。", "normal", "佬", "#20c4ab", 2, 31, 1680),
		func() Site {
			s := mkSite(322, 7, "CSDN", "https://www.csdn.net/", "专业开发者社区，涵盖技术博客、编程问答与开源项目资料。", "normal", "C", "#fc5531", 3, 41, 2490)
			s.ShowIconInCat = true
			return s
		}(),
		mkSite(323, 7, "富贵论坛", "https://www.fuguiluntan.com/", "综合资源交流与互联网经验分享社区。", "normal", "富", "#faad14", 1, 18, 1090),
		mkSite(324, 7, "飘云阁", "https://www.chinapyg.com/", "资深安全研究与软件技术交流论坛。", "normal", "飘", "#2f54eb", 2, 28, 1620),

		// 8 设计
		mkSite(331, 8, "千图网", "https://www.58pic.com/", "海量设计素材、PSD模板、矢量图与商用海报资源库。", "normal", "千", "#18b566", 2, 29, 1640),
		mkSite(332, 8, "熊猫办公", "https://www.tukuppt.com/", "专业PPT模板、Word简历与Excel财务图表办公素材站。", "normal", "熊", "#ff6a00", 2, 26, 1520),
		mkSite(333, 8, "站酷", "https://www.zcool.com.cn/", "中国设计师互动平台，展示平面、UI、插画与工业设计作品。", "normal", "酷", "#eab308", 2, 30, 1780),
		mkSite(334, 8, "创客贴", "https://www.chuangkit.com/", "极简在线平面设计工具，拖拽式快速出图。", "normal", "创", "#2b6eff", 1, 21, 1260),
		mkSite(335, 8, "标点狗", "https://www.biaodiangou.com/", "创意字体、Logo灵感与品牌视觉参考导航。", "normal", "标", "#722ed1", 1, 17, 1080),

		// 9 AIGC
		mkSite(341, 9, "千问AI", "https://tongyi.aliyun.com/", "通义千问大模型助手，支持长文本分析、编程与内容创作。", "normal", "问", "#6366f1", 3, 38, 2260),
		mkSite(342, 9, "DeepSeek", "https://chat.deepseek.com/", "高性能开源大语言模型对话与代码推理平台。", "normal", "DS", "#3b82f6", 3, 45, 2790),
		mkSite(343, 9, "纳米Work", "https://www.n.cn/", "AI 搜索与智能文档协同办公效率平台。", "normal", "纳", "#10b981", 2, 24, 1410),
		mkSite(344, 9, "元宝AI", "https://yuanbao.tencent.com/", "腾讯出品智能AI助手，融合搜索、文档总结与多场景创作。", "normal", "元", "#06b6d4", 2, 29, 1680),

		// 10 直播
		mkSite(351, 10, "YY直播", "https://www.yy.com/", "全民娱乐直播平台，汇聚音乐、脱口秀与互动才艺。", "normal", "YY", "#faad14", 1, 19, 1210),
		mkSite(352, 10, "花椒直播", "https://www.huajiao.com/", "热门移动端互动娱乐视频直播平台。", "normal", "花", "#ff4d4f", 1, 16, 1050),
		mkSite(353, 10, "快手直播", "https://live.kuaishou.com/", "拥抱每一种生活，覆盖游戏、才艺与生活好物直播。", "normal", "快", "#ff5000", 2, 23, 1420),

		// 11 学习
		mkSite(361, 11, "XD学习网", "https://www.xdxuexi.com/", "编程开发、运维实战与互联网技能课程整理。", "normal", "学", "#20c4ab", 2, 24, 1380),
		mkSite(362, 11, "学堂在线", "https://www.xuetangx.com/", "清华大学发起建立的慕课在线教育平台，汇聚高校精品课程。", "normal", "堂", "#722ed1", 2, 28, 1650),
		mkSite(363, 11, "豆丁网", "https://www.docin.com/", "全球中文社会化阅读与专业文档分享平台。", "normal", "豆", "#1890ff", 1, 20, 1280),
		mkSite(364, 11, "虎课网", "https://huke88.com/", "专注设计与办公软件实战的自学视频教程网站。", "normal", "虎", "#faad14", 1, 22, 1340),
		mkSite(365, 11, "精易论坛", "https://bbs.125.la/", "中文编程技术交流、模块开源与开发教程社区。", "normal", "精", "#13c2c2", 2, 27, 1590),

		// 12 游戏
		mkSite(371, 12, "962乐游网", "https://www.962.net/", "单机游戏资讯、攻略评测与实用工具下载站。", "normal", "乐", "#52c41a", 1, 18, 1160),
		func() Site {
			s := mkSite(372, 12, "Steam", "https://store.steampowered.com/", "全球领先的PC数字游戏发行与玩家社区平台。", "normal", "ST", "#1b2838", 3, 39, 2560)
			s.ShowIconInCat = true
			return s
		}(),
		mkSite(373, 12, "U号租", "https://www.uhaozu.com/", "热门端游手游账号体验与安全租赁平台。", "normal", "U", "#1890ff", 1, 17, 1120),
		mkSite(374, 12, "山火租号", "https://www.shanhuozuhao.com/", "便捷游戏账号体验服务平台。", "normal", "火", "#fa541c", 1, 15, 980),
		mkSite(375, 12, "爱租号", "https://www.aizuhao.com/", "多品类游戏体验账号服务站。", "normal", "租", "#eb2f96", 1, 16, 1020),

		// 13 购物
		mkSite(381, 13, "闲鱼", "https://www.goofish.com/", "阿里巴巴旗下闲置好物交易与兴趣交流社区。", "normal", "闲", "#eab308", 2, 31, 1860),
		mkSite(382, 13, "返利网", "https://www.fanli.com/", "网购省钱导购与大额优惠券返利平台。", "normal", "返", "#ff4d4f", 1, 20, 1240),
		mkSite(383, 13, "苏宁易购", "https://www.suning.com/", "家电3C与全品类品质电商购物平台。", "normal", "苏", "#faad14", 1, 19, 1220),
		mkSite(384, 13, "1688", "https://www.1688.com/", "全球领先的源头工厂批发采购与B2B电商平台。", "normal", "16", "#ff6a00", 2, 27, 1640),
		mkSite(385, 13, "58同城", "https://www.58.com/", "本地生活分类信息服务平台，覆盖租房、招聘与二手市场。", "normal", "58", "#ff552e", 1, 21, 1310),

		// 14 IDC
		mkSite(391, 14, "轻极云", "https://www.qingjiyun.com/", "高性价比轻量云服务器与高速BGP线路IDC服务商。", "normal", "轻", "#20c4ab", 2, 23, 1320),
		mkSite(392, 14, "西部数码", "https://www.west.cn/", "国内老牌域名注册、虚拟主机与云服务器提供商。", "normal", "西", "#1890ff", 2, 28, 1690),
		mkSite(393, 14, "新网云", "https://www.xinnet.com/", "企业域名、企业邮箱与云主机综合服务平台。", "normal", "新", "#2f54eb", 1, 19, 1180),
		mkSite(394, 14, "京东云", "https://www.jdcloud.com/", "京东科技旗下全栈云计算与数智供应链基础设施。", "normal", "京", "#e1251b", 2, 25, 1490),
		mkSite(395, 14, "联通云", "https://www.cucloud.cn/", "中国联通安全数智云服务平台，覆盖政企算力与云网络。", "normal", "联", "#d4380d", 1, 18, 1140),

		// 15 站长
		mkSite(401, 15, "互站网", "https://www.huzhan.com/", "站长源码、域名、网站与程序交易担保平台。", "normal", "互", "#ff6a00", 2, 32, 1820),
		mkSite(402, 15, "2898", "https://www.2898.com/", "站长友链交易、网站收录与广告联盟信息平台。", "normal", "28", "#1890ff", 2, 26, 1490),
		mkSite(403, 15, "拨测网", "https://www.boce.com/", "多节点网站测速、PING检测、劫持排查与DNS拨测平台。", "normal", "测", "#20c4ab", 2, 29, 1650),
		mkSite(404, 15, "55Links", "https://www.55links.com/", "站长工具与优质站点外链交换导航。", "normal", "55", "#52c41a", 1, 17, 1080),
		mkSite(405, 15, "桔子SEO", "https://seo.juziseo.com/", "老域名历史记录、建站快照与SEO数据分析工具。", "normal", "桔", "#fa8c16", 2, 27, 1540),

		// 16 影视
		mkSite(411, 16, "360影视", "https://www.360kan.com/", "聚合全网正版电影、电视剧、综艺与动漫的高清影视大全。", "normal", "影", "#18b566", 1, 19, 1210),
		mkSite(412, 16, "PP视频", "https://www.pptv.com/", "高清影视、热门剧集与体育赛事在线视频平台。", "normal", "PP", "#1890ff", 1, 17, 1080),
		mkSite(413, 16, "hao123影视", "https://v.hao123.baidu.com/", "精选热播影视剧排行榜与正版观影导航。", "normal", "视", "#13c2c2", 1, 16, 1040),
		mkSite(414, 16, "1905电影", "https://www.1905.com/", "电影频道官方新媒体平台，提供海量经典正版电影在线观看。", "normal", "19", "#d9363e", 2, 24, 1460),

		// 17 小说
		mkSite(421, 17, "天方听书", "https://www.tingbook.com/", "有声小说、评书相声与精品播客听书平台。", "normal", "听", "#fa8c16", 1, 18, 1140),
		mkSite(422, 17, "17K小说网", "https://www.17k.com/", "原创网络文学阅读平台，海量都市、玄幻与科幻连载作品。", "normal", "17", "#ff4d4f", 1, 20, 1260),
		mkSite(423, 17, "网易云阅读", "https://yuedu.163.com/", "品质电子书、原创小说与出版图书数字阅读平台。", "normal", "阅", "#d43c33", 1, 19, 1210),
		mkSite(424, 17, "起点女生网", "https://www.qdmm.com/", "阅文集团旗下优质女性原创文学创作与阅读平台。", "normal", "起", "#eb2f96", 1, 17, 1090),
		mkSite(425, 17, "潇湘书院", "https://www.xxsy.net/", "知名原创言情小说与网络文学连载网站。", "normal", "潇", "#ff7a45", 1, 18, 1150),

		// 18 动漫
		mkSite(431, 18, "我爱漫画", "https://www.52mh.com/", "热门连载漫画与国漫新作精选阅读导航。", "normal", "漫", "#ff7a45", 1, 17, 1080),
		mkSite(432, 18, "极速漫画", "https://www.1kkk.com/", "快速更新的高清漫画在线阅读站。", "normal", "极", "#fa541c", 1, 18, 1140),
		mkSite(433, 18, "二次元漫画", "https://www.2cymh.com/", "二次元插画、番剧资讯与漫画社区。", "normal", "二", "#722ed1", 1, 15, 980),
		mkSite(434, 18, "AcFun", "https://www.acfun.cn/", "国内弹幕视频发源地之一，专注硬核二次元与番剧社区。", "normal", "AC", "#fd4c5d", 2, 25, 1520),

		// 19 音乐
		mkSite(441, 19, "全民K歌", "https://kg.qq.com/", "熟人社交K歌应用，提供高品质伴奏与在线合唱互动。", "normal", "K", "#ff4d4f", 1, 18, 1150),
		mkSite(442, 19, "咪咕音乐", "https://music.migu.cn/", "中国移动旗下正版高清音乐与演出直播平台。", "normal", "咪", "#eb2f96", 1, 19, 1210),
		mkSite(443, 19, "豆瓣音乐", "https://music.douban.com/", "独立音乐人、专辑评分与乐评交流社区。", "normal", "豆", "#00b51d", 1, 21, 1340),
		mkSite(444, 19, "千千音乐", "https://music.91q.com/", "太合音乐旗下正版在线音乐试听与歌单平台。", "normal", "千", "#1890ff", 1, 16, 1060),
		mkSite(445, 19, "酷我音乐", "https://www.kuwo.cn/", "无损音质在线听歌、有声电台与车载音乐平台。", "normal", "酷", "#faad14", 1, 20, 1290),

		// 20 其他
		func() Site {
			s := mkSite(451, 20, "爱企查", "https://aiqicha.baidu.com/", "百度旗下企业信用查询工具，一站式查询工商、股权与风险信息。", "normal", "企", "#1677ff", 2, 29, 1740)
			s.ShowIconInCat = true
			return s
		}(),
		mkSite(452, 20, "蓝奏云", "https://www.lanzou.com/", "轻量高速个人网盘，专注小文件分享与免登录极速下载。", "normal", "蓝", "#1890ff", 2, 33, 1960),
		mkSite(453, 20, "天眼查", "https://www.tianyancha.com/", "商业查询平台，提供全国企业工商信息与关系图谱检索。", "normal", "眼", "#0084ff", 2, 26, 1580),
		mkSite(454, 20, "易车", "https://www.yiche.com/", "专业汽车报价、评测视频与选车对比平台。", "normal", "易", "#2563eb", 1, 17, 1120),
	}

	softwares := []SoftwareItem{
		{ID: 323, Name: "QQ邮箱", Date: "08-27", FullTime: "2026-08-27 10:15:00", IconBg: "#f5b400", IconType: "mail", Version: "v6.8.2", Size: "48.6 MB", Desc: "腾讯官方高效邮件客户端，支持多账号聚合管理、超大附件中转站、日历提醒与垃圾邮件智能拦截。", DownloadURL: "https://mail.qq.com/", Views: 1842},
		{ID: 322, Name: "哔哩哔哩", Date: "08-27", FullTime: "2026-08-27 10:10:00", IconBg: "#f45a8d", IconType: "bili", Version: "v1.16.4", Size: "112.4 MB", Desc: "B站桌面高清客户端，支持 4K/杜比画质播放、弹幕交互、离线缓存与学习课程合集连播。", DownloadURL: "https://app.bilibili.com/", Views: 2630},
		{ID: 321, Name: "Steam", Date: "08-27", FullTime: "2026-08-27 09:58:00", IconBg: "#1b5886", IconType: "steam", Version: "v3.6.9", Size: "89.2 MB", Desc: "全球主流数字游戏发行平台客户端，支持云存档、创意工坊模组、远程同乐与高速 CDN 下载。", DownloadURL: "https://store.steampowered.com/about/", Views: 2195},
		{ID: 320, Name: "斗鱼直播", Date: "08-27", FullTime: "2026-08-27 09:42:00", IconBg: "#ff7700", IconType: "douyu", Version: "v8.7.5", Size: "74.1 MB", Desc: "高清电竞与娱乐直播 PC 客户端，支持蓝光低延迟画质、多窗口同看及赛事回放。", DownloadURL: "https://www.douyu.com/client", Views: 1420},
		{ID: 319, Name: "网易云", Date: "08-27", FullTime: "2026-08-27 09:30:00", IconBg: "#e60026", IconType: "music", Version: "v3.1.8", Size: "96.5 MB", Desc: "网易云音乐桌面端，提供无损音质试听、桌面歌词、每日精准推荐歌单及播客电台。", DownloadURL: "https://music.163.com/#/download", Views: 1988},
		{ID: 61, Name: "爱奇艺", Date: "08-23", FullTime: "2026-08-23 16:20:00", IconBg: "#00be06", IconType: "iqiyi", Version: "v11.8.0", Size: "105.0 MB", Desc: "爱奇艺高清桌面客户端，支持帧绮映画画质、跳过片头片尾、热播剧集追更与多端记录同步。", DownloadURL: "https://app.iqiyi.com/", Views: 1516},
	}

	articles := []Article{
		{ID: 501, Kind: 3, Badge: "第三方", SourceName: "爱Q生活网", Title: "伯希和冲锋衣+白象拌面组合立减实用凑单攻略", Date: "12/11", FullTime: "2026-12-11", IsNew: true, Summary: "整理跨店满减与隐藏品类券叠加技巧，实测一步到位省去比价时间。", Content: "1. 先领取品类满减券与店铺会员礼金；\n2. 将主商品与凑单副商品同时加入购物车结算；\n3. 核对实付金额与赠品清单，确认优惠生效后再提交订单。", Views: 642},
		{ID: 502, Kind: 3, Badge: "第三方", SourceName: "爱Q生活网", Title: "亲测5.61元支付宝无门槛消费红包领取路径汇总", Date: "12/11", FullTime: "2026-12-11", IsNew: true, Summary: "每日签到及精选活动页可叠加小额无门槛消费抵扣券。", Content: "打开支付宝首页搜索活动关键词进入签到页，连续签到可解锁翻倍无门槛实体店消费红包，有效期 3 天。", Views: 815},
		{ID: 503, Kind: 3, Badge: "第三方", SourceName: "活动资讯网", Title: "南网在线指尖营战 抽1-10元电费满减券教程", Date: "12/10", FullTime: "2026-12-10", IsNew: false, Summary: "参与活动答题或签到即可抽取家庭电费立减券。", Content: "进入南网在线官方入口，在热门活动栏参与互动任务，领取的电费券可在缴纳月度电费时自动抵扣。", Views: 423},
		{ID: 504, Kind: 3, Badge: "第三方", SourceName: "QQ业务乐园", Title: "电池大师(Battery Guru)专业版功耗监测设置指南", Date: "12/10", FullTime: "2026-12-10", IsNew: false, Summary: "精准统计安卓设备充放电电流、电池健康度与后台唤醒统计。", Content: "安装后开启充电温度阈值提醒（建议 40℃）与 80% 充电上限提示，可显著延缓锂电池循环容量衰减。", Views: 519},
		{ID: 505, Kind: 3, Badge: "第三方", SourceName: "小刀娱乐网", Title: "值得收藏的好看动漫头像与4K桌面壁纸合集分享", Date: "12/10", FullTime: "2026-12-10", IsNew: false, Summary: "精选清爽二次元与赛博极简风高分辨率壁纸资源。", Content: "本合集按 16:9 桌面端与 9:16 移动端完成分类裁切，均保持原图无损压缩，可直接用于社交头像与电脑壁纸。", Views: 374},
		{ID: 506, Kind: 3, Badge: "第三方", SourceName: "QQ技术网", Title: "人一辈子，最该联系的实用效率书签清单整理", Date: "12/10", FullTime: "2026-12-10", IsNew: false, Summary: "从文档转换、在线修图到开发者 API 调试工具一站配齐。", Content: "高频使用的工具不必反复搜索，将常用工具归档至技术导航站或浏览器书签栏，每天至少节省 15 分钟检索成本。", Views: 318},
		{ID: 507, Kind: 3, Badge: "第三方", SourceName: "爱Q生活网", Title: "安徽福彩答题抽随机微信立减金参与步骤实录", Date: "12/10", FullTime: "2026-12-10", IsNew: false, Summary: "完成 3 道科普问答即可参与抽奖，奖品实时到账卡包。", Content: "进入官方公众号菜单栏答题入口，答对全部题目即可获得一次抽奖机会，每日限参与一次。", Views: 295},
		{ID: 508, Kind: 3, Badge: "第三方", SourceName: "QQ资源网", Title: "移动随心选好礼领3-10GB通用流量与视频会员", Date: "12/10", FullTime: "2026-12-10", IsNew: false, Summary: "网龄达标用户可按月免费领取一次随心选权益包。", Content: "登录中国移动 App 搜索「网龄礼」，在权益列表中按需选择流量包或热门视频网站周卡即可生效。", Views: 467},
		{ID: 509, Kind: 3, Badge: "第三方", SourceName: "QQ业务乐园", Title: "渤海银行入冬送暖意集卡领微信立减金攻略", Date: "12/10", FullTime: "2026-12-10", IsNew: false, Summary: "完成浏览与分享任务集齐卡片兑换支付立减金。", Content: "活动期间每日可免费抽取 2 张主题卡片，集齐 4 张不同卡片即可合成礼包，数量有限先到先得。", Views: 289},
		{ID: 510, Kind: 3, Badge: "第三方", SourceName: "爱Q生活网", Title: "亲测10.52元秒到 平安口袋银行月度活动汇总", Date: "12/10", FullTime: "2026-12-10", IsNew: false, Summary: "整理月度签到、转账任务与还款立减叠加玩法。", Content: "依次完成每月基础任务，奖励金可直接提现或抵扣信用卡账单，适合日常顺手打卡。", Views: 512},

		{ID: 601, Kind: 1, Badge: "新鲜趣事", SourceName: "活动资讯网", Title: "头像女生冷艳霸气 好看的高质感女生头像合集", Date: "09/13", FullTime: "2026-09-13 20:11:42", CoverClass: "cover-bg-1", CoverLabel: "冷艳氛围", Summary: "精选高辨识度冷艳风格头像，适配主流社交平台圆形与方形裁切。", Content: "精选 20 组高质感冷艳氛围感女生头像，光影柔和、主体居中，在深色与浅色聊天界面下都具备极佳清晰度。", Views: 1320},
		{ID: 602, Kind: 1, Badge: "新鲜趣事", SourceName: "活动资讯网", Title: "很高清又很美好的优质女生头像 简单耐看真人风", Date: "08/31", FullTime: "2026-08-31 20:30:35", CoverClass: "cover-bg-2", CoverLabel: "清透自然", Summary: "自然光线下干净耐看的日常人像精选，清爽不过时。", Content: "一组以自然日光与简约构图为主的优质高清头像，色调温和通透，适合微信、QQ 与小红书主页展示。", Views: 1185},
		{ID: 603, Kind: 1, Badge: "新鲜趣事", SourceName: "活动资讯网", Title: "一组很优质的好看女生头像 美好生活灵感图鉴", Date: "08/28", FullTime: "2026-08-28 00:14:48", CoverClass: "cover-bg-3", CoverLabel: "日常灵感", Summary: "记录松弛感日常的氛围构图，温暖有故事感。", Content: "结合室内暖光与极简留白构图，整套图片色彩克制耐看，非常适合当作个人名片或动态封面使用。", Views: 964},
		{ID: 604, Kind: 1, Badge: "新鲜趣事", SourceName: "活动资讯网", Title: "很经典的高清版优质二次元头像 可爱治愈系画风", Date: "08/27", FullTime: "2026-08-27 09:49:35", CoverClass: "cover-bg-4", CoverLabel: "治愈插画", Summary: "线条精致的黑白与淡彩二次元插画头像合集。", Content: "收录多张高分辨率二次元线稿与清新手绘头像，无水印、边缘锐利，适合二次元社区与论坛使用。", Views: 1092},
		{ID: 605, Kind: 1, Badge: "技术导航", SourceName: "技术导航", Title: "大模型算力成本再探底：国产算力集群推理优化解析", Date: "08/27", FullTime: "2026-08-27 01:57:09", CoverClass: "cover-bg-5", CoverLabel: "AI 算力", Summary: "深度拆解 MoE 架构量化与批处理调度如何将推理单价压缩至全新水位。", Content: "通过 FP8 混合精度推理、KV Cache 分页复用与算子融合优化，大模型在高并发场景下的单位 Token 算力成本持续下降，加速了开发者应用落地。", Views: 2480},
		{ID: 606, Kind: 1, Badge: "技术导航", SourceName: "技术导航", Title: "秋季新品发布会前瞻：折叠屏形态与端侧 AI 升级亮点", Date: "08/27", FullTime: "2026-08-27 01:36:09", CoverClass: "cover-bg-6", CoverLabel: "数码前瞻", Summary: "盘点新一代旗舰芯片、轻薄铰链工艺与系统级端侧智能交互新特性。", Content: "今年秋季硬件发布季聚焦超薄折叠形态、更长续航电池技术以及全链路本地 AI 语音与图像处理能力，生态协同体验迎来显著跃升。", Views: 2150},
	}

	tools := []ToolItem{
		{ID: "cfhezi", Name: "活动助手", ShortName: "活动助手", URL: "https://www.cfhezi.com/", Desc: "CF活动助手网页版工具，无需下载软件 扫码一键领取所有活动道具!"},
		{ID: "dh6", Name: "网址压缩", ShortName: "网址压缩", URL: "http://dh6.ink/", Desc: "dh6.ink是互联网上第一家具有UI设计师的短连接网站功能最稳定、最安全、最快速的短网址服务，帮您把冗长的URL地址缩短成8个字符以内的短网址。"},
		{ID: "uupoop", Name: "在线PS", ShortName: "在线PS", URL: "http://www.uupoop.com/", Desc: "ps, ps在线图片编辑器是一个专业的在线ps照片处理软件。绿色免安装,直接在您的浏览器上用它修正,调整和美化您的图像。"},
		{ID: "yhq", Name: "优惠券", ShortName: "优惠券", URL: "http://www.1fqw.com/", Desc: "优惠券折扣直播第一站！每天更新千款，纯人工筛选验货，限时限量特卖，全场1折包邮！"},
		{ID: "vip", Name: "影视解析", ShortName: "影视解析", URL: "http://www.5ifxw.com/vip/", Desc: "为广大网友提供优酷VIP解析，爱奇艺VIP解析，腾讯VIP解析，乐视VIP解析，芒果VIP解析等解析服务，让你省去购买视频VIP费用，欢迎大家收藏本站，并将她介绍给您的朋友"},
		{ID: "pubg", Name: "战绩查询", ShortName: "战绩查询", URL: "http://pubg.ali213.net/", Desc: "绝地求生大逃杀战绩查询,可中文查询你的绝地求生大逃杀战绩数据，输入你的游戏昵称，STEAM账号即可查询绝地求生大逃杀战绩。查看你的绝地求生大逃杀战绩数据，浏览绝地求生大逃杀排行榜，查找游戏数据！来看看你的数据是多少？"},
		{ID: "sojson", Name: "GET测试", ShortName: "GET测试", URL: "https://www.sojson.com/httpRequest/", Desc: "支持跨域，提供在线HTTP请求模拟器，支持请求类型有POST、GET、DELETE、PUT、UPDATE请求，soJSON在线解析。"},
		{ID: "banner", Name: "广告制作", ShortName: "广告制作", URL: "https://www.zhaoxi.net/banner/", Desc: "免费动态banner图片在线生成,每日更新免费banner在线制作和条幅图片设计模板!"},
		{ID: "zbt", Name: "装逼图", ShortName: "装逼图", URL: "http://zb.yuanrenbang.com/", Desc: "在线免费生成各种装逼图片,举牌生成,装逼神器,装逼在线生成器"},
		{ID: "habo", Name: "病毒分析", ShortName: "病毒分析", URL: "https://habo.qq.com/", Desc: "“腾讯反病毒实验室”自主研发的安全辅助平台。用户可以通过简单的操作，上传样本并得知样本的基本信息、可能产生的行为、安全等级等等信息，从而更便捷地识别恶意文件"},
		{ID: "aizhan", Name: "权重查询", ShortName: "权重查询", URL: "https://baidurank.aizhan.com/", Desc: "爱站网百度权重查询提供最专业的百度流量分析、查询站长工具站"},
		{ID: "biaobai", Name: "在线表白", ShortName: "在线表白", URL: "http://www.51bbw.cn/", Desc: "我要表白网提供表白网页在线制作,情侣头像表白图片生成,表白视频定制,还有分享来自全球的浪漫表白求婚创意跟热门情感视频文字,总之你想要的全都在这里！"},
		{ID: "speed", Name: "电信宽带测速", ShortName: "宽带测速", URL: "http://netreport.sh.189.cn/speed/main.html", Desc: "宽带测速平台采用工信部验证测速标准，为ADSL宽带、光纤宽带用户提供精准的在线网络测速、下载测速、网页测速等宽带测速服务。"},
		{ID: "bccto", Name: "临时邮箱", ShortName: "临时邮箱", URL: "http://www.bccto.me/", Desc: "临时邮箱、10分钟邮箱、十分钟邮箱、临时邮、临时Email、快速注册Email、自动刷新接收！"},
		{ID: "cli", Name: "二维码生成", ShortName: "二维码", URL: "https://cli.im/", Desc: "草料二维码是国内专业的二维码服务提供商，提供二维码生成，美化，印制，管理，统计等服务，帮助企业通过二维码展示信息并采集线下数据，提升营销和管理效率。"},
		{ID: "ip138", Name: "IP地址查询", ShortName: "IP查询", URL: "http://ip138.com/", Desc: "ip,IP查询,IP地址查询,ip138"},
		{ID: "webscan", Name: "网站安全检测", ShortName: "安全检测", URL: "http://webscan.360.cn/", Desc: "360网站安全检测，是360旗下的网站安全平台，为站长免费提供了网站漏洞检测、网站漏洞修复、网站后门检测、木马查杀，网址安全查询等服务"},
		{ID: "meitu", Name: "在线美图秀秀", ShortName: "美图秀秀", URL: "http://xiuxiu.web.meitu.com/main.html", Desc: "美图秀秀网页版是美图秀秀图片处理软件的在线版，简单易用，功能强大，海量的饰品、边框、场景素材以及独有图片特效可以使您的图片获得绝妙的效果。"},
		{ID: "kuaidi", Name: "快递查询", ShortName: "快递查询", URL: "http://www.kuaidi100.com/", Desc: "一站式快递服务平台，提供超800家快递查询及网点、电话查询；提供免费快递查询API接口，为您搜索周边优质快递员；支持在线寄快递、在线支付。"},
		{ID: "qqjx", Name: "QQ号码测吉凶", ShortName: "QQ吉凶", URL: "http://life.httpcn.com/qq_jx.asp", Desc: "QQ号码是网友每天交流的聊天工具，汉程网QQ号码测吉凶，唯一可以结合八字进行QQ号码吉凶预测，并分析测试吉祥QQ号码、吉祥QQ网名、吉祥QQ皮肤等选择建议。"},
		{ID: "best114", Name: "114百事通", ShortName: "114百事通", URL: "http://www.114best.com/", Desc: "本站原创的电话号码归属地查询功能，可以通过输入固定座机电话号码，查询到该号码所在的地理位置，最精确可以到村镇；还可查询中国移动、联通和电信的所有手机号段的归属地；同时还有功能强大的IP反查域名工具，通过IP地址查询同一IP的服务器上有哪些网站，及网站名称"},
		{ID: "fanyi", Name: "英文翻译", ShortName: "英文翻译", URL: "http://fanyi.baidu.com/", Desc: "百度翻译提供即时免费的多语种文本翻译和网页翻译服务，支持中、英、日、韩、泰、法、西、德等28种热门语言互译，覆盖756个翻译方向。"},
		{ID: "idsearch", Name: "身份证查询", ShortName: "身份证查", URL: "http://qq.ip138.com/idsearch/", Desc: "ip138身份证号码查询系统提供身份证号码查询,身份证查询系统,身份证号码和姓名,居民身份证号码大全,验证身份证真实性和照片对比。"},
		{ID: "map", Name: "百度地图", ShortName: "百度地图", URL: "http://map.baidu.com", Desc: "景区热力图,景区人流图,景区人多不多,人群分布热力图,景区拥挤指数,春节拥挤指数,热力地图,地铁线路,地铁专题,地铁方案,地铁票价,地铁时间,地铁换乘"},
		{ID: "huafei", Name: "话费充值", ShortName: "话费充值", URL: "http://wt.taobao.com/", Desc: "天猫营业厅,天猫网厅,网上营业厅,阿里通信"},
		{ID: "cmd5", Name: "MD5加密解密", ShortName: "MD5加密", URL: "http://www.cmd5.com/", Desc: "md5,md5解密,md5在线解密,md5免费解密,md5破解,md5在线破解"},
		{ID: "lolbox", Name: "英雄联盟战绩查询", ShortName: "LOL战绩", URL: "http://lolbox.duowan.com/staticPub/v3.1/playerSearch.html", Desc: "lol战绩在线查询欢迎您!热爱生活,享受竞技!大家好,我是小苍！"},
	}

	sites = append(sites, extraSeedSites()...)
	mergeSeedFile("seed_bidianer.json", &categories, &sites)
	mergeSeedFile("seed_daohangtx.json", &categories, &sites)
	mergeSeedFile("seed_qqdhtx.json", &categories, &sites)
	calibrateSiteWeights(sites)
	promoteHighWeightHomeSections(sites)

	friendLinks := []FriendLink{
		{ID: 1, Name: "技术工具网", URL: "https://www.jsdhtx.com/"},
		{ID: 2, Name: "爱Q生活网", URL: "https://www.iqnew.com/"},
		{ID: 3, Name: "技术导航", URL: "/"},
		{ID: 4, Name: "QQ资源网", URL: "https://www.qqziyuan.com/"},
		{ID: 5, Name: "QQ技术网", URL: "https://www.qqjishu.com/"},
	}

	return StoreData{
		SchemaVersion:       currentSchemaVersion,
		Settings:            settings,
		Categories:          categories,
		Sites:               sites,
		Softwares:           softwares,
		Articles:            articles,
		Tools:               tools,
		FriendLinks:         friendLinks,
		CrawlSources:        defaultCrawlSources(),
		ResourceChannels:    defaultResourceChannels(),
		ChannelsInitialized: true,
		AppliedSeedPacks:    []string{seedPackQQDHTX, seedPackActivityChannel},
		BaseToday:           34,
		BaseMonth:           2350,
		BaseTotal:           0,
	}
}

type bidianerSeedFile struct {
	Categories []string           `json:"categories"`
	Sites      []bidianerSeedSite `json:"sites"`
}

type bidianerSeedSite struct {
	Category string `json:"category"`
	Name     string `json:"name"`
	URL      string `json:"url"`
	Desc     string `json:"desc"`
	Clicks   int    `json:"clicks"`
}

func mergeSeedFile(fileName string, categories *[]Category, sites *[]Site) {
	raw, err := embeddedFS.ReadFile(fileName)
	if err != nil {
		return
	}
	var seed bidianerSeedFile
	if err := json.Unmarshal(raw, &seed); err != nil {
		return
	}

	catIDByName := make(map[string]int, len(*categories)+len(seed.Categories))
	maxCatID := 0
	for _, c := range *categories {
		catIDByName[c.Name] = c.ID
		if c.ID > maxCatID {
			maxCatID = c.ID
		}
	}
	ensureCat := func(name string) int {
		name = strings.TrimSpace(name)
		if name == "" {
			name = "其他"
		}
		if id, ok := catIDByName[name]; ok {
			return id
		}
		maxCatID++
		*categories = append(*categories, Category{ID: maxCatID, Name: name})
		catIDByName[name] = maxCatID
		return maxCatID
	}
	for _, cname := range seed.Categories {
		ensureCat(cname)
	}

	existingHosts := make(map[string]bool, len(*sites)+len(seed.Sites))
	maxSiteID := 0
	for _, s := range *sites {
		if s.ID > maxSiteID {
			maxSiteID = s.ID
		}
		existingHosts[strings.ToLower(hostFromURL(s.URL))] = true
	}

	palette := []string{"#20c4ab", "#1890ff", "#ff7a45", "#722ed1", "#13c2c2", "#eb2f96", "#2f54eb", "#52c41a", "#fa8c16"}
	for _, item := range seed.Sites {
		if !isSafeHTTPURL(item.URL) {
			continue
		}
		h := strings.ToLower(hostFromURL(item.URL))
		if h == "" || existingHosts[h] {
			continue
		}
		existingHosts[h] = true
		catID := ensureCat(item.Category)
		maxSiteID++

		runes := []rune(strings.TrimSpace(item.Name))
		iconText := "站"
		if len(runes) > 0 {
			iconText = string(runes[:1])
		}
		bg := palette[catID%len(palette)]
		totalClicks := item.Clicks
		if totalClicks < 80 {
			totalClicks = 80 + (maxSiteID % 240)
		}
		monthClicks := maxInt(10, totalClicks/12)
		todayClicks := maxInt(1, totalClicks/180)
		if todayClicks > 25 {
			todayClicks = 25
		}

		s := mkSite(maxSiteID, catID, strings.TrimSpace(item.Name), strings.TrimSpace(item.URL), strings.TrimSpace(item.Desc), "normal", iconText, bg, todayClicks, monthClicks, totalClicks)
		*sites = append(*sites, s)
	}
}
