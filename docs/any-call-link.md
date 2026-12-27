# Any Call link

Your switch is connected to an Any Call account with an API key. This page explains what the key does, what it loads, how the regular check works, and what happens when the key is not accepted.

## What the key is for

| Use | What happens |
|---|---|
| Permission to carry calls | The switch takes calls only while Any Call accepts the key |
| SMS | Loads a provider, a route and prices per country |
| Numbers | Loads phone numbers that you can sell |
| eSIM | Loads travel data packages that you can sell |
| AI calling | AI agents can use the same account, if you choose Any Call as the AI provider |

Your calls go through your own carriers. The key does not add a carrier for calls.

What your customers buy from the Any Call offer (messages, numbers, eSIMs) is paid from the balance of your Any Call account. Your customers pay you, at your prices. Keep enough balance there.

## Get a key

You make the key at [anycallagency.org](https://anycallagency.org/signup?ref=SWITCH), under **Account > API keys**. Choose **Full access**. The steps are in the [install guide](install.md).

A key starts with `ack_` and is shown only once. Keep it private: anyone who has it can spend your Any Call balance.

## Connect or change the key

The installer already saved your first key. To change it:

1. Open **System > Settings > Default provider**.
2. Next to **API key**, click **Change** and paste the new key.
3. Click **Save key**.

If no key is saved, paste it and click **Connect**.

The switch asks Any Call at once. If the key is not accepted, you see why and the old key stays. If it is accepted, loading starts and calls are checked again right away.

You can also change the key on the server: see [Server tools](server-tools.md#change-the-any-call-key).

## What you see on the page

| Row | Meaning |
|---|---|
| **Calls on this switch** | **Allowed** or **Stopped**, with the reason and the time of the last answer |
| **API key** | The first and last characters of the saved key |
| **Account** | The name, plan and balance of your Any Call account |
| **SMS**, **Numbers**, **eSIM** | What is loaded, when, and a switch for each |
| **SMS markup**, **Numbers markup**, **eSIM markup** | What you add to Any Call's price |
| **Webhook (optional)** | An address for faster delivery reports and incoming texts |
| **Refresh or stop** | **Sync now** and **Disconnect** |

The label next to each part tells you its state:

| Label | Meaning |
|---|---|
| **Loaded** | Ready |
| **Loading…** | The switch is fetching it now |
| **Not opened by Any Call** | Your Any Call account cannot use this part |
| **Problem** | Loading failed. The reason is on the same row |
| **Not loaded** | Nothing yet. Click **Sync now** |

Everything is refreshed once a day. **Sync now** does it at once.

## Prices and markup

Your price is Any Call's price plus your markup. The default markup is 30 percent. You can set 0 to 1,000. Click **Save and reprice** to use a new markup.

| Part | How your price is made | Example with 30 percent |
|---|---|---|
| SMS | Cost plus markup, rounded up to 4 decimals | 0.0400 becomes 0.0520 |
| Numbers, setup and monthly | Cost plus markup, rounded up to the cent | 1.00 becomes 1.30 |
| Numbers, incoming calls per minute | Cost plus markup, rounded up to 4 decimals | 0.0100 becomes 0.0130 |
| eSIM | Cost plus markup, rounded up to the cent | 4.50 becomes 5.85 |

With a markup of 0 you earn nothing on these sales, and payment fees are your loss.

## What is loaded

### SMS

- A provider named **Any Call**, and a price for each country.
- It becomes the default route only if you have no default route yet. A route you made yourself stays.
- Countries that share one dialling code get the higher of their prices.
- A price that you typed yourself stays as it is.
- SMS is switched on for customers the first time the prices load.

More in [SMS](sms.md).

### Numbers

- The numbers that Any Call offers appear in your stock at your price.
- A number is bought from Any Call only when a customer buys it from you, or when your staff give it to a customer. The cost is taken from your Any Call balance at that moment.
- Calls to it are sent to your switch's public IPv4 address. If Any Call sees your switch at another address while you hold such numbers, a warning appears in **System > System Events**, because those calls may be refused.
- Numbers you already have from another provider are left alone.

More in [Numbers](numbers.md).

### eSIM

- The packages appear at your price. Packages that need a start date are left out.
- eSIM is switched on for customers the first time the packages load.

More in [eSIM](esim.md).

### AI calling

Choose **Any Call** as the AI provider in **AI > AI Setup**. Your agents are then kept in your Any Call account, and Any Call charges that account under its AI plan. The account needs an active AI plan.

Campaign calls reach these agents over a trunk of your own to Any Call, with the host `sip.anycallagency.org`. Use a line of the same Any Call account for it. Without that trunk, or when it is off, the campaign is paused and shows the reason. More in [AI calling](ai-calling.md).

## Switch a part off

Each of **SMS**, **Numbers** and **eSIM** has its own switch. When you switch a part off:

- its prices, packages or unsold numbers are taken off sale at once;
- history stays;
- numbers that customers already have keep working.

Switch it on again to load it again.

## Licence check

Every 5 minutes, and right after you change the key, the switch reports to Any Call and asks if it may carry calls.

| Answer | Result |
|---|---|
| The key is accepted | Calls are allowed |
| The key is wrong or was revoked | Calls stop at once |
| This switch was blocked by Any Call | Calls stop at once |
| No answer, for example an internet problem | Calls go on for up to 6 hours after the last good answer, then stop |

After a refusal, calls stay stopped until Any Call accepts the key again. A restart does not change this, and neither does a lost connection. The 6 hours apply only when there is no answer.

### What stops and what keeps working

When calls are stopped:

- New calls in both directions are refused. They do not appear in the call records.
- Campaigns stop dialling.
- The panel and the customer portal still open.
- A red bar, **Calls are stopped**, is shown on every page with the reason.

### What is sent to Any Call

- your API key;
- the install number of this switch, its version and the server's name;
- short events, such as a start, or calls being stopped;
- which Any Call news you have read;
- counts: calls in progress, the most calls at once today, calls, answered calls and minutes today, and the number of customers, SIP accounts and trunks;
- processor load, memory, disk use and running time of the server.

Call records, phone numbers, and the names of your customers are not part of this check.

The switch needs an open connection to anycallagency.org over HTTPS (port 443). The [firewall](firewall.md) that the installer sets up allows this.

## Calls are stopped: what to do

Read the reason in the red bar or in the row **Calls on this switch**.

| Reason | What to do |
|---|---|
| **No Any Call API key is connected** | Connect a key |
| **Any Call refused the API key** | The key is wrong or was revoked. Make a new key and save it with **Change** |
| **Could not reach Any Call to check the API key for 6 hours** | Check the server's internet connection, its DNS and any firewall of your hosting provider. Calls start again after the next good answer |
| **Checking the Any Call API key…** | Normal right after a start. Wait a minute |
| The switch was blocked | Contact Any Call. A new key may not help |

After you save a good key, the answer normally comes within seconds. The red bar can take up to a minute to go away.

## Disconnect

**Disconnect** removes the key from this switch. It is refused while a sync is running.

**All calls stop**, because the switch may not carry calls without a key. The confirmation window speaks only about SMS and eSIM, so keep this in mind.

SMS prices from Any Call are deleted, its eSIM packages can no longer be bought, and unsold numbers are taken off sale. History stays.

To change to another account, do not disconnect first. Use **Change** and save the new key.

If a key has leaked, revoke it in your Any Call account. Removing it here is not enough.

## News

Any Call can send news to all switches, for example about updates or price changes.

- The window **Any Call news** opens by itself once when there is something new. You can move it and minimise it.
- It has two tabs, **Platform** and **Telegram**. New items arrive with the 5-minute check.
- An item has a level: Info, Update, Warning or Important.
- Items also show in a bar at the top of each page. Click the x in the bar to hide an item in your browser.
- **Mark all read** clears the count.

Only your staff see this news. To tell something to your own customers, use [Announcements](branding-and-mail.md#announcements).

## Next

- [SMS](sms.md)
- [Numbers](numbers.md)
- [eSIM](esim.md)
- [Settings](settings.md)
