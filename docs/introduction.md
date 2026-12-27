# Introduction

Any Call Switch is a phone switch with billing that you install on your own server. This page explains what it does, what you need, and what it does not do.

## What it is for

You buy call minutes, numbers and messages from suppliers and sell them to your customers. The switch sits in the middle:

1. A customer's phone, dialer or phone system sends a call to your switch.
2. The switch checks who is calling, the customer's balance, your blocking rules and your price.
3. It picks a carrier, sends the call out, and tries the next carrier if the first one fails.
4. When the call ends, it takes the charge from the customer's balance and writes a call record.

Your staff work in the **panel**. Your customers sign in to their own **customer portal** at `/portal` on the same address.

## What it can do

| Area | What you get | Read more |
|---|---|---|
| Customers | Prepaid and postpaid accounts, credit limits, limits on calls at once and new calls per second, their own prices | [Customers](customers.md) |
| Phone lines | SIP accounts that sign in with a password or are trusted by IP address | [SIP users](sip-users.md) |
| Web Dialer | Calls from the browser, for staff and customers | [Web Dialer](web-dialer.md) |
| Customer portal | Balance, top-up, calls, prices, numbers, IVR, SMS, eSIM, tickets. You choose which sections customers see | [Customer portal](customer-portal.md) |
| Prices | Rate plans, prefix prices, jurisdiction prices for North America, surcharges, CSV import | [Plans and rates](plans-and-rates.md) |
| Routing | Trunk groups in a fixed order, cheapest first, or shared by weight. Routes by prefix and by caller ID | [Routing](routing.md) |
| Loss protection | A carrier that costs more than your selling price is skipped (on by default) | [Price calculation](price-calculation.md) |
| Records and reports | Every call with its result, charge, cost, and each carrier tried | [Call records](call-records.md) |
| Money | Payments, refills, vouchers, promo codes, invoices | [Billing](billing.md) |
| Phone numbers | Sell and rent numbers, forward inbound calls, review identity documents | [Numbers](numbers.md) |
| IVR and voicemail | Voice menus for incoming calls, with office hours, ring groups, queues and messages | [IVR and voicemail](ivr.md) |
| AI calling | AI agents, press-1 campaigns, contact lists, AI plans | [AI calling](ai-calling.md) |
| SMS and eSIM | Sell messages and travel data packages | [SMS](sms.md), [eSIM](esim.md) |
| Protection | Caller ID and number blocklists, firewall, fail2ban, sign-in history | [Security](security.md) |
| STIR/SHAKEN | Call signing with your own certificate, and signature checks on incoming calls | [STIR/SHAKEN](stir-shaken.md) |
| Staff | Built-in and custom roles, API keys, audit log | [API](api.md) |

Every screen is listed in the [module overview](module-overview.md).

## Words used in the panel

Some things have two names on the screens. They mean the same.

| Word | Meaning |
|---|---|
| **Trunk**, carrier | A connection to a phone company that carries your calls |
| **Trunk group**, route group | A list of trunks, and the order in which they are tried |
| **Plan**, rate plan | A price list that customers share. It also names the trunk group that carries the calls |
| **SIP user**, SIP account | One phone line of a customer |
| **CDR** | Call detail record: the record of one call |
| **ASR** | Answer rate: answered calls out of all calls |
| **ACD** | Average length of an answered call |
| **CPS** | New calls per second |

## What you need

| Item | Requirement |
|---|---|
| Server | A clean Debian 12 or 13 server, with nothing else installed on it |
| Memory | 2 GB. The installer stops on a server with much less |
| Processor | 64-bit Intel/AMD or ARM |
| Network | A public IP address, with port 80 reachable for the free HTTPS certificate |
| Access | Root |
| Any Call API key | Required. The installer checks it first, and calls run only while the key is valid. See [Any Call link](any-call-link.md) |
| A carrier | At least one company that accepts your calls |

How many calls a server can hold depends on its processor, network and codecs. In our own load test on 26 December 2026, a server with 8 virtual cores and 16 GB of RAM ran 750 calls at once with room to spare and reached 1,075 at its limit, with audio in both directions. Recording calls or changing the audio format lowers this a lot. Test your own server before you promise a number to customers.

## What it does not do

- **It is not a carrier.** You need an account with a company that carries your calls.
- **It does not run without an Any Call API key.** Without a valid key the panel works but calls are refused.
- **It is set up for G.711 audio.** New trunks and SIP accounts use ulaw and alaw unless you choose other codecs.
- **It has no restore button.** Backups are made for you, but putting one back is a manual job on the server. See [Backup](backup.md).
- **It runs on one server.** There is no built-in second server that takes over if this one stops.
- **It does not decide what is legal.** You must follow the law and the rules of your country for calling, messages, caller ID, STIR/SHAKEN, call recording, taxes and customer data.

## Built with

Go, Asterisk 22, MariaDB, nginx, nftables and fail2ban. Any Call Switch is free software under the GNU GPL version 3 or later. It comes without any warranty.

## Next

- [Install guide](install.md)
- [First call](first-call.md)
- [The panel](interface.md)
- [Module overview](module-overview.md)
