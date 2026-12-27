# Numbers

This page explains phone numbers for incoming calls: how to put them in stock, sell them in the portal, decide where their calls go, and bill them every month.

## The parts

| Screen | Use it to |
|---|---|
| **Numbers > Overview** | See income, cost and problems of all numbers |
| **Numbers > Inventory** | Add numbers, give them to customers, set where calls go |
| **Numbers > Provider** | Keep the companies your numbers come from, with their addresses and prices |
| **Numbers > Custom pricing** | Give one customer other prices |
| **Numbers > IVR** | Make voice menus that answer the calls of a number. See [IVR and voicemail](ivr.md) |
| **Numbers > Voicemail** | Listen to messages that callers left in an IVR |
| **Numbers > KYC Review** | Check identity papers for numbers that need them |

Customers have the pages **Buy Number**, **My Numbers**, **IVR** and **Voicemail** in the portal, in the group **Numbers**.

There are two ways to get numbers:

- **Your own carrier.** You buy numbers from a number provider and enter them here.
- **Any Call.** The switch loads the list of numbers with your Any Call key and buys a number when a customer buys it. See [Numbers bought through Any Call](#numbers-bought-through-any-call).

## Status of a number

| Status | Meaning |
|---|---|
| **Available** | In stock. Nobody has it |
| **Reserved** | A customer has it, but it waits for the identity check (KYC) |
| **Active** | A customer uses it |
| **Suspended** | The monthly fee was not paid, or staff paused it. Calls are refused |
| **Blocked** | Staff blocked it. Calls are refused |

## Numbers from your own carrier

### 1. Add the provider

1. Open **Numbers > Provider**, click **Manage providers**, then **Add provider**.
2. Enter a **Name** and the **IPs**: the addresses from which the provider sends you calls, with commas between.
3. Set the default prices and save.

| Field | Meaning |
|---|---|
| **Name**, **Note** | For your own use |
| **IPs** | Calls from these addresses are accepted. Saved addresses work at once |
| **Status** | **Off** removes the addresses, so calls from this provider are refused |
| **SMS only** | A label for a provider you use for texts. It does not stop calls: calls from its addresses are still accepted |
| **Default sell prices** | **Sell setup**, **Sell monthly**, **Sell /min**: what your customers pay |
| **Default buy prices (our cost)** | **Buy setup**, **Buy monthly**, **Buy /min**: what you pay |

If your prices differ for local, toll-free or mobile numbers, use **Rates by type…** in the row menu. An empty field there means the default of the provider.

If the provider is also a carrier that you send calls to, and the calls come from the same addresses, the trunk may be enough: a trunk always accepts calls from its own host and its **Inbound IPs**.

"… is not an IP address. Write addresses like 203.0.113.10, separated by commas." means that one entry is wrong. Host names are not accepted here.

### 2. Tell the provider where to send calls

Give the provider your server's public IP address and port 5060. The number can arrive with or without the leading 1. The switch accepts both.

### 3. Add the numbers

There are three ways:

- **One number:** **Numbers > Inventory > Add number**.
- **Many numbers of one provider:** open the provider on **Numbers > Provider** and use **Add numbers**. Enter one number per line. Empty prices are taken from the type, then from the provider.
- **A file:** import a CSV file on the inventory page. The columns are `number`, `country`, `number_type`, `provider_id`, `setup_price`, `monthly_price`, `minute_price`, `minute_cost` and `kyc_required`.

Fields of a number:

| Field | Meaning |
|---|---|
| **Number** | 5 to 20 digits with the country code, for example 12125550123 |
| **Type** | Local / DID, Toll-Free, Mobile, National or Other |
| **Category** | **Non-KYC**, or **KYC**: staff approve each customer first |
| **Country**, **Area code** | Help customers to search |
| **Provider** | Where the number comes from |
| **Arrives from carrier** | A note for yourself. The switch saves it, but does not check it: calls from any known carrier or provider reach the number |
| **For sale in the portal** | **Listed**: customers can buy it. **Unlisted**: only staff can give it out |
| **Monthly starts / next bill** | The next billing day. Shown only when a customer has the number |
| **Buy price per min**, **Sell price per min** | For incoming calls. A sell price of 0 is free for the customer |
| **Connection fee** | Charged once per answered incoming call |
| **Setup price**, **Monthly price** | What the customer pays |
| **Buy setup (our cost)**, **Buy monthly (our cost)** | What you pay |

Incoming minutes are billed per second.

To change many numbers together, use **Bulk update…**. Paste a list, or a range such as 12125550100-12125550199, up to 1,000 numbers. More than that are left out without a message, so work in parts. Both ends of a range need the same number of digits. Empty fields stay as they are.

## Give a number to a customer

Staff can do it, or the customer buys it in the portal.

**By staff:**

1. On **Numbers > Inventory**, open the row menu of an available number and choose **Assign to customer…**.
2. Choose the customer. The monthly fee is taken from their balance from today. No setup price is charged.
3. Choose **Forwarding…** in the row menu and set where calls go.

"Only a number in stock can be given to a customer. Release it first." means that somebody already has the number.

**By the customer in the portal:**

1. The customer opens **Buy Number**, searches, and clicks the number. Only listed numbers in stock are shown.
2. The button shows the price: setup plus the first month. The money is taken at once. The portal does not show the connection fee here, so tell your customers if you charge one.
3. A number without KYC works right away. A KYC number is reserved until you approve the papers.
4. The customer opens **My Numbers** and sets where calls go. **Until this is done, calls to the number are refused.**

| Portal message | Meaning |
|---|---|
| Not enough money. … Top up first. | The balance is below the setup price plus the first month |
| Someone else just took this number. Choose another one. | Two customers wanted it at the same moment |
| This number is not for sale. | It was unlisted in the meantime |
| This number cannot be bought right now. Choose another one, or try again later. | Any Call did not sell the number. Staff see the reason on **System > System Events** |

To hide the pages from customers, switch them off in **System > Settings > Customer portal**.

## Where calls go

Set it with **Forwarding…** in the inventory, or let the customer do it in **My Numbers**.

| **Calls go to** | What happens |
|---|---|
| **Not set yet** | Calls are refused |
| **SIP user** | One of the customer's SIP accounts rings for 30 seconds |
| **IVR** | A voice menu answers: keys, office hours, queues, voicemail and more. See [IVR and voicemail](ivr.md) |
| **IP address** | The call is sent to the customer's own phone system, for example 203.0.113.10:5060. It rings for 30 seconds |
| **Phone number** | The call goes out again to a normal phone number and rings for 60 seconds |

**Failover number:** for a SIP user or an IP address you can add a phone number that rings when the first destination is busy, offline or does not answer. It is not used when the caller hangs up first. For an IVR you can add one too, but it rings only when the IVR is switched off or missing, not when nobody answers inside the IVR.

Things to know:

- The SIP account or IVR must belong to the same customer.
- An IVR can be chosen when it is switched on and has no problems.
- With an IVR, the customer pays the incoming price from the moment the IVR answers, also while the caller waits. See [What a call costs](ivr.md#what-a-call-costs).
- A phone number needs the country code: "Forward to must be a full phone number with country code, like 14155550100."
- A customer can enter only public IP addresses in the portal.
- A call to **Phone number**, or to the failover number, is a second call. The customer pays the incoming price of the number and also the normal price of the outgoing call. You see two call records.
- The called person sees the original caller's number. Some carriers refuse a caller ID that is not yours. Ask your carrier.
- Forwarded calls use the route group of the price, or of the plan. The plan's prefix and caller ID routing rules do not apply to them.
- The customer's [number rules](customers.md#number-rules) and the areas their plan allows apply to the phone number and to the failover number too. A number they refuse is not called, and the call record says why.
- For the customers of a reseller, the outgoing call is also taken from the reseller's wallet, at the reseller's price.

### SIP delivery

**Security / caller-ID…** in the row menu has the switch for SIP delivery. When it is off, calls are not sent to a SIP account or an IP address. Only a phone number or a failover number rings. An IVR still answers, but its steps for SIP accounts, ring groups and queues are passed over as if nobody answered. The drawer holds more switches about using the number as a caller ID for outgoing calls. In this version the switch saves them, but they do not block or allow any call. Use the lists on the [Security](security.md) page for that.

## Monthly billing

- The monthly fee is taken on the number's own billing day, the day it was bought or given out. For a KYC number it is the day it was activated. In a short month, the last day is used.
- A prepaid customer needs the money on the balance. For a postpaid customer the credit limit counts too.
- Not enough money: the number becomes **Suspended**, calls are refused, and the customer gets an email.
- When the balance covers the fee again, the number comes back by itself within a minute.
- A number that staff suspended does not come back by itself. Choose **Reactivate**.
- Each month is charged once. The customer sees the fee in the list of transactions.

## Give back, suspend and delete

| Row menu | What it does |
|---|---|
| **Suspend**, **Reactivate** | Pause an active number and start it again |
| **Block**, **Unblock** | Stop a number completely. After **Unblock**, a number that a customer has is active again, and any other number is back in stock |
| **Unlist (hide from buy)**, **List for sale** | Hide it in the portal, or show it. An unsold Any Call number is listed again at the next daily refresh |
| **Release to inventory** | Takes the number from the customer. Its destination is cleared. A reserved number that was paid but never activated is refunded. In all other cases no money is returned |
| **Delete number** | Removes it from the switch. Type the number to confirm. Past charges and call records stay |

A customer can give a number back in the portal. For an active number, the money is not returned. For a reserved one, it is.

Deleting or releasing a number here does not cancel it at your number provider. Cancel it there, or you keep paying.

## Prices for one customer

**Numbers > Custom pricing** changes number prices for one customer.

1. Choose the customer and add an override.
2. Choose what it covers: all their numbers, all numbers from one provider, one number type (from all providers or from one), or one number.
3. Fill in **Setup**, **Monthly**, **Sell per minute** or **Connection fee**. An empty field keeps the list price.

The narrowest rule wins: one number, then a type, then a provider, then all numbers. Each price is looked up on its own, so one rule can set the monthly price and another the price per minute.

## KYC: identity checks

KYC means "know your customer". Some countries and carriers require papers before a number may be used. You must know the rules that apply to your numbers.

1. A customer buys a number of the category KYC. The number is **Reserved** and does not work yet.
2. In the portal, the customer first adds documents. PDF, JPG, PNG, GIF, WEBP, DOC and DOCX are accepted, up to 10 files of 10 MB each. At least one document is needed. Then the customer clicks **Submit KYC** and fills in the form. The use of the number and the business details are required. The business name and the contact are optional.
3. You open **Numbers > KYC Review**, read the submission and look at the documents.
4. Choose **Approve**, or **Reject** with a reason. The customer sees the reason and can send the form again. An email goes out in both cases.

Approval activates the numbers that are reserved at that moment. A KYC number bought later waits for you again.

The table **Reserved — awaiting KYC** lists the waiting numbers. **Nudge** sends a reminder by email. The customer needs an email address, and your [mail server](branding-and-mail.md#mail) must work. **Activate** starts one number. If the papers are not approved, the button in the window is **Waive & activate**: it starts the number without papers. Use it only when you have checked the customer another way.

Identity papers are sensitive. Give access to this screen only to staff who need it.

## Money and usage

**Numbers > Overview** shows income and cost for today, 7 days or a month. **Revenue** is usage plus monthly fees. The carrier cost is an estimate from today's buy price of each number.

Two flags in the list of numbers point to problems:

| Flag | Meaning | What to do |
|---|---|---|
| **NO FORWARD** | Active, but no destination is set | Set a destination, or ask the customer to do it |
| **ALL MISSED** | Calls came in and none was answered. A number with an IVR does not get this flag, because the IVR answers | Check the phone or the address behind the number |

On **Numbers > Provider**, below the list, you find **Provider usage** (calls, minutes, buy, sell and margin) and **Provider payments** (owed, paid and balance). Staff whose role hides prices do not see the payments. **Record payment** adds what you paid. This is bookkeeping only and never blocks a call.

## Numbers bought through Any Call

With an accepted Any Call key, you can sell numbers without having a number provider of your own.

### Switch it on

1. Open **System > Settings > Default provider**.
2. Turn on the part for numbers.
3. Set **Numbers markup**: how many percent you add to Any Call's price. The default is 30.
4. Click **Save and reprice**. The numbers appear in the inventory under the provider "Any Call". **Sync now** loads the list again.

The list is refreshed once a day. Setup and monthly prices are rounded up to the next cent. Any Call's price is your cost. A price you change by hand on an unsold number is replaced at the next refresh. Numbers that a customer holds are never changed.

### What happens at a sale

1. The customer clicks **Buy**, or you assign the number.
2. The switch buys the number at Any Call and pays from **your Any Call balance**. Keep money there.
3. Any Call is told to send the calls of this number to your switch.
4. The customer sets a destination, as for any other number.

If Any Call refuses, the customer pays nothing. After a purchase in the portal, the reason is on **System > System Events**. When you assign the number yourself, you see it on the screen: "Any Call did not sell this number: …". Any Call decides which numbers need an identity check.

### If calls to such a number do not arrive

Look at **System > System Events**. The events say what to do:

| Event starts with | Meaning |
|---|---|
| Number … : Any Call could not be told to send its calls to this switch | Set the forwarding by hand in your Any Call portal. The event shows the address to enter |
| Number … was bought, but its calls will be refused | The calls are sent to another address than the one at which Any Call sees your switch. Both must be the same IPv4 address. The event names both addresses and the setting to correct |
| Calls to numbers bought from Any Call may be refused | Any Call sees your switch at another address than the one it uses for calls. Both must be the same IPv4 address |

When a customer gives back such a number, it stays in your stock and you still own it at Any Call. You can sell it again.

More about the key and the other parts is in [Any Call link](any-call-link.md).

## When an incoming call is refused

Open **Reports > CDR**, choose **Inbound**, and click the call. The reason is written there. All reasons are explained in [Problems with calls](troubleshooting-calls.md).

## Next

- [IVR and voicemail](ivr.md)
- [Customer portal](customer-portal.md)
- [Any Call link](any-call-link.md)
- [SMS](sms.md)
- [Problems with calls](troubleshooting-calls.md)
