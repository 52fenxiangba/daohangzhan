//go:build ignore

package main

import (
	"archive/tar"
	"archive/zip"
	"bytes"
	"compress/gzip"
	"encoding/binary"
	"encoding/json"
	"flag"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"strings"
	"time"
)

const startSH = `#!/bin/sh
set -eu
DIR="$(CDPATH= cd -- "$(dirname -- "$0")" && pwd)"
cd "$DIR"
chmod +x "$DIR/daohangzhan" 2>/dev/null || true
mkdir -p "$DIR/data"
HOST="${HOST:-127.0.0.1}"
PORT="${PORT:-8080}"
exec "$DIR/daohangzhan" -addr "${HOST}:${PORT}" -data "$DIR/data/store.json" "$@"
`

const nginxBTConf = `# 宝塔面板 Nginx 反向代理参考配置
# 在宝塔「网站 -> 对应站点 -> 设置 -> 反向代理 -> 添加反向代理」中：
#   代理名称：daohangzhan
#   目标URL：http://127.0.0.1:8080
#   发送域名：$host
# 如需手动编辑站点配置文件，可参考下方 location 段：

location / {
    proxy_pass http://127.0.0.1:8080;
    proxy_http_version 1.1;
    proxy_set_header Host $host;
    proxy_set_header X-Real-IP $remote_addr;
    proxy_set_header X-Forwarded-For $proxy_add_x_forwarded_for;
    proxy_set_header X-Forwarded-Proto $scheme;
    proxy_read_timeout 60s;
    client_max_body_size 10m;
}
`

const deployDoc = `# 技术导航站 · 宝塔 Linux 面板部署指南

本压缩包为纯静态编译的单文件 Go 程序（零系统依赖），已内置全部前端模板、CSS/JS、在线工具与种子数据，并打包了当前本地 data/ 目录（含站点数据库与媒体缓存）。

## 包内文件清单
- daohangzhan：Linux 静态可执行主程序（权限 0755）
- start.sh：通用启动脚本（支持 HOST / PORT 环境变量，默认监听 127.0.0.1:8080）
- nginx-bt.conf：宝塔 Nginx 反向代理配置参考
- data/：初始站点数据 store.json 与媒体缓存目录

---

## 方式 A：宝塔「Go 项目」一键部署（推荐）

1. **上传并解压**
   - 打开宝塔面板 ->「文件」，新建目录 /www/wwwroot/daohangzhan
   - 上传 daohangzhan-<版本号>-bt-linux-amd64.zip（ARM64 服务器用 tar.gz）并解压到该目录。
   - 解压后确认存在 /www/wwwroot/daohangzhan/daohangzhan 与 /www/wwwroot/daohangzhan/data/store.json。
   - 若手动检查权限，确保 daohangzhan 权限为 755（如在终端执行：chmod +x /www/wwwroot/daohangzhan/daohangzhan /www/wwwroot/daohangzhan/start.sh）。

2. **创建 Go 项目**
   - 宝塔面板 ->「网站」->「Go项目」->「添加Go项目」
   - **项目路径**：/www/wwwroot/daohangzhan
   - **项目执行文件**：/www/wwwroot/daohangzhan/daohangzhan
   - **启动命令**：
     /www/wwwroot/daohangzhan/daohangzhan -addr 127.0.0.1:8080 -data /www/wwwroot/daohangzhan/data/store.json
   - **项目端口**：8080
   - **运行用户**：www 或 root（注意 data/ 目录需对运行用户有读写权限）
   - **绑定域名**：填写你的域名，提交后在项目设置中开启「外网映射」与 SSL 证书即可访问。

---

## 方式 B：Supervisor 守护 + 普通站点反向代理

1. 上传解压到 /www/wwwroot/daohangzhan，执行：
   chmod +x /www/wwwroot/daohangzhan/daohangzhan /www/wwwroot/daohangzhan/start.sh
2. 宝塔「软件商店」安装 **Supervisor管理器**，添加守护进程：
   - **启动命令**：/www/wwwroot/daohangzhan/start.sh
   - **运行目录**：/www/wwwroot/daohangzhan
3. 宝塔「网站 -> PHP项目(纯静态) -> 添加站点」绑定域名，进入站点「设置 -> 反向代理 -> 添加反向代理」：
   - **目标URL**：http://127.0.0.1:8080
   - **发送域名**：$host
   - 若需上传较大附件或自定义反代参数，可参考包内 nginx-bt.conf。

---

## 后台管理与常用维护

- **后台地址**：https://你的域名/admin（建议登录后在「系统设置」修改为自定义目录如 /console-8899，原 /admin 将自动返回 404）
- **默认账号 / 密码**：默认账号 admin，首次启动自动随机生成 32 位高强度密码并保存在 data/admin-init.key（权限 0600），可通过 cat data/admin-init.key 查看；登录后修改密码将自动清理该文件，建议同步修改后台目录
- **命令行重置密码或后台目录**：启动命令追加 -admin-user admin -admin-pass 你的新密码 或 -admin-path /admin 重启一次即可覆盖。
- **恢复纯净默认库**：停止服务并另行备份整个 data 目录，使用空数据目录重新启动。
- **HTTPS 反向代理提示**：程序已识别 X-Forwarded-Proto，宝塔开启 SSL 后规范链接（canonical）与站点地图（sitemap.xml）会自动输出 https://。
- **编码转换支持**：Linux 下抓取 GBK/GB18030 资源站依赖系统 iconv（主流 CentOS/Ubuntu/Debian 均已自带）。
`

const upgradeDoc = `# 技术导航站 · 增量升级包说明（不覆盖服务器数据）

本压缩包为【修复/增量升级包】，**仅包含全新编译的 Linux 主程序 daohangzhan**，
不包含 data/store.json、data/favicons/、data/media/、start.sh 或 nginx-bt.conf。

## 安全升级步骤（宝塔面板）
1. 在宝塔面板「网站 -> Go项目」或 Supervisor 中 **停止** 当前运行中的 daohangzhan 服务。
2. 打开项目目录（例如 /www/wwwroot/daohangzhan），上传本压缩包并解压，**仅覆盖 daohangzhan 主程序文件**。
3. 确认可执行权限：chmod +x /www/wwwroot/daohangzhan/daohangzhan
4. 重新 **启动** 服务即可。

## 数据保护说明
- 升级前先停机，备份旧程序及完整 data 目录到站外。程序启动后默认将 store.json 导入同目录 store.sqlite，不改写原 JSON。已有 SQLite 则以它为准，勿同时运行新旧两个进程。
- 每日快照在 data/snapshots，包含敏感数据，请在宝塔禁止外网访问 data 目录。点击和统计按照 10 秒批量提交，正常停止时刷新。
- 回退到 JSON 版本前，在当前版本停机后执行 ./daohangzhan -data data/store.json -export-json data/rollback.json，验收后保留原文件副本，将导出文件作为旧程序的 store.json。回退后再次升级前务必先移出过期的 store.sqlite 及其附属文件。
- 若需延用旧存储，请从首次启动就使用 -storage json，切勿混用两个数据源。
`

type archiveEntry struct {
	Name string
	Mode int64
	Data []byte
}

func main() {
	rootDir := flag.String("root", ".", "项目根目录")
	amd64Path := flag.String("amd64", "", "linux/amd64 二进制路径")
	arm64Path := flag.String("arm64", "", "linux/arm64 二进制路径")
	outDir := flag.String("out", "dist", "输出目录")
	version := flag.String("version", "v1.0.0", "发布版本号")
	mode := flag.String("mode", "both", "打包模式: upgrade(仅主程序增量包) | full(含data完整包) | both")
	flag.Parse()

	packMode := strings.ToLower(strings.TrimSpace(*mode))
	if packMode != "upgrade" && packMode != "full" && packMode != "both" {
		panic("无效的 -mode 参数，仅支持 upgrade | full | both")
	}

	ver := strings.TrimSpace(*version)
	if ver == "" {
		ver = "v1.0.0"
	}
	if !strings.HasPrefix(ver, "v") && !strings.HasPrefix(ver, "V") {
		ver = "v" + ver
	}
	if *amd64Path == "" || *arm64Path == "" {
		panic("必须指定 -amd64 与 -arm64 二进制路径")
	}
	if err := os.MkdirAll(*outDir, 0o755); err != nil {
		panic(err)
	}

	amdBin, err := os.ReadFile(*amd64Path)
	if err != nil {
		panic(err)
	}
	armBin, err := os.ReadFile(*arm64Path)
	if err != nil {
		panic(err)
	}

	prefix := "daohangzhan-" + ver
	var produced []string

	if packMode == "upgrade" || packMode == "both" {
		upNote := archiveEntry{Name: "升级说明-不覆盖数据.txt", Mode: 0o644, Data: []byte(strings.ReplaceAll(upgradeDoc, "\r\n", "\n"))}
		upAmdEntries := []archiveEntry{{Name: "daohangzhan", Mode: 0o755, Data: amdBin}, upNote}
		upArmEntries := []archiveEntry{{Name: "daohangzhan", Mode: 0o755, Data: armBin}, upNote}

		upAmdZip := filepath.Join(*outDir, prefix+"-upgrade-linux-amd64.zip")
		upAmdTar := filepath.Join(*outDir, prefix+"-upgrade-linux-amd64.tar.gz")
		upArmTar := filepath.Join(*outDir, prefix+"-upgrade-linux-arm64.tar.gz")

		if err := writeZip(upAmdZip, upAmdEntries); err != nil {
			panic(err)
		}
		if err := writeTarGz(upAmdTar, upAmdEntries); err != nil {
			panic(err)
		}
		if err := writeTarGz(upArmTar, upArmEntries); err != nil {
			panic(err)
		}
		if err := verifyZip(upAmdZip, 0x3e, true); err != nil {
			panic(err)
		}
		if err := verifyTarGz(upAmdTar, 0x3e, true); err != nil {
			panic(err)
		}
		if err := verifyTarGz(upArmTar, 0xb7, true); err != nil {
			panic(err)
		}
		produced = append(produced, upAmdZip, upAmdTar, upArmTar)
	}

	if packMode == "full" || packMode == "both" {
		sharedEntries, err := collectSharedEntries(*rootDir)
		if err != nil {
			panic(err)
		}
		amdEntries := append([]archiveEntry{{Name: "daohangzhan", Mode: 0o755, Data: amdBin}}, sharedEntries...)
		armEntries := append([]archiveEntry{{Name: "daohangzhan", Mode: 0o755, Data: armBin}}, sharedEntries...)

		amdZip := filepath.Join(*outDir, prefix+"-bt-linux-amd64.zip")
		amdTar := filepath.Join(*outDir, prefix+"-bt-linux-amd64.tar.gz")
		armTar := filepath.Join(*outDir, prefix+"-bt-linux-arm64.tar.gz")

		if err := writeZip(amdZip, amdEntries); err != nil {
			panic(err)
		}
		if err := writeTarGz(amdTar, amdEntries); err != nil {
			panic(err)
		}
		if err := writeTarGz(armTar, armEntries); err != nil {
			panic(err)
		}
		if err := verifyZip(amdZip, 0x3e, false); err != nil {
			panic(err)
		}
		if err := verifyTarGz(amdTar, 0x3e, false); err != nil {
			panic(err)
		}
		if err := verifyTarGz(armTar, 0xb7, false); err != nil {
			panic(err)
		}
		produced = append(produced, amdZip, amdTar, armTar)
	}

	for _, p := range produced {
		fi, _ := os.Stat(p)
		fmt.Printf("OK %s (%d bytes)\n", p, fi.Size())
	}
}

func collectSharedEntries(rootDir string) ([]archiveEntry, error) {
	entries := []archiveEntry{
		{Name: "start.sh", Mode: 0o755, Data: []byte(strings.ReplaceAll(startSH, "\r\n", "\n"))},
		{Name: "nginx-bt.conf", Mode: 0o644, Data: []byte(strings.ReplaceAll(nginxBTConf, "\r\n", "\n"))},
		{Name: "部署说明-宝塔面板.md", Mode: 0o644, Data: []byte(strings.ReplaceAll(deployDoc, "\r\n", "\n"))},
	}

	dataRoot := filepath.Join(rootDir, "data")
	if _, err := os.Stat(dataRoot); os.IsNotExist(err) {
		return entries, nil
	}
	err := filepath.WalkDir(dataRoot, func(path string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if strings.HasPrefix(d.Name(), "proxy-private.") || strings.HasSuffix(strings.ToLower(d.Name()), ".key") {
			return nil
		}
		if d.IsDir() && (path == filepath.Join(dataRoot, "favicons") || path == filepath.Join(dataRoot, "snapshots")) {
			return filepath.SkipDir
		}
		if d.IsDir() || strings.HasSuffix(strings.ToLower(d.Name()), ".tmp") {
			return nil
		}
		rel, err := filepath.Rel(rootDir, path)
		if err != nil {
			return err
		}
		rel = filepath.ToSlash(rel)
		if strings.Contains(rel, ".sqlite") {
			return nil
		}
		raw, err := os.ReadFile(path)
		if err != nil {
			return err
		}
		if rel == "data/store.json" {
			var doc map[string]any
			if err := json.Unmarshal(raw, &doc); err != nil {
				return fmt.Errorf("data/store.json 非法 JSON: %w", err)
			}
			delete(doc, "BaiduToken")
			delete(doc, "IndexKey")
			delete(doc, "Audit")
			delete(doc, "Searches")
			delete(doc, "Trash")
			if settings, ok := doc["settings"].(map[string]any); ok {
				delete(settings, "admin_pass_sha")
				delete(settings, "admin_salt")
				if r2, ok := settings["r2"].(map[string]any); ok {
					r2["enabled"] = false
					delete(r2, "access_key_id")
					delete(r2, "secret_access_key")
					delete(r2, "api_token")

				}
			}
			raw, err = json.MarshalIndent(doc, "", "  ")
			if err != nil {
				return err
			}
		}
		entries = append(entries, archiveEntry{Name: rel, Mode: 0o644, Data: raw})
		return nil
	})
	return entries, err
}

func writeZip(outPath string, entries []archiveEntry) error {
	f, err := os.Create(outPath)
	if err != nil {
		return err
	}
	defer f.Close()

	zw := zip.NewWriter(f)
	now := time.Now()
	for _, e := range entries {
		hdr := &zip.FileHeader{
			Name:     e.Name,
			Method:   zip.Deflate,
			Modified: now,
		}
		hdr.CreatorVersion = 3 << 8
		hdr.SetMode(fs.FileMode(e.Mode))
		w, err := zw.CreateHeader(hdr)
		if err != nil {
			return err
		}
		if _, err := w.Write(e.Data); err != nil {
			return err
		}
	}
	return zw.Close()
}

func writeTarGz(outPath string, entries []archiveEntry) error {
	f, err := os.Create(outPath)
	if err != nil {
		return err
	}
	defer f.Close()

	gw, err := gzip.NewWriterLevel(f, gzip.BestCompression)
	if err != nil {
		return err
	}
	tw := tar.NewWriter(gw)
	now := time.Now()

	seenDirs := map[string]bool{}
	for _, e := range entries {
		dir := filepath.ToSlash(filepath.Dir(e.Name))
		if dir != "." && dir != "" {
			parts := strings.Split(dir, "/")
			cur := ""
			for _, p := range parts {
				if cur == "" {
					cur = p
				} else {
					cur += "/" + p
				}
				if !seenDirs[cur] {
					seenDirs[cur] = true
					if err := tw.WriteHeader(&tar.Header{
						Name:     cur + "/",
						Mode:     0o755,
						Typeflag: tar.TypeDir,
						ModTime:  now,
					}); err != nil {
						return err
					}
				}
			}
		}
		if err := tw.WriteHeader(&tar.Header{
			Name:     e.Name,
			Mode:     e.Mode,
			Size:     int64(len(e.Data)),
			Typeflag: tar.TypeReg,
			ModTime:  now,
		}); err != nil {
			return err
		}
		if _, err := tw.Write(e.Data); err != nil {
			return err
		}
	}
	if err := tw.Close(); err != nil {
		return err
	}
	return gw.Close()
}

func verifyELFAndCommon(name string, data []byte, wantMachine uint16) error {
	if len(data) < 20 || !bytes.HasPrefix(data, []byte{0x7f, 'E', 'L', 'F'}) {
		return fmt.Errorf("%s 非法 ELF 头", name)
	}
	machine := binary.LittleEndian.Uint16(data[18:20])
	if machine != wantMachine {
		return fmt.Errorf("%s ELF e_machine=0x%x, 期望 0x%x", name, machine, wantMachine)
	}
	return nil
}

func verifyZip(zipPath string, wantMachine uint16, upgradeOnly bool) error {
	zr, err := zip.OpenReader(zipPath)
	if err != nil {
		return err
	}
	defer zr.Close()

	var gotBin, gotStart bool
	for _, f := range zr.File {
		if upgradeOnly && (strings.HasPrefix(f.Name, "data/") || f.Name == "start.sh" || f.Name == "nginx-bt.conf") {
			return fmt.Errorf("%s 增量升级包禁止包含会覆盖服务器的文件: %s", zipPath, f.Name)
		}
		rc, err := f.Open()
		if err != nil {
			return err
		}
		data, err := io.ReadAll(rc)
		_ = rc.Close()
		if err != nil {
			return err
		}
		switch f.Name {
		case "daohangzhan":
			if f.Mode().Perm()&0o111 == 0 {
				return fmt.Errorf("%s zip daohangzhan 缺少可执行权限: %v", zipPath, f.Mode())
			}
			if err := verifyELFAndCommon(f.Name, data, wantMachine); err != nil {
				return err
			}
			gotBin = true
		case "start.sh":
			if f.Mode().Perm()&0o111 == 0 {
				return fmt.Errorf("%s zip start.sh 缺少可执行权限: %v", zipPath, f.Mode())
			}
			if bytes.Contains(data, []byte("\r")) {
				return fmt.Errorf("start.sh 包含 CRLF")
			}
			gotStart = true
		case "data/store.json":
			var js any
			if err := json.Unmarshal(data, &js); err != nil {
				return err
			}
		}
	}
	if !gotBin || (!upgradeOnly && !gotStart) {
		return fmt.Errorf("%s 缺少关键文件 bin=%v start=%v", zipPath, gotBin, gotStart)
	}
	return nil
}

func verifyTarGz(tgzPath string, wantMachine uint16, upgradeOnly bool) error {
	f, err := os.Open(tgzPath)
	if err != nil {
		return err
	}
	defer f.Close()
	gr, err := gzip.NewReader(f)
	if err != nil {
		return err
	}
	defer gr.Close()
	tr := tar.NewReader(gr)

	var gotBin, gotStart bool
	for {
		hdr, err := tr.Next()
		if err == io.EOF {
			break
		}
		if err != nil {
			return err
		}
		if hdr.Typeflag != tar.TypeReg {
			continue
		}
		if upgradeOnly && (strings.HasPrefix(hdr.Name, "data/") || hdr.Name == "start.sh" || hdr.Name == "nginx-bt.conf") {
			return fmt.Errorf("%s 增量升级包禁止包含会覆盖服务器的文件: %s", tgzPath, hdr.Name)
		}
		data, err := io.ReadAll(tr)
		if err != nil {
			return err
		}
		switch hdr.Name {
		case "daohangzhan":
			if hdr.Mode&0o111 == 0 {
				return fmt.Errorf("%s tar daohangzhan 缺少可执行权限: %o", tgzPath, hdr.Mode)
			}
			if err := verifyELFAndCommon(hdr.Name, data, wantMachine); err != nil {
				return err
			}
			gotBin = true
		case "start.sh":
			if hdr.Mode&0o111 == 0 {
				return fmt.Errorf("%s tar start.sh 缺少可执行权限: %o", tgzPath, hdr.Mode)
			}
			if bytes.Contains(data, []byte("\r")) {
				return fmt.Errorf("start.sh 包含 CRLF")
			}
			gotStart = true
		case "data/store.json":
			var js any
			if err := json.Unmarshal(data, &js); err != nil {
				return err
			}
		}
	}
	if !gotBin || (!upgradeOnly && !gotStart) {
		return fmt.Errorf("%s 缺少关键文件 bin=%v start=%v", tgzPath, gotBin, gotStart)
	}
	return nil
}
