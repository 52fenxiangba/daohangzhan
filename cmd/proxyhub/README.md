# ProxyHub v1.16.0

仅安装在持有本地 SSH 转发端口的国外 Linux x86_64 服务器。无需改国内 Dante，也无需开放公网端口。现有项目仍可使用 1080，直连 1080 的流量不受本服务统计或限制。只适合可信同机项目，容器中的 127.0.0.1 指向容器自身。

1. 宝塔上传独立压缩包到 /root/proxyhub 并解压。首次安装执行 `cd /root/proxyhub && bash install.sh`。脚本创建低权限账号、私有数据目录、systemd 服务，遇到已有安装会退出。查看密码用 `cat /var/lib/dhz-proxyhub/admin.key; echo`。
2. 自己电脑运行 `ssh -N -L 127.0.0.1:19090:127.0.0.1:19090 root@SERVER_IP`，将 SERVER_IP 替换为国外服务器 IP，需要时加 -p 实际SSH端口或改用允许转发的账号。保持窗口打开，浏览器访问 http://127.0.0.1:19090/ ，用 admin 登录。不要反代到公网。
3. 添加上游端口 1080、账号 dhzproxy 和原代理密码。每分钟检测一次，刷新查看。备用节点须预先建立其他本机 SSH 转发，按顺序尝试，接通后不会重放请求。隧道重连由原 SSH 服务维护，ProxyHub 只自动重启自身并在新连接时重试节点。
4. 添加项目账号，如 aihot，立即保存一次性密码。项目填写 SOCKS5、127.0.0.1、11080 和新账号密码。可先执行 `curl --noproxy '' --socks5-hostname 127.0.0.1:11080 --proxy-user aihot --max-time 25 https://myip.ipip.net/`，按提示输入新密码，核对国内出口后逐个切换。只允许公网 IPv4 TCP 80/443，域名在国外网关解析，单连接最长 10 分钟。来源白名单限单个回环 IPv4，项目间依靠不同密码区分。
5. 可选域名。在国外 /etc/hosts 增加一行 `127.0.0.1 proxy.example.com`（替换为自己的域名），用 getent ahostsv4 proxy.example.com 验证，再填入管理页。导航站 v1.16.0 支持该别名。删除别名前先恢复项目配置为 IP。
6. 只读状态接口 `curl -u admin http://127.0.0.1:19090/api/status`。仅供管理员，不要给项目分发管理凭据。统计按服务器本地日期、已结束且已认证的连接计数，每 10 秒落盘。失败指未建成连接，不包括 HTTP 错误。节点检测会向百度发起请求。
7. 数据备份用 `cp -a /var/lib/dhz-proxyhub /root/proxyhub-backup-$(date +%Y%m%d-%H%M%S)`。包含上游明文密码及管理密钥，严禁上传。恢复时先停止服务，用备份中的 hub.json 和 admin.key 覆盖对应文件并保留属主权限，随后启动服务。排查用 `journalctl -u dhz-proxyhub -n 30`。
8. 回滚时先将项目改回 127.0.0.1:1080 和原凭据，再执行 `systemctl stop dhz-proxyhub && systemctl disable dhz-proxyhub`。保留配置，重新启用用 `systemctl enable dhz-proxyhub && systemctl start dhz-proxyhub`。导航站如需降级另用 v1.15.0 恢复包。

## v1.17.0 升级

适用于已安装 ProxyHub 的 Linux amd64 主机。上传升级包到单独的私有目录并解压，运行 `bash upgrade.sh`，服务会短暂重启。脚本备份原程序和配置，回滚用 `bash upgrade.sh rollback`，保留当前数据。不要把私有备份放进网站目录。

线路对比只允许不带账号、查询参数的公网 HTTPS 地址，固定同一 IPv4，仅显示首个响应状态与耗时。测试会分别从宿主机和选中上游发送一次 GET，不会验证项目密码。请使用公开且允许测试的地址。认证记录在内存中保留最近 30 条，重启清空。管理入口在一分钟窗口内累计 10 次错误认证后暂停接受所有账号认证到窗口结束，代理流量不受影响。建议继续限制管理入口的外部访问。
