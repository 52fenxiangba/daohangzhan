# 更新日志（CHANGELOG）

本项目遵循语义化版本规范，每次更新新功能或修复 Bug 前均自动备份至 `backups/`，完成后输出对应版本并打 Git 标签：
- **更新版本（Minor `vX.(Y+1).0`）**：新增功能、模块改版或接口扩展（`scripts/release.ps1 -Type feature`）
- **修复版本（Patch `vX.Y.(Z+1)`）**：Bug 修复、兼容性修正、安全加固或样式微调（`scripts/release.ps1 -Type fix`）
- **主版本（Major `v(X+1).0.0`）**：不兼容架构调整（`scripts/release.ps1 -Type major`）

## [v1.0.0] - 2026-12-12 [基线版本]
- 完成纯 Go 1.22 零第三方依赖全栈技术导航站架构（内置 `4,983` 个去重站点、`33` 个分类与搜索引擎权重校准）。
- 实现分类页多列瀑布流与 `IntersectionObserver` 无限滚动加载，以及平台真实 ICO 图标三级抓取缓存。
- 集成 AIHOT 模式文章资源自动监控抓取（RSS/Atom 自动探测 + HTML 每日列表兜底 + GBK/GB18030 转码 + 指纹去重 + 最新时间排序）。
- 支持后台全面管理：站点分页管理、收录审核、文章/软件与站内/第三方频道、可编辑页脚、Cloudflare R2（AWS SigV4）图片自动转存与站内原文镜像复现。
- 对齐 `daohangtx.com/html/tools.html` 完成 27 个在线工具外链与原版图标本地嵌入，并完成移动端（`<= 720px`）响应式适配与宝塔 Linux 一键部署打包。
