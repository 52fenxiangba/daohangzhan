param(
  [Parameter(Mandatory=$true)]
  [ValidateSet('feature','fix','major')]
  [string]$Type,

  [Parameter(Mandatory=$true)]
  [string]$Message,

  [switch]$NoPush,
  [switch]$NoRelease,
  [switch]$FullPackage
)
$ErrorActionPreference = 'Stop'
$root = Split-Path -Parent $PSScriptRoot
Set-Location $root

function Find-Exe($names) {
  foreach ($n in $names) {
    $cmd = Get-Command $n -ErrorAction SilentlyContinue
    if ($cmd) { return $cmd.Source }
    if (Test-Path $n) { return $n }
  }
  return $null
}

$goExe = Find-Exe @('go', 'C:\Program Files\Go\bin\go.exe')
if (-not $goExe) { throw '未找到 go.exe' }

# 1. 发版前强制自动备份当前版本
Write-Output '==> [1/6] 正在备份当前版本快照...'
& powershell -NoProfile -ExecutionPolicy Bypass -File (Join-Path $PSScriptRoot 'backup.ps1')
if ($LASTEXITCODE -ne 0) { throw '备份失败' }

# 2. 运行测试与 Linux 静态检查门禁
Write-Output '==> [2/6] 正在运行单元测试与 Linux 静态检查...'
if (-not $env:GOCACHE) { $env:GOCACHE = Join-Path $env:TEMP 'daohangzhan-gocache' }
& $goExe test ./...
if ($LASTEXITCODE -ne 0) { throw 'go test 失败，已中止发版' }

$prevCgo = $env:CGO_ENABLED; $prevOs = $env:GOOS; $prevArch = $env:GOARCH
$env:CGO_ENABLED = '0'; $env:GOOS = 'linux'; $env:GOARCH = 'amd64'
& $goExe vet ./...
if ($LASTEXITCODE -ne 0) { throw 'Linux go vet 失败，已中止发版' }

# 3. 计算新版本号（更新版本=Minor / 修复版本=Patch）
$verFile = Join-Path $root 'VERSION'
$curRaw = ((Get-Content -Raw -Encoding UTF8 $verFile) -replace '^\uFEFF', '').Trim().TrimStart('v','V')
$parts = $curRaw.Split('.')
if ($parts.Count -ne 3) { throw "VERSION 格式异常: $curRaw" }
$maj = [int]$parts[0]; $min = [int]$parts[1]; $pat = [int]$parts[2]

switch ($Type) {
  'major'   { $maj++; $min = 0; $pat = 0; $tagLabel = '主版本' }
  'feature' { $min++; $pat = 0; $tagLabel = '更新版本' }
  'fix'     { $pat++; $tagLabel = '修复版本' }
}
$newSemVer = "$maj.$min.$pat"
$newTag = "v$newSemVer"
Write-Output "==> [3/6] 版本升级: v$curRaw -> $newTag [$tagLabel]"

$utf8NoBom = [System.Text.UTF8Encoding]::new($false)
[System.IO.File]::WriteAllText($verFile, "$newSemVer`n", $utf8NoBom)

# 4. 更新 CHANGELOG.md
$changelogFile = Join-Path $root 'CHANGELOG.md'
$oldLog = if (Test-Path $changelogFile) { [System.IO.File]::ReadAllText($changelogFile, $utf8NoBom) } else { "# 更新日志（CHANGELOG）`n" }
$dateStr = Get-Date -Format 'yyyy-MM-dd'
$newSection = "## [$newTag] - $dateStr [$tagLabel]`n- $Message`n`n"
$marker = "`n## ["
$idx = $oldLog.IndexOf($marker)
if ($idx -ge 0) {
  $updatedLog = $oldLog.Substring(0, $idx + 1) + $newSection + $oldLog.Substring($idx + 1)
} else {
  $updatedLog = $oldLog.TrimEnd() + "`n`n" + $newSection
}
[System.IO.File]::WriteAllText($changelogFile, $updatedLog, $utf8NoBom)

# 5. 交叉编译并生成带新版本号的宝塔部署包
Write-Output "==> [4/6] 正在交叉编译并打包宝塔发布包 ($newTag)..."
$stageDir = Join-Path $env:TEMP "dhz-release-$newTag"
if (Test-Path $stageDir) { Remove-Item $stageDir -Recurse -Force }
New-Item -ItemType Directory -Path $stageDir | Out-Null

$amdBin = Join-Path $stageDir 'daohangzhan-amd64'
$armBin = Join-Path $stageDir 'daohangzhan-arm64'
$ldFlags = "-s -w -X main.buildVersion=$newTag"

$env:CGO_ENABLED = '0'; $env:GOOS = 'linux'; $env:GOARCH = 'amd64'
& $goExe build -trimpath -ldflags="$ldFlags" -o $amdBin .
if ($LASTEXITCODE -ne 0) { throw 'amd64 编译失败' }

$env:GOARCH = 'arm64'
& $goExe build -trimpath -ldflags="$ldFlags" -o $armBin .
if ($LASTEXITCODE -ne 0) { throw 'arm64 编译失败' }

$env:CGO_ENABLED = $prevCgo; $env:GOOS = $prevOs; $env:GOARCH = $prevArch

$packMode = if ($FullPackage) { 'both' } else { 'upgrade' }
& $goExe run (Join-Path $PSScriptRoot 'pack_bt.go') -root $root -amd64 $amdBin -arm64 $armBin -out (Join-Path $root 'dist') -version $newTag -mode $packMode
if ($LASTEXITCODE -ne 0) { throw '宝塔打包失败' }
Remove-Item $stageDir -Recurse -Force -ErrorAction SilentlyContinue

# 生成 更新文件/、恢复文件/、部署说明/ 三文件夹存档及纯净公开回滚包
$prevTag = "v$curRaw"
$prevUpgradePkgs = @(Get-ChildItem (Join-Path $root "dist/daohangzhan-$prevTag-upgrade-*") -ErrorAction SilentlyContinue)
$rollbackZipPath = Join-Path $root "dist/daohangzhan-$newTag-rollback-to-$prevTag.zip"
$distShaPath = Join-Path $root "dist/$newTag-SHA256.txt"
if ($prevUpgradePkgs.Count -eq 3) {
  Write-Output "==> [4.5/6] 正在生成版本存档目录（更新文件 / 恢复文件 / 部署说明）与回滚包..."
  & powershell -NoProfile -ExecutionPolicy Bypass -File (Join-Path $PSScriptRoot 'archive-version.ps1') -Previous $prevTag -Version $newTag -ReleaseNotes $Message -Force
  if ($LASTEXITCODE -ne 0) { throw '生成版本存档失败' }
}

# 6. Git 提交、打标签并推送 GitHub
$gitExe = Find-Exe @('git', 'C:\Program Files\Git\cmd\git.exe', 'C:\Program Files (x86)\Git\cmd\git.exe')
$ghExe  = Find-Exe @('gh', 'C:\Program Files\GitHub CLI\gh.exe')

if ($gitExe -and (Test-Path (Join-Path $root '.git'))) {
  Write-Output "==> [5/6] 正在提交 Git 与创建标签 $newTag..."
  $prefixMsg = if ($Type -eq 'fix') { "fix($newTag)" } elseif ($Type -eq 'feature') { "feat($newTag)" } else { "release($newTag)" }
  & $gitExe add -A
  & $gitExe commit -m "$prefixMsg`: $Message"
  if ($LASTEXITCODE -ne 0) { throw 'git commit 失败' }
  & $gitExe tag -a $newTag -m "$tagLabel $newTag`: $Message"
  if ($LASTEXITCODE -ne 0) { throw 'git tag 失败' }

  if (-not $NoPush) {
    $hasOrigin = (& $gitExe remote) -contains 'origin'
    if ($hasOrigin) {
      Write-Output "==> [6/6] 正在推送到 GitHub (main + $newTag)..."
      & $gitExe push origin main --tags
      if ($LASTEXITCODE -ne 0) { throw 'git push 失败' }

      if (-not $NoRelease -and $ghExe) {
        $distDir = Join-Path $root 'dist'
        $assets = @()
        if ($packMode -eq 'upgrade' -or $packMode -eq 'both') {
          $assets += @(
            (Join-Path $distDir "daohangzhan-$newTag-upgrade-linux-amd64.zip"),
            (Join-Path $distDir "daohangzhan-$newTag-upgrade-linux-amd64.tar.gz"),
            (Join-Path $distDir "daohangzhan-$newTag-upgrade-linux-arm64.tar.gz")
          )
        }
        if ($packMode -eq 'full' -or $packMode -eq 'both') {
          $assets += @(
            (Join-Path $distDir "daohangzhan-$newTag-bt-linux-amd64.zip"),
            (Join-Path $distDir "daohangzhan-$newTag-bt-linux-amd64.tar.gz"),
            (Join-Path $distDir "daohangzhan-$newTag-bt-linux-arm64.tar.gz")
          )
        }
        if (Test-Path $rollbackZipPath) { $assets += $rollbackZipPath }
        if (Test-Path $distShaPath) { $assets += $distShaPath }
        & $ghExe release create $newTag @assets --title "$newTag [$tagLabel]" --notes "[$tagLabel] $Message"
      }
    }
  }
} else {
  Write-Output '==> [5/6] 未检测到本地 Git 仓库，已完成备份、版本号升级与宝塔包构建。'
}

Write-Output "RELEASE_OK: $newTag [$tagLabel]"
