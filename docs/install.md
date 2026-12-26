# Install guide

## Before you start

- A clean **Debian 12 or 13** server with **2 GB of RAM** and a public IP address.
- Root access.
- An **Any Call API key**. The switch will not install or take calls without one.

## 1. Get your Any Call API key

1. Create a free account at [anycallagency.org](https://anycallagency.org/signup?ref=SWITCH) and confirm your email.
2. In your Any Call portal, open **Account > API keys**.
3. Type a name (for example "My switch"), choose **Full access**, and click **Create key**.
4. Copy the key. It starts with `ack_` and is shown only once, so keep it somewhere safe.

**Full access** lets the switch sell SMS, numbers and eSIMs from your Any Call balance. Keep the key private:
anyone who has it can use your Any Call account. If it leaks, revoke it on the same page and make a new one.

## 2. Install

Sign in to your server as root and run:

```bash
apt-get update && apt-get install -y git
git clone https://github.com/anycallagency/anycallswitch.git && cd anycallswitch
bash install/install.sh
```

The installer asks for your API key. Paste it and press Enter (nothing is shown while you type).
It checks the key with Any Call first; if Any Call does not accept the key, nothing is installed.

Then it installs everything by itself. This takes about 15 to 30 minutes, most of it building Asterisk:

- the Any Call Switch program, built from this checkout (Go is downloaded and checked automatically)
- MariaDB, tuned for a small server
- Asterisk 22, built from the official source
- the firewall (nftables) and fail2ban
- a 1 GB swap file, so small servers do not run out of memory

At the end it prints the panel address. A full log is kept in `/var/log/anycall-install.log`.

Something went wrong? Fix the cause shown and run `bash install/install.sh` again; it carries on safely.

## 3. First sign-in

Open `http://<your-server-ip>` and sign in as `root` / `anycallagency`. The panel makes you choose a new
password straight away.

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

You connected your key during the install. You can see or change it in **Settings > Default provider**.
The switch takes calls only while a valid Any Call API key is connected.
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
cd anycallswitch && git pull
bash install/update.sh
```

The updater builds the new version, saves the database and the Asterisk config to
`/var/backups/anycall-switch` first, keeps this server's own IP and passwords, and puts the old program back
if the database update fails.
