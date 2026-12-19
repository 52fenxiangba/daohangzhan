# 版本迭代与强制备份规范

在本项目中进行任何代码修改（新功能开发、功能优化或 Bug 修复）时，必须严格遵守以下流程：

1. **改前/改后必备份**：
   - 在发布新版本或应用重大变更前，运行 `powershell -ExecutionPolicy Bypass -File .\scripts\backup.ps1`，将当前版本源码、资源及 `data/store.json` 归档至 `backups/`。
2. **严格区分更新版本与修复版本**：
   - **更新新功能 / 需求迭代（feature）**：必须升级 **更新版本（Minor，`vX.(Y+1).0`）**，运行 `scripts\release.ps1 -Type feature -Message "..."`。
   - **修复 Bug / 兼容性或安全修正（fix）**：必须升级 **修复版本（Patch，`vX.Y.(Z+1)`）**，运行 `scripts\release.ps1 -Type fix -Message "..."`。
3. **同步产物与记录**：
   - 每次发版必须同步更新 `VERSION`、`CHANGELOG.md`、重新构建带新版本号的宝塔部署包（`dist/`），并提交、打 Git 标签与推送到 GitHub 仓库（如已关联）。
4. **交付目录固定三文件夹结构**：
   - 每次发版必须在 `backups/版本存档/<版本号>/` 下调用 `scripts/archive-version.ps1`，单独生成 `更新文件/`、`恢复文件/`、`部署说明/` 三个文件夹；
   - `本机私有快照/`（含 `backup-*.zip` 与 `本地数据.json`）仅本机留存，严禁打入公开回滚包或上传 GitHub 仓库/Release；
   - 公开上传的回滚包 `dist/daohangzhan-<版本号>-rollback-to-<上一版本>.zip` 仅允许包含 `恢复文件/` 与 `部署说明/恢复说明.txt`。
