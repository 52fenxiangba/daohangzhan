# 技术导航站（Pure Go 旗舰版）

Go 1.22 + 内嵌 SQLite 的 全栈网址导航、文章资源自动聚合与在线工具平台，内置完整管理后台，支持 Windows 本地运行与宝塔 Linux 一键部署。

## 核心特性
- **海量高权重导航库**：内置 `4,983` 个去重站点与 `33` 个分类，支持搜索引擎权重校准排序、7 列热门名录速达、分类多列瀑布流无限加载。
- **平台真实 ICO 图标抓取**：优先使用远程地址，探测失败或浏览器加载失败时显示短字图标，不保存图标文件。
- **首页推荐位**：在运营位与单页中从普通分类搜索加入，黄金推荐、第一推荐、第二精选、热门名录可分别拖动排序，取消展示不影响原分类和点击榜。
- **AIHOT 模式自动采集**：支持 `auto` 智能探测（RSS/Atom 优先，无则回退 HTML 每日更新列表）、GB18030/GBK 转码、关键词预筛与 SHA-256 指纹去重。
- **站内原文复现与 Cloudflare R2 图床**：支持「浏览」站内防盗链/XSS 清洗镜像原文与「直达」原文链接，图片自动转存至 Cloudflare R2（纯标准库 AWS SigV4）或本地 `/media/`。
- **27 款在线工具与响应式设计**：对齐 `daohangtx.com/html/tools.html` 全部 27 个工具及远程图标，支持 `<= 720px` 移动端适配与底部 5 Tab 导航。
- **完备管理后台（默认 `/admin`，支持自定义隐藏目录）**：默认账号 `admin` / 密码 `admin123`（登录后请及时修改），支持在后台「系统设置」在线修改后台登录目录名称或通过 `-admin-path /console-8899` 启动参数指定（修改后原 `/admin` 自动返回 404）；支持站点、分类、审核、文章软件、抓取监控、友链工具、页脚与 R2 全配置。

## v1.10 数据迁移与恢复

默认单实例运行，数据库使用纯 Go SQLite 驱动，无需部署外部数据库。启动时读同名 .sqlite 文件，首次从 -data 指向的 JSON 导入，保留原始文件。仅需 JSON 时从一开始指定 -storage json。两个后端不双写。请勿在同一目录同时运行多个实例。

升级前停服并备份整个 data 目录、旧程序及启动参数。默认数据目录与每日快照含密钥，必须放在非公开位置。停机后可使用当前程序导出到不存在的新文件。

```sh
./daohangzhan -data data/store.json -export-json data/rollback.json
```

回退前验证导出记录数和后台登录，保存原目录备份，再将 rollback.json 作为旧版 store.json 使用。再升级时需移出此前 SQLite 文件，防止读取旧版本数据。日备份只包含数据库，另行保留 media。点击和运营统计每 10 秒提交，异常断电可能丢失最后一个周期。

后台「运营中心」提供首页编排、站点维护、分类、审核、SEO、流量统计、回收站和快照恢复。采集窗口使用服务器本地时区，推荐到期按北京时间。首页缓存至多 10 秒，内容保存时立即失效。后台统计为访问和点击次数，未去重独立访客。

## 本地运行与测试
```powershell
go test -v ./...
go build -o daohangzhan.exe .
.\daohangzhan.exe -addr 127.0.0.1:8080
```

## 备份与版本发布规范
每次更新功能或修复 Bug 前都会先生成备份快照，完成后按类型生成新版本并打包宝塔安装包：
- **仅创建全量备份**：
  ```powershell
  powershell -ExecutionPolicy Bypass -File .\scripts\backup.ps1
  ```
- **发布更新版本（新增功能，Minor `+0.1.0`）**：
  ```powershell
  powershell -ExecutionPolicy Bypass -File .\scripts\release.ps1 -Type feature -Message "功能更新说明"
  ```
- **发布修复版本（Bug 修复，Patch `+0.0.1`）**：
  ```powershell
  powershell -ExecutionPolicy Bypass -File .\scripts\release.ps1 -Type fix -Message "问题修复说明"
  ```

## 宝塔 Linux 部署
通过 `scripts\release.ps1` 或 `scripts\pack_bt.go` 生成的 `dist\daohangzhan-<version>-bt-linux-amd64.zip` 可直接上传至宝塔面板，使用「网站 -> Go项目」运行，详见压缩包内 `部署说明-宝塔面板.md`。
