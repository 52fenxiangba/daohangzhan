#!/bin/bash
set -eu
cd "$(dirname "$0")"
[ "$(id -u)" = 0 ] && [ "$(uname -m)" = x86_64 ] || exit 1
state=/var/lib/dhz-proxyhub
unit=/etc/systemd/system/dhz-proxyhub.service
bin=/usr/local/bin/dhz-proxyhub
if [ -e "$unit" ] || [ -e "$bin" ] || [ -e "$state" ] || id dhzproxyhub >/dev/null 2>&1; then
 echo "检测到已有安装或同名账号，保留原配置并退出"; exit 1
fi
if ss -lntH | grep -Eq ':(11080|19090)[[:space:]]';then echo "端口已被占用";exit 1;fi
useradd -r -U -M -d "$state" -s /sbin/nologin dhzproxyhub
install -d -m700 -o dhzproxyhub -g dhzproxyhub "$state"
install -m755 proxyhub "$bin"
cat > "$unit" <<'UNIT'
[Unit]
Description=DHZ ProxyHub
After=network.target
[Service]
User=dhzproxyhub
WorkingDirectory=/var/lib/dhz-proxyhub
ExecStart=/usr/local/bin/dhz-proxyhub
Restart=on-failure
RestartSec=5
UMask=0077
NoNewPrivileges=yes
PrivateTmp=true
ProtectHome=true
ProtectSystem=full
[Install]
WantedBy=multi-user.target
UNIT
systemctl daemon-reload
systemctl enable dhz-proxyhub
systemctl start dhz-proxyhub
sleep 2
systemctl is-active dhz-proxyhub
curl -sS --noproxy '*' --max-time 4 -o /dev/null -w '%{http_code}' http://127.0.0.1:19090/ | grep -qx 401
echo "管理账号 admin，密码见 $state/admin.key"
