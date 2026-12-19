param(
  [Parameter(Mandatory)][string]$Previous,
  [string]$Version = '',
  [string[]]$ExtraUpdateFiles = @(),
  [string]$ReleaseNotes = '',
  [switch]$Force
)
$ErrorActionPreference = 'Stop'
Add-Type -AssemblyName System.IO.Compression
Add-Type -AssemblyName System.IO.Compression.FileSystem

$root = Split-Path -Parent $PSScriptRoot
Set-Location $root

$utf8NoBom = [System.Text.UTF8Encoding]::new($false)

if ([string]::IsNullOrWhiteSpace($Version)) {
  $Version = ((Get-Content -Raw -Encoding UTF8 (Join-Path $root 'VERSION')) -replace '^﻿', '').Trim()
}
if (-not $Version.StartsWith('v') -and -not $Version.StartsWith('V')) { $Version = "v$Version" }
if (-not $Previous.StartsWith('v') -and -not $Previous.StartsWith('V')) { $Previous = "v$Previous" }
if ($Previous -notmatch '^v\d+\.\d+\.\d+$' -or $Version -notmatch '^v\d+\.\d+\.\d+$') {
  throw "版本号格式错误: Version=$Version Previous=$Previous"
}

foreach ($v in @($Previous, $Version)) {
  $pkgs = @(Get-ChildItem (Join-Path $root "dist/daohangzhan-$v-upgrade-*") -ErrorAction SilentlyContinue)
  if ($pkgs.Count -ne 3) { throw "缺少 3 个架构升级包: dist/daohangzhan-$v-upgrade-*（当前 $($pkgs.Count) 个）" }
}

$dir = Join-Path $root "backups/版本存档/$Version"
if (Test-Path $dir) {
  if ($Force) {
    Remove-Item $dir -Recurse -Force
  } else {
    throw "存档目录已存在: $dir（如需重建请追加 -Force）"
  }
}

$updateDir = Join-Path $dir '更新文件'
$restoreDir = Join-Path $dir '恢复文件'
$docsDir = Join-Path $dir '部署说明'
$privateDir = Join-Path $dir '本机私有快照'
foreach ($d in @($updateDir, $restoreDir, $docsDir, $privateDir)) {
  New-Item -ItemType Directory -Path $d -Force | Out-Null
}

# 1. 更新文件/
Get-ChildItem (Join-Path $root "dist/daohangzhan-$Version-upgrade-*") | ForEach-Object {
  Copy-Item $_.FullName $updateDir -Force
}
$copiedExtraNames = @()
foreach ($extra in $ExtraUpdateFiles) {
  if ([string]::IsNullOrWhiteSpace($extra)) { continue }
  $full = if ([System.IO.Path]::IsPathRooted($extra)) { $extra } else { Join-Path $root $extra }
  if (-not (Test-Path $full)) { throw "未找到附加更新文件: $full" }
  $leaf = Split-Path -Leaf $full
  Copy-Item $full (Join-Path $updateDir $leaf) -Force
  $copiedExtraNames += $leaf
}

# 2. 恢复文件/
Get-ChildItem (Join-Path $root "dist/daohangzhan-$Previous-upgrade-*") | ForEach-Object {
  Copy-Item $_.FullName $restoreDir -Force
}

# 3. 本机私有快照/（严禁上传公开仓库或 Release）
& powershell -NoProfile -ExecutionPolicy Bypass -File (Join-Path $PSScriptRoot 'backup.ps1')
if ($LASTEXITCODE -ne 0) { throw '执行 backup.ps1 失败' }
$latestZip = Get-ChildItem (Join-Path $root "backups/backup-$Version-*.zip") -ErrorAction SilentlyContinue | Sort-Object LastWriteTime -Descending | Select-Object -First 1
if (-not $latestZip) {
  $latestZip = Get-ChildItem (Join-Path $root 'backups/backup-*.zip') | Sort-Object LastWriteTime -Descending | Select-Object -First 1
}
if ($latestZip) {
  Copy-Item $latestZip.FullName $privateDir -Force
}
$localJsonTarget = Join-Path $privateDir '本地数据.json'
if (Test-Path (Join-Path $root 'data/store.sqlite')) {
  & go run -buildvcs=false . -data data/store.json -export-json $localJsonTarget
  if ($LASTEXITCODE -ne 0) { throw 'SQLite 快照导出失败' }
} elseif (Test-Path (Join-Path $root 'data/store.json')) {
  Copy-Item (Join-Path $root 'data/store.json') $localJsonTarget -Force
}
$privateWarn = @(
  '本目录为本机私有备份快照（可能包含密钥、运行数据或敏感配置），仅限本地留存。'
  '严禁上传至公开 GitHub 仓库、Release 附件或放入网站公开访问目录！'
) -join "`n"
[System.IO.File]::WriteAllText((Join-Path $privateDir '严禁上传说明.txt'), "$privateWarn`n", $utf8NoBom)

# 4. 部署说明/（部署与升级说明.md + 恢复说明.txt + SHA256.txt）
$notesText = $ReleaseNotes.Trim()
if ([string]::IsNullOrWhiteSpace($notesText) -and (Test-Path (Join-Path $root 'CHANGELOG.md'))) {
  $cl = [System.IO.File]::ReadAllText((Join-Path $root 'CHANGELOG.md'), $utf8NoBom)
  $pattern = "(?ms)^## \[" + [regex]::Escape($Version) + "\].*?\r?\n(.*?)(?=^## \[|\z)"
  $m = [regex]::Match($cl, $pattern)
  if ($m.Success) { $notesText = $m.Groups[1].Value.Trim() }
}
if ([string]::IsNullOrWhiteSpace($notesText)) {
  $notesText = "- 详见仓库 CHANGELOG.md"
}

$updateListMd = (Get-ChildItem $updateDir -File | Sort-Object Name | ForEach-Object { "- ``更新文件/$($_.Name)`` ($([math]::Round($_.Length / 1KB, 1)) KB)" }) -join "`n"
$restoreListMd = (Get-ChildItem $restoreDir -File | Sort-Object Name | ForEach-Object { "- ``恢复文件/$($_.Name)`` ($([math]::Round($_.Length / 1KB, 1)) KB)" }) -join "`n"

$emailScriptSection = ''
if ($copiedExtraNames -contains 'replace-server-email.sh') {
  $emailScriptSection = @"

## 附加：服务器旧邮箱批量替换脚本
若服务器历史库中仍残留 ``52fenxiangba@gamil.com``，可先在宝塔停止 Go 项目后执行（脚本会自动站外备份并校验 JSON 合法性）：
``````bash
bash replace-server-email.sh /www/wwwroot/daohangzhan
``````
说明：``$Version`` 主程序启动时也会自动将 ``SchemaVersion < 3`` 的旧库全量迁移至 ``52fenxiangba@gmail.com``，与脚本兼容不冲突。
"@
}

$deployMd = @"
# 技术导航站 $Version 部署与升级说明

- **目标版本**：``$Version``
- **上一版本（可回退）**：``$Previous``
- **生成时间**：$(Get-Date -Format 'yyyy-MM-dd HH:mm:ss')

## 本次变更摘要
$notesText

## 目录文件清单
### ``更新文件/``（上传至服务器执行升级）
$updateListMd

### ``恢复文件/``（升级异常时用于回退至 $Previous）
$restoreListMd

### ``部署说明/``
- ``部署说明/部署与升级说明.md``（本文件）
- ``部署说明/恢复说明.txt``（回退步骤）
- ``部署说明/SHA256.txt``（上述公开交付目录文件校验和）

> 安全提示：``本机私有快照/`` 仅供本机留存，**严禁上传**至服务器公开目录或 GitHub。

## 宝塔面板增量升级步骤
1. 在宝塔面板「网站 -> Go项目」或 Supervisor 中 **停止** 当前运行中的 ``daohangzhan`` 服务。
2. 先将服务器原有的 ``daohangzhan`` 主程序与整个 ``data/`` 目录备份到站外安全位置。
3. 从 ``更新文件/`` 选择对应服务器架构的升级包（常见为 ``linux-amd64.zip``），上传解压并 **仅覆盖 ``daohangzhan`` 主程序文件**。
4. 确认可执行权限：``chmod +x /www/wwwroot/daohangzhan/daohangzhan``。
5. 重新 **启动** 服务，确认进程正常监听。
$emailScriptSection
## 管理员密码安全说明
- **已有服务器升级**：沿用服务器原有管理员密码、后台隐藏目录与全部站点数据，不会覆盖也不会生成 ``data/admin-init.key``。
- **全新实例首次启动**：自动随机生成 32 位高强度管理员密码并保存至 ``data/admin-init.key``（权限 ``0600``），可通过 ``cat data/admin-init.key`` 查看；登录后修改密码或通过 ``-admin-pass`` 重置后自动清理该文件。

## 升级后验收清单
- 首页、分类页、站点详情页、文章更新页正常打开（HTTP 200）。
- 后台登录正常，联系方式、R2 配置与站点数据量一致。
- ``/sitemap.xml``、``/robots.txt`` 与抓取任务运行正常。
- 如需校验压缩包完整性，可对比 ``部署说明/SHA256.txt``。
"@
[System.IO.File]::WriteAllText((Join-Path $docsDir '部署与升级说明.md'), "$deployMd`n", $utf8NoBom)

$restoreTxt = @"
$Version 回退至 $Previous 恢复说明
1. 宝塔停止 Go 项目。升级前和回退前分别复制服务器整个 data 目录及旧程序到站外安全位置。不要把本机测试数据覆盖到服务器。
2. 在「恢复文件/」目录选择服务器对应架构的压缩包，解压并替换 daohangzhan，保留启动参数和配置，执行 chmod +x daohangzhan。
3. 如需恢复历史数据，在停机状态下使用升级前服务器整份 data 快照，避免混用不同版本数据库。回退历史数据会丢失快照后的新增记录，请保留副本。旧版仅支持 JSON 时应先导出最新 JSON 或恢复升级前快照。
   如已使用 SQLite，回退前先停机执行 ./daohangzhan -data data/store.json -export-json data/rollback.json 并核对导出。再次迁移前移出旧 store.sqlite 及附属文件，以免误读旧库。
4. 启动项目并验证首页、后台、数据量。源码可从对应 Git 标签 $Previous 恢复。

安全提醒：「本机私有快照/」目录中的 本地数据.json 与 backup-*.zip 为本机私有快照（可能含密钥），严禁上传公开仓库、Release 或放进网站公开目录。
"@
[System.IO.File]::WriteAllText((Join-Path $docsDir '恢复说明.txt'), "$restoreTxt`n", $utf8NoBom)

# 生成 部署说明/SHA256.txt（仅覆盖 更新文件/、恢复文件/、部署说明/ 三个公开交付目录）
$resolvedDir = (Resolve-Path $dir).Path
$hashLines = @()
foreach ($sub in @($updateDir, $restoreDir, $docsDir)) {
  Get-ChildItem $sub -Recurse -File | Sort-Object FullName | ForEach-Object {
    if ($_.FullName -eq (Join-Path $docsDir 'SHA256.txt')) { return }
    $rel = $_.FullName.Substring($resolvedDir.TrimEnd('\','/').Length + 1) -replace '\\', '/'
    $h = (Get-FileHash -Algorithm SHA256 $_.FullName).Hash.ToLower()
    $hashLines += "$h  $rel"
  }
}
[System.IO.File]::WriteAllText((Join-Path $docsDir 'SHA256.txt'), ($hashLines -join "`n") + "`n", $utf8NoBom)

# 5. 生成公开回滚包与校验文件至 dist/（严格仅含 恢复文件/ 与 部署说明/恢复说明.txt）
$rollbackZip = Join-Path $root "dist/daohangzhan-$Version-rollback-to-$Previous.zip"
if (Test-Path $rollbackZip) { Remove-Item $rollbackZip -Force }
$zip = [System.IO.Compression.ZipFile]::Open($rollbackZip, [System.IO.Compression.ZipArchiveMode]::Create)
try {
  Get-ChildItem $restoreDir -File | Sort-Object Name | ForEach-Object {
    [System.IO.Compression.ZipFileExtensions]::CreateEntryFromFile($zip, $_.FullName, "恢复文件/$($_.Name)", [System.IO.Compression.CompressionLevel]::Optimal) | Out-Null
  }
  $restoreDocPath = Join-Path $docsDir '恢复说明.txt'
  [System.IO.Compression.ZipFileExtensions]::CreateEntryFromFile($zip, $restoreDocPath, '部署说明/恢复说明.txt', [System.IO.Compression.CompressionLevel]::Optimal) | Out-Null
} finally {
  $zip.Dispose()
}

$distHashFiles = @(Get-ChildItem (Join-Path $root "dist/daohangzhan-$Version-upgrade-*") | Sort-Object Name)
$distHashFiles += Get-Item $rollbackZip
foreach ($extraName in $copiedExtraNames) {
  $cand = Join-Path $root "dist/$extraName"
  if (Test-Path $cand) { $distHashFiles += Get-Item $cand }
}
$distHashLines = @()
foreach ($f in $distHashFiles) {
  $h = (Get-FileHash -Algorithm SHA256 $f.FullName).Hash.ToLower()
  $distHashLines += "$h  $($f.Name)"
}
$distShaFile = Join-Path $root "dist/$Version-SHA256.txt"
[System.IO.File]::WriteAllText($distShaFile, ($distHashLines -join "`n") + "`n", $utf8NoBom)

Write-Output "ARCHIVE_OK: $dir"
Write-Output "ROLLBACK_ZIP_OK: $rollbackZip"
Write-Output "DIST_SHA256_OK: $distShaFile"
