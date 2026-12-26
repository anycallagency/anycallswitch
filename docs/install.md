# Install guide

## Before you start

- A clean **Debian 12 or 13** server with **2 GB of RAM** and a public IP address.
- Root or sudo access.
- An **Any Call API key** (`ack_...`). No account yet? [Create one free](https://anycallagency.org/signup?ref=SWITCH).
- Go 1.27 on the machine where you build the program (this can be your own computer).

## 1. Build the program

```bash
git clone https://github.com/anycallagency/anycallswitch.git && cd anycallswitch
(cd core && go test ./... && go build -o ../anycall-switch ./cmd/anycall-switch)
```

Building elsewhere? Copy `anycall-switch` and the `install/` folder to the server.

## 2. Install

```bash
sudo ANYCALL_API_KEY=ack_... ANYCALL_BIN=./anycall-switch bash install/install.sh
```

An Any Call API key is required. Leave out `ANYCALL_API_KEY` and the installer asks for it (typed without
showing). The key is checked with Any Call before anything is installed; a key that Any Call does not
accept stops the install.

The installer sets up:

- MariaDB, tuned for a small server
- Asterisk 22, built from the official source (PJSIP only, realtime over ODBC); a 1 GB swap file protects
  small servers during the build
- the `anycall-switch` service
- an nftables firewall and fail2ban

## 3. First sign-in

Open the panel and sign in as `root` / `anycallagency`. The panel makes you choose a new password straight away.

Forgot it later? This sets the default again, with a forced change at the next sign-in:

```bash
sudo -u anycall anycall-switch reset-password
```

## 4. HTTPS

Serve the panel over HTTPS in production. Put nginx (or another proxy) on the same server in front of it:

1. In `/etc/anycall-switch/anycall.env` set `ANYCALL_LISTEN=127.0.0.1:8080` and `ANYCALL_TRUST_PROXY=1`,
   then `systemctl restart anycall-switch`.
2. Let the proxy answer on 443 with your certificate, pass everything to `http://127.0.0.1:8080`, and send
   `X-Real-IP $remote_addr`, `X-Forwarded-Proto https` and the WebSocket headers
   (`Upgrade $http_upgrade`, `Connection "upgrade"`) so the Web Dialer works.
3. Make port 80 redirect to `https://`.

The switch believes `X-Real-IP` and `X-Forwarded-Proto` only from a proxy on the same server (127.0.0.1),
and marks its sign-in cookies `Secure` once requests arrive over HTTPS.

### SIP address shown to customers and apps

Phones and the mobile apps must reach Asterisk directly, not through a web proxy such as Cloudflare.
By default the switch shows its public IP (`ANYCALL_PUBLIC_IP` in `anycall.env`, set by the installer).
To show a host name instead, set **Settings > SIP address for customers** to a name that points straight
at this server.

## 5. Connect Any Call

The switch takes calls only while a valid Any Call API key is connected (Settings > Default provider).
It checks the key every 5 minutes. A wrong or revoked key stops calls at once; if Any Call cannot be
reached, calls carry on for 6 hours. The same key loads SMS prices and eSIM plans.

To change the key from the command line (typed without showing, and passed in the environment so it
never appears in `ps` or your shell history):

```bash
read -rsp "Any Call API key: " ANYCALL_API_KEY && export ANYCALL_API_KEY
sudo -u anycall --preserve-env=ANYCALL_API_KEY anycall-switch connect
```

A key Any Call does not accept is refused and the saved key stays as it was.

## 6. Add a carrier and a customer

1. **Routes > Trunks > Add trunk**: the carrier's host, and a username and password if they gave you a login.
2. **Routes > Trunk Groups**: put the trunk in a route group.
3. **Rates > Plans**: make a rate plan that uses the route group, and import its prices.
4. **Clients > Customers > New customer**, then add a SIP account for them.

## Update

```bash
sudo ANYCALL_BIN=./anycall-switch anycall-switch-update
```

The updater saves the database and the Asterisk config to `/var/backups/anycall-switch` first, keeps this
server's own IP and passwords, and puts the old program back if the database update fails.
