# Billing

This page covers how customers pay you: recording money, payment methods, approving payments, vouchers, the money history and low-balance alerts.

What a call costs is on its own page: [Price calculation](price-calculation.md).

## The five billing pages

| Page | What it is for |
|---|---|
| **Billing > Payments** | Payments customers made or reported in the portal. Approve or reject the ones that wait |
| **Billing > Refill** | Record money yourself, and see recurring charges |
| **Billing > Transactions** | Every movement on every balance, except call charges |
| **Billing > Vouchers** | Prepaid codes |
| **Billing > Payment Method** | How customers can pay in the portal |

Call charges are not listed one by one in **Transactions**. They are on the call records, see [Call records](call-records.md).

## Add money yourself

Use this for cash, a bank transfer or a correction.

1. Open **Billing > Refill** and click **Record refill**.
2. Choose the **Customer**.
3. Choose the **Type**.
4. Enter the **Amount**.
5. Fill in **Received via**, **External reference** and **Note** if you want to find it later.
6. Click **Continue**. The screen shows the balance before and after.
7. Click **Apply — credit balance**.

| Type | Amount | What it does |
|---|---|---|
| **Payment (gets an invoice number)** | Must be above zero | Adds money, gives an invoice number and emails a receipt |
| **Correction (+ or −)** | Plus or minus | Adds or removes money. No invoice, no receipt |
| **Refund** | Plus or minus | Changes the balance exactly as typed. No invoice, no receipt |

**Take care with Refund.** A positive amount adds money to the balance. If you paid money back to the customer and want to take it off the balance, type a minus, for example `-20`.

**Money received?** has two choices. **Yes, it is in our account** marks the entry paid. **Not yet (credit now, collect later)** adds the money to the balance now and marks the entry **Not paid**, so you can find it later.

You can do the same on the customer's page, tab **Billing**, under **Add money**.

The tab **Recurring charges** shows number rentals, subscriptions and identity check fees of the last 90 days.

## Payment methods

Open **Billing > Payment Method** and click **New payment method**. The **Kind** cannot be changed after you save.

| Kind | How the balance is credited |
|---|---|
| **Card (Stripe)** | By itself, when Stripe confirms the payment |
| **PayPal** | By itself, when the customer comes back from PayPal |
| **Bank transfer or other** | After you approve it |
| **Crypto wallet address (you confirm each payment)** | After you approve it |

Fields for every kind:

| Field | Default | Meaning |
|---|---|---|
| **Name customers see** | Depends on the kind | Up to 80 characters |
| **Status** | Hidden | Set to **Shown to customers** when you are ready |
| **Smallest top-up** | 5 | |
| **Largest top-up** | 1000 | |
| **Fee added, percent** | 0 | Added on top. With 3 percent, a customer who adds 100.00 pays 103.00 and gets 100.00 |

Before you use card or PayPal, set **System > Settings > General > Portal address**. Customers are sent back there after paying.

You need your own account with the payment company and must follow its rules.

### Card (Stripe)

1. In Stripe, copy your secret key. It starts with `sk_live_`, or `sk_test_` for tests.
2. In the panel, add the method and paste it in **Secret key**.
3. In Stripe, add a webhook. The address is your panel address followed by `/api/pay/stripe/webhook`, for example `https://panel.example.com/api/pay/stripe/webhook`. Choose the event `checkout.session.completed`.
4. Copy the webhook's signing secret, which starts with `whsec_`, into **Webhook signing secret**.
5. Set **Status** to **Shown to customers** and save.
6. Make a small test payment.

Without a working webhook, customers pay but the balance does not go up. The payment then stays **Waiting** on **Billing > Payments**. Check in Stripe that the money arrived, then approve it by hand.

### PayPal

1. In PayPal's developer area, create an app and copy its client ID and secret.
2. Fill in **Client ID** and **Secret**.
3. Set **Mode**. The default is **Sandbox (test money)**. Choose **Live** for real payments, with the live ID and secret.
4. Set **Status** to **Shown to customers** and save.

The payment is completed when the customer returns to your portal. If they approve it in PayPal and close the browser before returning, the money is not taken and the payment stays **Waiting**. Do not approve it unless you see the money in PayPal. Ask the customer to pay again.

### Bank transfer or other

Write everything the customer needs in **What the customer must do**: bank, account number, and which reference to use. Up to 2000 characters. You can use this kind for any payment you check yourself.

### Crypto wallet address

| Field | Meaning |
|---|---|
| **Coin** | USDT, USDC, BTC, ETH, TRX, BNB, LTC or SOL |
| **Network** | TRC20 (Tron), ERC20 (Ethereum), BEP20 (BNB Smart Chain), Polygon, Solana, Arbitrum One, Bitcoin or Litecoin |
| **Your wallet address** | 20 to 160 letters and digits. Customers see it with a QR code and a copy button |
| **Note for the customer (optional)** | Extra text under the address |

Check the address twice, and check that the coin exists on the network you choose. Coins sent to a wrong address or on a wrong network are usually lost.

The switch does not watch the blockchain and does not convert coin values. The customer enters the amount and the transaction ID. You check your wallet and approve.

## Approve payments

Bank and crypto payments wait for you on **Billing > Payments**. The page opens with the waiting ones.

1. Compare **Reference** and **Amount** with your bank account or wallet.
2. If the money is there, click **Approve**. The balance goes up at once and a receipt is emailed.
3. If it never arrived, click **Reject**. Nothing is credited.

Each payment is credited once, even if you click twice. A rejected payment cannot be approved later. If the money arrives after all, record it with **Record refill**.

The list shows **Rejected** both for payments you rejected and for payments the customer cancelled.

## Vouchers

A voucher is a prepaid code. Sell it in a shop or give it away.

### Make vouchers

1. Open **Billing > Vouchers** and click **Make vouchers**.
2. Fill in the fields.
3. Click **Make vouchers**. A CSV file with the codes downloads.

| Field | Meaning |
|---|---|
| **How many** | 1 to 1000 at a time |
| **Value each** | Must be above zero |
| **Also move the customer to plan** | Optional. Whoever uses the code is moved to this plan |
| **Tag** | A name for the batch, up to 80 characters, so you can find it later |

Codes look like `ABCD-EFGH-JKLM`. They never contain 0, O, 1 or I, which are easy to mix up. Capitals, spaces and dashes do not matter when typing one.

### Use a voucher

- **The customer**: portal, **Billing > Balance**, box **Voucher or promo code**, then **Apply**.
- **You**: customer page, tab **Billing**, **Use a voucher**, then **Redeem**.

### Rules

- Each code works once, for one customer.
- Codes have no end date. To cancel unused codes, delete them from the list.
- The plan change works at once and replaces the customer's plan.
- After 5 wrong codes from one internet address, the portal asks to wait 15 minutes. Wrong codes and wrong passwords are counted together, so sign-in from this address also waits.

Promo codes are different. You make them on **System > Promotions**, and customers type them in the same box.

## Transactions

**Billing > Transactions** shows the last 30 days when you open it. Filter by date, customer, type, and paid or not paid. Search looks at customer, invoice and note. Up to 1000 rows are loaded at a time. **Export** saves these rows as CSV, so for a long period export month by month.

| Type | What it is |
|---|---|
| Payment | Money you recorded |
| Online payment | A portal payment, by itself or after you approved it |
| Voucher | A used voucher |
| Starting credit | Given by the plan when the customer was created |
| Bonus | Sign-up bonus or promotion |
| Correction, Refund | Changes made by staff |
| Number rental, SMS, eSIM, Subscription, KYC, AI calls, Campaign | Charges for services other than calls |

### Invoices

Payments, online payments and vouchers get an invoice number: your prefix and a counter, for example INV-00001. Set the prefix, the next number and your company address in **System > Settings > General**.

Click a row to open it. You can:

- **Print** it, or save it as a PDF from the print window
- **Attach a file**, for example a bank receipt (PNG, JPEG, WebP or PDF, up to 5 MB)
- **Mark paid** or **Mark not paid**. This does not change the balance

Customers see and print their own invoices in the portal under **Billing > Wallet**.

Check with your accountant whether these invoices meet the rules of your country.

## Low-balance alerts

An alert tells the customer to top up before calls stop.

It is sent when all of these are true:

- The customer is active.
- **Low-balance alert at** is above 0, and the balance is below it.
- The customer has an email address or a **Telegram chat ID**.

Set it up:

1. Set up email on **System > Mail**, see [Mail](branding-and-mail.md#mail). For Telegram messages, enter your bot on **System > Telegram**, see [Telegram](branding-and-mail.md#telegram).
2. In **System > Settings > General**, set **Low-balance alert for new customers**. The default is 1.
3. Change the amount for one customer with **Edit**, field **Low-balance alert at**.
4. Change the text on **System > Email templates**, template **Low balance**.

Good to know:

- The switch checks every minute. The customer gets one alert, and a new one only after the balance has been back at or above the amount and falls again.
- Postpaid customers get alerts too. Only the balance counts, not the credit limit.
- To turn alerts off for one customer, edit the customer and set the amount to 0. A 0 entered while creating the customer is replaced by the default.
- If the email could not be sent, it is not tried again for the same low balance. Look at **System > Settings > Sent messages** to see if messages go out.

## Common problems

| Problem | Reason |
|---|---|
| Customers see no way to pay | The method is still **Hidden** |
| Card payment made, balance unchanged | The Stripe webhook is missing or its signing secret is wrong |
| The customer returns to a wrong address after paying | Set **Portal address** in **System > Settings > General** |
| The amount is refused | It is below **Smallest top-up** or above **Largest top-up** |
| "That voucher was already used." | Each code works once. **Used by** in the list shows who used it |
| No receipt arrives | Set up [email](branding-and-mail.md#mail), and check that **Payment receipt** is switched on, on **System > Email templates** |

## Next

- [Price calculation](price-calculation.md)
- [Plans and rates](plans-and-rates.md)
- [Customer portal](customer-portal.md)
- [Branding and mail](branding-and-mail.md)
