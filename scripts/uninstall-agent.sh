#!/bin/sh
# Remove the fleet agent and its service from this host.
set -eu
[ "$(id -u)" -eq 0 ] || { echo "must run as root" >&2; exit 1; }

if command -v systemctl >/dev/null 2>&1 && [ -d /run/systemd/system ]; then
	systemctl disable --now fleet-agent 2>/dev/null || true
	rm -f /etc/systemd/system/fleet-agent.service
	systemctl daemon-reload
elif command -v rc-update >/dev/null 2>&1; then
	rc-service fleet-agent stop 2>/dev/null || true
	rc-update del fleet-agent default 2>/dev/null || true
	rm -f /etc/init.d/fleet-agent
else
	/etc/init.d/fleet-agent stop 2>/dev/null || true
	rm -f /etc/init.d/fleet-agent
fi

rm -f /usr/local/bin/fleet-agent
rm -rf /etc/fleet-agent
echo ">> fleet-agent removed"
