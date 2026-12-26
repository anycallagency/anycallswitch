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
  <a href="#what-you-get">What you get</a> ·
  <a href="#compared-with-magnusbilling-8">Compared with MagnusBilling</a> ·
  <a href="#screenshots">Screenshots</a> ·
  <a href="docs/install.md">Install guide</a> ·
  <a href="CHANGELOG.md">Changelog</a>
</p>

<p align="center">
  <img src="docs/screenshots/dashboard.png" alt="The staff dashboard: calls, answer rate, revenue and margin for today and this month, with a 24-hour call chart" width="900">
</p>

## Why Any Call Switch

- **Every call is priced while it is talking.** Billing runs in real time, so a call ends before it costs more than the customer has.
- **Small.** The whole switch is one Go program using about 18 MB of RAM. A 2 GB server runs it, Asterisk and the database.
- **One panel for the whole business.** Outbound and inbound calls, phone numbers, SMS, eSIM, AI calling and payments, for your staff and for your customers.
- **No build step for the UI.** The panel and portal are plain HTML, CSS and JavaScript, shipped inside the program.

## Quick start

You need a clean **Debian 12 or 13** server with **2 GB of RAM**, and an **Any Call API key** (`ack_...`).
No Any Call account yet? [Create one free](https://anycallagency.org/signup?ref=SWITCH).

```bash
git clone https://github.com/anycallagency/anycallswitch.git && cd anycallswitch
(cd core && go build -o ../anycall-switch ./cmd/anycall-switch)
sudo ANYCALL_API_KEY=ack_... ANYCALL_BIN=./anycall-switch bash install/install.sh
```

The installer checks your API key with Any Call before it installs anything, then sets up MariaDB,
Asterisk 22 (built from the official source), the `anycall-switch` service, an nftables firewall and fail2ban.
Leave out `ANYCALL_API_KEY` and it asks for the key without showing it.

Open the panel and sign in as `root` / `anycallagency`. You are asked to choose a new password straight away.

Next: put the panel behind HTTPS and add your first carrier. The [install guide](docs/install.md) covers HTTPS,
updates, password reset and the API key.

## What you get

| Area | What it does |
|---|---|
| **Customers and SIP** | Prepaid and postpaid customers with credit and channel limits. SIP accounts with password or IP sign-in; changes reach Asterisk at once, no reload. Bulk create, CSV import, caller-ID lists, number rules. |
| **Routing** | Trunks with live registration and reachability, route groups (fixed order, cheapest first, or share by weight), failover by SIP code, tech prefixes, caller-ID rewrite, and calls that would lose money skipped. |
| **Rates** | Rate plans with CSV import, billing steps, minimum seconds and connect fees. Prefix rates and US NPA-NXX jurisdiction pricing with LERG import. Provider rates and provider balances. |
| **Numbers** | A stock of inbound numbers with monthly rent and per-minute price. Customers buy numbers in the portal and send calls to a SIP account or forward them to a phone. |
| **SMS and eSIM** | Any HTTP SMS supplier, with delivery reports and replies. eSIM packages from your own codes or a supplier API, sold in the portal with a QR code. |
| **AI calling** | AI agents with ElevenLabs voices and press-1 campaigns with pacing, calling hours and do-not-call. |
| **Web Dialer** | Calls from the browser, no plugins, for staff and customers, billed to the SIP account. |
| **Money** | Top-ups with a full money log, invoices and receipts, vouchers and promo codes, Stripe Checkout, PayPal, bank transfer or crypto with approval. |
| **Reports** | Call records with SIP code and hangup side, failed and blocked calls, summary by day, customer, trunk or destination with ASR, ACD and profit. |
| **Security** | Staff roles with per-screen rights, IP-limited API keys, blocklists, login devices, fail2ban blocking from the panel, STIR/SHAKEN signing, audit log. |
| **Customer portal** | Calls, balance, top-up, numbers, SMS, eSIM, AI, plan changes and support tickets, in the same design as the panel. |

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

## Screenshots

| | |
|---|---|
| <img src="docs/screenshots/signin.png" alt="Staff sign-in page" width="440"><br>**Sign-in** | <img src="docs/screenshots/portal.png" alt="Customer portal home with balance, calls and plan" width="440"><br>**Customer portal** |
| <img src="docs/screenshots/trunks.png" alt="Trunks list with live registration and far-end status" width="440"><br>**Trunks with live status** | <img src="docs/screenshots/customers.png" alt="Customers list with balances and actions" width="440"><br>**Customers** |
| <img src="docs/screenshots/dialer.png" alt="Web Dialer keypad in the browser" width="440"><br>**Web Dialer** | <img src="docs/screenshots/numbers.png" alt="Numbers overview with revenue, calls and top customers" width="440"><br>**Numbers** |
| <img src="docs/screenshots/reports.png" alt="Summary report with calls, answer rate, revenue, cost and profit per day" width="440"><br>**Reports** | <img src="docs/screenshots/dashboard.png" alt="Staff dashboard" width="440"><br>**Dashboard** |

Screenshots use demo data.

## The Any Call API key

The switch takes calls only while a valid Any Call API key is connected (Settings > Default provider).
It checks the key every 5 minutes. A wrong or revoked key stops calls at once; if Any Call cannot be
reached, calls carry on for 6 hours. The same key loads SMS prices and eSIM plans.

## How it fits together

```
           SIP / RTP                         HTTPS
 phones ─────────────► Asterisk 22 ◄──FastAGI──► anycall-switch ◄──────── staff panel
 carriers ◄──────────►   (PJSIP,                  (Go: API, billing,       customer portal
                         realtime via ODBC)        routing, jobs)           mobile apps
                              │                        │
                              └────────► MariaDB ◄─────┘
```

| Folder | What is in it |
|---|---|
| `core/cmd/anycall-switch` | the program |
| `core/internal/agi` | call engine (FastAGI) |
| `core/internal/api` | JSON API for the panel, portal and apps |
| `core/internal/rating` | call maths, tested |
| `core/internal/pjsip` | writes Asterisk realtime rows |
| `core/internal/jobs` | backups, alarms, archive, low-balance mail, number rent, SMS retries |
| `core/internal/messaging` | SMS and eSIM suppliers |
| `core/internal/web/static` | panel and portal (plain HTML, CSS and JS) |
| `core/migrations` | database schema |
| `install/` | installer, updater and Asterisk config |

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
