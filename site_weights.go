package main

import (
	"net/url"
	"sort"
	"strings"
)

type weightTriple struct {
	BR int
	SR int
	PR int
}

// exactHostWeights 精确主机名权威权重表（BR=百度权重, SR=搜狗权重, PR=谷歌权重）
var exactHostWeights = map[string]weightTriple{
	// BR 10 顶级国民/全球流量平台
	"www.baidu.com":       {10, 10, 9},
	"www.qq.com":          {10, 10, 9},
	"www.taobao.com":      {10, 10, 8},
	"www.tmall.com":       {10, 9, 8},
	"www.jd.com":          {10, 10, 8},
	"www.bilibili.com":    {10, 9, 8},
	"www.zhihu.com":       {10, 9, 8},
	"www.douyin.com":      {10, 9, 8},
	"weibo.com":           {10, 9, 8},
	"www.weibo.com":       {10, 9, 8},
	"www.xiaohongshu.com": {10, 9, 8},
	"github.com":          {10, 9, 10},
	"www.aliyun.com":      {10, 9, 8},
	"cloud.tencent.com":   {10, 9, 8},
	"www.163.com":         {10, 9, 8},
	"www.sina.com.cn":     {10, 9, 8},
	"www.sohu.com":        {10, 9, 8},
	"www.toutiao.com":     {10, 9, 8},
	"v.qq.com":            {10, 9, 8},
	"www.iqiyi.com":       {10, 9, 8},
	"www.youku.com":       {10, 9, 8},
	"music.163.com":       {10, 9, 8},
	"y.qq.com":            {10, 9, 8},
	"www.douban.com":      {10, 9, 8},
	"www.csdn.net":        {10, 9, 8},
	"www.pinduoduo.com":   {10, 9, 8},
	"www.meituan.com":     {10, 9, 8},
	"www.apple.com":       {10, 9, 10},
	"www.mi.com":          {10, 9, 8},
	"www.huawei.com":      {10, 9, 9},
	"www.people.com.cn":   {10, 9, 9},
	"www.xinhuanet.com":   {10, 9, 9},
	"www.cctv.com":        {10, 9, 9},
	"www.gov.cn":          {10, 9, 9},
	"www.12306.cn":        {10, 9, 8},

	// BR 9 一线 AI / 开发者 / 垂类头部平台
	"www.doubao.com":        {9, 8, 8},
	"chat.deepseek.com":     {9, 8, 9},
	"www.deepseek.com":      {9, 8, 9},
	"kimi.moonshot.cn":      {9, 8, 8},
	"chatgpt.com":           {9, 8, 10},
	"openai.com":            {9, 8, 10},
	"yiyan.baidu.com":       {9, 8, 8},
	"tongyi.aliyun.com":     {9, 8, 8},
	"chatglm.cn":            {9, 8, 8},
	"juejin.cn":             {9, 8, 8},
	"gitee.com":             {9, 8, 8},
	"www.oschina.net":       {9, 8, 8},
	"segmentfault.com":      {9, 8, 8},
	"stackoverflow.com":     {9, 8, 10},
	"developer.mozilla.org": {9, 8, 10},
	"www.cloudflare.com":    {9, 8, 10},
	"www.huaweicloud.com":   {9, 8, 8},
	"pan.baidu.com":         {9, 9, 8},
	"www.alipan.com":        {9, 8, 8},
	"www.wps.cn":            {9, 9, 8},
	"www.feishu.cn":         {9, 8, 8},
	"www.dingtalk.com":      {9, 8, 8},
	"www.eastmoney.com":     {9, 9, 8},
	"finance.sina.com.cn":   {9, 8, 8},
	"www.zhipin.com":        {9, 8, 8},
	"www.zhaopin.com":       {9, 8, 8},
	"www.51job.com":         {9, 8, 8},
	"www.autohome.com.cn":   {9, 9, 8},
	"www.dongchedi.com":     {9, 8, 7},
	"www.hupu.com":          {9, 8, 8},
	"sports.sina.com.cn":    {9, 8, 8},
	"www.ithome.com":        {9, 8, 8},
	"36kr.com":              {9, 8, 8},
	"www.ifeng.com":         {9, 9, 8},
	"www.thepaper.cn":       {9, 8, 8},
	"store.steampowered.com": {9, 8, 9},
	"www.qidian.com":        {9, 9, 8},
	"weread.qq.com":         {9, 8, 8},
	"www.kugou.com":         {9, 8, 7},
	"www.kuwo.cn":           {9, 8, 7},
	"open.spotify.com":      {9, 7, 9},
	"www.figma.com":         {9, 7, 9},
	"www.canva.cn":          {9, 8, 8},
	"www.iconfont.cn":       {9, 8, 8},
	"www.zcool.com.cn":      {9, 8, 8},
	"www.smzdm.com":         {9, 8, 8},
	"www.goofish.com":       {9, 8, 7},
	"www.1688.com":          {9, 8, 8},
	"www.suning.com":        {9, 8, 7},
	"www.58.com":            {9, 9, 8},
	"www.ctrip.com":         {9, 9, 8},
	"www.dianping.com":      {9, 8, 8},
	"map.baidu.com":         {9, 9, 8},
	"www.amap.com":          {9, 8, 8},
	"mail.qq.com":           {9, 9, 8},
	"mail.163.com":          {9, 9, 8},
	"mail.126.com":          {9, 8, 7},
	"mail.google.com":       {9, 8, 10},
	"www.runoob.com":        {9, 8, 8},
	"leetcode.cn":           {9, 8, 8},
	"www.mgtv.com":          {9, 8, 7},
	"www.douyu.com":         {9, 8, 8},
	"www.huya.com":          {9, 8, 8},
	"www.kuaishou.com":      {9, 8, 8},
	"www.acfun.cn":          {9, 8, 7},
	"ac.qq.com":             {9, 8, 7},

	// BR 7~8 高权重专业站与经典工具社区
	"www.v2ex.com":           {8, 7, 8},
	"www.52pojie.cn":         {8, 8, 7},
	"www.coolapk.com":        {8, 7, 7},
	"www.ghxi.com":           {7, 7, 6},
	"www.appinn.com":         {7, 7, 7},
	"www.aizhan.com":         {8, 8, 7},
	"tool.chinaz.com":        {8, 8, 7},
	"www.jb51.net":           {8, 8, 7},
	"www.bt.cn":              {8, 7, 7},
	"ziyuan.baidu.com":       {8, 8, 8},
	"www.taptap.cn":          {8, 8, 7},
	"www.gamersky.com":       {8, 8, 7},
	"bbs.nga.cn":             {8, 7, 7},
	"www.4399.com":           {8, 8, 7},
	"www.yuque.com":          {8, 8, 8},
	"www.notion.so":          {8, 7, 9},
	"www.weiyun.com":         {8, 8, 7},
	"www.jianguoyun.com":     {7, 7, 7},
	"pan.quark.cn":           {8, 8, 7},
	"www.huaban.com":         {8, 7, 7},
	"unsplash.com":           {8, 7, 9},
	"pixabay.com":            {8, 7, 9},
	"www.pexels.com":         {8, 7, 9},
	"wallhaven.cc":           {7, 6, 8},
	"www.duitang.com":        {7, 7, 7},
	"www.hao123.com":         {8, 8, 8},
	"search.chongbuluo.com":  {7, 6, 7},
	"ai-bot.cn":              {7, 7, 6},
	"metaso.cn":              {8, 7, 7},
	"www.coze.cn":            {8, 7, 7},
	"jimeng.jianying.com":    {8, 7, 7},
	"www.hexun.com":          {8, 8, 8},
	"www.yicai.com":          {8, 8, 8},
	"www.caixin.com":         {8, 8, 8},
	"www.lagou.com":          {8, 8, 7},
	"www.liepin.com":         {8, 8, 7},
	"www.pcauto.com.cn":      {8, 8, 7},
	"www.lianjia.com":        {8, 8, 8},
	"www.anjuke.com":         {8, 8, 7},
	"www.kuaidi100.com":      {8, 8, 7},
	"www.weather.com.cn":     {8, 8, 8},
	"www.ele.me":             {8, 8, 7},
	"www.mafengwo.cn":        {8, 8, 8},
	"www.xiachufang.com":     {8, 8, 7},
	"www.ximalaya.com":       {8, 8, 8},
	"www.fanqienovel.com":    {8, 7, 7},
	"www.jjwxc.net":          {8, 8, 7},
	"zh.moegirl.org.cn":      {8, 7, 7},
	"bgm.tv":                 {7, 7, 7},
	"www.jdcloud.com":        {8, 7, 7},
	"vercel.com":             {8, 7, 9},
	"military.china.com":     {8, 8, 7},
	"mil.news.sina.com.cn":   {8, 8, 8},
	"www.ccgp.gov.cn":        {8, 8, 8},
	"www.mwr.gov.cn":         {7, 7, 8},
	"www.mohrss.gov.cn":      {8, 8, 8},
	"www.ncss.cn":            {7, 7, 7},
	"www.cantonfair.org.cn":  {7, 7, 8},
	"www.iqnew.com":          {6, 6, 5},
	"www.x6d.com":            {6, 5, 5},
}

var rootDomainWeights = map[string]weightTriple{
	"baidu.com":         {9, 9, 8},
	"qq.com":            {9, 9, 8},
	"taobao.com":        {9, 9, 8},
	"tmall.com":         {9, 8, 8},
	"jd.com":            {9, 9, 8},
	"bilibili.com":      {9, 8, 8},
	"zhihu.com":         {9, 8, 8},
	"douyin.com":        {9, 8, 8},
	"weibo.com":         {9, 8, 8},
	"xiaohongshu.com":   {9, 8, 8},
	"github.com":        {9, 8, 9},
	"aliyun.com":        {9, 8, 8},
	"tencent.com":       {9, 8, 8},
	"163.com":           {9, 8, 8},
	"sina.com.cn":       {9, 8, 8},
	"sohu.com":          {9, 8, 8},
	"toutiao.com":       {9, 8, 8},
	"iqiyi.com":         {9, 8, 8},
	"youku.com":         {9, 8, 8},
	"douban.com":        {9, 8, 8},
	"csdn.net":          {9, 8, 8},
	"pinduoduo.com":     {9, 8, 8},
	"meituan.com":       {9, 8, 8},
	"apple.com":         {9, 8, 9},
	"mi.com":            {8, 8, 8},
	"huawei.com":        {9, 8, 8},
	"people.com.cn":     {9, 8, 8},
	"xinhuanet.com":     {9, 8, 8},
	"cctv.com":          {9, 8, 8},
	"gov.cn":            {8, 8, 8},
	"doubao.com":        {8, 7, 7},
	"deepseek.com":      {8, 7, 8},
	"moonshot.cn":       {8, 7, 7},
	"openai.com":        {8, 7, 9},
	"juejin.cn":         {8, 7, 7},
	"gitee.com":         {8, 7, 7},
	"oschina.net":       {8, 7, 7},
	"stackoverflow.com": {8, 7, 9},
	"mozilla.org":       {8, 7, 9},
	"cloudflare.com":    {8, 7, 9},
	"huaweicloud.com":   {8, 7, 7},
	"alipan.com":        {8, 7, 7},
	"wps.cn":            {8, 8, 7},
	"eastmoney.com":     {8, 8, 7},
	"zhipin.com":        {8, 7, 7},
	"zhaopin.com":       {8, 7, 7},
	"51job.com":         {8, 7, 7},
	"autohome.com.cn":   {8, 8, 7},
	"hupu.com":          {8, 7, 7},
	"ithome.com":        {8, 7, 7},
	"36kr.com":          {8, 7, 7},
	"ifeng.com":         {8, 8, 7},
	"steampowered.com":  {8, 7, 8},
	"qidian.com":        {8, 8, 7},
	"figma.com":         {8, 6, 8},
	"zcool.com.cn":      {8, 7, 7},
	"smzdm.com":         {8, 7, 7},
	"ctrip.com":         {8, 8, 7},
	"amap.com":          {8, 7, 7},
	"google.com":        {9, 8, 10},
	"runoob.com":        {8, 7, 7},
	"leetcode.cn":       {8, 7, 7},
	"52pojie.cn":        {7, 7, 6},
	"chinaz.com":        {7, 7, 6},
	"aizhan.com":        {7, 7, 6},
}

func extractRootDomain(host string) string {
	host = strings.ToLower(strings.TrimSpace(host))
	parts := strings.Split(host, ".")
	if len(parts) < 2 {
		return host
	}
	last2 := parts[len(parts)-2] + "." + parts[len(parts)-1]
	if len(parts) >= 3 && (last2 == "com.cn" || last2 == "net.cn" || last2 == "org.cn" || last2 == "gov.cn" || last2 == "edu.cn") {
		return parts[len(parts)-3] + "." + last2
	}
	return last2
}

func lookupKnownWeight(rawURL string, totalClicks int) weightTriple {
	u, err := url.Parse(strings.TrimSpace(rawURL))
	if err == nil && u.Host != "" {
		host := strings.ToLower(u.Hostname())
		if wt, ok := exactHostWeights[host]; ok {
			return wt
		}
		if wt, ok := exactHostWeights["www."+host]; ok {
			return wt
		}
		root := extractRootDomain(host)
		if wt, ok := rootDomainWeights[root]; ok {
			return wt
		}
		if strings.HasSuffix(host, ".gov.cn") {
			return weightTriple{6, 6, 6}
		}
		if strings.HasSuffix(host, ".edu.cn") {
			return weightTriple{6, 5, 6}
		}
		if strings.HasSuffix(host, ".org.cn") {
			return weightTriple{5, 4, 5}
		}
	}

	switch {
	case totalClicks >= 3000:
		return weightTriple{4, 3, 4}
	case totalClicks >= 1200:
		return weightTriple{3, 2, 3}
	case totalClicks >= 400:
		return weightTriple{2, 2, 2}
	default:
		return weightTriple{1, 1, 1}
	}
}

func siteAuthorityScore(s Site) int {
	clickBonus := s.TotalClicks / 20
	if clickBonus > 400 {
		clickBonus = 400
	}
	return s.BaiduWeight*1000 + s.GoogleWeight*450 + s.SogouWeight*300 + clickBonus
}

func calibrateSiteWeights(sites []Site) bool {
	changed := false
	for i := range sites {
		wt := lookupKnownWeight(sites[i].URL, sites[i].TotalClicks)
		if sites[i].BaiduWeight < wt.BR || (sites[i].SogouWeight == 0 && wt.SR > 0) || (sites[i].GoogleWeight == 0 && wt.PR > 0) {
			if sites[i].BaiduWeight < wt.BR {
				sites[i].BaiduWeight = wt.BR
			}
			if sites[i].SogouWeight < wt.SR {
				sites[i].SogouWeight = wt.SR
			}
			if sites[i].GoogleWeight < wt.PR {
				sites[i].GoogleWeight = wt.PR
			}
			changed = true
		}
	}
	return changed
}

func promoteHighWeightHomeSections(sites []Site) bool {
	if len(sites) == 0 {
		return false
	}
	topSum, topCnt := 0, 0
	for _, s := range sites {
		if s.Section == "top" {
			topSum += s.BaiduWeight
			topCnt++
		}
	}
	// 如果当前 top 区平均百度权重已经 >= 8，说明已优选过或由站长手工调配，不覆盖
	if topCnt >= 6 && topSum >= topCnt*8 {
		return false
	}

	for i := range sites {
		if sites[i].Section == "top" || sites[i].Section == "featured" || sites[i].Section == "quick" {
			sites[i].Section = "normal"
		}
		sites[i].ShowIconInCat = false
	}

	indices := make([]int, len(sites))
	for i := range sites {
		indices[i] = i
	}
	sort.SliceStable(indices, func(a, b int) bool {
		sa := siteAuthorityScore(sites[indices[a]])
		sb := siteAuthorityScore(sites[indices[b]])
		if sa != sb {
			return sa > sb
		}
		return sites[indices[a]].TotalClicks > sites[indices[b]].TotalClicks
	})

	usedRoot := make(map[string]bool)
	picked := make([]int, 0, 53)
	for _, idx := range indices {
		u, err := url.Parse(sites[idx].URL)
		root := sites[idx].Name
		if err == nil && u.Host != "" {
			root = extractRootDomain(u.Hostname())
		}
		if usedRoot[root] {
			continue
		}
		usedRoot[root] = true
		picked = append(picked, idx)
		if len(picked) >= 53 {
			break
		}
	}

	for rank, idx := range picked {
		switch {
		case rank < 10:
			sites[idx].Section = "top"
		case rank < 25:
			sites[idx].Section = "featured"
		default:
			sites[idx].Section = "quick"
		}
	}

	// 每个分类综合权重最高的前 1 个站点在首页分类索引中显示小图标
	catMarked := make(map[int]bool)
	for _, idx := range indices {
		cid := sites[idx].CategoryID
		if !catMarked[cid] {
			sites[idx].ShowIconInCat = true
			catMarked[cid] = true
		}
	}
	return true
}
