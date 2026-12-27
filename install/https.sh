#!/usr/bin/env bash
# Any Call Switch over HTTPS: nginx on ports 80 and 443 in front of the panel, with free Let's Encrypt
# certificates that renew by themselves. install.sh runs it; run it again any time to change the address:
#
#   sudo anycall-switch-https                     certificate for this server's public IP address
#   sudo anycall-switch-https panel.example.com   certificate for a name that points at this server
#   sudo anycall-switch-https renew               check all certificates now (a timer does this every hour)
#
# Resellers' own domains get their certificates by themselves once they show as connected.
# The panel is never served over plain HTTP: port 80 only redirects. Until a trusted certificate can be
# issued, a self-signed one is used and the timer keeps trying.
set -euo pipefail

LEGO_VERSION="v5.9.0"
LEGO=/usr/local/lib/anycall-lego/lego
ENV_FILE=/etc/anycall-switch/anycall.env
TLS=/etc/anycall-switch/tls
CERTS="$TLS/acme/certificates"
WEBROOT=/var/www/anycall-acme
SITE=/etc/nginx/conf.d/anycall-switch.conf
DOMAINS=/etc/nginx/conf.d/anycall-switch-domains.conf
PROXY=/etc/nginx/anycall-switch-proxy.inc

die() { printf '\n\033[1;31mERROR: %s\033[0m\n' "$*" >&2; exit 1; }
[ "$(id -u)" = 0 ] || die "Run as root (sudo)."

is_ip()   { [[ "$1" =~ ^([0-9]{1,3}\.){3}[0-9]{1,3}$ ]]; }
is_name() { [ "${#1}" -le 253 ] && [[ "$1" =~ ^([a-z0-9]([a-z0-9-]*[a-z0-9])?\.)+([a-z]{2,}|xn--[a-z0-9-]*[a-z0-9])$ ]]; }

get_lego() {
  local arch sum tmp
  case "$(uname -m)" in
    x86_64)  arch=amd64; sum=996d191bd3684e812df703d8dd72cf4f8afe8965f41c5bf49da1f2df9904a793 ;;
    aarch64) arch=arm64; sum=3bce4a80ae89416ce3f31dc661e2a6e3c1e98e2c96217091f20bee46a9647dcc ;;
    *) echo "Unsupported processor: $(uname -m)." >&2; return 1 ;;
  esac
  [ -x "$LEGO" ] && [ -f "$LEGO.$LEGO_VERSION" ] && return 0
  tmp="$(mktemp -d /tmp/anycall-lego.XXXXXX)"
  if curl -fsSL --retry 3 --max-time 120 -o "$tmp/l.tgz" \
       "https://github.com/go-acme/lego/releases/download/${LEGO_VERSION}/lego_${LEGO_VERSION}_linux_${arch}.tar.gz" \
     && echo "$sum  $tmp/l.tgz" | sha256sum -c --quiet - && tar -xzf "$tmp/l.tgz" -C "$tmp" lego; then
    install -d "$(dirname "$LEGO")"; rm -f "$LEGO".v*
    install -m 0755 "$tmp/lego" "$LEGO"; touch "$LEGO.$LEGO_VERSION"; rm -rf "$tmp"; return 0
  fi
  rm -rf "$tmp"; echo "The certificate tool could not be downloaded or failed its checksum." >&2; return 1
}

# nginx, openssl and the certificate tool. The package must not start nginx with its default site.
packages() {
  if ! command -v nginx >/dev/null || ! command -v openssl >/dev/null || ! command -v curl >/dev/null; then
    export DEBIAN_FRONTEND=noninteractive
    local guard="" i ok=""
    if [ ! -e /usr/sbin/policy-rc.d ]; then
      guard=/usr/sbin/policy-rc.d; printf '#!/bin/sh\nexit 101\n' > "$guard"; chmod 0755 "$guard"
    fi
    for i in 1 2 3 4 5 6; do
      if apt-get update -q >/dev/null && apt-get -o DPkg::Lock::Timeout=300 -o Dpkg::Options::=--force-confdef -o Dpkg::Options::=--force-confold install -yq --no-install-recommends nginx openssl curl ca-certificates >/dev/null; then ok=1; break; fi
      sleep 10
    done
    [ -z "$guard" ] || rm -f "$guard"
    [ -n "$ok" ] || die "nginx could not be installed. See the message above."
  fi
  get_lego || true   # tried again when the certificate is requested
}

# runs the certificate tool. When Let's Encrypt says "too many certificates", the tool would wait until the
# day it may ask again, and the installer with it: stop it then, and after 4 minutes in any case.
LEGO_PID=""
trap '[ -z "$LEGO_PID" ] || kill "$LEGO_PID" 2>/dev/null || true' EXIT   # Ctrl-C must not leave it behind with the lock
run_lego() {  # run_lego <log file> <command...>
  local log="$1" pid rc=0; shift
  timeout -k 10 240 "$@" >"$log" 2>&1 &
  pid=$!; LEGO_PID=$pid
  while kill -0 "$pid" 2>/dev/null; do
    if grep -q 'error:rateLimited' "$log"; then kill "$pid" 2>/dev/null || true; break; fi
    sleep 1
  done
  wait "$pid" || rc=$?
  LEGO_PID=""
  cat "$log"
  return $rc
}

# one certificate: gets it, or renews it when it is due (does nothing while it is fresh)
order() {
  local name="$1" profile=() log rc=0
  is_ip "$name" && profile=(--profile shortlived)   # Let's Encrypt signs IP addresses for 6 days at a time
  local cmd=("$LEGO" run --accept-tos --account-id anycall-switch --path "$TLS/acme" --server "${ANYCALL_ACME_SERVER:-letsencrypt}"
    --domains "$name" "${profile[@]}" --http --http.webroot "$WEBROOT" --no-random-sleep)
  log="$(mktemp)"
  run_lego "$log" "${cmd[@]}" || rc=$?
  # the old certificate belongs to another Let's Encrypt account (restored or copied files): order without naming it
  if [ "$rc" != 0 ] && grep -q "ARI 'replaces'" "$log"; then rc=0; run_lego "$log" "${cmd[@]}" --ari-disable || rc=$?; fi
  ORDER_LIMIT="$(grep 'error:rateLimited' "$log" | tail -n 1 || true)"
  rm -f "$log"
  [ "$rc" = 0 ] && [ -s "$CERTS/$name.crt" ] && [ -s "$CERTS/$name.key" ]
}

server_block() {  # server_block <server_name> <crt> <key> <default_server or nothing>
  local v6=""
  # the size of a file in /proc is always 0, so read it
  if grep -q . /proc/net/if_inet6 2>/dev/null; then v6="listen [::]:443 ssl $4;"; fi
  cat <<NGINX
server {
    listen 443 ssl $4;
    $v6
    server_name $1;
    ssl_certificate     $2;
    ssl_certificate_key $3;
    ssl_protocols TLSv1.2 TLSv1.3;
    server_tokens off;
    client_max_body_size 200m;
    include $PROXY;
}
NGINX
}

# resellers' connected domains, one certificate and one server block each
reseller_domains() {
  local d new; new="$(mktemp)"
  echo "# Written by anycall-switch-https: resellers' own domains. Edits here are replaced." > "$new"
  while IFS= read -r d; do
    is_name "$d" && [ "$d" != "$NAME" ] || continue
    order "$d" || echo "No certificate for $d yet; it is tried again." >&2
    [ -s "$CERTS/$d.crt" ] && [ -s "$CERTS/$d.key" ] && server_block "$d" "$CERTS/$d.crt" "$CERTS/$d.key" "" >> "$new"
  done < <(mariadb -N anycall -e "SELECT LOWER(custom_domain) FROM resellers WHERE domain_status='active' AND status='active' AND custom_domain<>''" 2>/dev/null || true)
  install -m 0644 "$new" "$DOMAINS"; rm -f "$new"
}

# reload only when something changed: a reload leaves old nginx workers behind for open Web Dialer sockets
reload_if_changed() {
  local sum; sum="$(cat "$SITE" "$DOMAINS" "$PROXY" "$TLS/panel.crt" "$CERTS"/*.crt 2>/dev/null | sha256sum)"
  [ "$sum" = "$(cat "$TLS/loaded" 2>/dev/null)" ] && return 0
  nginx -t -q || return 1
  systemctl reload-or-restart nginx && printf '%s\n' "$sum" > "$TLS/loaded"
}

renew() {
  local rc=0
  PANEL_LIMIT=""; ORDER_LIMIT=""   # what Let's Encrypt refused, for the panel's own address
  NAME="$(cat "$TLS/name")"
  get_lego || return 1
  if order "$NAME"; then
    ln -sfn "$CERTS/$NAME.crt" "$TLS/panel.crt"; ln -sfn "$CERTS/$NAME.key" "$TLS/panel.key"
  else rc=1; PANEL_LIMIT="$ORDER_LIMIT"; fi
  reseller_domains
  reload_if_changed || rc=1
  return $rc
}

if [ "${1:-}" = packages ]; then packages; exit; fi
[ -f "$ENV_FILE" ] || die "Any Call Switch is not installed here yet. Run install.sh first."
install -d -m 0700 "$TLS"
# a check of an older version may still be waiting for Let's Encrypt and hold the lock below
[ "${1:-}" = renew ] || systemctl stop anycall-switch-cert.service 2>/dev/null || true
# one at a time: two requests in the same moment make two accounts, and the certificate can no longer renew
exec 9>"$TLS/lock"; flock -w 600 9 || die "Another certificate request is still running."
if [ "${1:-}" = renew ]; then
  [ -s "$TLS/name" ] || die "HTTPS is not set up yet. Run: sudo anycall-switch-https"
  if renew; then exit 0; else exit 1; fi
fi

IP="$(sed -n 's/^ANYCALL_PUBLIC_IP=//p' "$ENV_FILE" | tail -1)"
NAME="${1:-$IP}"; NAME="${NAME,,}"
is_ip "$NAME" || is_name "$NAME" || die "Not an IP address or a host name: ${NAME:-(empty)}"
packages
install -d -m 0755 "$WEBROOT"
OLD="$(cat "$TLS/name" 2>/dev/null || true)"

# a self-signed certificate first, so the panel is on HTTPS from the first second
if [ "$NAME" != "$OLD" ] || [ ! -s "$TLS/panel.crt" ] || [ ! -s "$TLS/panel.key" ]; then
  if is_ip "$NAME"; then SAN="IP:$NAME"; else SAN="DNS:$NAME"; fi
  openssl req -x509 -newkey ec -pkeyopt ec_paramgen_curve:prime256v1 -nodes -days 3650 -subj "/CN=anycall-switch" \
    -addext "subjectAltName=$SAN" -keyout "$TLS/self.key" -out "$TLS/self.crt" 2>"$TLS/last.log" || die "The first certificate could not be made. See $TLS/last.log."
  ln -sfn "$TLS/self.crt" "$TLS/panel.crt"; ln -sfn "$TLS/self.key" "$TLS/panel.key"
fi
printf '%s\n' "$NAME" > "$TLS/name"

cat > "$PROXY" <<'NGINX'
location / {
    proxy_pass http://127.0.0.1:8080;
    proxy_http_version 1.1;
    proxy_set_header Host $host;
    proxy_set_header X-Real-IP $remote_addr;
    proxy_set_header X-Forwarded-For $remote_addr;
    proxy_set_header X-Forwarded-Proto https;
    proxy_set_header Upgrade $http_upgrade;
    proxy_set_header Connection $anycall_connection;
    proxy_read_timeout 900s;
    proxy_send_timeout 900s;
    proxy_buffering off;
}
NGINX
V6=""; if grep -q . /proc/net/if_inet6 2>/dev/null; then V6="listen [::]:80 default_server;"; fi
[ ! -f "$SITE" ] || cp -p "$SITE" "$TLS/site.before"
{ cat <<NGINX
# Written by anycall-switch-https. Run that command to change the address; edits here are replaced.
map \$http_upgrade \$anycall_connection { default upgrade; "" close; }
ssl_session_cache shared:anycall:2m;
server {
    listen 80 default_server;
    $V6
    server_name _;
    location ^~ /.well-known/acme-challenge/ { root $WEBROOT; default_type text/plain; }
    location / { return 301 https://\$host\$request_uri; }
}
NGINX
server_block _ "$TLS/panel.crt" "$TLS/panel.key" default_server; } > "$SITE"
rm -f /etc/nginx/sites-enabled/default
if ! nginx -t -q; then
  if [ -f "$TLS/site.before" ]; then cp -p "$TLS/site.before" "$SITE"; else rm -f "$SITE"; fi
  die "The nginx configuration is not valid (see the message above). The old one was put back."
fi

# the panel itself answers only on this machine; nginx passes the visitor's address and "https" on to it
set_env() { if grep -q "^$1=" "$ENV_FILE"; then sed -i "s|^$1=.*|$1=$2|" "$ENV_FILE"; else [ -z "$(tail -c1 "$ENV_FILE")" ] || echo >> "$ENV_FILE"; echo "$1=$2" >> "$ENV_FILE"; fi; }
BEFORE="$(sha256sum < "$ENV_FILE")"
set_env ANYCALL_LISTEN 127.0.0.1:8080
set_env ANYCALL_TRUST_PROXY 1
# links in emails and payment pages use this address, and resellers point their domains at this server's IP,
# unless you set your own values
mariadb anycall -e "INSERT INTO settings (k,v) VALUES ('portal_url','https://$NAME')
    ON DUPLICATE KEY UPDATE v=IF(v IN ('','https://$OLD','http://$OLD','http://$NAME','http://$IP'),VALUES(v),v);
  INSERT INTO settings (k,v) VALUES ('reseller_domain_target','$IP') ON DUPLICATE KEY UPDATE v=IF(v='',VALUES(v),v)" \
  || echo "  The panel address could not be saved; set it in Settings." >&2
if [ "$BEFORE" != "$(sha256sum < "$ENV_FILE")" ] && systemctl is-enabled --quiet anycall-switch 2>/dev/null; then systemctl restart anycall-switch; fi
systemctl enable nginx >/dev/null 2>&1
systemctl reload-or-restart nginx || die "nginx did not start. See: journalctl -u nginx"

if [ "$(readlink -f "${BASH_SOURCE[0]}")" != /usr/local/sbin/anycall-switch-https ]; then
  install -m 0755 "${BASH_SOURCE[0]}" /usr/local/sbin/anycall-switch-https
fi
cat > /etc/systemd/system/anycall-switch-cert.service <<'UNIT'
[Unit]
Description=Any Call Switch: get or renew the HTTPS certificates
After=network-online.target nginx.service mariadb.service
Wants=network-online.target
[Service]
Type=oneshot
ExecStart=/usr/local/sbin/anycall-switch-https renew
UNIT
cat > /etc/systemd/system/anycall-switch-cert.timer <<'UNIT'
[Unit]
Description=Any Call Switch: check the HTTPS certificates every hour
[Timer]
OnBootSec=1min
OnUnitActiveSec=1h
RandomizedDelaySec=5min
[Install]
WantedBy=timers.target
UNIT
systemctl daemon-reload

if renew >"$TLS/last.log" 2>&1; then
  echo "  HTTPS is on: https://$NAME/ (trusted certificate, renews by itself)"
elif [ "$(readlink "$TLS/panel.crt")" = "$CERTS/$NAME.crt" ]; then
  echo "  HTTPS is on: https://$NAME/ (the last check had a problem and is repeated every hour; details: $TLS/last.log)"
else
  echo "  HTTPS is on with a self-signed certificate: https://$NAME/ (browsers show a warning)" >&2
  WHEN="$(grep -oE 'retry after [0-9-]+ [0-9:]+ UTC' <<<"$PANEL_LIMIT" || true)"
  if [[ "$PANEL_LIMIT" == *"too many certificates"* ]]; then
    echo "  Let's Encrypt has already given its limit of certificates for this address, which happens after several installs in one week.${WHEN:+ It allows a new one again after ${WHEN#retry after }.}" >&2
  else
    echo "  A trusted certificate could not be issued yet. Port 80 must reach this server from the internet$(is_ip "$NAME" || echo " and $NAME must point at $IP").${WHEN:+ The next try is possible after ${WHEN#retry after }.}" >&2
  fi
  echo "  It is tried again every hour, or run: sudo anycall-switch-https renew   (details: $TLS/last.log)" >&2
fi
exec 9>&-
systemctl enable --now anycall-switch-cert.timer >/dev/null 2>&1
