#!/bin/sh
# Create the system user before any files land, so postinstall can chown to it.
set -e

if ! getent group videoconv >/dev/null; then
    addgroup --system videoconv
fi

if ! getent passwd videoconv >/dev/null; then
    # The home dir must exist before adduser or it warns; postinstall fixes up
    # ownership and mode afterwards.
    mkdir -p /var/lib/videoconv
    adduser --system --ingroup videoconv --no-create-home \
        --home /var/lib/videoconv --shell /usr/sbin/nologin \
        --gecos "videoconv server" videoconv
fi
