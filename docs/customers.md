# Customers

A customer is a person or company that pays you for calls. This page covers **Clients > Customers**: creating a customer, every field, prepaid and postpaid, limits, portal access and suspending.

## What a customer owns

| Item | Notes |
|---|---|
| One balance | All SIP accounts, numbers, SMS, eSIM and AI calls of the customer use the same balance |
| One rate plan | It decides prices and routing. Every SIP account of the customer uses it |
| SIP accounts | The lines that make and receive calls. See [SIP users](sip-users.md) |
| Own prices | Optional. They win over the plan for this customer only |
| Portal login | Optional. See [Customer portal](customer-portal.md) |

## Create a customer

1. Open **Clients > Customers** and click **New customer**.
2. Enter a **Name**. Add an **Email** if the customer will use the portal or must get receipts.
3. Choose the **Account type**: prepaid or postpaid.
4. Choose a **Rate plan**. Without one, calls to outside numbers are refused, even if you add prices for this customer yourself.
5. Set limits if you need them.
6. Click **Create customer**. The customer's page opens.
7. Add money on the tab **Billing** and a line on the tab **SIP Users**.

The portal is off for a new customer, also when an email is set. Turn it on as described under [Portal access](#portal-access).

## All fields

### General

| Field | Meaning |
|---|---|
| **Name** | Required, up to 120 characters |
| **Portal username** | Read only, and shown only when you edit a customer. Set only when the customer made the account on the sign-up page |
| **Company** | Shown on invoices and lists |
| **Email** | Portal sign-in name. Receipts and low-balance alerts go here. Two customers cannot share an email |
| **Phone**, **Address**, **City**, **Country**, **VAT or tax number** | Contact details |
| **Telegram chat ID** | A numeric chat ID. Low-balance alerts also go here when your Telegram bot is set up |
| **Telegram**, **WhatsApp** | How to reach the customer. For your information only |

### Billing

| Field | Default | Meaning |
|---|---|---|
| **Account type** | Prepaid | **Prepaid (pays first)** or **Postpaid (credit limit)** |
| **Rate plan** | No plan (cannot call) | If the plan has a starting credit, it is added once when you create the customer |
| **Credit limit** | 0 | Postpaid only. How far below zero the balance may go |
| **Low-balance alert at** | From Settings | An alert is sent when the balance falls below this amount. See [Billing](billing.md#low-balance-alerts) |
| **Currency** | The [switch's currency](settings.md#currency) | A three-letter code. Amounts are not converted, so keep your prices and your customers in one currency |

### Limits

| Field | Default | Meaning |
|---|---|---|
| **Calls at once** | 0, no limit | Outgoing and incoming calls of all lines together. Calls between the customer's own lines do not count |
| **New calls per second** | 0, no limit | How many outgoing calls may start within one second |
| **Most SIP accounts** | 0, no limit | How many lines the customer may have |
| **Account ends on** | Empty, never | The customer can still call on this day, in the switch's [time zone](settings.md#time-zone). After it, calls the customer makes are refused with "Account expired on" and the date. Incoming calls to their numbers go on. To stop both, suspend the customer |
| **Number rules** | Off | **Block numbers on the list** or **Allow only numbers on the list**. The list is on the customer's **Security** tab |
| **Account manager** | None | The staff member who looks after this customer |
| **Status** | Active | **Active** or **Suspended (all lines stop)** |

When you edit a customer there is one more field, **Portal password**. Type at least 10 characters or generate one. The old password cannot be shown. A new password signs the customer out of the portal and the apps.

Changes work at once for new calls.

## Prepaid and postpaid

| | Prepaid | Postpaid |
|---|---|---|
| Can spend | The balance | The balance plus the credit limit |
| Example | Balance 10.00: can spend 10.00 | Balance 10.00, credit limit 50.00: can spend 60.00 |
| Balance below zero | Calls refused | Allowed down to minus the credit limit |

A credit limit on a prepaid customer has no effect.

Money is held while a call is running, so several calls at once cannot spend the same money twice. This also means a customer with a small balance may be refused a second call while the first is running. [Price calculation](price-calculation.md#money-held-for-live-calls) explains this with numbers.

## The list

The tiles show **Active accounts**, **Prepaid balance**, **Postpaid accounts**, **Low balance** and **Suspended**. You can search by name, email, company or phone, and filter by status, account type, plan and account manager.

Each row has **Edit**, **Balance**, **Security**, **Delete** and **Manage**. The row menu adds **SIP accounts**, **Call records** and **Suspend** or **Enable**.

Tick several rows to change them together: status, rate plan, billing, calls at once, new calls per second, low-balance alert, credit limit, end date or account manager. You can also delete them together.

### Create many

**Create many** makes up to 500 customers in one go.

| Field | Meaning |
|---|---|
| **How many** | 1 to 500 |
| **Name starts with** | "Shop" gives Shop-0001, Shop-0002 and so on. A name in use is skipped |
| **Rate plan**, **Billing** | The same for all of them |
| **Credit each** | A starting balance for every customer |
| **Give each a SIP account** | Makes one line each with a random username and password |

A CSV file with the logins downloads at the end. It is offered only once, so store it safely.

To load your own list from a file, see [Imports](imports.md#customers-and-sip-accounts).

## The customer page

Click a customer to open it. The tabs you see depend on your staff rights.

| Tab | What it is for |
|---|---|
| **Overview** | Balance, limits, contact details, live calls and lines |
| **SIP Users** | The customer's lines. **Add SIP account** and **Create many** |
| **Live Calls** | Calls in progress |
| **Billing** | Add money, use a voucher, see all money movements |
| **Rates** | Prices for this customer only |
| **Agent** | Choose the account manager |
| **CDR** | Calls of the last 30 days |
| **Security** | Caller IDs and number rules |
| **Account security** | Sign-ins and devices, with **Log out all devices** |
| **Capacity** | Limits and how much of them is in use now |
| **Notes** | Notes for your staff |
| **Audit** | Who changed what |
| **Portal access** | Turn the portal on or off, make a password |
| **Delete** | Delete the customer |

### Prices for one customer

1. Open the tab **Rates** and click **Add price**.
2. Enter the prefix, the rate per minute and the billing steps.
3. Save.

These prices win over the plan. If the customer has a price for `1` and the plan has one for `1212`, the customer's price for `1` is used, although the plan's prefix is longer. **Import CSV** loads many prices at once.

A customer still needs a plan with a route group, or a carrier for the call cannot be found.

### Caller IDs

The list on the tab **Security** decides which numbers the customer may show.

- **Empty list**: no check.
- **List with active numbers**: only these numbers may be shown. If a call uses another number, the first active number on the list is shown instead. The call is not refused.

Enter numbers with digits only, for example 12125550123. Only let customers show numbers they have the right to use. You must follow the caller ID rules of the countries you call from and to.

### Number rules

1. On the tab **Security**, under **Number rules**, add the first digits of the numbers, for example `1900`.
2. Click **Edit** and set **Number rules** to **Block numbers on the list** or **Allow only numbers on the list**.

The list does nothing while **Number rules** is **Off**. With **Allow only numbers on the list** and an empty list, no outside number can be called.

## Portal access

1. Make sure the customer has an email. It is the sign-in name.
2. Open the tab **Portal access**.
3. Click **Turn on and make a password**.
4. Copy the password. It is shown only once. Give it to the customer together with the address on the screen, which ends in `/portal`.

| Button | What it does |
|---|---|
| **Turn on and make a password** | Turns the portal on and shows a new password once |
| **Turn on and email the password** | The same, and also sends the **Portal welcome** email |
| **Make a new password** | Replaces the password and signs the customer out |
| **Email a new password** | The same, and also sends the **Portal welcome** email |
| **Turn off** | Closes the portal for this customer |

**The welcome email does not contain the password.** It says that the account is ready and gives the portal address. Always copy the password from the screen and send it yourself. Email must be set up first, see [Mail](branding-and-mail.md#mail).

### Open the portal as the customer

Click **Log in as customer** at the top of the customer page. The portal opens in a new tab, signed in as this customer, for one hour. It is also in the row menu of the customer list. It works when the customer has no portal sign-in of their own; the customer must be active. The sign-in is written to the audit log, and the customer sees it on their **Security** page with your staff username.

Staff whose role may not change **SIP Users** do not see SIP passwords in the portal they opened this way, and cannot add, change or delete SIP accounts or use the web dialer there.

## Suspend a customer

Use **Disable** on the customer page or **Suspend** in the row menu.

What happens:

- All lines stop at once. New calls in both directions are refused.
- Calls already in progress are not cut.
- The portal and the apps stop working for this customer.
- Balance, prices, lines and records stay.

Click **Enable** to undo it.

## Delete a customer

Deleting cannot be undone.

| Goes at once | Stays |
|---|---|
| SIP accounts, portal and app sign-in | Call records and recordings |
| IVRs with their recordings, and voicemail messages | |
| Contacts, notes, tickets and identity documents | Money history, payments, receipts and invoices |
| Special prices, caller IDs and number rules | Sales of numbers, eSIMs, texts and AI plans |
| The rest of the balance | Bonuses, promo codes and used vouchers |

Phone numbers the customer held go back to your stock. Running AI plans, campaigns and waiting texts stop.

What stays keeps the customer's name with the note "(deleted)", in **Payments**, **Transactions**, **Reports**, **CDR** and exports. Totals in reports do not change. Invoices can still be printed with the customer's name, address, email and VAT number. (For customers deleted before this was added, only the name and company were kept.)

The content of campaigns, AI agents, AI calls and texts stays too, until you use **Erase name**.

Things to know:

- A balance is not paid back. Look at it before you delete.
- A payment that was still waiting can only be rejected. Refills and refunds are refused, because there is no balance any more.
- AI calls that were not billed yet when you deleted the customer are not charged.
- If the customer pays by card after you deleted the account, nothing is credited. The switch writes a note on the payment and an entry in **System > System Events**. Pay the money back at the payment provider.
- A customer ID is never given to a new customer.
- Delete recordings by hand on **System > Recordings** if you must.

The button **Deleted** on the customers page lists deleted customers, with who deleted them and when. **Erase name** there replaces the name with the customer number and erases the billing details and the names, numbers and texts in campaigns, AI calls and SMS. Use it when somebody asks you to erase their data. It erases the same as an approved request: [Deletion requests](security.md#deletion-requests) has the list.

Customers that were deleted with an older version of the switch are gone together with their money history. Only a backup still holds it.

If you are not sure, suspend the customer instead.

## Staff who see only their own customers

A staff member can be limited to their own customers. They see only customers where they are the **Account manager**, and customers they create are given to them.

## Common problems

| Problem | Reason |
|---|---|
| "The customer has no rate plan" on a call | Choose a **Rate plan** |
| "No price for this number" on a call | The plan has no price whose prefix matches. See [Plans and rates](plans-and-rates.md) |
| Call result is **NO CREDIT** | The balance does not cover the first charged block, or other live calls hold the money |
| The customer cannot sign in to the portal | The portal is off, the customer is suspended, or the password is wrong |
| The wrong caller ID is shown | The number is not on the customer's **Caller IDs** list |

## Next

- [SIP users](sip-users.md)
- [Customer portal](customer-portal.md)
- [Billing](billing.md)
- [Plans and rates](plans-and-rates.md)
