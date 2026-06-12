#!/bin/sh
# Fleet controller installer. Installs the controller binary, writes its config,
# and registers a service. Run as root on the box you designate as controller.
#
#   sudo sh scripts/install-controller.sh \
#       --discord-token  XXXX \
#       --user-ids       111,222 \
#       --guild-id       333            # optional
#
# AGENT_TOKEN is generated automatically and printed at the end (or pass
# --agent-token to set your own).
set -eu

DISCORD_TOKEN=""
USER_IDS=""
GUILD_ID=""
AGENT_TOKEN=""
LISTEN=":8443"
TLS_CERT=""
TLS_KEY=""
BINARY="${FLEET_CONTROLLER_BINARY:-}"
BASE_URL="${FLEET_BASE_URL:-}"

CONF_DIR="/etc/fleet-controller"
LOG_DIR="/var/log/fleet-controller"
BIN_DEST="/usr/local/bin/fleet-controller"

while [ $# -gt 0 ]; do
	case "$1" in
		--discord-token) DISCORD_TOKEN="$2"; shift 2 ;;
		--user-ids)      USER_IDS="$2";      shift 2 ;;
		--guild-id)      GUILD_ID="$2";      shift 2 ;;
		--agent-token)   AGENT_TOKEN="$2";   shift 2 ;;
		--listen)        LISTEN="$2";        shift 2 ;;
		--tls-cert)      TLS_CERT="$2";      shift 2 ;;
		--tls-key)       TLS_KEY="$2";       shift 2 ;;
		--binary)        BINARY="$2";        shift 2 ;;
		--base-url)      BASE_URL="$2";      shift 2 ;;
		*) echo "unknown option: $1" >&2; exit 1 ;;
	esac
done

[ "$(id -u)" -eq 0 ] || { echo "must run as root" >&2; exit 1; }
[ -n "$DISCORD_TOKEN" ] || { echo "--discord-token is required" >&2; exit 1; }
[ -n "$USER_IDS" ]      || { echo "--user-ids is required (comma-separated Discord user IDs)" >&2; exit 1; }

# --- detect architecture -----------------------------------------------------
case "$(uname -m)" in
	x86_64|amd64)        ARCH=amd64 ;;
	aarch64|arm64)       ARCH=arm64 ;;
	armv7l|armv7|armhf)  ARCH=armv7 ;;
	*) echo "unsupported arch: $(uname -m)" >&2; exit 1 ;;
esac
echo ">> arch: $ARCH"

# --- locate or download the controller binary -------------------------------
if [ -z "$BINARY" ]; then
	here="$(cd "$(dirname "$0")" && pwd)"
	for cand in "$here/../dist/fleet-controller-$ARCH" "$here/../dist/fleet-controller"; do
		[ -f "$cand" ] && { BINARY="$cand"; break; }
	done
fi

if [ -n "$BINARY" ] && [ -f "$BINARY" ]; then
	echo ">> installing local binary $BINARY"
	install -m 0755 "$BINARY" "$BIN_DEST"
elif [ -n "$BASE_URL" ]; then
	URL="${BASE_URL%/}/fleet-controller-${ARCH}"
	echo ">> downloading $URL"
	if command -v curl >/dev/null 2>&1; then
		curl -fsSL "$URL" -o "$BIN_DEST"
	elif command -v wget >/dev/null 2>&1; then
		wget -qO "$BIN_DEST" "$URL"
	else
		echo "need curl or wget to download" >&2; exit 1
	fi
	chmod 0755 "$BIN_DEST"
else
	echo "controller binary not found; build it (make dist), pass --binary PATH, or set --base-url" >&2
	exit 1
fi
echo ">> installed $BIN_DEST"

# --- generate agent token if not provided -----------------------------------
if [ -z "$AGENT_TOKEN" ]; then
	if command -v openssl >/dev/null 2>&1; then
		AGENT_TOKEN="$(openssl rand -hex 32)"
	else
		AGENT_TOKEN="$(head -c 32 /dev/urandom | od -An -tx1 | tr -d ' \n')"
	fi
	GENERATED=1
fi

# --- write config ------------------------------------------------------------
mkdir -p "$CONF_DIR" "$LOG_DIR"
umask 077
cat > "$CONF_DIR/controller.env" <<EOF
DISCORD_TOKEN=$DISCORD_TOKEN
DISCORD_GUILD_ID=$GUILD_ID
ALLOWED_USER_IDS=$USER_IDS
AGENT_TOKEN=$AGENT_TOKEN
LISTEN_ADDR=$LISTEN
TLS_CERT=$TLS_CERT
TLS_KEY=$TLS_KEY
AUDIT_LOG=$LOG_DIR/audit.log
EOF
chmod 0600 "$CONF_DIR/controller.env"
echo ">> wrote $CONF_DIR/controller.env"

# --- install service (systemd preferred, OpenRC/sysv fallback) --------------
if command -v systemctl >/dev/null 2>&1 && [ -d /run/systemd/system ]; then
	echo ">> init: systemd"
	cat > /etc/systemd/system/fleet-controller.service <<EOF
[Unit]
Description=Fleet Controller (Discord)
After=network-online.target
Wants=network-online.target

[Service]
EnvironmentFile=$CONF_DIR/controller.env
ExecStart=$BIN_DEST
Restart=always
RestartSec=5
NoNewPrivileges=true
ProtectSystem=strict
ReadWritePaths=$LOG_DIR
ProtectHome=true

[Install]
WantedBy=multi-user.target
EOF
	systemctl daemon-reload
	systemctl enable --now fleet-controller
	STATUS_CMD="systemctl status fleet-controller; journalctl -u fleet-controller -f"

elif command -v rc-update >/dev/null 2>&1; then
	echo ">> init: OpenRC"
	cat > /etc/init.d/fleet-controller <<EOF
#!/sbin/openrc-run
name="fleet-controller"
description="Fleet Controller"
command="$BIN_DEST"
command_background=true
pidfile="/run/fleet-controller.pid"
output_log="$LOG_DIR/controller.log"
error_log="$LOG_DIR/controller.log"
respawn_delay=5
supervisor=supervise-daemon
start_pre() {
	set -a; . $CONF_DIR/controller.env; set +a
}
depend() { need net; }
EOF
	chmod 0755 /etc/init.d/fleet-controller
	rc-update add fleet-controller default
	rc-service fleet-controller restart
	STATUS_CMD="rc-service fleet-controller status"

else
	echo ">> init: sysvinit (fallback)"
	cat > /etc/init.d/fleet-controller <<EOF
#!/bin/sh
### BEGIN INIT INFO
# Provides:          fleet-controller
# Required-Start:    \$network \$remote_fs
# Required-Stop:     \$network \$remote_fs
# Default-Start:     2 3 4 5
# Default-Stop:      0 1 6
# Short-Description: Fleet Controller
### END INIT INFO
PIDFILE=/run/fleet-controller.pid
LOG=$LOG_DIR/controller.log
case "\$1" in
	start)
		start-stop-daemon --start --background --make-pidfile \\
			--pidfile "\$PIDFILE" --startas /bin/sh -- \\
			-c "set -a; . $CONF_DIR/controller.env; set +a; exec $BIN_DEST >> \$LOG 2>&1"
		;;
	stop)    start-stop-daemon --stop --pidfile "\$PIDFILE" --retry 5 ;;
	restart) "\$0" stop; "\$0" start ;;
	status)  [ -f "\$PIDFILE" ] && kill -0 "\$(cat "\$PIDFILE")" 2>/dev/null && echo running || echo stopped ;;
	*) echo "usage: \$0 {start|stop|restart|status}"; exit 1 ;;
esac
EOF
	chmod 0755 /etc/init.d/fleet-controller
	command -v update-rc.d >/dev/null 2>&1 && update-rc.d fleet-controller defaults || true
	command -v chkconfig  >/dev/null 2>&1 && chkconfig --add fleet-controller || true
	/etc/init.d/fleet-controller restart || /etc/init.d/fleet-controller start
	STATUS_CMD="/etc/init.d/fleet-controller status"
fi

echo
echo "============================================================"
echo " Controller jalan."
[ "${GENERATED:-0}" = 1 ] && {
	echo
	echo " AGENT_TOKEN (simpan! dipakai semua agent):"
	echo "   $AGENT_TOKEN"
}
echo
echo " Cek log:"
echo "   $STATUS_CMD"
echo
echo " Lalu pasang agent di tiap server (ganti SERVER_URL sesuai TLS-mu):"
echo "   curl -fsSL http://INI_IP:8000/install-agent.sh | sudo sh -s -- \\"
echo "       --server SERVER_URL --token $AGENT_TOKEN --base-url http://INI_IP:8000"
echo "============================================================"
