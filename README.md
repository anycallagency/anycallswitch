# Any Call Switch

Open-source VoIP switching and billing that runs on a 2 GB server.
One small Go program (panel + portal + API + call engine, ~18 MB RAM) next to Asterisk 22 and MariaDB.

## Install (Debian 12/13, clean server)

    sudo ANYCALL_API_KEY=ack_... ANYCALL_BIN=./anycall-switch bash install/install.sh

An Any Call API key is required to install. Leave out `ANYCALL_API_KEY` and the installer asks for it
(typed without showing). The key is checked with Any Call before anything is installed; a key that
Any Call does not accept stops the install.

First sign-in: `root` / `anycallagency`. The panel makes you choose a new password straight away.
Forgot it? `sudo -u anycall anycall-switch reset-password` sets the default again (with a forced change).

## Any Call API key (required)

The switch takes calls only while a valid Any Call API key is connected (Settings > Default provider).
It checks the key with Any Call every 5 minutes. A wrong or revoked key stops calls at once; if Any Call
cannot be reached, calls carry on for 6 hours. The same key loads SMS prices and eSIM plans.
No Any Call account yet? Create one free at https://anycallagency.org/signup?ref=SWITCH

## HTTPS

Serve the panel over HTTPS in production. Put nginx (or another proxy) on this server in front of it:

1. In `/etc/anycall-switch/anycall.env` set `ANYCALL_LISTEN=127.0.0.1:8080` and `ANYCALL_TRUST_PROXY=1`,
   then `systemctl restart anycall-switch`.
2. Let the proxy answer on 443 with your certificate, pass everything to `http://127.0.0.1:8080`, and send
   `X-Real-IP $remote_addr`, `X-Forwarded-Proto https` and the WebSocket headers
   (`Upgrade $http_upgrade`, `Connection "upgrade"`) so the Web Dialer works.
3. Make port 80 redirect to `https://`.

The switch believes `X-Real-IP` and `X-Forwarded-Proto` only from a proxy on the same server (127.0.0.1),
and marks its sign-in cookies `Secure` once requests arrive over HTTPS.

## Update

    sudo ANYCALL_BIN=./anycall-switch anycall-switch-update

Saves the database and the Asterisk config to `/var/backups/anycall-switch` first, keeps this server's own
IP and passwords, and puts the old program back if the database update fails.

## New in v0.4 (full panel)

- Admin menu in the same order as a full carrier panel: Overview, Clients, Numbers, AI, SMS, eSIM, Billing,
  Rates, Import, Routes, Reports, Security, Account Security, Security Groups, STIR/SHAKEN, Support, System
- Web Dialer in the browser (no plugins) for staff and customers; calls are billed to the SIP account
- AI Setup with ElevenLabs as the default voice (API key typed in the panel, never shown again), AI agents,
  and P1 press-1 campaigns with pacing, calling hours, do-not-call on 9 and per-number results
- App users for the mobile app
- Prefix rates and NPA-NXX (US jurisdiction) pricing with LERG import; provider rates and provider refills
- Calling-number and NPA-NXX blocklists, login devices, security groups, abuse reports, deletion requests
- STIR/SHAKEN signing (A/B/C) on carrier calls, certificates in the panel
- Tickets, announcements, promo codes, branding (name, icon, colour), mail templates, recordings, audit log
- Customer portal: plan change requests (or self-service), voucher or promo code, numbers, SMS, eSIM, AI

## New in v0.3 (small-server release)

- Inbound numbers: stock list with CSV import, monthly rent and per-minute price, customers buy numbers in
  the portal and send calls to a SIP account or forward them to another number; monthly rent is taken from
  the balance and the number is paused when money runs out; In/Out direction on call records and reports
- SMS: any HTTP SMS supplier (send, delivery reports, inbound messages), price list by prefix, message log,
  customers send to up to 100 numbers and read replies in the portal; paid from the balance, refunded if
  no supplier accepts the message
- eSIM: suppliers with your own uploaded codes or an HTTP API, packages with cost and price, customers buy
  in the portal and get a QR code
- New look: dark amber theme (light mode too), Geist fonts, grouped side menu, live channel/CPS/ASR chips,
  dashboard with channel chart and route health; the customer portal uses the same layout

## What it does (v0.2)

- Customers (prepaid/postpaid, credit limit, channel limit), top-ups with a full money log
- SIP accounts with password or IP sign-in; changes reach Asterisk instantly (realtime, no reload)
- Carriers, buy prices, route groups (fixed priority or cheapest first), failover by SIP code
- Rate plans with CSV import, billing steps, minimum seconds, connect fees
- Real-time billing: a call can never cost more than the money the customer has
- Calls that would lose money are skipped (setting)
- Call records with SIP code, hangup side and tries; CSV download
- One summary report (per day/month × customer/carrier/prefix) with ASR, ACD, profit
- Live calls with hang up and listen-in (Asterisk manager), dashboard with server meters, health checks
- Staff roles: built-in admin/manager/support plus custom roles with per-screen rights and hidden prices,
  staff limited to their own customers, API keys (read or read-and-change, IP-limited)
- Customers: caller-ID lists, number rules (block or allow-only), own prices, notes, CPS limit, expiry date,
  SIP-account limit, bulk create, batch change, CSV import
- SIP accounts: short numbers, tech prefix, NAT, DTMF, qualify, permit/deny, bulk create
- Carriers: registration, from user/domain, caller-ID rewrite, prepaid balance that can stop traffic
- Route groups: fixed order, cheapest first, or share by weight; rate plans with starting credit, tech prefix,
  per-prefix route group, free seconds, price change by percent; destination names
- Money: invoices and receipts (print), unpaid top-ups, attached receipt files, vouchers, payment methods
  (Stripe Checkout, PayPal, bank transfer with approval)
- Customer portal at `/portal`: calls, balance, top-up, invoices, voucher, phone settings, password
- Reports: call records with totals, diagnose a call, archive; summary by customer, carrier, prefix,
  destination, manager or plan; carrier health
- Alarms (email + Telegram), email templates, daily database backups with download, blocked IPs (fail2ban)

## Layout

    core/cmd/anycall-switch   main program
    core/internal/agi         call engine (FastAGI)
    core/internal/api         JSON API used by the panel
    core/internal/rating      call maths (tested)
    core/internal/pjsip       writes Asterisk realtime rows
    core/internal/jobs        backups, alarms, archive, low-balance mail, number rent, SMS retries
    core/internal/messaging   SMS and eSIM suppliers
    core/internal/web/static  panel and portal (plain HTML/CSS/JS, no build step)
    core/migrations           database schema
    install/                  installer and Asterisk config

## Security

See [SECURITY.md](SECURITY.md) to report a problem privately.

## Build

    cd core && go test ./... && go build -o anycall-switch ./cmd/anycall-switch

## Licence

Copyright (C) 2026 Any Call Agency.

Any Call Switch is free software: you can redistribute it and/or modify it under the terms of the
GNU General Public License as published by the Free Software Foundation, version 3 or (at your option)
any later version. It comes with ABSOLUTELY NO WARRANTY. See [LICENSE](LICENSE) for the full text.

