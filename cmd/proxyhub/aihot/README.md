# AIHOT 网桥接入包 1.0.0

适用于 /opt/AIHOT、aihot_default 默认命名的 Docker 网桥、网关 172.19.0.1，以及同宿主机已安装的 ProxyHub v1.16.0。依赖 /usr/lib/systemd/systemd-socket-proxyd。遇到环境不符请停止，不要开放公网代理。

1. 将包上传到国外服务器 /root/aihot-bridge 并解压。确认 ProxyHub 上游正常，新增项目 aihot，来源 127.0.0.1，并发 8，保存生成密码。
2. 避开采集任务，在宝塔终端执行 cd /root/aihot-bridge && bash bridge.sh install 。会短暂重建 api 和 worker，保留数据库和卷。不会修改 SSH 或 ProxyHub。脚本将 .env 备份到 /var/lib/dhz-aihot-bridge 私有目录，不要分享该目录。
3. 两个容器都显示握手通过后，AIHOT 国内采集代理填 SOCKS5、172.19.0.1、11080 和项目凭据。指定采集目标域名，启用、保存并用信源预览验证。握手只检查协议协商，未验证密码与国内出口。
4. bash bridge.sh check 可重复检查。若失败，查看 journalctl -u dhz-aihot-bridge.socket -u dhz-aihot-bridge.service -n 30。Docker 网络被删除并重建后，网桥名称可能变化，需回滚后重新安装。
5. 回滚前先停用 AIHOT 内的代理，执行 bash bridge.sh rollback 。如 .env 已被改动则停止，需手动核对备份，避免损失新配置。已保存的 AIHOT 后台代理参数不会被清除。

systemd 仅在该网桥地址和网卡上监听，转到 127.0.0.1:11080。网桥内其他容器也能发起认证，ProxyHub 看到的来源统一是本机，请仅在可信网络使用并为每个项目单独分配密码。不要将管理端口、SSH 转发端口或代理端口发布到公网。
