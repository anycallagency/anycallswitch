# Routing

This page explains how a call leaves your switch: the carriers you send calls to, how the switch chooses one, and what it does when a carrier fails.

## The parts

| Screen | What it holds |
|---|---|
| **Routes > Trunks** | One connection to a carrier: address, sign-in, limits and buy prices |
| **Routes > Trunk Groups** | An ordered list of trunks. Plans and prices point to a group, not to a trunk |
| **Routes > Providers** | The companies you buy minutes from. One provider can own several trunks |
| **Routes > Provider Rates** | What you pay per minute on each trunk |
| **Routes > Provider Refill** | What you paid each provider and what you used |
| **Reports > Carrier Health** | How well each trunk completes calls |

Some screens say "carrier" where the menu says "trunk", and "route group" where the menu says "trunk group". They are the same thing.

The smallest working setup is one trunk, one trunk group with that trunk in it, and a plan that uses the group.

## Add a trunk

1. Open **Routes > Trunks** and click **Add trunk**.
2. Enter a **Trunk name** and the **Host** your carrier gave you.
3. Choose the **Authentication**:
   - **IP: the carrier knows us by our address.** Give the carrier your server's public IP address. You need no username.
   - **AUTH: we sign in with a username and password.** Fill in the **Username** and **Password** from the carrier. Turn on **Register with the carrier** if they ask you to register.
4. If your carrier sends you incoming calls from other addresses than the host, list them in **Inbound IPs**.
5. Save. Then add the trunk to a group on **Routes > Trunk Groups**.

### Trunk fields

| Field | Meaning | Default |
|---|---|---|
| **Carrier provider** | The company that owns this trunk. Shown once you have added a provider | No provider |
| **Trunk name** | Your own name for it. Up to 80 characters | Required |
| **Company** | The carrier's company name, for your own use | Empty |
| **Authentication** | IP or AUTH, see above | IP |
| **Host** | The carrier's host name or IP address only, without a port | Required |
| **Port** | The carrier's SIP port | 5060 |
| **Transport** | UDP or TCP | UDP |
| **Inbound IPs** | Extra addresses or ranges the carrier calls you from, with commas between. At most 20. The host is always trusted | Empty |
| **Username**, **Password** | AUTH only | |
| **Register with the carrier** | AUTH only. The switch signs in and stays signed in | |
| **From user**, **From domain** | Set these only when the carrier asks for them. With AUTH, an empty **From user** means the username | Empty |
| **Codecs** | The audio formats offered, in the order listed | ulaw, alaw |
| **Keypad tones (DTMF)** | RFC 4733, In audio, SIP INFO or Auto | RFC 4733 |
| **Remove prefix (digits)** | How many digits to cut from the front of the called number | 0 |
| **Add prefix** | Digits to put in front of the called number. Digits only | Empty |
| **Caller ID: remove first digits** | How many digits to cut from the front of the caller ID | 0 |
| **Caller ID: add in front** | Text to put in front of the caller ID, for example a country code. Up to 20 characters | Empty |
| **Max concurrent calls** | When the trunk carries this many calls, it is skipped. Incoming calls over the trunk count too. 0 means no limit | 0 |
| **Check carrier every (seconds)** | How often the switch asks the carrier "are you there?". 0 turns it off | 60 |
| **When our prepaid balance with them runs out** | **Stop sending calls** or **Keep sending calls** | Keep sending calls |
| **Trunk active** | Active or Disabled | Active |

The **Add prefix** box shows an example with a # sign. The switch accepts digits only there.

### Common number changes

| The carrier wants | You store numbers as | Set |
|---|---|---|
| 12125550123 | 12125550123 | Nothing |
| 2125550123 | 12125550123 | **Remove prefix (digits)** 1 |
| 445512125550123 | 12125550123 | **Add prefix** 4455 |

### The tabs in Edit trunk

- **Details:** the fields above.
- **Buy prices:** what this carrier charges you, by prefix. You can add prices one by one or import a CSV file with the columns `prefix`, `description`, `rate`, `increment` and `min_seconds`.
- **Balance:** your prepaid money with this carrier. Click **Add payment** when you pay them. The cost of each call is taken off.

The balance on this tab is the one that can stop traffic. If you choose **Stop sending calls**, enter your payments, or the trunk is skipped as soon as the balance is used up.

### What the trunk list tells you

| Column | Values |
|---|---|
| **Registration** | **Registered**, **Rejected** (wrong username or password, or the carrier refused), **IP auth** (no registration needed), **Does not register**, **Unknown** |
| **Far end** | **Avail** with the reply time, **Unreachable** (no answer to the check), **Not checked** (the check is off) |
| **Concurrent** | The limit from **Max concurrent calls**, or **Unlimited**. It does not show how many calls are on the trunk now |
| **Status** | Active or Disabled |

**Registration** and **Far end** come live from the phone system.

- **Unreachable** does not take the trunk out of use. The switch still tries it, and the call goes to the next trunk if this one fails.
- Some carriers do not answer the check although calls work. Then set **Check carrier every (seconds)** to 0.
- A registration that fails is tried again after 60 seconds. When the carrier says "forbidden", the switch waits 10 minutes.

Deleting a trunk takes it out of its groups at once. To take it out of use for a while, choose **Disable** in the row menu.

### Messages when you save a trunk

| Message | What to do |
|---|---|
| An AUTH trunk needs the username the carrier gave you. | Fill in the username, or choose IP |
| Host must be a hostname or IP address only. | Remove spaces, @, commas and other signs |
| Tech prefix must be digits only. | Remove signs such as # from **Add prefix** |
| ... is not an IP address or network. | Correct that entry in **Inbound IPs** |
| ... would trust the whole internet. | Enter the carrier's own addresses, not a range for everybody |
| ... is this server's own address, not a caller's. | Remove your own address from the list |

Also leave `sip:`, the port and slashes out of **Host**. The switch saves them without a warning, but calls to the carrier then fail.

## Trunk groups

1. Open **Routes > Trunk Groups** and click **New route group**.
2. Enter a **Name** and choose the **Order**.
3. Click **Create**, then add your trunks with **Add a carrier…**. Use **Up** and **Down** to sort them.

| Order | How the switch picks |
|---|---|
| **Fixed order (the list below)** | The first trunk in the list first, then the second, and so on |
| **Cheapest first (uses buy prices)** | The trunk with the lowest buy price for this number first. A trunk without a buy price for the number is skipped |
| **Share calls by weight** | A random order, in proportion to each trunk's **Weight** (1 to 1000). A trunk with weight 30 comes first three times as often as one with weight 10. The others are tried if it fails |

One trunk can be in several groups.

## How the switch chooses the route

The switch checks many things before it looks for a carrier: the account, the security lists, the price, the limits and the money. Those checks are in [Problems with calls](troubleshooting-calls.md). When the call may go out, the switch looks for a trunk group in this order and takes the first one it finds:

1. **Caller ID routing** on the customer's plan. The rule with the longest matching start of the caller ID wins.
2. **Prefix routing** on the plan. The rule with the longest matching start of the called number wins.
3. The trunk group on the **price** that matched the number.
4. The trunk group of the **plan** itself.

You set rules 1 and 2 on **Rates > Plans**: open the plan and use the tabs **Caller ID routing** and **Prefix routing**. Step 3 is a field of the price, and step 4 is on the plan. See [Plans and rates](plans-and-rates.md).

If the plan has none of these, the call ends with "The rate plan has no route group."

### Which trunks are skipped

Inside the group, a trunk is left out when:

- its prepaid balance is used up and it is set to **Stop sending calls**
- the group is **Cheapest first** and the trunk has no buy price for the number
- its buy price is above the customer's price. You can turn this off with **System > Settings > Calls & records > Skip carriers that cost more than the price**. It works only for trunks that have a buy price
- it already carries its **Max concurrent calls**

Each skipped trunk is written on the call record with the reason.

### Test a route without calling

1. Open **Rates > Plans** and open the plan.
2. On the **Overview** tab, find **Test a call**.
3. Enter a number, and a caller ID if you want, and click **Check**.

The answer is **Routes**, **Refused: jurisdiction**, **Refused: no price** or **Cannot route**. Nothing is dialled.

This test looks only at the jurisdiction, the price, the route and the trunks. It does not check the security lists, the customer's limits or the customer's money.

## When a carrier fails

The switch lets a trunk ring for up to 60 seconds. Then it depends on the answer:

| What happened | What the switch does |
|---|---|
| The call was answered | It stays on this trunk |
| The caller hung up | It stops |
| Busy, or nobody answered | It stops, unless the SIP code is on the list |
| Another SIP code that is on the list | It tries the next trunk |
| Another SIP code that is not on the list | It stops |
| The carrier gave no code at all | It tries the next trunk |

The list is in **System > Settings > Calls & records > Try the next carrier on these SIP codes**. The default is `403,404,408,480,500,502,503`. You can enter codes from 300 to 699.

Common codes:

| Code | Usual meaning |
|---|---|
| 403 | The carrier refuses the call: wrong address, no money, or destination not allowed |
| 404 | The carrier does not know the number or has no route to it |
| 408 | No answer from the carrier in time |
| 480 | The called side is not available |
| 486 | The called number is busy |
| 500, 502, 503 | A fault or too much traffic on the carrier's side |
| 603 | The call was declined |

Busy (486) is not on the list, because a second carrier would find the same busy line.

## Limits

| Limit | Where | What happens |
|---|---|---|
| Calls at once on a trunk | **Max concurrent calls** on the trunk | The trunk is skipped and the next one is tried |
| Calls at once for a customer | **Calls at once** on the customer | The call is refused |
| New calls per second for a customer | **New calls per second** on the customer | The call is refused |
| Calls at once on a SIP account | **Calls at once** on the SIP account | The call is refused |
| Length of a call | **System > Settings > Calls & records > Longest call (seconds)**, default 7200 | The call is ended |

There is no limit for new calls per second on a trunk. If your carrier allows only a few new calls per second, limit your customers.

## Providers

A provider is the company you buy from. Providers are optional. They help you keep the books when a company gives you several trunks.

1. Open **Routes > Providers** and add a provider: **Provider name**, **Prepaid balance** (your opening balance), **Currency**, **Account reference**, **NOC email**, **NOC phone** and **Notes**.
2. On the tab **Trunks**, choose the trunks this provider owns and click **Save trunks**.
3. When you pay, use **Balance** in the row and record a **Credit**. For a correction, use **Adjust** and give a reason.

Every entry needs a reference, for example the wire or invoice number. The tab **Statement** shows all entries.

The provider's balance is bookkeeping only. It never stops calls. Only the balance on a trunk, together with **Stop sending calls**, does that. Disabling a provider does not stop its trunks either: disable the trunks. If you delete a provider, its trunks stay and have no provider.

### Provider Rates

**Routes > Provider Rates** shows the buy prices of all trunks in one list. Filter by provider or trunk. Use **Add price** for one price and **Import provider rates** for a file.

| Field | Meaning |
|---|---|
| **Trunk** | The trunk the price is for |
| **Prefix** | The start of the number. The longest matching prefix is used |
| **Destination** | A name, for example "United States" |
| **Buy rate per minute** | What you pay |
| **Initial block (seconds)** | The shortest time the carrier bills |
| **Billing increment (seconds)** | The step after that |

Buy prices are worth the work. Without them the switch cannot show your cost and profit, cannot sort by cheapest, and cannot protect you from selling below cost.

### Provider Refill

**Routes > Provider Refill** shows per provider the **Balance**, the **Current usage** (the cost of this month's calls), the number of **Calls** and what is **Remaining** (balance minus this month's usage). **Record** adds a payment, and **Statement** opens the list.

Staff whose role hides prices do not see **Providers**, **Provider Rates** and **Provider Refill** in the menu.

## Carrier Health

**Reports > Carrier Health** shows how each trunk did in the **Last hour**, **Last 6 hours**, **Last 24 hours** or **Last 7 days**. It opens with the last 24 hours. It counts tries, not calls: one call that needed three trunks counts once on each of them.

| Column | Meaning |
|---|---|
| **ASR** | Answered tries divided by all tries. Skipped tries do not count |
| **Failed** | Share of tries that ended with a fault |
| **Busy** | Busy, not answered, and cancelled by the caller together |
| **SIP answers** | The codes the carrier sent most |

| Health | Rule |
|---|---|
| **Bad** | At least 10 tries and more than 50% failed |
| **Watch** | At least 10 tries and more than 20% failed |
| **Good** | Everything else. With fewer than 10 tries it is always Good |

A trunk without tries in the period is not in the list.

To get a message when a carrier goes bad, make an alarm in **System > Settings > Alarms** with **Carrier failures above** or **Carrier balance below**. See [Settings](settings.md).

## What often goes wrong

| Problem | Cause |
|---|---|
| Registration is **Rejected** | Wrong username or password, or the carrier does not accept your address |
| Every call gets 403 from an IP carrier | The carrier does not know your server's public address yet |
| Every call gets 404 | The carrier wants another number format. Check **Remove prefix** and **Add prefix** |
| A trunk is never used | It is not in the group, is disabled, has no buy price in a cheapest-first group, or costs more than you sell for. Open a call record to see the reason |
| Incoming calls from the carrier are refused | The carrier calls from an address that is not in **Inbound IPs** |

You must follow the calling rules of your country and of the countries you call. Ask your carriers what they allow.

## Next

- [Plans and rates](plans-and-rates.md)
- [Call records](call-records.md)
- [Problems with calls](troubleshooting-calls.md)
- [Numbers](numbers.md)
