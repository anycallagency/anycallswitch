# Services that come back by themselves after a crash. Sourced by install.sh and update.sh.

keep_running() {
  local s
  # The switch waits for the database but is not stopped with it: with "Requires" a security update of MariaDB
  # (stop, then start) left the switch stopped. Older installs still have that line.
  if grep -qs '^Requires=mariadb.service$' /etc/systemd/system/anycall-switch.service; then
    sed -i 's/^Requires=mariadb.service$/Wants=mariadb.service/' /etc/systemd/system/anycall-switch.service
  fi
  for s in anycall-switch asterisk nginx fail2ban; do   # MariaDB brings its own rule
    install -d "/etc/systemd/system/$s.service.d"
    cat > "/etc/systemd/system/$s.service.d/keep-running.conf" <<'UNIT'
# Written by Any Call Switch. "systemctl stop" still stops the service.
[Unit]
StartLimitIntervalSec=0
[Service]
Restart=always
RestartSec=2
UNIT
  done
  systemctl daemon-reload
}

# where the panel answers on this machine, read the same way as the program reads it
panel_listen() { sed -n 's/^[[:space:]]*ANYCALL_LISTEN[[:space:]]*=//p' /etc/anycall-switch/anycall.env 2>/dev/null | tail -n 1 | tr -d "\"' \t\r"; }
panel_address() {
  local listen host
  listen="$(panel_listen)"
  listen="${listen:-:8080}"; host="${listen%:*}"
  case "$host" in ''|0.0.0.0|'[::]') host=127.0.0.1 ;; esac
  echo "http://$host:${listen##*:}"
}
panel_answers() { curl -fsSg --noproxy '*' --max-time 3 "$(panel_address)/api/brand" 2>/dev/null | grep '"version"' >/dev/null; }
asterisk_answers() { timeout 5 asterisk -rx 'core waitfullybooted' 2>/dev/null | grep -i 'fully booted' >/dev/null; }
main_pid() { systemctl show -p MainPID --value "$1"; }

# works <service> <check>: it answers within 40 seconds and is still the same process 8 seconds later.
# "active" is not enough: a program that ends again and again is active for a moment each time.
works() {
  local i pid
  for i in $(seq 40); do "$2" && break; [ "$i" -lt 40 ] || return 1; sleep 1; done
  pid="$(main_pid "$1")"; sleep 8
  [ "$pid" != 0 ] && [ "$pid" = "$(main_pid "$1")" ] && "$2"
}
