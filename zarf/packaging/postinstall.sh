#!/bin/sh
# Set up the data directory and register the service. Runs on install and on
# upgrade, so everything here must be idempotent.
set -e

# The SQLite database lives here. 0750 keeps it private to the videoconv user and group.
mkdir -p /var/lib/videoconv
chown videoconv:videoconv /var/lib/videoconv
chmod 0750 /var/lib/videoconv

# The config may hold secrets (e.g. DB.Postgres.Password) — readable by root and
# the videoconv group only.
chown root:videoconv /etc/videoconv
chmod 0750 /etc/videoconv
if [ -f /etc/videoconv/config.yaml ]; then
    chown root:videoconv /etc/videoconv/config.yaml
    chmod 0640 /etc/videoconv/config.yaml
fi

if [ -d /run/systemd/system ]; then
    systemctl daemon-reload || true
    if [ "$1" = "configure" ] && [ -z "$2" ]; then
        # First install: enable and start, per Debian convention.
        systemctl enable --now videoconv.service || true
    elif systemctl is-active --quiet videoconv.service; then
        # Upgrade: respect the admin's enable/disable choice, restart into the
        # new binary only if it was already running.
        systemctl restart videoconv.service || true
    fi
fi
