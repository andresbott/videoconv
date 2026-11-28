#!/bin/sh
# Purge removes configuration and the system user; plain remove keeps both, and
# /var/lib/videoconv (the database) is never deleted automatically — the admin can
# drop it by hand.
set -e

if [ -d /run/systemd/system ]; then
    systemctl daemon-reload || true
fi

if [ "$1" = "purge" ]; then
    rm -f /etc/videoconv/config.yaml
    rmdir --ignore-fail-on-non-empty /etc/videoconv 2>/dev/null || true

    if getent passwd videoconv >/dev/null; then
        deluser --system videoconv || true
    fi
    if getent group videoconv >/dev/null; then
        delgroup --system videoconv || true
    fi

    echo "videoconv: /var/lib/videoconv was kept; remove it manually to delete the database."
fi
