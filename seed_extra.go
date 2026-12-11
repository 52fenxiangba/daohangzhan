package main

// extraSeedSites 返回扩容后的高质量活跃站点清单（覆盖 20 大分类，共 155+ 站，总库达 270+ 站）。
func extraSeedSites() []Site {
	return []Site{
		// ===== 首页 7 列「热门名录速达区」精选（Section="quick"，28 站）=====
		mkSite(501, 7, "GitHub", "https://github.com/", "全球最大的开源代码托管与开发者协作社区平台。", "quick", "GH", "#24292f", 14, 188, 9820),
		mkSite(502, 7, "Gitee 码云", "https://gitee.com/", "国内领先的代码托管与开源项目协作开发平台。", "quick", "码", "#c71d23", 9, 132, 6420),
		mkSite(503, 7, "稀土掘金", "https://juejin.cn/", "帮助开发者成长的中文技术社区与前沿技术专栏。", "quick", "掘", "#1e80ff", 11, 145, 7150),
		mkSite(504, 7, "V2EX", "https://www.v2ex.com/", "面向程序员、设计师与创意工作者的技术交流社区。", "quick", "V2", "#1f2937", 8, 118, 5630),
		mkSite(505, 7, "思否", "https://segmentfault.com/", "中国领先的新一代开发者社区与技术问答平台。", "quick", "思", "#009a61", 6, 94, 4120),
		mkSite(506, 7, "开源中国", "https://www.oschina.net/", "国内知名的开源技术社区，汇聚开源软件库与技术资讯。", "quick", "OS", "#21b351", 7, 102, 4690),
		mkSite(507, 1, "吾爱破解", "https://www.52pojie.cn/", "知名软件安全分析、逆向研究与实用技术交流论坛。", "quick", "吾", "#d9363e", 13, 176, 8950),
		mkSite(508, 1, "科学刀", "https://www.kxdao.net/", "聚焦活动线报、技术交流与实用软件工具的资源论坛。", "quick", "科", "#fa8c16", 6, 86, 3840),
		mkSite(509, 1, "小K娱乐网", "https://www.kjsv.com/", "老牌技术分享与活动资讯聚合站点，每日持续更新。", "quick", "K", "#10b981", 7, 92, 4210),
		mkSite(510, 9, "Kimi AI", "https://kimi.moonshot.cn/", "月之暗面长文本大模型助手，支持文档研读与代码分析。", "quick", "Ki", "#111827", 12, 168, 7640),
		mkSite(511, 9, "智谱清言", "https://chatglm.cn/", "基于 GLM 大模型的全能对话、长文写作与编程助手。", "quick", "智", "#4f46e5", 9, 129, 5420),
		mkSite(512, 9, "文心一言", "https://yiyan.baidu.com/", "百度新一代知识增强大语言模型与智能创作平台。", "quick", "文", "#2563eb", 8, 112, 4980),
		mkSite(513, 9, "秘塔AI搜索", "https://metaso.cn/", "无广告直达结果的智能搜索引擎，支持学术与深度研究。", "quick", "秘", "#0ea5e9", 10, 141, 6190),
		mkSite(514, 11, "菜鸟教程", "https://www.runoob.com/", "提供 HTML/CSS/JS/Python/Go 等基础编程实例教程。", "quick", "菜", "#6ab04c", 11, 152, 7420),
		mkSite(515, 11, "LeetCode", "https://leetcode.cn/", "全球开发者算法刷题、数据结构练习与技术面试平台。", "quick", "LC", "#ffa116", 9, 134, 6280),
		mkSite(516, 11, "MDN 文档", "https://developer.mozilla.org/", "权威 Web 前端技术标准参考文档，覆盖 HTML/CSS/API。", "quick", "MD", "#1f2937", 8, 116, 5410),
		mkSite(517, 15, "脚本之家", "https://www.jb51.net/", "站长与程序员常备的编程脚本、教程与源码资料站。", "quick", "脚", "#0284c7", 7, 96, 4520),
		mkSite(518, 14, "腾讯云", "https://cloud.tencent.com/", "腾讯旗下安全稳定的云计算、服务器与 AI 算力平台。", "quick", "腾", "#006eff", 9, 124, 5810),
		mkSite(519, 14, "Cloudflare", "https://www.cloudflare.com/", "全球领先的边缘 CDN 加速、DNS 解析与零信任安全平台。", "quick", "CF", "#f38020", 10, 138, 6390),
		mkSite(520, 8, "Figma", "https://www.figma.com/", "在线实时协作 UI/UX 界面设计与原型制作平台。", "quick", "Fg", "#a259ff", 8, 115, 5260),
		mkSite(521, 8, "iconfont", "https://www.iconfont.cn/", "阿里妈妈旗下海量矢量图标库与 SVG 在线管理平台。", "quick", "图", "#ff5000", 9, 127, 5940),
		mkSite(522, 5, "果核剥壳", "https://www.ghxi.com/", "专注纯净软件、便携工具与系统技巧分享的资源站。", "quick", "果", "#16a34a", 10, 142, 6510),
		mkSite(523, 5, "小众软件", "https://www.appinn.com/", "发现与推荐小巧、免费、实用的电脑与移动效率工具。", "quick", "众", "#0ea5e9", 7, 98, 4390),
		mkSite(524, 6, "IT之家", "https://www.ithome.com/", "国内热门科技数码资讯门户，聚焦软硬件与互联网动态。", "quick", "IT", "#d22222", 11, 149, 6840),
		mkSite(525, 6, "36氪", "https://36kr.com/", "专注科技创业、产业研究与商业趋势的深度资讯平台。", "quick", "36", "#2563eb", 7, 93, 4180),
		mkSite(526, 20, "语雀", "https://www.yuque.com/", "优雅高效的云端知识库与团队文档协作平台。", "quick", "语", "#00b96b", 7, 99, 4470),
		mkSite(527, 20, "阿里云盘", "https://www.alipan.com/", "不限速大容量云端存储与文件分享网盘服务。", "quick", "盘", "#4f46e5", 8, 114, 5190),
		mkSite(528, 13, "什么值得买", "https://www.smzdm.com/", "消费攻略、全网好价爆料与数码评测导购社区。", "quick", "值", "#e11d48", 7, 101, 4620),

		// ===== 各分类扩充站点（确保 20 大类每类至少 10~20+ 站）=====
		// 1 资源 (补足至 18+ 站)
		mkSite(529, 1, "卡饭论坛", "https://bbs.kafan.cn/", "老牌电脑安全、杀毒软件评测与装机系统技术社区。", "normal", "卡", "#dc2626", 4, 54, 2410),
		mkSite(530, 1, "异次元软件", "https://www.iplaysoft.com/", "精选桌面与移动端效率软件、实用系统工具推荐站。", "normal", "异", "#0284c7", 5, 68, 3120),
		mkSite(531, 1, "大眼仔旭", "https://www.dayanzai.me/", "专注绿色实用软件与办公效率工具整理分享。", "normal", "眼", "#2563eb", 4, 58, 2680),
		mkSite(532, 1, "奔跑中的奶酪", "https://www.runningcheese.com/", "浏览器扩展、效率插件与互联网实用技巧分享博客。", "normal", "酪", "#f59e0b", 4, 52, 2390),
		mkSite(533, 1, "酷安", "https://www.coolapk.com/", "真实数码玩家社区与精品安卓应用发现平台。", "normal", "酷", "#11ab60", 6, 84, 3920),

		// 2 权益 (补足至 11 站)
		mkSite(534, 2, "飞猪旅行", "https://www.fliggy.com/", "阿里旗下综合性旅游出行优惠与会员权益平台。", "normal", "猪", "#f59e0b", 2, 28, 1390),
		mkSite(535, 2, "美团", "https://www.meituan.com/", "本地生活吃喝玩乐优惠券与会员权益聚合入口。", "normal", "团", "#ffc300", 3, 41, 1980),
		mkSite(536, 2, "饿了么", "https://www.ele.me/", "日常外卖红包、商超立减与本地生活权益平台。", "normal", "饿", "#0085ff", 2, 34, 1670),
		mkSite(537, 2, "淘宝联盟", "https://pub.alimama.com/", "阿里妈妈官方推广返佣与商家优惠券分销平台。", "normal", "盟", "#ff5000", 3, 44, 2090),
		mkSite(538, 2, "携程旅行", "https://www.ctrip.com/", "机票酒店预订、积分兑换与出行权益平台。", "normal", "携", "#2577e3", 2, 31, 1520),

		// 3 个性 (补足至 10 站)
		mkSite(539, 3, "腾牛网", "https://www.qqtn.com/", "老牌QQ头像、个性签名、表情包与装扮素材站点。", "normal", "腾", "#16a34a", 3, 42, 1940),
		mkSite(540, 3, "美图吧", "https://www.meituba.com/", "唯美头像、高清壁纸与桌面背景分类图库。", "normal", "图", "#ec4899", 2, 30, 1460),
		mkSite(541, 3, "Wallhaven", "https://wallhaven.cc/", "全球优质 4K/8K 桌面壁纸与极简视觉精选社区。", "normal", "WH", "#334155", 5, 71, 3340),
		mkSite(542, 3, "彼岸图网", "https://pic.netbian.com/", "4K 超清桌面壁纸、风景动漫与护眼背景下载站。", "normal", "彼", "#0ea5e9", 4, 57, 2610),
		mkSite(543, 3, "Unsplash", "https://unsplash.com/", "全球免费可商用高分辨率摄影图库与壁纸灵感源。", "normal", "UN", "#111827", 5, 69, 3180),

		// 4 导航 (补足至 10 站)
		mkSite(544, 4, "hao123", "https://www.hao123.com/", "国内老牌综合上网主页导航，涵盖新闻与日常服务。", "normal", "hao", "#0aa770", 3, 46, 2240),
		mkSite(545, 4, "360导航", "https://hao.360.com/", "安全快捷的常用网址大全与实用频道聚合主页。", "normal", "360", "#19b955", 3, 41, 1980),
		mkSite(546, 4, "创造狮导航", "https://www.chuangzaoshi.com/", "面向创意工作者与前端开发的精品工具与灵感导航。", "normal", "狮", "#f97316", 4, 56, 2570),
		mkSite(547, 4, "AI工具集", "https://ai-bot.cn/", "国内外精选 AI 工具与大模型应用分类导航站。", "normal", "AI", "#6366f1", 6, 82, 3760),
		mkSite(548, 4, "虫部落快搜", "https://search.chongbuluo.com/", "聚合学术、图片、数据与全网检索的效率搜索导航。", "normal", "虫", "#10b981", 5, 67, 3080),

		// 5 下载 (补足至 12 站)
		mkSite(549, 5, "腾讯软件中心", "https://pc.qq.com/", "官方正版 PC 软件高速下载与安全检测中心。", "normal", "宝", "#1890ff", 3, 43, 2110),
		mkSite(550, 5, "MSDN 我告诉你", "https://next.itellyou.cn/", "纯净原版 Windows / Office 系统镜像索引站点。", "normal", "MS", "#0078d4", 7, 98, 4620),
		mkSite(551, 5, "GitHub Releases", "https://github.com/explore", "探索热门开源桌面应用与跨平台命令行工具发行版。", "normal", "RL", "#24292f", 5, 66, 3050),
		mkSite(552, 5, "Ninite", "https://ninite.com/", "一键批量勾选安装常用装机软件的纯净打包工具。", "normal", "Ni", "#4b5563", 3, 45, 2040),
		mkSite(553, 5, "FileHippo", "https://filehippo.com/", "国际知名免费软件历史版本归档与下载站。", "normal", "FH", "#0284c7", 2, 33, 1590),

		// 6 新闻 (补足至 11 站)
		mkSite(554, 6, "凤凰网", "https://www.ifeng.com/", "全球华人综合新闻资讯门户与深度观察平台。", "normal", "凤", "#d92b2b", 3, 39, 1840),
		mkSite(555, 6, "人民网", "http://www.people.com.cn/", "国家权威新闻门户与政策信息发布平台。", "normal", "人", "#c8161d", 2, 31, 1520),
		mkSite(556, 6, "新浪网", "https://www.sina.com.cn/", "综合新闻、财经股市与体育科技资讯门户。", "normal", "浪", "#e6162d", 2, 35, 1690),
		mkSite(557, 6, "搜狐网", "https://www.sohu.com/", "覆盖社会热点、汽车、财经与科技的内容资讯平台。", "normal", "狐", "#f59e0b", 2, 29, 1410),

		// 7 论坛 (补足至 14 站)
		mkSite(558, 7, "博客园", "https://www.cnblogs.com/", "面向开发者的纯技术博客与知识分享社区。", "normal", "博", "#2b6eff", 5, 64, 2980),
		mkSite(559, 7, "InfoQ", "https://www.infoq.cn/", "聚焦软件架构、云原生与工程实践的技术媒体社区。", "normal", "IQ", "#0f766e", 4, 53, 2460),
		mkSite(560, 7, "StackOverflow", "https://stackoverflow.com/", "全球程序员技术问答与 Bug 排查权威社区。", "normal", "SO", "#f48024", 7, 94, 4390),

		// 8 设计 (补足至 12 站)
		mkSite(561, 8, "Canva 可画", "https://www.canva.cn/", "零基础在线平面设计、PPT 与新媒体配图创作平台。", "normal", "Ca", "#00c4cc", 5, 72, 3310),
		mkSite(562, 8, "即时设计", "https://js.design/", "国产可云端协作的专业级 UI 设计与切图工具。", "normal", "即", "#ef4444", 4, 59, 2740),
		mkSite(563, 8, "花瓣网", "https://huaban.com/", "设计师灵感采集、图片收藏与视觉素材发现平台。", "normal", "花", "#e11d48", 4, 61, 2830),
		mkSite(564, 8, "Pixabay", "https://pixabay.com/", "百万级免费无版权高清图片、插画与矢量素材站。", "normal", "Px", "#02be6e", 4, 55, 2540),
		mkSite(565, 8, "素材中国", "https://www.sccnn.com/", "老牌免费平面设计、PSD 与矢量素材下载站。", "normal", "素", "#2563eb", 2, 32, 1490),

		// 9 AIGC (补足至 11 站)
		mkSite(566, 9, "即梦AI", "https://jimeng.jianying.com/", "字节旗下 AI 绘画与视频生成创意创作平台。", "normal", "梦", "#7c3aed", 6, 85, 3910),
		mkSite(567, 9, "可灵AI", "https://klingai.kuaishou.com/", "快手推出新一代高品质 AI 视频与图像生成大模型。", "normal", "灵", "#10b981", 5, 73, 3380),
		mkSite(568, 9, "扣子 Coze", "https://www.coze.cn/", "新一代 AI Agent 智能体低代码搭建与工作流平台。", "normal", "扣", "#4f46e5", 6, 81, 3690),

		// 10 直播 (补足至 10 站)
		mkSite(569, 10, "斗鱼直播", "https://www.douyu.com/", "热门电竞游戏与娱乐高清互动直播平台。", "normal", "鱼", "#ff6a00", 3, 46, 2190),
		mkSite(570, 10, "虎牙直播", "https://www.huya.com/", "大型游戏电竞赛事与技术流主播高清直播平台。", "normal", "虎", "#ffa200", 3, 44, 2110),
		mkSite(571, 10, "哔哩哔哩直播", "https://live.bilibili.com/", "二次元、虚拟主播、编程学习与游戏互动直播间。", "normal", "B", "#fb7299", 4, 58, 2690),
		mkSite(572, 10, "Twitch", "https://www.twitch.tv/", "全球最大的电子游戏与创意内容实时直播平台。", "normal", "Tw", "#9146ff", 3, 42, 1980),
		mkSite(573, 10, "淘宝直播", "https://taobaolive.taobao.com/", "官方好物讲解与品牌专场实时电商直播平台。", "normal", "淘", "#ff5000", 2, 29, 1380),
		mkSite(574, 10, "微信视频号", "https://channels.weixin.qq.com/", "微信生态内短视频与直播创作管理创作者平台。", "normal", "微", "#07c160", 3, 38, 1790),

		// 11 学习 (补足至 12 站)
		mkSite(575, 11, "w3cschool", "https://www.w3cschool.cn/", "编程狮在线编程入门教程与手册查询网站。", "normal", "W3", "#ae0000", 4, 56, 2580),
		mkSite(576, 11, "慕课网", "https://www.imooc.com/", "IT 技能实战视频课程与前后端全栈学习平台。", "normal", "慕", "#f01414", 4, 54, 2490),
		mkSite(577, 11, "网易云课堂", "https://study.163.com/", "覆盖职场办公、编程开发与考证的在线学习平台。", "normal", "云", "#10b981", 3, 41, 1920),
		mkSite(578, 11, "51CTO学堂", "https://edu.51cto.com/", "专注网络运维、云计算与网络安全实战课程。", "normal", "51", "#dc2626", 3, 39, 1810),

		// 12 游戏 (补足至 11 站)
		mkSite(579, 12, "游民星空", "https://www.gamersky.com/", "单机游戏资讯、全流程攻略与评测门户网站。", "normal", "游", "#e11d48", 4, 57, 2640),
		mkSite(580, 12, "TapTap", "https://www.taptap.cn/", "高品质手游发现社区与官方正版游戏分发平台。", "normal", "Tp", "#15c5ce", 5, 71, 3290),
		mkSite(581, 12, "米游社", "https://www.miyoushe.com/", "米哈游旗下游戏玩家官方攻略与同人交流社区。", "normal", "米", "#3b82f6", 4, 55, 2520),
		mkSite(582, 12, "NGA 玩家社区", "https://bbs.nga.cn/", "国内资深综合游戏攻略、硬件装机与数码讨论论坛。", "normal", "NG", "#b45309", 4, 53, 2430),
		mkSite(583, 12, "Epic Games", "https://store.epicgames.com/", "每周限免大作领取与虚幻引擎游戏数字商店。", "normal", "EP", "#1f2937", 5, 68, 3140),

		// 13 购物 (补足至 11 站)
		mkSite(584, 13, "京东", "https://www.jd.com/", "3C数码家电自营极速配送综合电商购物平台。", "normal", "京", "#e1251b", 4, 59, 2780),
		mkSite(585, 13, "淘宝", "https://www.taobao.com/", "国民级综合线上购物集市与品牌旗舰商城。", "normal", "淘", "#ff5000", 4, 61, 2860),
		mkSite(586, 13, "天猫", "https://www.tmall.com/", "品牌官方直营旗舰店与品质购物保障平台。", "normal", "猫", "#ff0036", 3, 42, 1980),
		mkSite(587, 13, "拼多多", "https://www.pinduoduo.com/", "高性价比百亿补贴与社交拼团购物平台。", "normal", "拼", "#e02e24", 3, 45, 2120),
		mkSite(588, 13, "唯品会", "https://www.vip.com/", "品牌特卖与服饰美妆限时折扣购物平台。", "normal", "唯", "#f10180", 2, 29, 1380),

		// 14 IDC (补足至 12 站)
		mkSite(589, 14, "华为云", "https://www.huaweicloud.com/", "全栈自主创新云计算、容器与企业级安全服务。", "normal", "华", "#cf0a2c", 4, 56, 2590),
		mkSite(590, 14, "百度智能云", "https://cloud.baidu.com/", "百度旗下千帆大模型与稳定弹性云服务器平台。", "normal", "百", "#2932e1", 3, 41, 1910),
		mkSite(591, 14, "Vercel", "https://vercel.com/", "面向前端与全栈 Web 应用的全球边缘托管部署平台。", "normal", "Vc", "#111827", 5, 74, 3420),
		mkSite(592, 14, "七牛云", "https://www.qiniu.com/", "国内老牌对象存储、CDN 加速与音视频处理云服务。", "normal", "七", "#00aae7", 3, 43, 1990),

		// 15 站长 (补足至 12 站)
		mkSite(593, 15, "A5创业网", "https://www.admin5.com/", "资深站长建站交易、互联网创业资讯与服务平台。", "normal", "A5", "#2563eb", 3, 44, 2060),
		mkSite(594, 15, "宝塔面板", "https://www.bt.cn/", "简单好用的 Linux/Windows 服务器运维管理面板。", "normal", "宝", "#20a53a", 6, 87, 4050),
		mkSite(595, 15, "1Panel", "https://1panel.cn/", "现代化开源 Linux 服务器容器化运维管理面板。", "normal", "1P", "#005eeb", 5, 72, 3310),
		mkSite(596, 15, "百度搜索资源平台", "https://ziyuan.baidu.com/", "站长提交收录、抓取诊断与搜索流量分析官方平台。", "normal", "度", "#2932e1", 5, 76, 3540),

		// 16 影视 (补足至 11 站)
		mkSite(597, 16, "爱奇艺", "https://www.iqiyi.com/", "正版热播剧集、电影、综艺与自制内容高清视频站。", "normal", "奇", "#00be06", 3, 47, 2240),
		mkSite(598, 16, "芒果TV", "https://www.mgtv.com/", "热门自制综艺、剧集与高清娱乐视频播放平台。", "normal", "芒", "#ff6f00", 3, 41, 1930),
		mkSite(599, 16, "优酷", "https://www.youku.com/", "经典港剧、动漫番剧与热门院线大片在线视频站。", "normal", "优", "#0d9bff", 3, 43, 2010),
		mkSite(600, 16, "豆瓣电影", "https://movie.douban.com/", "权威电影电视剧评分、影评讨论与高分片单指南。", "normal", "瓣", "#00b51d", 5, 71, 3340),
		mkSite(601, 16, "CCTV 节目官网", "https://tv.cctv.com/", "央视全频道高清直播、纪录片与节目回看平台。", "normal", "央", "#d92b2b", 3, 39, 1850),

		// 17 小说 (补足至 10 站)
		mkSite(602, 17, "起点中文网", "https://www.qidian.com/", "国内原创网络文学旗舰平台，汇聚海量玄幻都市神作。", "normal", "起", "#bf2c24", 4, 62, 2940),
		mkSite(603, 17, "微信读书", "https://weread.qq.com/", "海量正版出版电子书、网文与好友共读笔记平台。", "normal", "书", "#1b88ee", 5, 73, 3420),
		mkSite(604, 17, "番茄小说", "https://fanqienovel.com/", "免费正版热门连载小说与有声听书阅读平台。", "normal", "茄", "#ff4d4f", 4, 54, 2490),
		mkSite(605, 17, "晋江文学城", "https://www.jjwxc.net/", "知名女性向原创言情、纯爱与影视 IP 孵化文学站。", "normal", "晋", "#10b981", 3, 46, 2140),
		mkSite(606, 17, "掌阅书城", "https://www.ireader.com.cn/", "高品质数字阅读与正版电子书在线书城。", "normal", "掌", "#ef4444", 2, 31, 1460),

		// 18 动漫 (补足至 10 站)
		mkSite(607, 18, "快看漫画", "https://www.kuaikanmanhua.com/", "新生代条漫连载与国漫原创精品阅读社区。", "normal", "快", "#fde047", 3, 42, 1980),
		mkSite(608, 18, "哔哩哔哩漫画", "https://manga.bilibili.com/", "正版日漫国漫连载更新与高清双页阅读平台。", "normal", "漫", "#fb7299", 4, 55, 2560),
		mkSite(609, 18, "萌娘百科", "https://zh.moegirl.org.cn/", "ACG 动漫游戏文化百科全书与梗文化词条库。", "normal", "萌", "#10b981", 4, 59, 2740),
		mkSite(610, 18, "Bangumi 番组计划", "https://bgm.tv/", "ACG 动画、漫画与游戏评分标记与收视进度管理站。", "normal", "BG", "#f09199", 4, 56, 2610),
		mkSite(611, 18, "动漫之家", "https://www.dmzj.com/", "老牌综合二次元漫画连载与轻小说资讯站。", "normal", "家", "#2563eb", 3, 38, 1790),

		// 19 音乐 (补足至 10 站)
		mkSite(612, 19, "酷狗音乐", "https://www.kugou.com/", "海量曲库、HiFi 蝰蛇音效与 K 歌音乐娱乐平台。", "normal", "狗", "#00a9ff", 3, 45, 2140),
		mkSite(613, 19, "Spotify", "https://open.spotify.com/", "全球主流正版流媒体音乐与播客推荐平台。", "normal", "Sp", "#1db954", 4, 57, 2680),
		mkSite(614, 19, "Apple Music", "https://music.apple.com/", "支持空间音频与高解析度无损的流媒体音乐服务。", "normal", "AM", "#fa243c", 3, 41, 1940),

		// 20 其他 (补足至 12 站)
		mkSite(615, 20, "百度网盘", "https://pan.baidu.com/", "个人云端大文件备份、分享与在线文档预览网盘。", "normal", "度", "#06a7ff", 4, 62, 2910),
		mkSite(616, 20, "夸克网盘", "https://pan.quark.cn/", "高效云端网盘、PDF 转换与大文件极速传输工具。", "normal", "夸", "#4f46e5", 4, 58, 2690),
		mkSite(617, 20, "ProcessOn", "https://www.processon.com/", "免费在线流程图、思维导图与架构图协同绘制工具。", "normal", "PO", "#2563eb", 4, 53, 2450),
		mkSite(618, 20, "WPS 官网", "https://www.wps.cn/", "全平台免费文档表格演示办公套件与云协作平台。", "normal", "W", "#ef4444", 4, 56, 2610),
		mkSite(619, 20, "腾讯文档", "https://docs.qq.com/", "多人实时在线协作编辑文档、表格与收集表工具。", "normal", "档", "#1e6fff", 4, 51, 2380),
	}
}
