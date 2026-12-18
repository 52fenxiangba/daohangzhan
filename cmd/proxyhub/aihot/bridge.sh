#!/bin/bash
set -Eeuo pipefail
umask 077
cd /opt/AIHOT
unit=dhz-aihot-bridge
base=/etc/systemd/system/$unit
backup=/var/lib/$unit
endpoint=172.19.0.1:11080
die(){ echo "$*" >&2; exit 1; }
[[ $EUID == 0 && -f .env && ! -L .env ]] || die '请以 root 执行并检查 /opt/AIHOT/.env'
unset AIHOT_PROXY_TUNNEL
recreate(){
 docker compose up -d --no-build --no-deps --force-recreate api worker
}
restore(){
 if [[ -f $backup/changed ]]; then
   if ! cmp -s .env "$backup/original.env"; then
     cmp -s .env "$backup/applied.env" || die "检测到 .env 有新改动，避免覆盖，请手动对照 $backup/original.env"
     cp -p "$backup/original.env" .env
   fi
   recreate
 fi
 systemctl stop "$unit.socket" "$unit.service" || true
 systemctl disable "$unit.socket" || true
 for ext in socket service; do
   if [[ -f $base.$ext ]]; then mv "$base.$ext" "$backup/$ext.retired"; fi
 done
 systemctl daemon-reload
 mv "$backup" "$backup.rolled-back.$(date +%s)"
 echo '已回滚，保留私有备份'
}
check(){
 for svc in api worker; do
   docker compose exec -T "$svc" node - "$endpoint" <<'JS'
const expected=process.argv[2]
if(process.env.AIHOT_PROXY_TUNNEL!==expected) throw Error("AIHOT_PROXY_TUNNEL 未生效")
const [host,port]=expected.split(":")
const c=require("node:net").createConnection({host,port:Number(port)})
let data=Buffer.alloc(0)
const timer=setTimeout(()=>process.exit(1),5000)
c.on("connect",()=>c.write(Buffer.from([5,1,2])))
c.on("data",b=>{
 data=Buffer.concat([data,b])
 if(data.length<2)return
 if(data[0]!==5||data[1]!==2)process.exit(1)
 clearTimeout(timer)
 c.destroy()
})
JS
   echo "$svc $endpoint SOCKS5 握手通过"
 done
}
case ${1:-check} in
 check) check; exit 0;;
 rollback) [[ -f $backup/original.env ]] || die '没有本次安装备份'; restore; exit 0;;
 install) ;;
 *) die '使用 bash bridge.sh install | check | rollback';;
esac
[[ ! -e $backup && ! -e $base.socket && ! -e $base.service ]] || die '已有安装或备份，请先 check 或 rollback'
proxy=/usr/lib/systemd/systemd-socket-proxyd
[[ -x $proxy ]] || die '系统缺少 systemd-socket-proxyd，尚未修改配置'
systemctl is-active --quiet dhz-proxyhub || die '请先启动 ProxyHub'
ss -lnt | grep -E '127\.0\.0\.1:11080[[:space:]]' >/dev/null || die '找不到本机 ProxyHub'
docker compose config -q
info=$(docker network inspect aihot_default --format '{{.Driver}} {{(index .IPAM.Config 0).Gateway}} {{.Id}}')
read -r driver gateway id <<< "$info"
[[ $driver == bridge && $gateway == 172.19.0.1 && $id =~ ^[0-9a-f]{64}$ ]] || die '网关或网络类型变化，停止安装'
dev=br-${id:0:12}
ip -4 addr show dev "$dev" | grep -F 'inet 172.19.0.1/' >/dev/null || die '未找到对应 Docker 网桥'
for svc in api worker; do
 cid=$(docker compose ps -q "$svc")
 [[ -n $cid && $(docker inspect -f '{{(index .NetworkSettings.Networks "aihot_default").NetworkID}}' "$cid") == "$id" ]] || die "$svc 网络不匹配"
done
if grep -Eq '^[[:space:]]*(export[[:space:]]+)?AIHOT_PROXY_TUNNEL[[:space:]]*=' .env; then
 die '已有隧道变量，未覆盖，请核对'
fi
mkdir -m700 "$backup"
cp -p .env "$backup/original.env"
cp -p .env "$backup/applied.env"
printf '\nAIHOT_PROXY_TUNNEL=%s\n' "$endpoint" >> "$backup/applied.env"
trap 'trap - ERR; echo "安装失败，尝试回滚"; restore; exit 1' ERR
cat > "$base.socket" <<EOF
[Unit]
Description=AIHOT bridge to local ProxyHub
After=docker.service
Wants=docker.service
[Socket]
ListenStream=$endpoint
BindToDevice=$dev
[Install]
WantedBy=multi-user.target
EOF
cat > "$base.service" <<EOF
[Unit]
Description=AIHOT ProxyHub socket forwarder
After=dhz-proxyhub.service
Wants=dhz-proxyhub.service
[Service]
User=dhzproxyhub
ExecStart=$proxy 127.0.0.1:11080
NoNewPrivileges=true
PrivateTmp=true
ProtectHome=true
ProtectSystem=full
EOF
chmod 644 "$base.socket" "$base.service"
systemctl daemon-reload
systemctl enable "$unit.socket"
systemctl start "$unit.socket"
touch "$backup/changed"
cp -p "$backup/applied.env" .env
recreate
check
trap - ERR
echo "接入完成，AIHOT 使用 SOCKS5 $endpoint，账号密码在 ProxyHub 创建"
