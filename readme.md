## EC20 网关的个人改造分支

这个分支以 `scjtqs2/docker-asterisk-freepbx` 的 `a9ed8fcf24830d343059487ceb1192bf04a8f221` 为基线，记录在飞牛 NAS 的独立 Debian 虚拟机上的部署改动。下文保留原项目说明。 [上游仓库](https://github.com/scjtqs2/docker-asterisk-freepbx) · [基准提交](https://github.com/scjtqs2/docker-asterisk-freepbx/commit/a9ed8fcf24830d343059487ceb1192bf04a8f221)

- 入站短信通过 AGI 写入事件并交给本地服务，出站用结构化 AMI 请求。短信页面按文本显示消息。
- 短信后台按线路管理收发。Telegram 支持绑定线路、接收通知及回复。Bark 提供可选提醒。
- 保留 PJSIP TLS 和 DTLS-SRTP，补上 ICE、锁屏来电、号码显示及 UAC 音频缓冲配置。
- 在独立虚拟机中运行，容器按需映射 EC20 的 AT 串口和 `/dev/snd`。

此分支提供源码、配置示例和测试。`deploy/` 内的配置要按实际网络和硬件填写。单只 EC20 已在实机验证。多条短信线路已做模拟测试，实体多卡并发和从空白 VM 的整套复现仍待验证。 [配置与构建记录](deploy/README.md)

原项目及第三方组件的版权和许可按各自来源保留。`deploy/` 内附 EC20 驱动和离线号段数据的许可文件。此分支保留上游历史。

# 说明
> freepbx 安装和配置起来很麻烦，还各种bug。尤其是想要在arm板子上跑支持很少，于是自己做了个镜像自己用。
> 
> 纯 docker运行，支持arm64(rk3588上在跑)和x86

集成了如下内容：

+ asterisk 20
+ [asterisk-chan-quectel](https://github.com/IchthysMaranatha/asterisk-chan-quectel) 模块
+ freepbx 17
+ php8.2
+ acme.sh 自动生成证书脚本
+ postfix通过smtp发送邮件配置
+ fail2ban
+ 短信转发脚本
+ 4g语音转trunk。具体转发到哪个sip账号，在freepbx里面自行配置即可

# sms_send发送短信api
> 查看你配置的`SMS_SEND_PORT`环境变量，这里就以`1285`为例
> 
> 查看你配置的`FORWARD_SECRET`环境变量，这里就用`YOUR_FORWARD_SECRET`为例
> 
> 已添加了一个简单的前端页面。访问`http://<your_server_ip>:<SMS_SEND_PORT>/` 即可
```shell
curl --location --request POST 'http://<your_server_ip>:1285/api/v1/sms/send' \
--header 'Content-Type: application/json' \
--header 'X-Auth-Secret: YOUR_FORWARD_SECRET' \
--data '{
    "recipient": "目标手机号码",
    "message": "这是您的短信内容。\n可以包含换行符。",
    "device": "quectel0"
}'
```

对接demo可以参考 https://github.com/scjtqs2/bot_app_chat/blob/master/sms_asterisk.go

部署可以参考 [博客说明](https://jose.scjtqs.com/linux_about/2025-11-20-2211/%e9%80%9a%e8%bf%87docker%e9%83%a8%e7%bd%b2-asterisk-freepbx-asterisk-chan-quectel-%e5%ae%9e%e7%8e%b0%e7%9f%ad%e4%bf%a1%e8%bd%ac%e5%8f%91%e8%af%ad%e9%9f%b3%e9%80%9a%e8%af%9d%e8%bd%ac%e5%8f%91.html)
