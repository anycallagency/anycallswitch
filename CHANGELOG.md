# Changelog

## Unreleased

- New installs always serve the panel over HTTPS, with a free Let's Encrypt certificate for the server's IP
  address or your domain that renews by itself. `anycall-switch-https` changes the address later.
  Updating an older install turns HTTPS on too, and resellers' connected domains get their own certificates.
- Running the installer again after a failed run restarts Asterisk with the new passwords, and login
  protection (fail2ban) now also starts on minimal Debian 12 servers.
- Phone numbers and prefixes are shown without a leading "+" in the staff panel, customer portal and
  reseller portal, and in messages and money notes. Typing or pasting a "+" still works.
- A refused API key stays refused until Any Call accepts it again, even after a restart or a lost
  connection, and campaigns stop dialling and charging while the key is not active. A last good
  check dated in the future no longer stretches the 6-hour grace.
- The licence bar in the panel refreshes every minute, so an open panel shows a stopped or restarted
  key without a reload. Page assets carry a content version, so browsers and caches load new panel
  code after an update.
- Each check-in reply is signed by Any Call over a fresh challenge the switch sends, so a spoofed or
  replayed "active" reply can no longer keep a switch running; an unsigned reply counts only as a
  missed check-in (grace), never as a fresh go-ahead.
- A new install on a key whose switch is blocked is blocked too, so a block can no longer be slipped
  by changing the install id.
- `anycall-switch connect` reads the API key on standard input, so sudo no longer writes it to the
  system log. The installer and docs use this.
- Changing an SMS or eSIM provider's address now needs its auth value typed again, so a stored key is
  never sent to a new address.
- Trunks page shows live Registration and Far end from Asterisk, with Registered and Needs attention
  tiles, and an edit sheet with a provider picker and IP or AUTH authentication.
- Customers and the mobile apps get the server's public IP as the SIP address (or the name set in
  Settings > SIP address for customers), never a web-proxied host name.
- The installer checks the Any Call API key before installing anything; `anycall-switch connect` changes it.
- The installer and updater build the program from the checkout by themselves (pinned, checksum-checked Go).

## 0.4: full panel

- Admin menu in the order of a full carrier panel: Overview, Clients, Numbers, AI, SMS, eSIM, Billing,
  Rates, Import, Routes, Reports, Security, Account Security, Security Groups, STIR/SHAKEN, Support, System.
- Web Dialer in the browser (no plugins) for staff and customers; calls are billed to the SIP account.
- AI Setup with ElevenLabs as the default voice (API key typed in the panel, never shown again), AI agents,
  and press-1 campaigns with pacing, calling hours, do-not-call on 9 and per-number results.
- App users for the mobile app.
- Prefix rates and NPA-NXX (US jurisdiction) pricing with LERG import; provider rates and provider refills.
- Calling-number and NPA-NXX blocklists, login devices, security groups, abuse reports, deletion requests.
- STIR/SHAKEN signing (A/B/C) on carrier calls, certificates in the panel.
- Tickets, announcements, promo codes, branding (name, icon, colour), mail templates, recordings, audit log.
- Customer portal: plan change requests (or self-service), voucher or promo code, numbers, SMS, eSIM, AI.

## 0.3: small-server release

- Inbound numbers: stock list with CSV import, monthly rent and per-minute price. Customers buy numbers in
  the portal and send calls to a SIP account or forward them to another number. Rent is taken from the
  balance and the number pauses when money runs out. In/Out direction on call records and reports.
- SMS: any HTTP SMS supplier (send, delivery reports, inbound messages), price list by prefix, message log.
  Customers send to up to 100 numbers and read replies in the portal; paid from the balance, refunded if
  no supplier accepts the message.
- eSIM: suppliers with your own uploaded codes or an HTTP API, packages with cost and price. Customers buy
  in the portal and get a QR code.
- New look: dark amber theme (light mode too), grouped side menu, live channel, CPS and ASR chips, a
  dashboard with a channel chart and route health. The customer portal uses the same layout.

## 0.2: first billing switch

- Customers (prepaid or postpaid, credit limit, channel limit), top-ups with a full money log.
- SIP accounts with password or IP sign-in; changes reach Asterisk instantly (realtime, no reload).
- Carriers, buy prices, route groups (fixed priority, cheapest first or share by weight), failover by SIP code.
- Rate plans with CSV import, billing steps, minimum seconds, connect fees, starting credit, free seconds.
- Real-time billing: a call can never cost more than the money the customer has. Calls that would lose
  money are skipped (setting).
- Call records with SIP code, hangup side and tries; CSV download. Summary report by day or month and by
  customer, carrier, prefix, destination, manager or plan, with ASR, ACD and profit. Carrier health.
- Live calls with hang up and listen-in, a dashboard with server meters, health checks.
- Staff roles (admin, manager, support and custom roles with per-screen rights and hidden prices), staff
  limited to their own customers, API keys (read or read-and-change, IP-limited).
- Money: invoices and receipts, unpaid top-ups, attached receipt files, vouchers, payment methods
  (Stripe Checkout, PayPal, bank transfer with approval).
- Customer portal at `/portal`: calls, balance, top-up, invoices, voucher, phone settings, password.
- Alarms (email and Telegram), email templates, daily database backups with download, blocked IPs (fail2ban).
