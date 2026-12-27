# API

This page explains how your own scripts and programs can use Any Call Switch: how to make a key, how to send a request, and which addresses are useful. The API does the same things as the staff panel and follows the same rules.

If you only need to use the panel, you do not need this page.

## Make an API key

1. Sign in with the **Admin** role. Other roles cannot make keys. Open **System > Administrators** and choose the **API keys** tab.
2. Click **New key** and fill in the fields.
3. Click **Make key**.
4. Copy the key at once. It is shown only one time.

| Field | Notes |
|---|---|
| **Name** | Required, up to 80 characters. Use one key per program, for example "Website sign-up" |
| **Access** | **Read only** (default) or **Read and change** |
| **Only from these IPs** | Addresses or ranges separated by commas, for example `203.0.113.10, 198.51.100.0/24`. Empty means any address |
| **Status** | When editing: **Active** or **Disabled** |

The list shows when each key was last used. Deleting or disabling a key stops it at once. Keys do not expire, so delete the ones you no longer use.

A lost key cannot be shown again. Make a new one and delete the old one.

### Keep keys safe

- A key sees **all** customers and all prices. It cannot be limited to one customer or one page.
- A **Read only** key can also read SIP passwords and trunk passwords, and download the backups with the whole database. Treat it like the password of an administrator.
- Always fill in **Only from these IPs** if your program has a fixed address.
- Never put a key in a web page, a mobile app or a public code store. Call the API from your own server.
- Changes made with a key appear in **System > Audit Log** under the name `api:` followed by the key's name.

## Send a request

The address is your panel's address followed by `/api/`:

```
https://panel.example.com/api/customers
```

Every request needs this header, written exactly like this, with one space after `Bearer`:

```
Authorization: Bearer ak_xxxxxxxxxxxxxxxx.yyyyyyyy...
```

A key has two parts joined by a dot: the key ID (`ak_` and 16 characters) and a 64-character secret. Send both.

Requests that change something also need `Content-Type: application/json`. CSV imports use `Content-Type: text/csv`.

Test your key:

```bash
export PANEL="https://panel.example.com"
export KEY="ak_xxxxxxxxxxxxxxxx.your-secret"

curl -s "$PANEL/api/me" -H "Authorization: Bearer $KEY"
```

`GET /api/health` works without a key. It answers with `ok` and the version.

### What a key can do

| | Read only | Read and change |
|---|---|---|
| Read lists and records | Yes | Yes |
| Create, change, delete | No | Yes |
| **Settings** and **Backup** | Read. For backups this includes the download | The same |
| **Administrators**, **Access control**, **Audit Log**, API keys | No | No |

Reading uses the method `GET`. All other methods need **Read and change**, also when they only test something.

## Answers

Answers are JSON.

| Kind of request | Answer |
|---|---|
| List | `{"rows": [...], "total": 123}` |
| Create | Status 201 and the new record |
| Change | The changed record |
| Delete | `{"ok": true}` |
| Error | `{"error": "What went wrong"}` |

- Money comes as text with decimals, for example `"25.000000"`. Send money as text too: `"25"`.
- Yes/no fields come back as 1 or 0 for the records under [Standard addresses](#standard-addresses). Some other addresses use `true` and `false`.
- Dates are written `YYYY-MM-DD`. Times are UTC.
- Phone numbers are digits only, with the country code: `12125550123`.

### Error codes

| Code | Meaning |
|---|---|
| 400 | A field is missing or wrong. Read the message |
| 401 | The key is wrong or disabled, or it is used from an address that is not allowed |
| 402 | Not enough balance |
| 403 | The key may not do this |
| 404 | No such record or address |
| 405 | The address exists, but not with this method. The answer is plain text |
| 409 | It already exists, or it is still in use |
| 415 | The `Content-Type` header is missing or wrong |
| 429 | Too many failed tries. Wait 15 minutes |
| 500 | An error on the server. See **System > System Events** |
| 502 | A provider, or the phone system, refused the request |
| 503 | The phone system cannot be controlled at the moment |

After 5 requests with a bad key from one address within 15 minutes, that address must wait. Failed sign-ins to the staff panel from the same address count too, and the wait also stops staff from signing in there. Stop your program when it gets a 401. Do not let it try again and again.

> **Unknown field names are ignored.** If you misspell a field, there is no error and the value is not saved. Read the answer and check that your value is there.

## Lists: pages, search and filters

| Parameter | Meaning |
|---|---|
| `limit` | Rows per answer. Default 50, highest 1000 |
| `offset` | Rows to skip. For page 2 with 50 rows, use 50 |
| `q` | Search text |
| A field name | Filter, for example `status=active`. Several values with commas, up to 200: `customer_id=12,15`. A value that cannot exist gives error 400 |

`total` is the number of all matching rows. Ask again with a higher `offset` until you have them all.

Call records and the money list use a default of 100. Some SMS and AI lists stop at 500 rows.

These answer differently:

| Address | Answer |
|---|---|
| Payments, the ledger of one customer, the ledger of one trunk, the trunks of a trunk group | A plain list without `rows` and `total`. Payments: 200 rows, or up to 1000 with `limit` |
| Tickets | `tickets` and `kpis`. 200 rows. Closed tickets are left out unless you add `status=all` |
| KYC | `submissions` and `reserved_pending` |
| Summary report | `rows`, and a `total` that holds the sums of all rows, not a row count |

## Limits on size

| What you send | Largest size |
|---|---|
| JSON | 1 MB |
| CSV import | 20 MB |
| Rates of a plan or trunk (CSV) | 50 MB |
| Contacts and campaign numbers | 8 MB |
| Do-not-call numbers | 4 MB |

## Standard addresses

The records in this table all work the same way.

| Action | Request |
|---|---|
| List | `GET /api/NAME` |
| Read one | `GET /api/NAME/ID` |
| Create | `POST /api/NAME` |
| Change some fields | `PATCH /api/NAME/ID` |
| Delete | `DELETE /api/NAME/ID` |
| Change many (where marked) | `POST /api/NAME/batch` with `{"ids":[1,2],"set":{"status":"active"}}` or `{"ids":[1,2],"delete":true}`, up to 5,000 at once |
| Import CSV (where marked) | `POST /api/NAME/import`. The first line holds the field names |

A batch cannot set `username`, `prefix` or `code`. It answers with `changed`, `skipped` and `first_error`. An import answers with `added` and `problems`.

| NAME | What it is | Batch | Import |
|---|---|---|---|
| `customers` | Customers | Yes | Yes |
| `sip-accounts` | SIP users | Yes | Yes |
| `caller-ids` | Caller IDs of customers | Yes | Yes |
| `number-rules` | Allowed and blocked numbers of a customer | Yes | Yes |
| `customer-notes` | Notes on a customer | | |
| `rate-plans` | Plans | | |
| `rates` | Prices in a plan | Yes | |
| `customer-rates` | Special prices of one customer | Yes | Yes |
| `destinations` | Prefix names | Yes | Yes |
| `route-groups` | Trunk groups | | |
| `carriers` | Trunks | Yes | |
| `carrier-rates` | What a trunk costs you | Yes | |
| `providers` | Providers | Yes | |
| `numbers` | Phone numbers | Yes | Yes |
| `number-providers` | Companies that supply numbers | | |
| `payment-methods` | Ways to pay | | |
| `vouchers` | Voucher codes. Make them with `/api/vouchers/generate`, see below | Yes | |
| `sms-providers`, `sms-routes`, `sms-sender-rules` | SMS setup | | |
| `sms-prices` | SMS sell prices | Yes | Yes |
| `sms-optouts` | SMS opt-outs | | Yes |
| `esim-providers` | eSIM suppliers | | |
| `esim-packages`, `esim-stock` | eSIM packages and own codes | Yes | Yes |
| `announcements`, `promo-codes` | News and promotions | | |

### Customer fields

| Field | Notes |
|---|---|
| `name` | Required, up to 120 characters |
| `email` | Must be different for each customer. Needed for portal access |
| `company`, `phone`, `address`, `city`, `country`, `vat_number` | Text |
| `billing` | `prepaid` or `postpaid`. Filter |
| `credit_limit` | Money |
| `rate_plan_id` | Number of the plan. Filter |
| `max_channels` | Calls at the same time |
| `cps_limit` | New calls per second |
| `max_sip_accounts` | Most SIP users |
| `low_balance_alert` | Money |
| `expires_on` | Date |
| `status` | `active` or `suspended`. Filter |
| `balance`, `username` | Read only. Change the balance with a refill, see below |

### SIP user fields

| Field | Notes |
|---|---|
| `customer_id` | Required. Filter |
| `username` | Required. 3 to 40 letters, digits, dots, dashes or underscores |
| `secret` | The SIP password, at least 8 characters. Send a long random one |
| `auth_type` | `password` or `ip`. Filter |
| `ip_allow` | The address of the customer's phone system, when `auth_type` is `ip` |
| `callerid` | Caller ID, digits only |
| `max_channels` | Calls at the same time |
| `status` | `active` or `disabled`. Filter |

## Other useful addresses

In this table, "Read" works with both kinds of key. "Change" needs **Read and change**.

### Customers and money

| Request | What it does | Access |
|---|---|---|
| `POST /api/customers/ID/topup` | Refill, correct or refund a balance | Change |
| `GET /api/customers/ID/ledger` | Last 500 money movements of a customer | Read |
| `POST /api/customers/ID/voucher` | Use a voucher: `{"code":"..."}` | Change |
| `POST /api/customers/ID/portal` | Portal access: `{"enabled":true,"generate":true,"send_welcome":true}`, or `password` with at least 10 characters. The answer holds a password that was made for you | Change |
| `POST /api/customers/bulk` | Make many customers: `count` (1 to 500), `name_prefix`, `rate_plan_id`, `billing`, `credit`, `with_sip` | Change |
| `POST /api/sip-accounts/bulk` | Make many SIP users: `customer_id`, `count` (1 to 500), `prefix` | Change |
| `GET /api/ledger` | All money movements. Filters: `from`, `to`, `kind`, `customer_id`. Without dates: the last 7 days | Read |
| `GET /api/payments` | Payments. Filters: `status`, `customer_id` | Read |
| `POST /api/payments/ID/approve` or `/reject` | Decide on a waiting payment | Change |
| `POST /api/vouchers/generate` | Make 1 to 1,000 codes: `{"count":10,"amount":"5"}` | Change |

A new portal password signs the customer out everywhere.

### Calls and reports

| Request | What it does | Access |
|---|---|---|
| `GET /api/cdrs` | Call records | Read |
| `GET /api/cdrs/ID/diagnose` | Why one call ended as it did, with each trunk that was tried | Read |
| `GET /api/calls/live` | Calls in progress. Filter: `customer_id` | Read |
| `POST /api/calls/live/ID/hangup` | End a call | Change |
| `GET /api/reports/summary` | Totals. `from`, `to`, `group` (`day`, `month`, `none`), `by` (`customer`, `carrier`, `prefix`, `destination`, `manager`, `plan`, `direction`) | Read |
| `GET /api/reports/carrier-health` | How well each trunk connects, last 24 hours | Read |
| `GET /api/dashboard` | The dashboard figures | Read |

Filters for call records:

| Filter | Meaning |
|---|---|
| `from`, `to` | Days in UTC, both included. Without them: the last 7 days |
| `customer_id`, `carrier_id`, `sip_account_id` | One or more numbers |
| `direction` | `in` or `out` |
| `status` | `answered`, `failed` (everything not answered), `busy`, `no_answer`, `congestion`, `blocked`, `no_credit`, `no_route`, `cancel` |
| `dst` | The dialled number begins with this |
| `src` | The caller ID contains this |

The answer also has `totals` with calls, answered calls, minutes, charge, cost and profit for the whole selection.

### Prices and routes

| Request | What it does | Access |
|---|---|---|
| `GET /api/rates-quote?plan_id=ID&dst=NUMBER` | The price of a number on a plan. Add `src` for a caller ID | Read |
| `GET /api/rate-plans/ID/route-check?dst=NUMBER` | Which trunks a call would use. Add `cli` for a caller ID | Read |
| `POST /api/rate-plans/ID/import` | Load prices from CSV | Change |
| `POST /api/carriers/ID/import` | Load trunk costs from CSV | Change |
| `POST /api/rate-plans/ID/adjust` | Raise or lower prices, from -90 to 1000 percent: `{"percent":10,"prefix":"44"}` | Change |
| `GET /api/route-groups/ID/carriers` | Trunks in a trunk group | Read |
| `PUT /api/route-groups/ID/carriers` | Replace them: `[{"carrier_id":3,"priority":1,"weight":100}]` | Change |
| `POST /api/carriers/ID/topup` | Record money you paid to a trunk's company: `{"amount":"100","note":"..."}`. A correction may be below 0 | Change |

The columns for a plan are `prefix,description,rate,connect_fee,increment,min_seconds`. For a trunk, leave out `connect_fee`. Keep this order. The first three are required, and a line with the names is optional. With `?mode=replace` all other prices of that plan or trunk are removed first. Without it, prices are added and updated.

### Numbers

| Request | What it does | Access |
|---|---|---|
| `GET /api/numbers/inventory` | All numbers with holder and prices. Filters: `status`, `customer_id`, `provider_id`, `number_type`, `q` | Read |
| `POST /api/numbers/ID/action` | `{"action":"assign","customer_id":12}`. Also `activate`, `suspend`, `block`, `unblock`, `release` | Change |
| `GET /api/kyc` | Identity documents customers sent, the waiting ones first | Read |

### SMS and eSIM

| Request | What it does | Access |
|---|---|---|
| `GET /api/sms/messages` | Texts. Filters: `direction`, `status`, `customer_id`, `from`, `to`, `q` | Read |
| `POST /api/sms/send` | A test text: `to`, `from`, `text`. No customer is charged | Change |
| `POST /api/sms/messages/ID/refund` | Return the price: `{"reason":"..."}` | Change |
| `GET /api/sms/route-check?number=NUMBER` | Provider and price for a number | Read |
| `GET /api/esim/orders` | eSIM orders. Filters: `status`, `customer_id`, `q` | Read |
| `POST /api/esim/orders/ID/refund` | Return the price: `{"reason":"..."}` | Change |

### AI and campaigns

| Request | What it does | Access |
|---|---|---|
| `GET /api/ai-agents`, `GET /api/ai-plans`, `GET /api/ai-calls` | Lists | Read |
| `GET /api/contact-lists` | Contact lists | Read |
| `POST /api/contact-lists/ID/contacts` | Add contacts: `{"text":"12125550101, Alice\n12125550102, Bob"}` | Change |
| `GET /api/campaigns`, `GET /api/campaigns/ID` | Campaigns and their state | Read |
| `POST /api/campaigns/ID/numbers` | Add numbers: `{"text":"..."}` | Change |
| `POST /api/campaigns/ID/start` | Start. Also `pause`, `resume`, `stop`, `requeue` | Change |
| `GET /api/campaigns/ID/calls` | Result of each number | Read |
| `GET /api/dnc`, `POST /api/dnc` | Do-not-call list. Add with `{"text":"12125550103","customer_id":12}` | Read / Change |

These addresses do not follow the general rules in every point: AI records are changed with `PUT`, creating one answers with only its `id`, and deleting answers `{"deleted": true}`.

### Support and helpers

| Request | What it does | Access |
|---|---|---|
| `GET /api/tickets`, `GET /api/tickets/ID` | Support tickets | Read |
| `POST /api/tickets` | Open one: `customer_id`, `message` (up to 5,000 characters) and, if you like, `subject`. The customer gets an email | Change |
| `POST /api/tickets/ID/messages` | Reply: `{"body":"..."}`. Add `"internal":true` for a staff note | Change |
| `GET /api/lookups` | Numbers and names of customers, plans, trunk groups, trunks and SIP users. Use it to find an ID | Read |

## Examples

These use the `PANEL` and `KEY` values set above.

### 1. List customers

```bash
curl -s "$PANEL/api/customers?status=active&limit=100&offset=0" \
  -H "Authorization: Bearer $KEY"
```

### 2. Create a customer

```bash
curl -s -X POST "$PANEL/api/customers" \
  -H "Authorization: Bearer $KEY" \
  -H "Content-Type: application/json" \
  -d '{
    "name": "Example Ltd",
    "email": "office@example.com",
    "billing": "prepaid",
    "rate_plan_id": 1,
    "max_channels": 5,
    "status": "active"
  }'
```

The answer holds the new `id`. If the plan has a starting credit, the customer gets it.

### 3. Add a SIP user

```bash
curl -s -X POST "$PANEL/api/sip-accounts" \
  -H "Authorization: Bearer $KEY" \
  -H "Content-Type: application/json" \
  -d '{
    "customer_id": 12,
    "username": "example-desk1",
    "secret": "use-a-long-random-password",
    "auth_type": "password",
    "callerid": "12125550100",
    "max_channels": 2
  }'
```

### 4. Refill a balance

```bash
curl -s -X POST "$PANEL/api/customers/12/topup" \
  -H "Authorization: Bearer $KEY" \
  -H "Content-Type: application/json" \
  -d '{"amount": "25", "kind": "topup", "note": "Bank transfer 1042"}'
```

| Field | Notes |
|---|---|
| `amount` | Must be text in quotes: `"25"`, not `25` |
| `kind` | `topup` (default, above 0), `adjust` (may be below 0, for example `"-5"`) or `refund` |
| `note` | Shown in the money list |
| `unpaid` | `true` if the customer has not paid you yet |

The answer is the new balance. For a `topup`, the customer gets a receipt by email if an email address is saved.

This request is not protected against repeats: if you send it twice, the customer is credited twice. When you get no answer, read `GET /api/customers/12/ledger` before you try again.

### 5. Read call records

```bash
curl -s "$PANEL/api/cdrs?from=2027-01-01&to=2027-01-31&customer_id=12&status=answered&limit=1000" \
  -H "Authorization: Bearer $KEY"
```

Useful fields in each row: `started_at`, `src`, `dst`, `destination`, `billsec` (talk time in seconds), `disposition`, `reason`, `sell_rate`, `charge`, `cost`, `customer`, `carrier`, `direction`.

### 6. See live calls and end one

```bash
curl -s "$PANEL/api/calls/live" -H "Authorization: Bearer $KEY"

curl -s -X POST "$PANEL/api/calls/live/CALL_ID/hangup" \
  -H "Authorization: Bearer $KEY"
```

Take `CALL_ID` from the `id` field of the first answer. `can_control` tells you whether calls can be ended at the moment.

## Problems and answers

| What you see | Cause and fix |
|---|---|
| "Please sign in." | The header is missing or not written as shown above |
| "Bad API key." | Wrong or disabled key, or a part of it is missing |
| "This API key cannot be used from your address." | Add your server's address to **Only from these IPs** |
| "Too many failed attempts. Wait 15 minutes." | Fix the key, then wait |
| "Your role can view this but not change it." | The key is **Read only**, or the page can only be read by keys |
| "Your role cannot open this." | Keys never get access to this page |
| "Send JSON." | Add `Content-Type: application/json` |
| A value was not saved | The field name is misspelled, or the field is read only |

## Next

- [Customers](customers.md)
- [SIP users](sip-users.md)
- [Call records](call-records.md)
- [Security](security.md)
