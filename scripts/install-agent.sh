#!/bin/sh
# Fleet agent installer. Works on any Linux distro and auto-detects the init
# system (systemd / OpenRC / sysvinit).
#
#   curl -fsSL https://YOURHOST/install.sh | sudo sh -s -- \
#       --server wss://YOURHOST/agent --token YOUR_AGENT_TOKEN
#
# Where to fetch the binary from is controlled by --base-url (or FLEET_BASE_URL),
# which must serve files named fleet-agent-amd64 / fleet-agent-arm64 / etc.
set -eu

SERVER=""
TOKEN=""
BASE_URL="${FLEET_BASE_URL:-}"
BIN_DEST="/usr/local/bin/fleet-agent"
CONF_DIR="/etc/fleet-agent"

while [ $# -gt 0 ]; do
	case "$1" in
		--server) SERVER="$2"; shift 2 ;;
		--token)  TOKEN="$2";  shift 2 ;;
		--base-url) BASE_URL="$2"; shift 2 ;;
		*) echo "unknown option: $1" >&2; exit 1 ;;
	esac
done

[ "$(id -u)" -eq 0 ] || { echo "must run as root" >&2; exit 1; }
[ -n "$SERVER" ] || { echo "--server is required" >&2; exit 1; }
[ -n "$TOKEN" ]  || { echo "--token is required" >&2; exit 1; }

# --- detect architecture -----------------------------------------------------
case "$(uname -m)" in
	x86_64|amd64)        ARCH=amd64 ;;
	aarch64|arm64)       ARCH=arm64 ;;
	armv7l|armv7|armhf)  ARCH=armv7 ;;
	*) echo "unsupported arch: $(uname -m)" >&2; exit 1 ;;
esac
echo ">> arch: $ARCH"

# --- fetch binary ------------------------------------------------------------
if [ -n "${FLEET_BINARY:-}" ] && [ -f "$FLEET_BINARY" ]; then
	echo ">> installing local binary $FLEET_BINARY"
	install -m 0755 "$FLEET_BINARY" "$BIN_DEST"
else
	[ -n "$BASE_URL" ] || { echo "--base-url (or FLEET_BASE_URL) required to download the binary" >&2; exit 1; }
	URL="${BASE_URL%/}/fleet-agent-${ARCH}"
	echo ">> downloading $URL"
	if command -v curl >/dev/null 2>&1; then
		curl -fsSL "$URL" -o "$BIN_DEST"
	elif command -v wget >/dev/null 2>&1; then
		wget -qO "$BIN_DEST" "$URL"
	else
		echo "need curl or wget" >&2; exit 1
	fi
	chmod 0755 "$BIN_DEST"
fi

# --- write config ------------------------------------------------------------
mkdir -p "$CONF_DIR"
umask 077
cat > "$CONF_DIR/agent.env" <<EOF
FLEET_SERVER=$SERVER
FLEET_TOKEN=$TOKEN
EOF
chmod 0600 "$CONF_DIR/agent.env"
echo ">> wrote $CONF_DIR/agent.env"

# --- install service (init-system aware) -------------------------------------
if command -v systemctl >/dev/null 2>&1 && [ -d /run/systemd/system ]; then
	echo ">> init: systemd"
	cat > /etc/systemd/system/fleet-agent.service <<'EOF'
[Unit]
Description=Fleet Agent
After=network-online.target
Wants=network-online.target

[Service]
ExecStart=/usr/local/bin/fleet-agent
Restart=always
RestartSec=5
User=root

[Install]
WantedBy=multi-user.target
EOF
	systemctl daemon-reload
	systemctl enable --now fleet-agent
	echo ">> done. status: systemctl status fleet-agent"

elif command -v rc-update >/dev/null 2>&1; then
	echo ">> init: OpenRC"
	cat > /etc/init.d/fleet-agent <<'EOF'
#!/sbin/openrc-run
name="fleet-agent"
description="Fleet Agent"
command="/usr/local/bin/fleet-agent"
command_background=true
pidfile="/run/fleet-agent.pid"
output_log="/var/log/fleet-agent.log"
error_log="/var/log/fleet-agent.log"
respawn_delay=5
supervisor=supervise-daemon

depend() {
	need net
}
EOF
	chmod 0755 /etc/init.d/fleet-agent
	rc-update add fleet-agent default
	rc-service fleet-agent restart
	echo ">> done. status: rc-service fleet-agent status"

else
	echo ">> init: sysvinit (fallback)"
	cat > /etc/init.d/fleet-agent <<'EOF'
#!/bin/sh
### BEGIN INIT INFO
# Provides:          fleet-agent
# Required-Start:    $network $remote_fs
# Required-Stop:     $network $remote_fs
# Default-Start:     2 3 4 5
# Default-Stop:      0 1 6
# Short-Description: Fleet Agent
### END INIT INFO
DAEMON=/usr/local/bin/fleet-agent
PIDFILE=/run/fleet-agent.pid
LOG=/var/log/fleet-agent.log
case "$1" in
	start)
		echo "Starting fleet-agent"
		start-stop-daemon --start --background --make-pidfile \
			--pidfile "$PIDFILE" --startas /bin/sh -- \
			-c "exec $DAEMON >> $LOG 2>&1"
		;;
	stop)
		echo "Stopping fleet-agent"
		start-stop-daemon --stop --pidfile "$PIDFILE" --retry 5
		;;
	restart) "$0" stop; "$0" start ;;
	status)  [ -f "$PIDFILE" ] && kill -0 "$(cat "$PIDFILE")" 2>/dev/null && echo running || echo stopped ;;
	*) echo "usage: $0 {start|stop|restart|status}"; exit 1 ;;
esac
EOF
	chmod 0755 /etc/init.d/fleet-agent
	if command -v update-rc.d >/dev/null 2>&1; then
		update-rc.d fleet-agent defaults
	elif command -v chkconfig >/dev/null 2>&1; then
		chkconfig --add fleet-agent
	fi
	/etc/init.d/fleet-agent restart || /etc/init.d/fleet-agent start
	echo ">> done. status: /etc/init.d/fleet-agent status"
fi
