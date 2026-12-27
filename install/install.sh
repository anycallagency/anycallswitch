#!/usr/bin/env bash
# Any Call Switch installer: one clean Debian 13 server (2 GB RAM is enough).
#
#   git clone https://github.com/anycallagency/anycallswitch.git && cd anycallswitch
#   sudo bash install/install.sh
#
# The program is built from this checkout (Go is downloaded and checked automatically).
# Already built it yourself? Pass it with ANYCALL_BIN=./anycall-switch.
#
# Installs: MariaDB (tuned small), Asterisk 22 (built from the official source,
# PJSIP only, realtime over ODBC), the anycall-switch service, nftables firewall
# and fail2ban. The panel is served over HTTPS only (nginx, free Let's Encrypt certificate).
# Have a name pointing at this server? Add ANYCALL_DOMAIN=panel.example.com. Without one the
# certificate is for the server's IP address. First sign-in: root / anycallagency, changed at first login.
#
# An Any Call API key is required: the switch takes calls only while a valid key is connected.
# Give it as ANYCALL_API_KEY=ack_... or type it when asked. No key, no install.
set -euo pipefail

ASTERISK_VERSION="${ASTERISK_VERSION:-22-current}"
BIN_SRC="${ANYCALL_BIN:-}"
HERE="$(cd "$(dirname "${BASH_SOURCE[0]:-$0}")" && pwd)"
LOG=/var/log/anycall-install.log

# shellcheck source=screen.sh
if [ -f "$HERE/screen.sh" ]; then . "$HERE/screen.sh"; else
  screen_start() { :; }; screen_step() { :; }; screen_stop() { :; }; screen_build_log() { echo /dev/null; }
fi
say()  { printf '\n\033[1;36m==> %s\033[0m\n' "$*"; }
die()  { printf '\n\033[1;31mERROR: %s\033[0m\n' "$*" >&2; exit 1; }

[ "$(id -u)" = 0 ] || die "Run as root (sudo)."
. /etc/os-release
[ "${ID:-}" = debian ] && [ "${VERSION_ID%%.*}" -ge 12 ] || die "Needs Debian 12 or 13. Found: ${PRETTY_NAME:-unknown}."
# a finished install leaves this marker; a failed one can simply be run again
[ -f /etc/anycall-switch/.installed ] && die "Any Call Switch is already installed. To update: git pull, then bash install/update.sh."
MEM_MB=$(awk '/MemTotal/ {print int($2/1024)}' /proc/meminfo)
[ "$MEM_MB" -ge 1700 ] || die "At least 2 GB of RAM is needed (found ${MEM_MB} MB)."

# ---- Any Call API key: checked before anything is installed -----------------------------------
if [ -n "${ANYCALL_DOMAIN:-}" ]; then
  ANYCALL_DOMAIN="${ANYCALL_DOMAIN,,}"
  [[ "$ANYCALL_DOMAIN" =~ ^([a-z0-9]([a-z0-9-]*[a-z0-9])?\.)+([a-z]{2,}|xn--[a-z0-9-]*[a-z0-9])$ ]] || die "ANYCALL_DOMAIN must be a plain name such as panel.example.com."
fi
ANYCALL_API_URL="${ANYCALL_API_URL:-https://anycallagency.org/api/customer/v1}"
case "$ANYCALL_API_URL" in https://*) ;; *) die "ANYCALL_API_URL must start with https://." ;; esac
if [ -z "${ANYCALL_API_KEY:-}" ]; then
  { : </dev/tty; } 2>/dev/null || die "An Any Call API key is required. Run again with ANYCALL_API_KEY=ack_... (make one free at https://anycallagency.org/signup?ref=SWITCH, then Account > API keys)."
  printf '\nAny Call API key (starts with ack_; make one at anycallagency.org: Account > API keys, Full access): ' >/dev/tty
  IFS= read -rs ANYCALL_API_KEY </dev/tty || true
  printf '\n' >/dev/tty
fi
ANYCALL_API_KEY="$(printf '%s' "$ANYCALL_API_KEY" | tr -d '[:space:]')"
[ -n "$ANYCALL_API_KEY" ] || die "An Any Call API key is required. No account yet? Create one free: https://anycallagency.org/signup?ref=SWITCH"
[ "${#ANYCALL_API_KEY}" -le 200 ] || die "That does not look like an Any Call API key."
command -v curl >/dev/null || { apt-get update -q >/dev/null && apt-get install -yq --no-install-recommends curl ca-certificates >/dev/null; }
# the key goes to curl through a pipe, never on the command line (ps shows that to every user)
KEY_CODE="$(printf 'Authorization: Bearer %s\n' "$ANYCALL_API_KEY" | curl -sS -o /dev/null -w '%{http_code}' --max-time 20 \
  -H @- -H 'Accept: application/json' -A AnyCallSwitch-installer "$ANYCALL_API_URL/account" 2>/dev/null || true)"
case "$KEY_CODE" in
  200) ;;
  401|403) die "Any Call did not accept this API key. Make a key with Full access at anycallagency.org (Account > API keys) and run the installer again." ;;
  *) die "Could not reach Any Call to check the API key (answer: ${KEY_CODE:-none}). Check this server's internet connection and try again." ;;
esac
export ANYCALL_API_KEY ANYCALL_API_URL

# the screen ends however the installer ends; after a problem the last lines of the log are shown
finish() {
  local rc=$?
  trap - EXIT
  if [ -n "${SCREEN_ON:-}" ]; then
    screen_stop
    if [ "$rc" != 0 ]; then
      printf '\n\033[1;31mThe installation stopped.\033[0m The last lines of %s:\n\n' "$LOG"
      tail -n 25 "$LOG"
      printf '\nNothing is lost: fix the problem and run the installer again.\n'
    fi
  fi
  exit "$rc"
}
trap finish EXIT
trap 'exit 130' INT
trap 'exit 143' TERM HUP

PUBLIC_IP="${PUBLIC_IP:-$(curl -4fsS --max-time 5 https://api.ipify.org || hostname -I | awk '{print $1}')}"
# cut reads its whole input, so nothing gets SIGPIPE (which 'set -o pipefail' would turn into a silent exit)
rand() { head -c 1024 /dev/urandom | LC_ALL=C tr -dc 'A-Za-z0-9' | cut -c1-"${1:-32}"; }

screen_start "$LOG" "$PUBLIC_IP"
if [ -n "${SCREEN_ON:-}" ]; then exec >> "$LOG" 2>&1; else exec > >(tee -a "$LOG") 2>&1; fi

screen_step 0
say "Installing packages"
export DEBIAN_FRONTEND=noninteractive
apt-get update -q
apt-get -o DPkg::Lock::Timeout=300 -o Dpkg::Options::=--force-confdef -o Dpkg::Options::=--force-confold install -yq --no-install-recommends sudo mariadb-server unixodbc odbc-mariadb nftables fail2ban python3-systemd curl ca-certificates \
  build-essential pkg-config libedit-dev libjansson-dev libxml2-dev uuid-dev libsqlite3-dev libssl-dev libsrtp2-dev \
  libcurl4-openssl-dev unixodbc-dev xz-utils bzip2 patch wget
# nginx and the certificate tool for HTTPS, now, so a problem shows before the long build
bash "$HERE/https.sh" packages

screen_step 1
say "Making a 1 GB swap file (protects small servers during the Asterisk build)"
if [ -z "$(swapon --show)" ]; then
  fallocate -l 1G /swapfile && chmod 600 /swapfile && mkswap /swapfile >/dev/null && swapon /swapfile
  grep -q '^/swapfile' /etc/fstab || echo '/swapfile none swap sw 0 0' >> /etc/fstab
fi

say "Tuning MariaDB for a small server"
cat > /etc/mysql/mariadb.conf.d/90-anycall.cnf <<'EOF'
[mysqld]
bind-address            = 127.0.0.1
skip-name-resolve
performance_schema      = OFF
innodb_buffer_pool_size = 192M
innodb_log_file_size    = 64M
innodb_flush_log_at_trx_commit = 2
max_connections         = 60
table_open_cache        = 400
tmp_table_size          = 16M
max_heap_table_size     = 16M
key_buffer_size         = 8M
EOF
systemctl restart mariadb

DB_PASS="$(rand 32)"
# Asterisk's own database user (read-only on the SIP tables) gets its own password: its config file
# (/etc/asterisk/res_odbc.conf) must never unlock the billing database
AST_DB_PASS="$(rand 32)"
mariadb <<SQL
CREATE DATABASE IF NOT EXISTS anycall CHARACTER SET utf8mb4 COLLATE utf8mb4_unicode_ci;
CREATE USER IF NOT EXISTS 'anycall'@'localhost' IDENTIFIED BY '${DB_PASS}';
ALTER USER 'anycall'@'localhost' IDENTIFIED BY '${DB_PASS}';
GRANT ALL PRIVILEGES ON anycall.* TO 'anycall'@'localhost';
CREATE USER IF NOT EXISTS 'asterisk'@'localhost' IDENTIFIED BY '${AST_DB_PASS}';
ALTER USER 'asterisk'@'localhost' IDENTIFIED BY '${AST_DB_PASS}';
FLUSH PRIVILEGES;
SQL

screen_step 2
say "Installing the Any Call Switch service"
id anycall >/dev/null 2>&1 || useradd --system --home /var/lib/anycall-switch --shell /usr/sbin/nologin anycall
install -d -m 0750 -o root -g anycall /etc/anycall-switch
if [ -n "$BIN_SRC" ]; then
  [ -x "$BIN_SRC" ] || die "ANYCALL_BIN does not point to a program: $BIN_SRC"
  install -m 0755 "$BIN_SRC" /usr/local/bin/anycall-switch
elif [ -f "$HERE/../core/go.mod" ] && [ -f "$HERE/build.sh" ]; then
  say "Building Any Call Switch from source (a few minutes)"
  . "$HERE/build.sh"
  build_switch "$HERE/../core" /usr/local/bin/anycall-switch.new || die "The build failed. See $LOG."
  mv -f /usr/local/bin/anycall-switch.new /usr/local/bin/anycall-switch
else
  die "Run this from a checkout of the repository, or set ANYCALL_BIN to the anycall-switch program."
fi
# updater: anycall-switch-update (keeps the Asterisk config it needs next to it)
install -m 0755 "$HERE/update.sh" /usr/local/sbin/anycall-switch-update
rm -rf /usr/local/share/anycall-switch/asterisk; install -d /usr/local/share/anycall-switch
cp -r "$HERE/asterisk" /usr/local/share/anycall-switch/asterisk
install -m 0644 "$HERE/services.sh" /usr/local/share/anycall-switch/services.sh
AMI_SECRET="$(rand 32)"
cat > /etc/anycall-switch/anycall.env <<EOF
ANYCALL_DB_DSN=anycall:${DB_PASS}@unix(/run/mysqld/mysqld.sock)/anycall
ANYCALL_LISTEN=127.0.0.1:8080
ANYCALL_TRUST_PROXY=1
ANYCALL_AGI_LISTEN=127.0.0.1:4573
ANYCALL_DATA_DIR=/var/lib/anycall-switch
ANYCALL_AMI=127.0.0.1:5038
ANYCALL_AMI_USER=anycall
ANYCALL_AMI_SECRET=${AMI_SECRET}
ANYCALL_FAIL2BAN=sudo -n /usr/bin/fail2ban-client
ANYCALL_PUBLIC_IP=${PUBLIC_IP}
EOF
chmod 0640 /etc/anycall-switch/anycall.env; chown root:anycall /etc/anycall-switch/anycall.env
cat > /etc/systemd/system/anycall-switch.service <<'EOF'
[Unit]
Description=Any Call Switch (panel, API, call engine)
After=network-online.target mariadb.service
Wants=network-online.target
Wants=mariadb.service

[Service]
User=anycall
Group=anycall
ExecStart=/usr/local/bin/anycall-switch
Restart=always
RestartSec=2
# nginx answers on 80 and 443; the panel listens on this machine only. The bounding set also lets sudo switch to root, and sudo allows only
# the fail2ban commands in /etc/sudoers.d/anycall-switch (the Blocked IPs page).
CapabilityBoundingSet=CAP_SETUID CAP_SETGID CAP_AUDIT_WRITE CAP_SYS_RESOURCE
ProtectSystem=strict
ProtectHome=yes
PrivateTmp=yes
# backups, receipts and other files the panel keeps
StateDirectory=anycall-switch
StateDirectoryMode=0750
ReadWritePaths=-/run/sudo -/var/spool/anycall-switch
MemoryMax=200M
# the program tidies up its memory before it reaches the limit above
Environment=GOMEMLIMIT=150MiB

[Install]
WantedBy=multi-user.target
EOF
# The Blocked IPs page may list, block and unblock addresses in these two jails, nothing else.
cat > /etc/sudoers.d/anycall-switch <<'SUDO'
Defaults:anycall !requiretty, !lecture
anycall ALL=(root) NOPASSWD: /usr/bin/fail2ban-client status asterisk, /usr/bin/fail2ban-client status sshd, \
  /usr/bin/fail2ban-client set asterisk banip *, /usr/bin/fail2ban-client set asterisk unbanip *, \
  /usr/bin/fail2ban-client set sshd banip *, /usr/bin/fail2ban-client set sshd unbanip *
SUDO
chmod 0440 /etc/sudoers.d/anycall-switch
visudo -cf /etc/sudoers.d/anycall-switch >/dev/null || { rm -f /etc/sudoers.d/anycall-switch; die "The sudo rule for fail2ban is not valid."; }
install -d -m 0750 -o anycall -g anycall /var/lib/anycall-switch
# create the schema now so Asterisk finds its tables on first start
sudo -u anycall /usr/local/bin/anycall-switch migrate
# save the checked key, so the licence, SMS and eSIM work from the first start
# the key goes on standard input: sudo writes environment values it passes on to the system log
printf '%s\n' "$ANYCALL_API_KEY" | sudo -u anycall --preserve-env=ANYCALL_API_URL /usr/local/bin/anycall-switch connect \
  || die "Saving the Any Call API key failed."
unset ANYCALL_API_KEY
# Asterisk reads only the realtime SIP tables, which exist once the schema is in place.
mariadb <<'SQL'
GRANT SELECT ON anycall.ps_endpoints TO 'asterisk'@'localhost';
GRANT SELECT ON anycall.ps_auths TO 'asterisk'@'localhost';
GRANT SELECT ON anycall.ps_aors TO 'asterisk'@'localhost';
GRANT SELECT ON anycall.ps_endpoint_id_ips TO 'asterisk'@'localhost';
GRANT SELECT ON anycall.ps_registrations TO 'asterisk'@'localhost';
FLUSH PRIVILEGES;
SQL

screen_step 3
say "Building Asterisk ${ASTERISK_VERSION} from the official source (10–20 minutes)"
if ! command -v asterisk >/dev/null; then
  BUILD=/usr/src/anycall-asterisk; mkdir -p "$BUILD"; cd "$BUILD"
  wget -q "https://downloads.asterisk.org/pub/telephony/asterisk/asterisk-${ASTERISK_VERSION}.tar.gz" -O asterisk.tar.gz
  wget -q "https://downloads.asterisk.org/pub/telephony/asterisk/asterisk-${ASTERISK_VERSION}.tar.gz.sha256" -O asterisk.sha256 || true
  if [ -s asterisk.sha256 ]; then
    echo "$(awk '{print $1}' asterisk.sha256)  asterisk.tar.gz" | sha256sum -c - || die "Asterisk download is damaged."
  fi
  tar xzf asterisk.tar.gz && cd asterisk-*/
  ./configure --with-jansson-bundled --with-pjproject-bundled --without-x11 --without-gtk2 >/dev/null
  make menuselect.makeopts >/dev/null
  # small build: no sound packs beyond core English, no extras we do not use
  # only name modules this Asterisk release still has (22 dropped chan_mgcp and chan_skinny), or menuselect stops
  OFF=""; for m in chan_iax2 chan_unistim chan_mgcp chan_skinny chan_motif res_xmpp app_voicemail; do
    if grep -q "<member name=\"$m\"" menuselect-tree; then OFF="$OFF --disable $m"; fi; done
  # shellcheck disable=SC2086
  menuselect/menuselect --disable-category MENUSELECT_ADDONS $OFF \
    --enable res_config_odbc --enable res_odbc --enable codec_ulaw --enable codec_alaw --enable CORE-SOUNDS-EN-GSM \
    --enable res_http_websocket --enable res_pjsip_transport_websocket --enable func_curl --enable res_http_media_cache \
    --enable app_mixmonitor --enable res_pjsip_header_funcs \
    menuselect.makeopts
  BUILD_LOG="$(screen_build_log)"
  make -j"$(nproc)" >"$BUILD_LOG"
  make install >/dev/null
  id asterisk >/dev/null 2>&1 || useradd --system --home /var/lib/asterisk --shell /usr/sbin/nologin asterisk
  chown -R asterisk:asterisk /var/lib/asterisk /var/spool/asterisk /var/log/asterisk /var/run/asterisk 2>/dev/null || true
  cd /; rm -rf "$BUILD"
fi
# Asterisk records voicemail here and the switch takes it away: both must be able to write
install -d -m 0755 /var/spool/anycall-switch
install -d -m 2770 -o asterisk -g anycall /var/spool/anycall-switch/voicemail
# and here it keeps the recordings it fetches from the switch; without it campaign and IVR messages stay silent
install -d -m 0750 -o asterisk -g asterisk /var/cache/asterisk

screen_step 4
say "Configuring Asterisk"
install -d /etc/asterisk
for f in "$HERE"/asterisk/*.conf; do install -m 0640 "$f" /etc/asterisk/; done
sed -i "s/@PUBLIC_IP@/${PUBLIC_IP}/g" /etc/asterisk/pjsip.conf
sed -i "s/@DB_PASS@/${AST_DB_PASS}/g" /etc/asterisk/res_odbc.conf
# the switch uses the Asterisk manager (local only) to hang up and listen to live calls
install -m 0640 /dev/null /etc/asterisk/manager.conf   # it holds a password: never world-readable
cat > /etc/asterisk/manager.conf <<AMI
[general]
enabled = yes
bindaddr = 127.0.0.1
port = 5038

[anycall]
secret = ${AMI_SECRET}
deny = 0.0.0.0/0.0.0.0
permit = 127.0.0.1/255.255.255.255
read = system,call,reporting
write = system,call,originate,command
AMI
cat > /etc/odbc.ini <<'EOF'
[anycall]
Driver   = MariaDB Unicode
Socket   = /run/mysqld/mysqld.sock
Database = anycall
EOF
chown -R asterisk:asterisk /etc/asterisk
# native systemd unit (the source tree's SysV script races with 'enable --now' and can miss the first start)
rm -f /etc/init.d/asterisk
cat > /etc/systemd/system/asterisk.service <<'UNIT'
[Unit]
Description=Asterisk PBX (Any Call Switch)
After=network-online.target mariadb.service
Wants=network-online.target

[Service]
Type=simple
ExecStart=/usr/sbin/asterisk -f -C /etc/asterisk/asterisk.conf
ExecReload=/usr/sbin/asterisk -rx "core reload"
ExecStop=/usr/sbin/asterisk -rx "core stop now"
RuntimeDirectory=asterisk
RuntimeDirectoryMode=0755
User=asterisk
Group=asterisk
Restart=on-failure
RestartSec=3
LimitNOFILE=65536

[Install]
WantedBy=multi-user.target
UNIT
systemctl daemon-reload
cat > /etc/default/asterisk <<'EOF'
AST_USER="asterisk"
AST_GROUP="asterisk"
EOF

say "Firewall and fail2ban"
cat > /etc/nftables.conf <<'EOF'
#!/usr/sbin/nft -f
flush ruleset
table inet filter {
  chain input {
    type filter hook input priority 0; policy drop;
    ct state established,related accept
    iif lo accept
    ip protocol icmp accept
    ip6 nexthdr icmpv6 accept
    tcp dport { 22, 80, 443 } accept
    udp dport 5060 accept
    tcp dport 5060 accept
    udp dport 10000-20000 accept
  }
  chain forward { type filter hook forward priority 0; policy drop; }
  chain output { type filter hook output priority 0; policy accept; }
}
EOF
systemctl enable --now nftables >/dev/null
cat > /etc/fail2ban/jail.d/anycall.conf <<'EOF'
[DEFAULT]
banaction = nftables-multiport
banaction_allports = nftables-allports

[sshd]
enabled = true
backend = systemd

[asterisk]
enabled  = true
filter   = asterisk
logpath  = /var/log/asterisk/security.log
maxretry = 5
findtime = 600
bantime  = 3600
EOF
# fail2ban refuses to start while a jail's log file is missing, and Asterisk writes security.log
# only once it runs: make the file now, so the SIP jail is live from the first minute.
install -d -o asterisk -g asterisk /var/log/asterisk
[ -e /var/log/asterisk/security.log ] || install -o asterisk -g asterisk -m 640 /dev/null /var/log/asterisk/security.log
systemctl enable fail2ban >/dev/null 2>&1 || true
systemctl restart fail2ban || true

say "Starting services"
. "$HERE/services.sh"
keep_running
systemctl enable asterisk anycall-switch
systemctl restart asterisk anycall-switch   # restart: after a failed run they still hold the old passwords
works anycall-switch panel_answers || die "anycall-switch did not start. See: journalctl -u anycall-switch"
works asterisk asterisk_answers || die "Asterisk did not start. See: journalctl -u asterisk and /var/log/asterisk/messages.log"
systemctl is-active --quiet fail2ban || systemctl restart fail2ban || true
F2B_NOTE=""
systemctl is-active --quiet fail2ban || F2B_NOTE="  Warning: fail2ban is not running, so SIP password guessers are not blocked. See: journalctl -u fail2ban
"

screen_step 5
say "Turning on HTTPS"
PANEL_NAME="${ANYCALL_DOMAIN:-$PUBLIC_IP}"
HTTPS_NOTE="$(bash "$HERE/https.sh" "$PANEL_NAME" 2>&1)" || { printf '%s\n' "$HTTPS_NOTE"; die "HTTPS could not be set up. See $LOG, then run the installer again."; }
touch /etc/anycall-switch/.installed
if [ -n "${SCREEN_ON:-}" ]; then screen_stop; exec > >(tee -a "$LOG") 2>&1; fi

cat <<EOF

  Any Call Switch is installed.

${HTTPS_NOTE}
${F2B_NOTE}

  Panel:     https://${PANEL_NAME}/
  Sign in:   root / anycallagency   (you must choose a new password at first sign-in)
  SIP:       ${PUBLIC_IP}:5060 (UDP/TCP)

  Any Call:  your API key is connected. SMS prices and eSIM plans load in the
            first minutes (Settings > Default provider shows the progress).

  Next: add a carrier, a route group, a rate plan, then a customer and a SIP account.
  Log: ${LOG}   (installed in $((SECONDS / 60)) min $((SECONDS % 60)) s)
EOF
