# SMS

This page covers the **SMS** menu: connecting an SMS provider, prices, routing, sender names, bulk sends, opt-outs and the webhooks that bring in replies and delivery reports. It ends with what customers see in the portal.

You must follow the law and the carrier rules of each country you send to. That includes consent, content rules, sender registration and opt-outs.

## How a text is handled

A customer sends a text in the portal. The switch then checks, in this order:

1. The number has 6 to 16 digits in international form, for example 12125550123.
2. The text is not empty and is not longer than the allowed number of parts.
3. The customer has not reached the daily limit.
4. The number is not on the opt-out list.
5. The sender is allowed for this customer and this country.
6. There is a sell price for the number.
7. The customer has enough balance.

If a check fails, nothing is sent and nothing is charged. If all pass, the price is taken from the balance and the text is queued for the provider that matches the number.

SMS is **off** for customers until you turn it on in **SMS > Settings**. The [Any Call link](any-call-link.md) also turns it on, the first time it loads its prices and again after a refresh that had failed. If you want SMS off for good while the link is in use, switch SMS off in **System > Settings > Default provider** too.

## Set up SMS

There are two ways.

### With Any Call

1. Connect your Any Call API key in **System > Settings > Default provider** and leave SMS switched on there. See [Any Call link](any-call-link.md).
2. The switch adds the provider, its prices with your markup, and a route for every number if you have no such route yet. If you already have one, change its provider in **SMS > Routing**.
3. Open **SMS > Messages**, click **Send test SMS** and text your own phone.

### With your own provider

1. Open **SMS > SMS Providers** and click **Add provider**. Fill in the fields from your provider's API guide.
2. Set its status to **Active**.
3. Open **SMS > Routing**, click **Add route**, leave the prefix empty and pick the provider. Every number now goes there.
4. Open **SMS > Sell prices** and add a price for each country you sell.
5. Open **SMS > Messages** and click **Send test SMS**.
6. Copy the two webhook addresses of the provider into your provider's website. See [Webhooks](#webhooks).
7. Open **SMS > Settings** and turn on **SMS for customers**.

**SMS > Overview** has a **Finish setting up** list that shows what is still missing: a provider, a provider that is on, a route, prices, and SMS turned on for customers.

## Overview

The tiles show texts delivered, sent, received and failed today, and the profit. Below are each provider's results of the last 30 days and the countries your texts go to.

## Messages

Every text in and out. Use the **Sent**, **Received** and **Problems** filters.

| Status | Meaning |
|---|---|
| Queued | Waiting to be sent, or waiting for the next try |
| Sent | The provider accepted it. No delivery report yet |
| Delivered | The provider reported delivery |
| Failed | It could not be sent, or the provider reported it was not delivered |
| Refunded | The money went back to the customer |
| Received | A text that came in |

**Send test SMS** sends one text without charging a customer. Leave **From** empty to use the default sender. Opt-outs and country rules still apply, and your provider still charges you.

### When money goes back

| Case | Refund |
|---|---|
| No route, refused by the provider, or 3 tries failed | Automatic |
| Accepted by the provider, later reported as failed | Not automatic. The provider has usually charged you. Use **Refund...** if you want to return the money |

A text is tried up to 3 times: at once, after 1 minute and after 4 more minutes. If the provider says the request itself is wrong, there is no second try.

To refund by hand, open the menu of the text's row in the list, choose **Refund...** and enter a **Reason**. The customer sees the reason in the wallet. Only charged texts that were not refunded before can be refunded.

## SMS Providers

Actions: **Open**, **Webhooks**, **Switch off** or **Switch on**, **Delete**. Deleting a provider also deletes its routes. A provider's own page has the tabs **Traffic**, **Texts**, **Routes** and **Setup**.

### Sending

| Field | What to enter |
|---|---|
| **Name** | Your name for it |
| **Status** | **Active** or **Off**. When it is off, its numbers go to the next matching route |
| **Method** | POST or GET |
| **Body** | JSON or Form |
| **Address** | The provider's sending address. It may contain `{to}`, `{from}`, `{text}` and `{ref}` |
| **Body template** | The body with the same placeholders. Empty sends to, from, text and a reference |
| **Key header**, **Key value** | The header the provider wants for sign-in, and your key. The key is never shown again. If you change the address, you must type the key again |
| **Other headers** | One per line, as `Name: value` |
| **Answer must contain** | A word that a good answer contains. Empty accepts any normal success answer |
| **Message id in the answer** | Where the provider's message number is, for example `data.id` |
| **Your cost per part** | Used for profit figures |
| **Messages per second** | Default 10 |

`{ref}` is the switch's own message number. The provider has 20 seconds to answer.

Example of a body template:

```
{"to": "{to}", "from": "{from}", "text": "{text}", "reference": "{ref}"}
```

### Delivery reports and received texts

These fields tell the switch what the provider calls each thing in its webhook.

| Field | Default |
|---|---|
| Delivery report: **Message id field** | `id` |
| Delivery report: **Status field** | `status` |
| Delivery report: **Delivered values** | `delivered,DELIVRD` |
| Delivery report: **Failed values** | `failed,undelivered,UNDELIV,REJECTD,EXPIRED` |
| Received text: **From field** | `from` |
| Received text: **To field** | `to` |
| Received text: **Text field** | `text` |
| Received text: **Id field** | `id` |

### Webhooks

Click **Webhooks** on the provider to see its two addresses. They look like this:

| For | Address |
|---|---|
| Received texts | `https://panel.example.com/api/sms/inbound/<token>` |
| Delivery reports | `https://panel.example.com/api/sms/dlr/<token>` |

- Enter both at your provider. GET and POST both work, with JSON or form data.
- The token is the password. Do not publish the addresses.
- They work only while the provider is **Active**.
- After 5 calls with a wrong token within 15 minutes, the calling address is blocked for a while.

The Any Call provider needs no delivery webhook: the switch collects the reports itself. To receive texts, copy the address from the row **Webhook (optional)** in **System > Settings > Default provider** into your Any Call portal.

## Sell prices

What customers pay per part. Each row has a **Prefix**, a **Country** and a **Price per part**. The longest matching prefix wins: with prices for 1 and 1212, a text to 12125550123 uses 1212.

- **Add price** adds one row.
- **Import** loads a CSV with the columns `prefix,country,price`.
- The filters show prices that **have a route**, have **no route**, or are **losing money**.

A number without a matching price cannot be texted.

**Any Call prices:** the switch works these out from Any Call's price plus your SMS markup, rounded up to 4 decimals, and refreshes them once a day. If you edit an Any Call price, the next refresh overwrites it. To keep your own price, delete the Any Call row and use **Add price** for the same prefix. A price you added yourself is never overwritten. The USA and Canada share prefix 1, so the dearer of the two costs is used.

The margin and the **Losing money** filter use the **Your cost per part** of the provider. That cost is not filled in for Any Call, so do not rely on them for Any Call prices.

### Parts

Long texts are split and each part is charged.

`charge = price per part x number of parts`

| Text | One part holds | Each part when split |
|---|---|---|
| Standard letters | 160 characters | 153 characters |
| Any other character, for example Arabic or Hindi script | 70 characters | 67 characters |

The characters `^ { } \ [ ~ ] |` and the euro sign count as two. One special character makes the whole text use the shorter limits.

Example: 200 standard letters are 2 parts. At $0.05 per part the text costs $0.10.

## Routing

A route sends a prefix to a provider. An empty prefix means every other number. The longest prefix with an active provider wins.

1. Click **Add route**.
2. Enter the **Prefix**, or leave it empty.
3. Pick the **Provider** and save.

Use **Check a number** to see which provider, price and sender rule a number gets, what it costs you, and whether it opted out.

## Sender names

Customers may ask for a name to send from, such as a shop name. The request needs a name of 2 to 11 letters or digits with at least one letter, and a reason of at least 10 characters. A customer can have 5 requests waiting.

- **Approve** lets the customer use the name. A note is optional.
- **Reject** needs a reason, which the customer sees.

Approve only names the customer has a right to use. Many countries require a name to be registered first, and some do not accept names at all.

## Sender ID by country

Rules for countries that restrict the sender.

| Field | Notes |
|---|---|
| **Country prefix**, **Country** | Where the rule applies |
| **Sender allowed** | **Any approved sender**, **Phone numbers only** or **One fixed sender** |
| **Fixed sender** | Replaces whatever the customer chose |
| **Note** | For your staff |

With **Phone numbers only**, a text with a name as sender is refused before it is charged.

## SMS numbers

A list of the phone numbers your customers hold, with texts sent and received. A text that comes in for one of these numbers goes to its holder's inbox.

**Turn texting on** and **Turn texting off** on this page only set a label. In this version it does not stop a customer from sending or receiving with the number. To stop texts from a number, use **Release to inventory** in **Numbers > Inventory**. To find out if a number can carry texts, ask the company that supplies it.

## Bulk sends

Customers start bulk sends in the portal, to 2 to 2,000 numbers at a time. Here you follow them.

| Status | Meaning |
|---|---|
| Running | Texts are going out |
| Done | All were handled |
| Cancelled | Stopped by you |

**Stop** works while a bulk send is running. The texts that have not gone out become **Failed** and their money goes back. Customers cannot stop a bulk send themselves. **Refused** counts numbers that were never queued, for example because there is no price for them or they opted out.

## Opt-outs

Numbers that must not get texts. When somebody replies and the **first word** is a stop word, the number is added by itself. An opt-out counts for all your customers.

- **Add number** adds one by hand, with a note and the reason under **Why**: **Added by staff**, **Customer asked** or **Replied STOP**.
- **Import** loads a CSV with `number,source,note`. The source is `stop`, `staff` or `customer`.
- Remove a number only if the person asked for it.

Stop words can only be seen if the received-text webhook works. Test it by replying STOP from your own phone, then remove your number again.

## Settings

| Field | What it does | Default |
|---|---|---|
| **SMS for customers** | Shows and allows SMS in the portal | Off |
| **Default sender** | Used when the customer chooses no sender. A number, or a name of up to 11 letters | Empty |
| **Texts per customer per day** | 0 means no limit. The day begins at midnight in the switch's [time zone](settings.md#time-zone) | No limit |
| **Parts per text** | Longest text allowed, 1 to 10 | 10 |
| **Stop words** | Separated by commas, up to 200 characters in all | `STOP,UNSUBSCRIBE,STOPALL,CANCEL,END,QUIT` |

## What customers see

The portal page **SMS** has these tabs:

| Tab | What it is for |
|---|---|
| **Send** | One text to up to 100 numbers, with a preview and the expected cost |
| **Inbox** | Replies to the customer's numbers |
| **Sent** | Texts and their status |
| **Bulk sends** | Larger sends |
| **Sender names** | Ask for a name and see the answer |
| **Prices** | What each country costs. Receiving is free |

A customer may send from the numbers they hold, from approved names, or from your default sender. If a text fails, the customer sees a plain message. The provider's own error text is shown only to staff, in **SMS > Messages**.

## Problems and answers

| What you see | Cause and fix |
|---|---|
| "There is no SMS price for ... yet" | Add a price for the prefix in **Sell prices** |
| Text fails at once and is refunded | No route, or the provider refused it. Open the text to read the provider's answer |
| Texts stay on **Sent** | No delivery reports. Check the webhook address and the delivered and failed values |
| "... asked not to get messages (replied STOP)." | The number is in **Opt-outs** |
| "Not enough balance. Top up and try again." | Refill the customer. See [Billing](billing.md) |
| Replies do not arrive | The webhook for received texts is not set at the provider, or the provider is off, or no customer holds the number |
| Customer has no SMS page | **SMS for customers** is off, or the page is hidden in **System > Settings > Customer portal** |
| Name refused as sender | It is not approved, or the country allows only phone numbers |

## Next

- [Any Call link](any-call-link.md)
- [Numbers](numbers.md)
- [Billing](billing.md)
- [Customer portal](customer-portal.md)
