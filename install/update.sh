#!/usr/bin/env bash
# Any Call Switch updater: installs a new anycall-switch program and the matching Asterisk
# config, keeping this server's own values (public IP, database and manager passwords).
#   cd anycallswitch && git pull && sudo bash install/update.sh
#   (builds the new program from the checkout; or pass a ready one with ANYCALL_BIN=./anycall-switch)
# Before anything changes it saves the database to /var/backups/anycall-switch.
set -euo pipefail

HERE="$(cd "$(dirname "${BASH_SOURCE[0]}")" && pwd)"
LOG=/var/log/anycall-switch-update.log
say() { printf '\n\033[1;36m==> %s\033[0m\n' "$*"; }
die() { printf '\n\033[1;31mERROR: %s\033[0m\n' "$*" >&2; exit 1; }

[ "$(id -u)" -eq 0 ] || die "Run as root (sudo)."
[ -f /etc/anycall-switch/.installed ] || die "Any Call Switch is not installed here yet. Run install.sh first."
BIN_SRC="${ANYCALL_BIN:-}"
if [ -z "$BIN_SRC" ]; then
  [ -f "$HERE/../core/go.mod" ] && [ -f "$HERE/build.sh" ] || die "Run this from an updated checkout (git pull first), or set ANYCALL_BIN to the new anycall-switch program."
  say "Building the new program from source"
  . "$HERE/build.sh"
  BIN_SRC="$(mktemp /var/tmp/anycall-switch.XXXXXX)"
  trap 'rm -f "$BIN_SRC"' EXIT
  build_switch "$HERE/../core" "$BIN_SRC" || die "The build failed; nothing was changed."
  chmod 0755 "$BIN_SRC"
fi
[ -x "$BIN_SRC" ] || die "Set ANYCALL_BIN to the new anycall-switch program."
CONF_SRC="${ANYCALL_ASTERISK_CONF:-$HERE/asterisk}"
[ -f "$CONF_SRC/extensions.conf" ] || CONF_SRC=/usr/local/share/anycall-switch/asterisk
[ -f "$CONF_SRC/extensions.conf" ] || die "Asterisk config folder not found: $CONF_SRC (set ANYCALL_ASTERISK_CONF)."
exec > >(tee -a "$LOG") 2>&1

STAMP="$(date +%Y%m%d-%H%M%S)"
say "Saving the database and current config ($STAMP)"
install -d -m 0700 /var/backups/anycall-switch
mariadb-dump --single-transaction --routines anycall | gzip > "/var/backups/anycall-switch/anycall-$STAMP.sql.gz"
tar -czf "/var/backups/anycall-switch/asterisk-etc-$STAMP.tgz" -C /etc asterisk
cp -a /usr/local/bin/anycall-switch "/var/backups/anycall-switch/anycall-switch-$STAMP"
# keep the last 5 of each
for pat in 'anycall-*.sql.gz' 'asterisk-etc-*.tgz' 'anycall-switch-*'; do
  ls -1t /var/backups/anycall-switch/$pat 2>/dev/null | tail -n +6 | xargs -r rm -f
done

# this server's own values, read from the config it already has
PUBLIC_IP="$(sed -n 's/^external_signaling_address *= *//p' /etc/asterisk/pjsip.conf | head -n1)"
DB_PASS="$(sed -n 's/^password *=> *//p' /etc/asterisk/res_odbc.conf | head -n1)"
[ -n "$PUBLIC_IP" ] && [ -n "$DB_PASS" ] || die "Could not read the public IP or database password from /etc/asterisk; nothing was changed."

say "Installing the new program"
systemctl stop anycall-switch
install -m 0755 "$BIN_SRC" /usr/local/bin/anycall-switch
if ! sudo -u anycall /usr/local/bin/anycall-switch migrate; then
  say "Database update failed: putting the old program back"
  install -m 0755 "/var/backups/anycall-switch/anycall-switch-$STAMP" /usr/local/bin/anycall-switch
  systemctl start anycall-switch
  die "The database update failed. The old program is running again; the database as it was before is in /var/backups/anycall-switch/anycall-$STAMP.sql.gz"
fi

say "Updating the Asterisk config"
# manager.conf holds this server's manager password and is written by install.sh: never replaced here
for f in "$CONF_SRC"/*.conf; do
  name="$(basename "$f")"
  [ "$name" = manager.conf ] && continue
  install -m 0640 -o asterisk -g asterisk "$f" "/etc/asterisk/$name"
done
sed -i "s/@PUBLIC_IP@/${PUBLIC_IP}/g" /etc/asterisk/pjsip.conf
sed -i "s/@DB_PASS@/${DB_PASS}/g" /etc/asterisk/res_odbc.conf

# The service cannot read Asterisk's pjsip.conf: give it the public SIP address itself.
if [ -n "${PUBLIC_IP:-}" ] && ! grep -q '^ANYCALL_PUBLIC_IP=' /etc/anycall-switch/anycall.env; then
  echo "ANYCALL_PUBLIC_IP=${PUBLIC_IP}" >> /etc/anycall-switch/anycall.env
fi

# Asterisk records voicemail here and the switch takes it away: both must be able to write
install -d -m 0755 /var/spool/anycall-switch
install -d -m 2770 -o asterisk -g anycall /var/spool/anycall-switch/voicemail
# and here it keeps the recordings it fetches from the switch; without it campaign and IVR messages stay silent
install -d -m 0750 -o asterisk -g asterisk /var/cache/asterisk
if ! grep -qs '^ReadWritePaths=.*/var/spool/anycall-switch' /etc/systemd/system/anycall-switch.service; then
  install -d /etc/systemd/system/anycall-switch.service.d
  printf '[Service]\nReadWritePaths=-/var/spool/anycall-switch\n' > /etc/systemd/system/anycall-switch.service.d/voicemail.conf
  systemctl daemon-reload
fi
# the program tidies up its memory before it reaches the service's limit (an owner's own limit is left alone)
if grep -qs '^MemoryMax=200M$' /etc/systemd/system/anycall-switch.service && ! grep -rqs 'GOMEMLIMIT=' /etc/systemd/system/anycall-switch.service /etc/systemd/system/anycall-switch.service.d; then
  install -d /etc/systemd/system/anycall-switch.service.d
  printf '[Service]\nEnvironment=GOMEMLIMIT=150MiB\n' > /etc/systemd/system/anycall-switch.service.d/memory.conf
  systemctl daemon-reload
fi

# the HTTPS command (certificate, renewal, change of address)
[ ! -f "$HERE/https.sh" ] || install -m 0755 "$HERE/https.sh" /usr/local/sbin/anycall-switch-https
# a check of an older version may still be waiting for Let's Encrypt; the timer starts the next one by itself
systemctl stop anycall-switch-cert.service 2>/dev/null || true
# keep the installed copies as new as the program (anycall-switch-update uses them when it runs without a checkout)
if [ "$CONF_SRC" = "$HERE/asterisk" ] && [ -f "$HERE/update.sh" ]; then
  install -d /usr/local/share/anycall-switch
  rm -rf /usr/local/share/anycall-switch/asterisk.new; cp -r "$CONF_SRC" /usr/local/share/anycall-switch/asterisk.new
  rm -rf /usr/local/share/anycall-switch/asterisk; mv /usr/local/share/anycall-switch/asterisk.new /usr/local/share/anycall-switch/asterisk
  install -m 0755 "$HERE/update.sh" /usr/local/sbin/anycall-switch-update.new && mv -f /usr/local/sbin/anycall-switch-update.new /usr/local/sbin/anycall-switch-update
fi

say "Restarting"
systemctl start anycall-switch
systemctl restart asterisk
sleep 4
systemctl is-active --quiet anycall-switch || die "anycall-switch did not start. See: journalctl -u anycall-switch"
systemctl is-active --quiet asterisk || die "Asterisk did not start. See: journalctl -u asterisk"
# fail2ban blocks SIP password guessers; older installs could leave it stopped (security.log missing at install)
if [ -f /etc/fail2ban/jail.d/anycall.conf ] && ! systemctl is-active --quiet fail2ban; then
  [ -e /var/log/asterisk/security.log ] || install -o asterisk -g asterisk -m 640 /dev/null /var/log/asterisk/security.log
  systemctl enable fail2ban >/dev/null 2>&1 || true
  systemctl restart fail2ban || echo "  Warning: fail2ban did not start. See: journalctl -u fail2ban" >&2
fi
# the panel's own port (behind an HTTPS proxy it listens on 127.0.0.1:8080, not :80)
LISTEN="$(sed -n 's/^ANYCALL_LISTEN=//p' /etc/anycall-switch/anycall.env 2>/dev/null | tail -1)"
PORT="${LISTEN##*:}"; PORT="${PORT:-80}"
VER="$(curl -fsS --max-time 5 "http://127.0.0.1:${PORT}/api/brand" 2>/dev/null | sed -n 's/.*"version":"\([^"]*\)".*/\1/p')"
say "Updated to ${VER:-the new version}."
# a switch installed before HTTPS was built in: turn it on now (one behind its own proxy is left alone)
case "$LISTEN" in
  127.*|localhost:*|"[::1]"*) ;;
  *) say "Turning on HTTPS"
     /usr/local/sbin/anycall-switch-https || echo "  HTTPS could not be turned on. Fix the cause shown and run: sudo anycall-switch-https" >&2 ;;
esac
echo "  Backups: /var/backups/anycall-switch ($STAMP)"
