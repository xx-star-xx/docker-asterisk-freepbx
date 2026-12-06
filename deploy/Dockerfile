FROM scjtqs/asterisk-freepbx@sha256:4137f6bfe7d4ae0d7f480bc0e8e6b00381c608a4c9ce90ebbe85296fee50a045
RUN sed -i 's|http://mirrors.aliyun.com/ubuntu/|https://mirrors.ustc.edu.cn/ubuntu/|g' /etc/apt/sources.list.d/ubuntu.sources && apt-get update && DEBIAN_FRONTEND=noninteractive apt-get -y --no-install-recommends upgrade && rm -rf /var/lib/apt/lists/*
# Debian ships three alternative voicemail backends; autoloading IMAP wins over
# file storage and can crash on shutdown with an unconfigured IMAP mailbox.
RUN mkdir -p /usr/lib64/asterisk/disabled && for module in app_voicemail_imap.so app_voicemail_odbc.so; do if [ -f "/usr/lib64/asterisk/modules/$module" ]; then mv "/usr/lib64/asterisk/modules/$module" /usr/lib64/asterisk/disabled/; fi; done
COPY deploy/quectel-uac.patch /tmp/quectel-uac.patch
RUN git init /tmp/ec20-quectel \
    && git -C /tmp/ec20-quectel fetch --depth 1 https://github.com/IchthysMaranatha/asterisk-chan-quectel.git 3d45c7f072131296a7e3c1a4faf5bb18751dbd87 \
    && git -C /tmp/ec20-quectel checkout --detach FETCH_HEAD \
    && git -C /tmp/ec20-quectel apply /tmp/quectel-uac.patch \
    && (cd /tmp/ec20-quectel && ./bootstrap && ./configure --with-astversion=20 DESTDIR=/usr/lib64/asterisk/modules && make -j1) \
    && install -m 0644 /tmp/ec20-quectel/chan_quectel.so /usr/lib64/asterisk/modules/chan_quectel.so \
    && rm -rf /tmp/ec20-quectel /tmp/quectel-uac.patch
COPY deploy/sms-gateway /usr/local/bin/sms-gateway
COPY safe_events.php /usr/local/bin/safe_events.php
COPY caller_display.py /usr/local/bin/caller_display.py
COPY deploy/caller-regions.sqlite3 /usr/share/ec20-gateway/caller-regions.sqlite3
COPY deploy/caller-regions.LICENSE /usr/share/ec20-gateway/caller-regions.LICENSE
COPY safe_events.php /var/lib/asterisk/agi-bin/safe_events.php
COPY safe_events.php /usr/src/asterisk-lib/agi-bin/safe_events.php
COPY extensions_custom.conf /usr/src/asterisk-etc/extensions_custom.conf
COPY deploy/quectel.conf /usr/src/asterisk-etc/quectel.conf
COPY deploy/pjsip.transports_custom.conf deploy/pjsip.endpoint_custom_post.conf deploy/rtp_custom.conf /usr/src/asterisk-etc/
COPY docker-entrypoint.sh /docker-entrypoint.sh
COPY run-httpd.sh /run-httpd.sh
COPY deploy/configure-pbx.php /usr/local/bin/configure-pbx.php
RUN chmod 0755 /usr/local/bin/sms-gateway /usr/local/bin/safe_events.php /var/lib/asterisk/agi-bin/safe_events.php /usr/src/asterisk-lib/agi-bin/safe_events.php /docker-entrypoint.sh /run-httpd.sh && chown asterisk:asterisk /var/lib/asterisk/agi-bin/safe_events.php /usr/src/asterisk-lib/agi-bin/safe_events.php
LABEL org.opencontainers.image.title="EC20 gateway with safe SMS handling" org.opencontainers.image.revision="a9ed8fcf24830d343059487ceb1192bf04a8f221-local"
