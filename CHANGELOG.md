# Changelog

## Unreleased

- **Time zone** in Settings > General: the clock the whole switch runs on. Today, this month, reports, number rent,
  daily limits, the backup hour, calling hours and the times on every page follow it. Until you choose one, nothing
  changes: days are UTC days and pages show times in the browser's zone.
- **Currency** in Settings > General: the switch can bill in another currency than US dollars. Any Call's own prices
  are in US dollars and are turned into your currency with the exchange rate you enter. Amounts that are already on
  the switch are not converted, so choose the currency before you add customers.
- Card payments in currencies without cents, such as JPY, are sent to Stripe and PayPal with the right amount. A
  payment that arrives in another currency than the customer's account is not credited by itself; it is written to
  the system events.
- Services come back by themselves in more cases: the web server after a crash, and the switch after MariaDB was
  stopped and started, as Debian's automatic security updates do. Before, both stayed off. Updating an existing
  switch sets this up too.
- The updater is safer when something goes wrong. A closed terminal, a lost connection or Ctrl-C no longer stops it
  halfway with the switch off. After a power cut during an update, run the update again. If the new version does not start or does not keep running, the old program and the old Asterisk
  configuration are put back. Two updates cannot run at the same time. If the disk has no room for a safe copy of
  the database, it says so before it changes anything. Old copies are removed only after an update that worked.
- The installer shows a live screen: the steps, a progress bar and about how much time is left. If something goes
  wrong it shows the last lines of the log. `ANYCALL_PLAIN=1` gives the plain text lines of before.
- The installer no longer stands still at "Turning on HTTPS" when Let's Encrypt has given its weekly limit of
  certificates for the address. It finishes with a temporary certificate, says when a new one is possible, and
  the switch gets it by itself. The hourly renewal could wait for hours in the same case.
- IVR: voice menus that answer the calls of a number. Staff and customers draw the way of a call: announcement,
  menu keys, office hours, SIP account, ring group, queue with music, forward to a phone number, voicemail,
  another IVR, or hang up. Messages are WAV files or texts read by an ElevenLabs voice, and a test call tries
  the drawing without calling anybody. Voicemail messages are heard, downloaded and deleted on their own page,
  can be announced by email, and are deleted after 90 days (System > Recordings). The number's price per minute
  runs from the moment the IVR answers; a forward is billed as an outgoing call on top. Two new portal sections,
  IVR and Voicemail, can be switched off.
- STIR/SHAKEN rules for each plan, on the plan's **STIR/SHAKEN** tab. The lowest level that is signed can be
  chosen: only A, A and B, or all calls as before. **Require A/B attestation** refuses outgoing calls, with SIP
  403 and without a charge, when their caller ID is not registered at level A or B on TN / Attestation.
- STIR/SHAKEN: incoming calls can be checked. **Inbound verification** on a plan checks the signature of calls to
  the numbers of its customers before the phone rings, and records every result. Calls whose check fails can be
  refused with SIP 403 or 503; calls without a signature are always let through. The authorities whose signers
  are believed are set on STIR/SHAKEN > Identity Verification. All of this is off until you switch it on.
- STIR/SHAKEN rules are copied to a reseller's plan when it is created. Later changes on the plan it buys on do not
  reach the plans of resellers; change those one by one.
- STIR/SHAKEN > Identity Verification: a check by hand now believes the same trusted authorities as the check of
  incoming calls, and the switch's own CA certificates. Without any, or without a certificate, a header with no
  fault shows "Not judged", and `valid` in the answer of `POST /api/stir/verify` is false. An authority pasted
  with the certificate is no longer believed because of that.
- Forwards of numbers, also to the failover number, now follow the customer's number rules and the areas the plan
  allows. A forward to a number they refuse stops working after the update; the call record says why.
- Forwards of numbers of a reseller's customers are now taken from the reseller's wallet too, like other outgoing
  calls. Before, the reseller paid nothing for them. Tell your resellers before you update.
- Sound files are converted with much less memory, and the updater sets a memory target for the service.
- Security: backups can be listed, made, downloaded and deleted only by signed-in staff whose role may change
  settings, never with an API key. Before, a read-only key could download the whole database. If you gave a
  read-only key to somebody you do not fully trust, change your SIP, trunk and staff passwords and your keys.
- Security: SIP and trunk passwords, addresses and keys of SMS and eSIM suppliers, webhook tokens, voucher
  codes, eSIM activation codes and web dialer passwords are given only to people who may change that page.
  View-only staff and read-only keys get `secret_hidden: true` and the panel shows "Hidden for your role".
  Search no longer looks in hidden values, and saving a form without the secret keeps the stored one.
- Deleting a customer keeps the money history: payments, transactions, receipts, invoices, sales of numbers,
  eSIMs, texts and AI plans, bonuses and vouchers stay with the customer's name and "(deleted)", and report
  totals do not change. This is true for one customer, several at once, a reseller's customers and deletion
  requests. Nothing can be credited to a deleted customer any more, and an ID is never used again.
  Unbilled AI calls of a deleted customer no longer stop the AI billing of other customers.
- Customers page: **Deleted** lists deleted customers; **Erase name** removes the kept name on request.
  Approving a deletion request now deletes the customer and erases the name from the records that stay.
  Both also erase the billing details, the texts, names and numbers in campaigns, AI calls and SMS, and the
  customer's name in the switch's own messages and events. Until then an invoice of a deleted customer still
  prints the address, email and VAT number.
- STIR/SHAKEN: staff who see only their own customers get only the signed calls and the checked incoming calls of
  those. Before, the lists showed the calls of every customer. Roles that do not see buying prices no longer see
  the trunk there.
- Deletion requests: staff who see only their own customers see and answer only the requests of those, and
  approving needs a role that may change customers. Before, the System page alone was enough.
- "Log in as customer" is always on the customer's page and in the row menu of the list. It also works when the
  customer has no portal sign-in. Before, the button was hidden then.
- "Log in as customer" hides SIP passwords from staff whose role may not change SIP users.
- New customers and tickets are no longer named in System Events and in the message log.
- API: the header `Idempotency-Key` on refills (customer, trunk, provider, reseller) makes a repeated request
  count once and return the first answer.
- The question before suspending a customer no longer says that portal sign-in still works.
- Calls in progress keep their record and charge when the switch or Asterisk is restarted or crashes. Each
  answered call ends with exactly one record and one charge, also when it ends while the switch is down. After
  a restart these calls are back in Live Calls and still count for held money and limits. If Asterisk itself
  crashed, only the time that is certain is charged. The first update to this version still loses the records
  of calls in progress, because the old version did not save them.
- A call record that the database refuses no longer stops the others: its channel and spare money are free after
  the third try, a system event tells you, and the switch keeps trying. Caller IDs with broken characters are
  cleaned instead of refused, and texts are cut between characters.
- Many calls of a reseller's customers that end in the same moment no longer freeze the switch for 10 seconds.
- AI minutes of campaign calls can no longer take a prepaid balance below zero or a postpaid one past its credit
  limit. The money
  for the AI minutes of a campaign call is held before the agent answers, the call ends when it is used up, and
  the campaign waits or pauses. Held money cannot be spent on numbers, eSIMs, texts or plan fees, and a direct
  call to an agent is charged in full, also when a campaign called the same agent at that time.
- Pages and reports of staff who see only their own customers are faster with many call records.
- Campaigns pause when their AI agent is switched off, and finished AI calls are billed also while the AI
  provider is set to Off.
- The switch reconnects to Asterisk quickly after each Asterisk restart; the wait used to grow up to 30 seconds.
  It also no longer stays disconnected for good when Asterisk stops in the middle of the login, which could
  happen during an update: calls could then not be hung up or listened to from the panel.
- The updater removes the program it built from /var/tmp; about 17 MB stayed there after every update.
- Calls to numbers bought from Any Call are accepted: Any Call names the address its calls come from at each
  check-in, and the switch trusts that address, repairs the whitelist if it was lost, and lifts a ban the
  address got before it was known.
- The switch talks to Any Call over IPv4 when it can, so Any Call sees the address its calls must be sent to.
  The System page warns when that address differs from the switch's own public address.
- System page: failed number purchases and routing problems are recorded again; their entries were lost before.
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
