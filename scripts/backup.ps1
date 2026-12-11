param(
  [string]$Root = (Split-Path -Parent $PSScriptRoot)
)
$ErrorActionPreference = 'Stop'
Add-Type -AssemblyName System.IO.Compression
Add-Type -AssemblyName System.IO.Compression.FileSystem

$verFile = Join-Path $Root 'VERSION'
$ver = '1.0.0'
if (Test-Path $verFile) {
  $ver = ((Get-Content -Raw -Encoding UTF8 $verFile) -replace '^\uFEFF', '').Trim()
}
if (-not $ver.StartsWith('v')) { $ver = "v$ver" }

$backupDir = Join-Path $Root 'backups'
if (-not (Test-Path $backupDir)) { New-Item -ItemType Directory -Path $backupDir | Out-Null }

$stamp = Get-Date -Format 'yyyyMMdd-HHmmss'
$zipPath = Join-Path $backupDir "backup-$ver-$stamp.zip"
if (Test-Path $zipPath) { Remove-Item $zipPath -Force }

$zip = [System.IO.Compression.ZipFile]::Open($zipPath, [System.IO.Compression.ZipArchiveMode]::Create)
try {
  $rootLen = $Root.TrimEnd('\','/').Length + 1
  $files = Get-ChildItem -Path $Root -Recurse -File | Where-Object {
    $rel = $_.FullName.Substring($rootLen)
    $top = ($rel -split '[\\/]')[0]
    ($top -notin @('.git', 'backups', 'dist')) -and
    ($_.Extension -notin @('.exe', '.tmp', '.log')) -and
    ($_.Name -ne 'daohangzhan')
  }
  foreach ($f in $files) {
    $entryName = $f.FullName.Substring($rootLen) -replace '\\', '/'
    [System.IO.Compression.ZipFileExtensions]::CreateEntryFromFile($zip, $f.FullName, $entryName, [System.IO.Compression.CompressionLevel]::Optimal) | Out-Null
  }
} finally {
  $zip.Dispose()
}

$info = Get-Item $zipPath
Write-Output ("BACKUP_OK: {0} ({1:N2} MB)" -f $info.FullName, ($info.Length / 1MB))
