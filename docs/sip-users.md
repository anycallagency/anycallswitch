# SIP users

A SIP user, also called a SIP account or a line, is what a phone, a softphone or a PBX uses to connect. This page covers **Clients > SIP Users**: password and IP sign-in, every field, connection details, codecs and caller ID.

Each SIP account belongs to one customer. It uses that customer's balance and rate plan.

## Create a SIP account

1. Open **Clients > SIP Users** and click **New SIP account**. You can also open a customer and use the tab **SIP Users**.
2. Choose the **Customer**.
3. Keep the suggested **Username** or type your own.
4. Choose the **Sign-in** method.
5. Copy the username and password for the customer.
6. Click **Create SIP account**.

The phone system knows the account at once.

## Password or IP address

| | **Username and password** | **IP address only** |
|---|---|---|
| Best for | Phones, softphones, a PBX that registers | A PBX or dialer with a fixed public address |
| How it works | The device signs in and stays registered | Calls from the listed addresses are accepted without a password |
| Fill in | **Password** | **Allowed IPs** |
| Can receive calls | Yes, while registered | Not by registration. To send a number to a fixed address, use an IP address as the number's destination. See [Numbers](numbers.md) |

With IP sign-in, anyone who can send calls from that address can spend the customer's money. Use exact addresses, not large networks.

### Two lines on one address

Several IP lines can share one address. Give each one a **Tech prefix**.

Example: two lines both allow 203.0.113.10. One has tech prefix `11`, the other `22`. The PBX dials 1112125550123. The switch picks the first line, removes `11` and calls 12125550123.

- Enter the same text in **Allowed IPs** on both lines.
- Choose prefixes that no real number starts with. A normal number that starts with these digits would lose them.

## All fields

### Sign-in

| Field | Default | Meaning |
|---|---|---|
| **Customer** | | Required |
| **Username** | A suggested name | 3 to 40 letters, digits, dots, dashes or underscores. Must be unique. Some names are reserved, such as `anonymous` and names starting with `carrier-` or `web-` |
| **Sign-in** | Username and password | See above |
| **Password** | A strong one is generated | At least 8 characters, up to 64. **New** makes another. When editing, an empty field keeps the old password |
| **Allowed IPs** | | For IP sign-in. Addresses or networks with commas between, for example `203.0.113.10, 198.51.100.0/24` |
| **Tech prefix** | | Digits only. Removed from the dialled number |

### Calls

| Field | Default | Meaning |
|---|---|---|
| **Short number** | | Up to 20 digits. Other lines of the same customer can dial it. These calls are free |
| **Caller ID** | | The number the called person sees. Empty keeps what the phone sends |
| **Calls at once** | 0, no limit | For this line only. The customer's own limit also counts |
| **Codecs** | ulaw, alaw | See [Codecs](#codecs) |

### Phone connection

| Field | Default | Meaning |
|---|---|---|
| **Behind NAT** | Yes | Right for most phones at home or in an office |
| **Keypad tones (DTMF)** | RFC 4733 | Others are **In audio**, **SIP INFO** and **Auto**. Change it only when key presses are not understood |
| **Phones at once** | 1 | How many devices can be registered at the same time. When a new one signs in over the limit, the oldest is replaced |
| **Check phone every (seconds)** | 0, off | Sends a small test message to the phone. It can help when a router closes the connection |
| **Allow sign-in only from** | | Networks that may sign in although **Refuse sign-in from** covers them, with commas between. Alone it has no effect |
| **Refuse sign-in from** | | Networks that may not sign in, for example `0.0.0.0/0` for all |
| **Note** | | For your staff |
| **Status** | Active | **Disabled** stops the line at once |

To let a line sign in from one office only, fill in both fields: set **Refuse sign-in from** to `0.0.0.0/0` and **Allow sign-in only from** to the office network, for example `203.0.113.0/24`. The **Allowlist** button in the list opens these fields directly.

## Connection details

Give these to the customer. They are also shown in the portal under **Client > My SIP Users > View details**.

| Setting in the phone or PBX | Value |
|---|---|
| Server, domain, host or proxy | The address in **System > Settings > General > SIP address for customers**. If it is empty, your server's public IP address |
| Port | 5060 |
| Transport | UDP or TCP |
| Username, also called user ID or auth ID | The SIP username |
| Password | The SIP password |
| Codecs | G.711 ulaw and alaw, also called PCMU and PCMA |
| Register | Yes for password sign-in, no for IP sign-in |

### Softphone

1. Add a new SIP account in the app.
2. Enter the server, username and password from the table.
3. Save and wait for "Registered".
4. Dial the full number with country code, digits only, for example 12125550123.

Numbers that start with 00 also work: the 00 is removed.

### PBX with a password

Make a trunk that registers. Use the SIP username as the registration user, the auth user and the "from" user.

### PBX with a fixed address

1. Create the line with **Sign-in** set to **IP address only** and enter the PBX's public address in **Allowed IPs**.
2. In the PBX, make a trunk to your switch address, port 5060, without registration.
3. Send the full number with country code, digits only.

A dialled number that contains letters is refused, unless it is the username of another line of the same customer.

## Codecs

Available: ulaw, alaw, g729, g722, opus and gsm. They are offered in the order listed.

Keep ulaw and alaw unless you have a reason to change. Nearly every phone and carrier accepts them, and the switch does not need to convert the sound. The line and the carrier need a codec that works for both. If they have none in common, the call fails.

Audio always passes through the switch, so your server's bandwidth counts for every call.

## Caller ID

The switch chooses the number in this order:

1. The **Caller ID** of the SIP account, if set. Otherwise the number the phone sends.
2. If the customer has a **Caller IDs** list, the number must be on it. Otherwise the first active number on the list is used. See [Customers](customers.md#caller-ids).
3. Security rules can replace the number, for example with one from a random pool. See [Security](security.md).
4. The trunk can remove or add digits before the call goes to the carrier.

Many carriers refuse calls without a valid caller ID. Use only numbers that you or your customer have the right to use, and follow the caller ID rules of your country and of the country you call.

When prices depend on the caller's state, the number the phone itself sends is used to work out the price, not the **Caller ID** field. Set the same number in both places. See [Price calculation](price-calculation.md#jurisdiction).

## Free calls between lines

A line can call another line of the same customer by its username or its **Short number**. These calls never go to a carrier and cost nothing. The call record says **ON-NET**. Lines of different customers cannot reach each other this way.

## Create many

**Create many** makes up to 500 lines for one customer.

1. Choose the **Customer** and **How many**.
2. Set **Usernames start with**. `u` gives u0001, u0002 and so on. Names in use are skipped. An empty field gives random usernames.
3. Click **Create accounts**.

A CSV file with all usernames and passwords downloads. It is offered only once.

You can also load lines from a file. See [Imports](imports.md#customers-and-sip-accounts).

## Change or stop a line

- Tick several rows to change status, customer, codecs, NAT, keypad tones, limits or caller ID together.
- **Disable** in the row menu stops the line at once. **Enable** starts it again.
- **Delete** removes the line. Its call records stay.

Lines of a suspended customer stop as well, whatever their own status is.

## Common problems

| Problem | Check |
|---|---|
| The phone does not register | Username and password, the server address, **Status**, and the two sign-in network fields |
| It worked and then stopped for everyone at one office | Too many wrong passwords can block the address. See [Firewall](firewall.md) |
| A second phone signs the first one out | Raise **Phones at once** |
| "SIP account limit of 1 call at once reached" | Raise **Calls at once** on the line |
| Calls connect without sound | See [Problems with sound](troubleshooting-audio.md) |

## Next

- [Web Dialer](web-dialer.md)
- [Plans and rates](plans-and-rates.md)
- [Problems with calls](troubleshooting-calls.md)
- [Security](security.md)
