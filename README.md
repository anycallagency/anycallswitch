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
  <a href="#apps">Apps</a> ·
  <a href="docs/install.md">Install guide</a> ·
  <a href="docs/README.md">Documentation</a> ·
  <a href="CHANGELOG.md">Changelog</a>
</p>

## Why Any Call Switch

- **Small.** The whole switch is one Go program using about 30 MB of RAM. A 2 GB server runs it, Asterisk and the database.
- **One panel for the whole business.** Outbound and inbound calls, phone numbers, IVR and voicemail, SMS, eSIM, AI calling and payments, for your staff and for your customers.
- **Answers calls too.** Draw a voice menu on the screen: keys, office hours, ring groups, queues, forwards and voicemail. Try it with a test call that rings nobody.
- **Your clock and your currency.** Choose the time zone of the whole switch and the currency it bills in.
- **Updates that can go back.** The updater saves the database first. If the new version does not start, it puts the old program back.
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
installs anything. It then builds the switch and sets up MariaDB, Asterisk 22, HTTPS with a free certificate, the firewall and fail2ban.
This takes about 10 minutes, most of it building Asterisk. The screen shows each step and about how much time is left.

**3. Sign in.** Open `https://<your-server-ip>` and sign in as `root` / `anycallagency`. You are asked to choose
a new password straight away.

The [install guide](docs/install.md) covers using your own domain, adding your first carrier and customer, and updates.
Everything else is in the [documentation](docs/README.md): customers, prices, routing, numbers, IVR, AI calling, SMS, eSIM,
security, troubleshooting and the API.

## Update

```bash
cd anycallswitch && git pull
sudo bash install/update.sh
```

Customers, balances, prices, call records and settings stay. Calls in progress are cut, so choose a quiet hour.
The [update guide](docs/update.md) explains each step.

## Apps

Your customers can call with the Any Call app. It signs in to your own switch.

| App | Get it | Signs in to your switch |
|---|---|---|
| Android | [Google Play](https://play.google.com/store/apps/details?id=com.anycallagency.org) | Yes, from version 0.2.8 |
| Windows | [Download page](https://anycallagency.org/apps) | Yes, from version 1.0.4 |
| iPhone | [TestFlight beta](https://testflight.apple.com/join/ZdGXubfK) | Not yet. Use a SIP app |

The app has calls, balance, rates, numbers and call history, and SMS when you switch it on.
During a call, both apps show the keys the other person presses (DTMF), live on the call screen.
Other SIP apps and phones work too, for example PortSIP. See [Any Call apps](docs/web-dialer.md#any-call-apps) and
[SIP users](docs/sip-users.md#connection-details).

## Compared with MagnusBilling 8

MagnusBilling is a popular open-source billing switch. This is how version 8, as shipped, compares.
Checked against its source code on 28 December 2026.

| | MagnusBilling 8 | Any Call Switch |
|---|---|---|
| **Billing** | | |
| Several calls at once on one balance | Each call's time limit comes from the full balance, so parallel calls can spend it more than once | Money is held before each call goes out, so a second call cannot use it |
| Calls that would lose money | Not checked | Carrier skipped when its price per minute is higher than yours (on by default, needs your buy prices) |
| US prices by area code and exchange, inside and between states | Partly: a second "Intra" plan when both numbers share an area code. No LERG import, no surcharges | Yes, with LERG import and surcharges |
| **Routing** | | |
| Caller-ID routing | Only by naming a number's description after a trunk | Caller-ID routes for each plan, on their own tab |
| Prefix routing | Trunk group on each price row | Plan prefix routes, separate from prices, plus the price row and plan default |
| Failover to the next carrier | Fixed: unavailable or congestion only | You choose the SIP codes |
| Trunk "max calls" | Stored, not enforced when dialling | Enforced for outgoing calls: a full trunk is skipped |
| Every try in the call record, with its reason | Failed calls in a separate list. The tries on each trunk show when Magnus Sentinel is installed | Yes, in one record |
| **Incoming calls** | | |
| IVR menus, queues, voicemail | Yes, with a queue dashboard | Yes, drawn on one screen, with a test call |
| Callback | Yes | No |
| **Security** | | |
| STIR/SHAKEN | Only on a separate OpenSIPS proxy, set up with database commands. No screen in the panel | In the switch: certificates, signing, checking and rules for each plan, all in the panel |
| Blocking | Restricted numbers and caller IDs, mostly per customer | Caller ID blocklist and allowlist, called number blocklist, NPA-NXX blocklist and allowlist. Groups of each list for a plan or a customer; customer allow/block prefix lists |
| Two-factor sign-in | Yes | No |
| **More to sell** | | |
| AI voice agents | Yes, on incoming numbers. Needs your own OpenAI account and backend server | Yes, in campaigns. With your own ElevenLabs account or an Any Call AI plan |
| Press-1 campaigns | Yes | Yes |
| WhatsApp campaigns | Yes | No |
| eSIM sales | No | Yes, with QR code in the portal |
| Phone apps | A browser phone, or any SIP app. No mobile or Windows app of its own found | Any Call app for Android and Windows, a web dialer, or any SIP app |
| **Running it** | | |
| SIP account changes | Asterisk reload | Work at once, no reload |
| Updates | The updater makes no copy of the database first; a backup runs every night | Database copy first. If the new version does not start, the old program is put back |
| More than one server | Yes | No |
| Languages | 8 built in | Google Translate button on panel and portal |
| Calls at once on one server | About 500 on a fresh install, whatever the RAM: each billed call keeps a database connection open, and the installer allows 500. An administrator can raise it. From the source code, not a load test | 1,075 in our own load test on 26 December 2026, all connected, audio both ways (G.711), on 8 virtual cores and 16 GB of RAM. Comfortable up to about 750 |

Any Call Switch has no callback, no two-factor sign-in and runs on one server. If you need one of these today, MagnusBilling 8 has it.
Any Call Switch needs a free Any Call API key, and calls run only while the key is valid.

## Built with

- **Go** for the switch, billing engine and API (one program, about 30 MB of RAM)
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
