#!/bin/sh
# Run as root from the directory containing the compiled binary and unit.
set -eu
cd "$(dirname "$0")"
install -d -m 0700 /etc/onepanel-ssl-sync /var/lib/onepanel-ssl-sync
for site in aoe.top glossmod.com; do
    install -d -m 0700 "/var/lib/onepanel-ssl-sync/$site"
done
install -d /usr/local/libexec
install -m 0755 onepanel-ssl-sync /usr/local/libexec/onepanel-ssl-sync.new
mv -f /usr/local/libexec/onepanel-ssl-sync.new /usr/local/libexec/onepanel-ssl-sync
install -m 0644 onepanel-ssl-sync@.service /etc/systemd/system/onepanel-ssl-sync@.service
systemctl daemon-reload
