<p align="center">
  <img src="docs/logo.svg" width="72" height="72" alt="Any Call Switch logo">
</p>

<h1 align="center">Any Call Switch</h1>

<p align="center">
  Open-source VoIP switching and billing for a 2 GB server.<br>
  Staff panel, customer portal, web dialer and call engine in one small Go program, next to Asterisk 22 and MariaDB.
</p>

<p align="center">
  <a href="LICENSE"><img src="https://img.shields.io/badge/licence-GPL--3.0-f7931e" alt="Licence: GPL-3.0"></a>
  <img src="https://img.shields.io/badge/version-0.4-f7931e" alt="Version 0.4">
  <img src="https://img.shields.io/badge/Go-1.27-00add8" alt="Go 1.27">
  <img src="https://img.shields.io/badge/Asterisk-22-ef4136" alt="Asterisk 22">
  <img src="https://img.shields.io/badge/Debian-12%20%7C%2013-a81d33" alt="Debian 12 or 13">
</p>

<p align="center">
  <a href="#quick-start">Quick start</a> ·
  <a href="#compared-with-magnusbilling-8">Compared with MagnusBilling</a> ·
  <a href="docs/install.md">Install guide</a> ·
  <a href="CHANGELOG.md">Changelog</a>
</p>

## Why Any Call Switch

- **Every call is priced while it is talking.** Billing runs in real time, so a call ends before it costs more than the customer has.
- **Small.** The whole switch is one Go program using about 18 MB of RAM. A 2 GB server runs it, Asterisk and the database.
- **One panel for the whole business.** Outbound and inbound calls, phone numbers, SMS, eSIM, AI calling and payments, for your staff and for your customers.
- **No build step for the UI.** The panel and portal are plain HTML, CSS and JavaScript, shipped inside the program.

## Quick start

You need a clean **Debian 12 or 13** server with **2 GB of RAM** and an **Any Call API key**.

**1. Get your Any Call API key.** [Create a free account at anycallagency.org](https://anycallagency.org/signup?ref=SWITCH),
open **Account > API keys**, choose **Full access** and click **Create key**. Copy the key (it starts with `ack_`
and is shown only once).

**2. Install on your server:**

```bash
apt-get install -y git
git clone https://github.com/anycallagency/anycallswitch.git && cd anycallswitch
sudo bash install/install.sh
```

The installer asks for your API key (it is not shown while you type) and checks it with Any Call before it
installs anything. It then builds the switch and sets up MariaDB, Asterisk 22, the firewall and fail2ban.
This takes about 15 to 30 minutes, most of it building Asterisk.

**3. Sign in.** Open `http://<your-server-ip>` and sign in as `root` / `anycallagency`. You are asked to choose
a new password straight away.

The [install guide](docs/install.md) covers HTTPS, adding your first carrier and customer, and updates.

## Compared with MagnusBilling 8

MagnusBilling is a popular open-source billing switch. This is how version 8, as shipped, compares.

| | MagnusBilling 8 | Any Call Switch |
|---|---|---|
| Several calls at once on one balance | Each call's time limit comes from the full balance, so parallel calls can spend it more than once | Money is held for every live call: the balance never goes below zero |
| Calls that would lose money | Not checked | Carrier skipped when it costs more than the selling price (setting) |
| Caller-ID routing | Only by naming a number's description after a trunk | Plan caller-ID routes, on their own screen |
| Prefix routing | Trunk group on each price row | Plan prefix routes, separate from prices, plus the price row and plan default |
| Failover to the next carrier | Fixed: unavailable or congestion only | You choose the SIP codes |
| Trunk "max calls" | Stored, not enforced when dialling | Enforced |
| NPA-NXX prices, US state rules (LERG), surcharges | No | Yes |
| STIR/SHAKEN signing | No | Yes |
| Blocking | Restricted numbers per customer | Caller ID, calling number and NPA-NXX lists for all customers, per plan or per customer, with groups; customer allow/block prefix lists |
| Every try in the call record, with its reason | Failed calls in a separate list | Yes, in one record |
| AI calling (voice agents, press-1 campaigns) | No | Yes |
| eSIM sales | No | Yes, with QR code in the portal |
| Customer apps | No own app | Any Call app for Android and Windows (Switch sign-in arrives with the next app release) |
| Translation | A few built-in languages | Translate button on panel and portal, any language |
| Load tested | — | 1,075 calls at once with audio both ways, all connected, on one 8-core server |

MagnusBilling 8 is still ahead on calling cards and PIN sign-in, IVR and queues on numbers, a trunk group per SIP account,
and running several call servers.

## The Any Call API key

Create a key in your Any Call account and connect it in Settings > Default provider. The same key
also loads SMS prices and eSIM plans.

## Built with

- **Go** for the switch, billing engine and API (one program, about 18 MB of RAM)
- **Asterisk 22** with PJSIP for calls, connected over FastAGI and realtime ODBC
- **MariaDB** for all data
- **Plain HTML, CSS and JavaScript** for the panel and portal, no framework and no build step
- **WebRTC** (SIP over WebSocket) for the Web Dialer
- **nftables** and **fail2ban** for the firewall and blocking attacks
- **Debian 12 or 13**, installed and updated by one script

## Build and test

```bash
cd core
go test ./...
go build -o anycall-switch ./cmd/anycall-switch
```

## Contributing and security

Pull requests are welcome; read [CONTRIBUTING.md](CONTRIBUTING.md) first.
Report security problems privately, as described in [SECURITY.md](SECURITY.md).

## Licence

Copyright (C) 2026 Any Call Agency.

Any Call Switch is free software: you can redistribute it and/or modify it under the terms of the
GNU General Public License as published by the Free Software Foundation, version 3 or (at your option)
any later version. It comes with ABSOLUTELY NO WARRANTY. See [LICENSE](LICENSE) for the full text.
