#!/bin/bash
set -euo pipefail
umask 077
cd "$(dirname "$0")"
bin=/usr/local/bin/dhz-proxyhub
backup=/var/backups/dhz-proxyhub-pre-1.17.0
[[ $EUID == 0 && $(uname -m) == x86_64 && -x $bin ]] || exit 1
deploy(){
 install -m755 "$1" "$bin.new" && mv -f "$bin.new" "$bin" &&
 systemctl restart dhz-proxyhub && sleep 2 &&
 systemctl is-active --quiet dhz-proxyhub &&
 [[ $(curl --noproxy '*' -sS -o /dev/null --max-time 5 -w '%{http_code}' http://127.0.0.1:19090/) == 401 ]]
}
case ${1:-upgrade} in
 rollback) deploy "$backup/proxyhub"; echo '已恢复旧版程序，保留当前数据';;
 upgrade)
 [[ -s proxyhub && -f /var/lib/dhz-proxyhub/hub.json ]] || exit 1
 mkdir -p /var/backups
 mkdir -m700 "$backup" || { echo '已有备份，未覆盖'; exit 1; }
 cp -p "$bin" "$backup/proxyhub"
 cp -a /var/lib/dhz-proxyhub "$backup/data"
 if ! deploy proxyhub; then
   echo '升级检查失败，尝试恢复旧程序'
   deploy "$backup/proxyhub"
   exit 1
 fi
 echo "ProxyHub 升级完成，私有备份在 $backup"
 ;;
 *) exit 1;;
esac
