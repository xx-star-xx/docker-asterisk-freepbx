# EC20 网关配置与构建

这套示例对应 Debian 12 x86-64 虚拟机、单只 EC20 和 Docker Compose。配置示例使用 `phone.example.com` 和保留地址 `203.0.113.10`，替换成自己的域名、公开地址和家庭网段后使用。先在可信内网验证，再开放电话和短信端口。

## 构建用的本地文件

以下命令从仓库根目录执行。短信服务的 Go 模块要求 Go 1.25.1 或更新的兼容版本。号段索引在本地从固定版本的公开资料生成。

```sh
(cd sms_send && CGO_ENABLED=0 go build -trimpath -o ../deploy/sms-gateway .)

geo_source=a82c3ec0ceafc4ff71feae633a180f23e3d8d336
geo_data=$(mktemp)
curl -fsSL "https://raw.githubusercontent.com/google/libphonenumber/$geo_source/resources/geocoding/zh/86.txt" -o "$geo_data"
python3 deploy/build-caller-regions.py "$geo_data" deploy/caller-regions.sqlite3 --commit "$geo_source"
rm -f "$geo_data"
```

## 部署前的配置

1. 复制 `.env.example` 为 `deploy/.env`，复制 `mysql-init.example.sql` 为 `deploy/mysql-init.sql`。分别填入独立的随机凭据，SQL 中的应用数据库密码与 `.env` 的 `APP_DB_PASSWORD` 一致。使用十六进制随机值可避免 SQL 和 shell 引号转义问题。两个实际配置文件设为 `0600`。
2. 通过 `lsusb`、`/dev/serial/by-id/` 和 `/proc/asound/cards` 核对 VM 内的 EC20、AT 串口和 UAC 声卡。用设备实际路径设置 `EC20_AT_DEVICE`，再核对 `quectel.conf` 的 ALSA 声卡名。
3. 把受信任证书 `fullchain.pem` 和配对的 `privkey.pem` 放在 `EC20_TLS_DIRECTORY`。Asterisk 进程需要对两者有读取权限。按实际网段与公网地址修改 `pjsip.transports_custom.conf`，按实际域名修改 Nginx 的 `server_name`。用 DDNS 做公网入口时，同步维护外部信令和媒体地址。
4. 创建 `deploy/secrets/telegram-proxy.env`，设为 `0600`，配置一行 `TELEGRAM_PROXY_URL=socks5://...`。Telegram 尚未启用时可用空文件占位，等配置好代理后再在短信页面绑定机器人。

用以下命令核对 Compose 并启动。待 FreePBX 初始化完成后，在新环境中执行一次 PBX 初始化脚本。已有运行环境的账号和路由从 FreePBX 管理界面核对。

```sh
docker compose --env-file deploy/.env -f deploy/compose.yaml config --quiet
docker compose --env-file deploy/.env -f deploy/compose.yaml up -d --build
docker compose --env-file deploy/.env -f deploy/compose.yaml ps
docker exec ec20-freepbx php /usr/local/bin/configure-pbx.php
docker exec ec20-freepbx fwconsole reload
docker exec ec20-freepbx asterisk -rx 'quectel show devices'
docker exec ec20-freepbx asterisk -rx 'pjsip show transports'
```

## 电话和短信的公网入口

Nginx 示例在虚拟机宿主侧监听 HTTPS `18443` 并转给 `127.0.0.1:1285`。把 TLS 证书目录和 `server_name` 调整好，再用 `nginx -t` 检查并启用。SIP TLS 使用 TCP `15061`，单卡布局使用 UDP `20000–20003`。只转发这些已配置的电话和短信入口。FreePBX 管理界面和数据库端口留在受控网络。

Groundwire 使用分机 `6001`、SIP TLS、双向 DTLS Required、ICE 和通知来电。先拨 `*43` 核对媒体，再试运营商短信、外呼和锁屏来电。移动网络与家庭 Wi-Fi 分别测试。公网使用 DDNS 时，内网可把电话域名覆写成 VM 地址，公网继续解析到当前外部地址。

## 第三方源码及数据

- `quectel-uac.patch` 基于 `asterisk-chan-quectel` 的 `3d45c7f072131296a7e3c1a4faf5bb18751dbd87`。Dockerfile 在本机获取对应源码、应用补丁并编译。驱动采用 GPLv2，许可证和版权声明见 `quectel.LICENSE` 和 `quectel.COPYRIGHT`。 [驱动源码](https://github.com/IchthysMaranatha/asterisk-chan-quectel)
- 离线号段数据来自 `libphonenumber` 的中文号段文件，由 `build-caller-regions.py` 转为 SQLite。生成的数据保留来源、原始通知与校验值。 `caller-regions.LICENSE` 是 Apache-2.0 许可证。 [号段数据来源](https://github.com/google/libphonenumber/blob/a82c3ec0ceafc4ff71feae633a180f23e3d8d336/resources/geocoding/zh/86.txt)
