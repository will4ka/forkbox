#!/bin/sh
# Create the group that grants access to the control socket now instead of
# waiting for the next boot, and let systemd see the unit.
systemd-sysusers /usr/lib/sysusers.d/forkbox.conf || true
systemctl daemon-reload || true
