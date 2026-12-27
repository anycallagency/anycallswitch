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
# two updates at the same time would mix two versions
exec 9>/run/anycall-switch-update.lock
flock -n 9 || die "Another update is still running. Follow it in $LOG."
SERVICES="$HERE/services.sh"
[ -f "$SERVICES" ] || SERVICES=/usr/local/share/anycall-switch/services.sh
[ -f "$SERVICES" ] || die "Run this from an updated checkout (git pull first)."
# shellcheck source=services.sh
. "$SERVICES"
PROGRAM=/usr/local/bin/anycall-switch
BIN_SRC="${ANYCALL_BIN:-}"
BUILT=""; STOPPED=""
# however the updater ends, the switch is running afterwards
leave() {
  local rc=$?
  trap - EXIT
  [ -z "$BUILT" ] || rm -f "$BUILT"
  if [ -n "$STOPPED" ]; then
    trap '' PIPE   # nobody may be reading the output any more
    systemctl start mariadb asterisk anycall-switch || true
    if [ -e "$PROGRAM.old" ]; then
      if works anycall-switch panel_answers; then rm -f "$PROGRAM.old"
      else put_back || true; systemctl restart anycall-switch || true; fi
    fi
    printf '\nThe update did not finish. The switch was started again.\n' || true
  fi
  exit "$rc"
}
trap leave EXIT
if [ -z "$BIN_SRC" ]; then
  [ -f "$HERE/../core/go.mod" ] && [ -f "$HERE/build.sh" ] || die "Run this from an updated checkout (git pull first), or set ANYCALL_BIN to the new anycall-switch program."
  say "Building the new program from source"
  . "$HERE/build.sh"
  BIN_SRC="$(mktemp /var/tmp/anycall-switch.XXXXXX)"
  BUILT="$BIN_SRC"
  build_switch "$HERE/../core" "$BIN_SRC" || die "The build failed; nothing was changed."
  chmod 0755 "$BIN_SRC"
fi
[ -x "$BIN_SRC" ] || die "Set ANYCALL_BIN to the new anycall-switch program."
CONF_SRC="${ANYCALL_ASTERISK_CONF:-$HERE/asterisk}"
[ -f "$CONF_SRC/extensions.conf" ] || CONF_SRC=/usr/local/share/anycall-switch/asterisk
[ -f "$CONF_SRC/extensions.conf" ] || die "Asterisk config folder not found: $CONF_SRC (set ANYCALL_ASTERISK_CONF)."
# room for the copy: a full disk would also stop the database
DB_MB="$(mariadb -N -e "SELECT CEIL(COALESCE(SUM(data_length+index_length),0)/1048576) FROM information_schema.tables WHERE table_schema='anycall'")"
install -d -m 0700 /var/backups/anycall-switch
FREE_MB="$(df -Pm /var/backups/anycall-switch | awk 'NR==2 {print $4}')"
[ "$FREE_MB" -gt $(( DB_MB / 2 + 300 )) ] || die "Not enough free disk space for a safe copy of the database (free: ${FREE_MB} MB, needed: $(( DB_MB / 2 + 300 )) MB). Nothing was changed."
# from here on a closed terminal or Ctrl-C does not stop the updater halfway
trap '' HUP INT PIPE
exec > >(tee -a "$LOG") 2>&1

STAMP="$(date +%Y%m%d-%H%M%S)"
say "Saving the database and current config ($STAMP)"
mariadb-dump --single-transaction --routines anycall | gzip > "/var/backups/anycall-switch/anycall-$STAMP.sql.gz" \
  || { rm -f "/var/backups/anycall-switch/anycall-$STAMP.sql.gz"; die "The database could not be copied; nothing was changed."; }
tar -czf "/var/backups/anycall-switch/asterisk-etc-$STAMP.tgz" -C /etc asterisk
cp -a /usr/local/bin/anycall-switch "/var/backups/anycall-switch/anycall-switch-$STAMP"
# this server's own values, read from the config it already has
PUBLIC_IP="$(sed -n 's/^external_signaling_address *= *//p' /etc/asterisk/pjsip.conf | head -n1)"
DB_PASS="$(sed -n 's/^password *=> *//p' /etc/asterisk/res_odbc.conf | head -n1)"
[ -n "$PUBLIC_IP" ] && [ -n "$DB_PASS" ] || die "Could not read the public IP or database password from /etc/asterisk; nothing was changed."
case "$PUBLIC_IP$DB_PASS" in *@PUBLIC_IP@*|*@DB_PASS@*)
  die "/etc/asterisk has lost this server's own values in an update that was cut off. Put back the newest good asterisk-etc copy from /var/backups/anycall-switch first. Nothing was changed." ;;
esac
# the new Asterisk config is made ready beside the live one, so that the live one is never half written
esc() { printf '%s' "$1" | sed 's/[&/\\]/\\&/g'; }
CONF_NEW=/etc/asterisk/.new
rm -rf "$CONF_NEW"; install -d -m 0750 "$CONF_NEW"
for f in "$CONF_SRC"/*.conf; do
  # manager.conf holds this server's manager password and is written by install.sh: never replaced here
  [ "$(basename "$f")" = manager.conf ] || install -m 0640 "$f" "$CONF_NEW/"
done
sed -i "s/@PUBLIC_IP@/$(esc "$PUBLIC_IP")/g" "$CONF_NEW/pjsip.conf"
sed -i "s/@DB_PASS@/$(esc "$DB_PASS")/g" "$CONF_NEW/res_odbc.conf"
chown -R asterisk:asterisk "$CONF_NEW"

COPY_NOTE="A copy of the database from $STAMP is in /var/backups/anycall-switch/anycall-$STAMP.sql.gz. Calls and payments after that time are not in it: never load it without saving the current database first."
put_back() { mv -f "$PROGRAM.old" "$PROGRAM"; }   # only a new name: works on a full disk too
install -m 0755 "$BIN_SRC" "$PROGRAM.new" || { rm -f "$PROGRAM.new"; die "No room for the new program; nothing was changed."; }
# An .old that is still here is from an update that was cut off. It stays the way back unless the program of now works.
if [ ! -e "$PROGRAM.old" ] || panel_answers; then
  ln -f "$PROGRAM" "$PROGRAM.old" || { rm -f "$PROGRAM.new"; die "No room to keep the old program; nothing was changed."; }
fi
AST_WORKED=""; if asterisk_answers; then AST_WORKED=1; fi

say "Installing the new program"
STOPPED=1
systemctl stop anycall-switch
mv -f "$PROGRAM.new" "$PROGRAM"
# in a session of its own: Ctrl-C must not stop a database update halfway
if ! setsid --wait sudo -u anycall /usr/local/bin/anycall-switch migrate </dev/null; then
  say "Database update failed: putting the old program back"
  put_back
  rm -rf "$CONF_NEW"
  systemctl start anycall-switch || true
  STOPPED=""
  if works anycall-switch panel_answers; then die "The database update failed. The old program is running again. $COPY_NOTE"; fi
  die "The database update failed and the old program does not start. See: journalctl -u anycall-switch. $COPY_NOTE"
fi

say "Updating the Asterisk config"
ADDED=()   # files that this version brings for the first time: they go away again with it
for f in "$CONF_NEW"/*.conf; do [ -e "/etc/asterisk/${f##*/}" ] || ADDED+=("/etc/asterisk/${f##*/}"); done
mv -f "$CONF_NEW"/*.conf /etc/asterisk/
rmdir "$CONF_NEW"

# The service cannot read Asterisk's pjsip.conf: give it the public SIP address itself.
if [ -n "${PUBLIC_IP:-}" ] && ! grep -q '^ANYCALL_PUBLIC_IP=' /etc/anycall-switch/anycall.env; then
  [ -z "$(tail -c1 /etc/anycall-switch/anycall.env)" ] || echo >> /etc/anycall-switch/anycall.env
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

install -d /usr/local/share/anycall-switch
[ "$SERVICES" = /usr/local/share/anycall-switch/services.sh ] || install -m 0644 "$SERVICES" /usr/local/share/anycall-switch/services.sh
keep_running

say "Restarting"
systemctl start anycall-switch || true
systemctl restart asterisk || true
GOOD=1
works anycall-switch panel_answers || GOOD=""
if [ -n "$GOOD" ] && [ -n "$AST_WORKED" ]; then works asterisk asterisk_answers || GOOD=""; fi
if [ -z "$GOOD" ]; then
  say "The new version does not run well: putting the old one back"
  systemctl stop anycall-switch || true
  put_back
  tar -xzf "/var/backups/anycall-switch/asterisk-etc-$STAMP.tgz" -C /etc \
    || echo "  Warning: the old Asterisk config could not be put back completely." >&2
  rm -f "${ADDED[@]}"
  systemctl start anycall-switch || true
  systemctl restart asterisk || true
  STOPPED=""
  works anycall-switch panel_answers || die "The switch does not start. See: journalctl -u anycall-switch. $COPY_NOTE"
  [ -z "$AST_WORKED" ] || works asterisk asterisk_answers \
    || die "The old program is back, but Asterisk does not answer, so calls do not work. See: journalctl -u asterisk. The old Asterisk config is in /var/backups/anycall-switch/asterisk-etc-$STAMP.tgz"
  die "The new version did not run well, so the old one is running again. No data was removed. See: journalctl -u anycall-switch -u asterisk"
fi
STOPPED=""
rm -f "$PROGRAM.old"
[ -n "$AST_WORKED" ] || works asterisk asterisk_answers || die "The switch is updated, but Asterisk does not answer; it did not before the update either. See: journalctl -u asterisk"
# fail2ban blocks SIP password guessers; older installs could leave it stopped (security.log missing at install)
if [ -f /etc/fail2ban/jail.d/anycall.conf ] && ! systemctl is-active --quiet fail2ban; then
  [ -e /var/log/asterisk/security.log ] || install -o asterisk -g asterisk -m 640 /dev/null /var/log/asterisk/security.log
  systemctl enable fail2ban >/dev/null 2>&1 || true
  systemctl restart fail2ban || echo "  Warning: fail2ban did not start. See: journalctl -u fail2ban" >&2
fi
VER="$(curl -fsSg --noproxy '*' --max-time 5 "$(panel_address)/api/brand" 2>/dev/null | sed -n 's/.*"version":"\([^"]*\)".*/\1/p')"
say "Updated to ${VER:-the new version}."
# keep the last 5 copies of each, only after a good update: failed tries never push out the last good copy
for pat in 'anycall-*.sql.gz' 'asterisk-etc-*.tgz' 'anycall-switch-*'; do
  ls -1 /var/backups/anycall-switch/$pat 2>/dev/null | sort -r | tail -n +6 | xargs -r rm -f || true
done
# a switch installed before HTTPS was built in: turn it on now (one behind its own proxy is left alone)
case "$(panel_listen)" in
  127.*|localhost:*|"[::1]"*) ;;
  *) say "Turning on HTTPS"
     /usr/local/sbin/anycall-switch-https || echo "  HTTPS could not be turned on. Fix the cause shown and run: sudo anycall-switch-https" >&2 ;;
esac
echo "  Backups: /var/backups/anycall-switch ($STAMP)"
