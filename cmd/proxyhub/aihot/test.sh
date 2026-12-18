#!/bin/bash
# Run on Git Bash or Linux. All system paths are replaced in a temporary fixture.
set -eu
cd "$(dirname "$0")"
bash -n bridge.sh
tmp=$(mktemp -d)
trap 'rm -f "$tmp/.env" "$tmp/fixture" "$tmp/expected"' EXIT
sed -e 's|cd /opt/AIHOT|cd "$tmp"|' -e 's|/etc/systemd/system/|./|' -e 's|/var/lib/|./|' -e 's|/usr/lib/systemd/systemd-socket-proxyd|/bin/bash|' -e 's/\$EUID == 0/1 == 1/' bridge.sh > "$tmp/fixture"
cd "$tmp"
export tmp
systemctl(){ :; }
ss(){ echo 'LISTEN 127.0.0.1:11080 local'; }
ip(){ echo 'inet 172.19.0.1/16'; }
docker(){
 case "$1 $2" in
 "network inspect") printf "bridge %s %064d\n" "${gw:-172.19.0.1}" 1;;
 "inspect -f") printf "%064d\n" 1;;
 "compose ps") echo cid;;
 "compose exec") cat >/dev/null; [[ ${fail:-no} != yes ]];;
 "compose up"|"compose config") :;;
 *) return 1;;
 esac
}
export -f docker ip ss systemctl
echo 'OTHER=ok' > expected
cp expected .env
if gw=10.0.0.1 bash fixture install; then exit 1; fi
cmp .env expected
bash fixture install
grep -Fx 'AIHOT_PROXY_TUNNEL=172.19.0.1:11080' .env
grep -Fx 'BindToDevice=br-000000000000' dhz-aihot-bridge.socket
bash fixture rollback
cmp .env expected
sleep 1
if fail=yes bash fixture install; then exit 1; fi
cmp .env expected
[[ ! -f dhz-aihot-bridge.socket ]]
echo 'PASS network guard, install, rollback, failed handshake recovery'
