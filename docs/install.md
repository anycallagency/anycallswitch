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

Then it installs everything by itself. This takes about 10 minutes, most of it building Asterisk:

- the Any Call Switch program, built from this checkout (Go is downloaded and checked automatically)
- MariaDB, tuned for a small server
- Asterisk 22, built from the official source
- nginx with a free HTTPS certificate
- the firewall (nftables) and fail2ban
- a 1 GB swap file, so small servers do not run out of memory

While it works, a live screen shows the steps, a progress bar and about how much time is left. The time is an
estimate and corrects itself on faster or slower servers. To see plain text lines instead, run it with
`ANYCALL_PLAIN=1`; a very small window and a run without a terminal use plain lines too.

At the end it prints the panel address. A full log is kept in `/var/log/anycall-install.log`.

Something went wrong? Fix the cause shown and run `bash install/install.sh` again; it carries on safely.

## 3. First sign-in

Open `https://<your-server-ip>` and sign in as `root` / `anycallagency`. The panel makes you choose a new
password straight away.

Forgot it later? This sets the default again, with a forced change at the next sign-in:

```bash
sudo -u anycall anycall-switch reset-password
```

## 4. HTTPS

The panel is always served over HTTPS; port 80 only redirects. The installer sets up nginx and a free
[Let's Encrypt](https://letsencrypt.org/repository/) certificate that renews by itself (installing accepts
their subscriber agreement). It works without a domain: the certificate is then for your server's IP address.

To use your own name, point it at the server (an A record), then run:

```bash
sudo anycall-switch-https panel.example.com
```

Or give it at install time: `ANYCALL_DOMAIN=panel.example.com bash install/install.sh`.

If your browser shows a certificate warning, Let's Encrypt could not reach the server yet. Open port 80 to the
internet (check your hosting provider's firewall too) and run `sudo anycall-switch-https renew`. The switch
also tries again by itself every hour.

Installed several times on the same address? Let's Encrypt gives at most 5 certificates a week for one address.
The installer then finishes with a temporary certificate and shows when a new one is possible. The switch gets
it by itself after that time.

### SIP address shown to customers and apps

Phones and the mobile apps must reach Asterisk directly, not through a web proxy such as Cloudflare.
By default the switch shows its public IP (`ANYCALL_PUBLIC_IP` in `anycall.env`, set by the installer).
To show a host name instead, set **Settings > SIP address for customers** to a name that points straight
at this server.

## 5. Connect Any Call

You connected your key during the install. You can see or change it in **Settings > Default provider**.
The switch takes calls only while a valid Any Call API key is connected. The same key loads SMS
prices and eSIM plans.

To change the key from the command line (typed without showing, and passed on standard input so it
never appears in `ps`, your shell history or the system log):

```bash
read -rsp "Any Call API key: " ANYCALL_API_KEY; echo
printf '%s\n' "$ANYCALL_API_KEY" | sudo -u anycall anycall-switch connect; unset ANYCALL_API_KEY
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
if the database update fails. A switch installed before HTTPS was built in is moved to HTTPS by the update; after
that, use `sudo anycall-switch-https panel.example.com` if you want your own name.
