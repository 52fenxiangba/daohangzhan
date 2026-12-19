#!/usr/bin/env bash
set -euo pipefail

# 用法: bash replace-server-email.sh [项目目录，默认 /www/wwwroot/daohangzhan]
DIR="${1:-/www/wwwroot/daohangzhan}"
OLD="52fenxiangba@gamil.com"
NEW="52fenxiangba@gmail.com"

if [ ! -d "$DIR/data" ]; then
  echo "错误: 未找到数据目录 $DIR/data" >&2
  exit 1
fi

if pgrep -f "$DIR/daohangzhan" >/dev/null 2>&1; then
  echo "错误: 检测到 $DIR/daohangzhan 仍在运行，请先在宝塔停止该 Go 项目后再执行替换" >&2
  exit 1
fi

SQLITE_FILE="$DIR/data/store.sqlite"
JSON_FILE="$DIR/data/store.json"
if [ ! -f "$SQLITE_FILE" ] && [ ! -f "$JSON_FILE" ]; then
  echo "错误: 未找到 $SQLITE_FILE 或 $JSON_FILE" >&2
  exit 1
fi

umask 077
STAMP="$(date +%Y%m%d-%H%M%S)"
PARENT_DIR="$(cd "$(dirname "$DIR")" && pwd)"
BACKUP_DIR="$PARENT_DIR/daohangzhan-email-backup-$STAMP"
mkdir -p "$BACKUP_DIR"

for f in "$DIR/data/store.sqlite" "$DIR/data/store.sqlite-wal" "$DIR/data/store.sqlite-shm" "$DIR/data/store.json"; do
  if [ -f "$f" ]; then
    cp -p "$f" "$BACKUP_DIR/"
  fi
done
echo "已备份原始数据至站外目录: $BACKUP_DIR"

if command -v python3 >/dev/null 2>&1; then
  python3 - "$SQLITE_FILE" "$JSON_FILE" "$OLD" "$NEW" <<'PY'
import json
import os
import re
import sqlite3
import sys

sqlite_path, json_path, old_email, new_email = sys.argv[1:5]
pat = re.compile(re.escape(old_email), re.IGNORECASE)

if os.path.isfile(sqlite_path):
    conn = sqlite3.connect(sqlite_path)
    try:
        cur = conn.cursor()
        state_changed = 0
        for row_id, doc in cur.execute("SELECT id, doc FROM state").fetchall():
            text = doc.decode("utf-8") if isinstance(doc, (bytes, bytearray)) else str(doc)
            replaced, n = pat.subn(new_email, text)
            if n > 0:
                json.loads(replaced)
                cur.execute("UPDATE state SET doc = ? WHERE id = ?", (replaced.encode("utf-8"), row_id))
                state_changed += n
        sites_changed = 0
        for row_id, doc in cur.execute("SELECT id, doc FROM sites").fetchall():
            text = doc.decode("utf-8") if isinstance(doc, (bytes, bytearray)) else str(doc)
            replaced, n = pat.subn(new_email, text)
            if n > 0:
                json.loads(replaced)
                cur.execute("UPDATE sites SET doc = ? WHERE id = ?", (replaced.encode("utf-8"), row_id))
                sites_changed += n
        conn.commit()
        remain = 0
        for (doc,) in cur.execute("SELECT doc FROM state").fetchall() + cur.execute("SELECT doc FROM sites").fetchall():
            text = doc.decode("utf-8") if isinstance(doc, (bytes, bytearray)) else str(doc)
            remain += len(pat.findall(text))
        print(f"SQLite 替换完成: state 替换 {state_changed} 处, sites 替换 {sites_changed} 处, 剩余残留 {remain} 处")
        if remain != 0:
            sys.exit(2)
    finally:
        conn.close()

if os.path.isfile(json_path):
    with open(json_path, "r", encoding="utf-8") as f:
        raw = f.read()
    replaced, n = pat.subn(new_email, raw)
    if n > 0:
        json.loads(replaced)
        tmp = json_path + ".tmp"
        with open(tmp, "w", encoding="utf-8") as f:
            f.write(replaced)
        os.chmod(tmp, 0o600)
        os.replace(tmp, json_path)
    remain = len(pat.findall(replaced if n > 0 else raw))
    print(f"store.json 替换完成: 替换 {n} 处, 剩余残留 {remain} 处")
    if remain != 0:
        sys.exit(2)
PY
else
  echo "未检测到 python3，改用 sqlite3/sed 回退模式..."
  if [ -f "$SQLITE_FILE" ]; then
    if ! command -v sqlite3 >/dev/null 2>&1; then
      echo "错误: 服务器既无 python3 也无 sqlite3，无法安全修改 store.sqlite" >&2
      exit 1
    fi
    sqlite3 "$SQLITE_FILE" "BEGIN; UPDATE state SET doc = CAST(REPLACE(CAST(doc AS TEXT), '$OLD', '$NEW') AS BLOB) WHERE CAST(doc AS TEXT) LIKE '%$OLD%'; UPDATE sites SET doc = CAST(REPLACE(CAST(doc AS TEXT), '$OLD', '$NEW') AS BLOB) WHERE CAST(doc AS TEXT) LIKE '%$OLD%'; COMMIT;"
    echo "SQLite (sqlite3 CLI) 替换完成"
  fi
  if [ -f "$JSON_FILE" ]; then
    sed -i "s|$OLD|$NEW|g" "$JSON_FILE"
    echo "store.json (sed) 替换完成"
  fi
fi

echo "全部替换完成，现在可以在宝塔启动 daohangzhan 项目。"
