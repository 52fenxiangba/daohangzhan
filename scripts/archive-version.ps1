param([Parameter(Mandatory)][string]$Previous)
$ErrorActionPreference='Stop'
Set-Location (Split-Path $PSScriptRoot -Parent)
$version='v'+(Get-Content VERSION -Raw).Trim()
if ($Previous -notmatch '^v\d+\.\d+\.\d+$' -or $version -notmatch '^v\d+\.\d+\.\d+$') {throw '版本号错误'}
$dir="backups/版本存档/$version"
if(Test-Path $dir){throw "存档已存在 $dir"}
foreach($v in @($Previous,$version)){
 if(@(Get-ChildItem "dist/daohangzhan-$v-upgrade-*").Count -ne 3){throw "缺少安装包 $v"}
}
& "$PSScriptRoot/backup.ps1"
$zip=Get-ChildItem "backups/backup-$version-*.zip"|Sort-Object LastWriteTime -Descending|Select-Object -First 1
New-Item -ItemType Directory -Path "$dir/恢复程序","$dir/升级程序" | Out-Null
Copy-Item $zip.FullName $dir
Copy-Item "dist/daohangzhan-$Previous-upgrade-*" "$dir/恢复程序"
Copy-Item "dist/daohangzhan-$version-upgrade-*" "$dir/升级程序"
if(Test-Path data/store.sqlite) {
  & go run -buildvcs=false . -data data/store.json -export-json "$dir/本地数据.json"
  if($LASTEXITCODE){throw 'SQLite 快照导出失败'}
} else { Copy-Item data/store.json "$dir/本地数据.json" }
@"
$version 回退至 $Previous
1. 宝塔停止 Go 项目。升级前和回退前分别复制服务器整个 data 目录及旧程序到站外安全位置。不要把本机测试数据覆盖到服务器。
2. 在恢复程序目录选择服务器对应架构的压缩包，解压并替换 daohangzhan，保留启动参数和配置，执行 chmod +x daohangzhan。
3. 如需恢复历史数据，在停机状态下使用升级前服务器整份 data 快照，避免混用不同版本数据库。回退历史数据会丢失快照后的新增记录，请保留副本。旧版仅支持 JSON 时应先导出最新 JSON 或恢复升级前快照。
如已使用 SQLite，回退前先停机执行 ./daohangzhan -data data/store.json -export-json data/rollback.json 并核对导出。再次迁移前移出旧 store.sqlite 及附属文件，以免误读旧库。
4. 启动项目并验证首页、后台、数据量。源码可从对应 Git 标签恢复。
本地数据.json 与 backup 压缩包为本机快照（可能含密钥），禁止上传公开仓库或放进网站公开目录。完整快照可解压到新目录核对源码与 data。
"@ | Set-Content "$dir/恢复说明.txt" -Encoding utf8BOM
Get-ChildItem $dir -Recurse -File | Get-FileHash | ForEach-Object {"$($_.Hash)  $([IO.Path]::GetRelativePath((Resolve-Path $dir).Path,$_.Path))"} | Set-Content "$dir/SHA256.txt"
Write-Output $dir
