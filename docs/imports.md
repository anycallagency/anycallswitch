# Imports

This page explains how to load prices, surcharges, jurisdiction data, customers and other lists from CSV files, which columns each file needs, and what to do with rejected rows.

## Which import to use

| You want to load | Where | Can be reversed |
|---|---|---|
| Selling prices by prefix | **Import > Import Rates**, method **Prefix** | Yes |
| Selling prices by NPA-NXX | **Import > Import Rates**, method **NPA-NXX + Jurisdiction** | Yes |
| Buying prices of a trunk | **Import > Import Rates**, method **Provider buy prices** | Yes |
| Surcharge rules | **Import > Import Surcharges** | Yes |
| States and exchanges (LERG) | **Import > Import Jurisdiction (LERG)** | Yes |
| Customers, SIP accounts, one customer's prices, caller IDs, number rules, prefix names | The **Import** or **Import CSV** button on that page | No |

The method **Provider buy prices** shows only for staff who may edit trunks and see buying prices.

## Prepare the file

- Save it as CSV. The pages under **Import** accept commas, semicolons or tabs, and files up to 40 MB.
- A first line with column names is best. Without one, the columns must be in the order given below.
- Write prices with a dot: `0.0125`, not `0,0125`.
- Write prefixes with digits only: `44`, `1212`.
- Prices must be in the currency you bill in. The import pages treat them as amounts in the [switch's currency](settings.md#currency). Nothing is converted.
- Spreadsheet programs may shorten long numbers to a form with an E in it, or drop zeros at the start. Format those columns as text before saving.

## The import pages, step by step

The pages for rates, surcharges and jurisdiction work the same way.

1. **Upload.** Choose the method if there is a choice, then click **Choose CSV**.
2. **Map.** Check the table **Column mapping**. Each column of your file shows a sample and what it is used as. Correct it under **Use as**. Columns set to **Ignore** are not imported. Choose the target, for example the plan, and what happens **If a row fails validation**.
3. **Preview.** Click **Validate and preview**. Nothing is written yet. Look at the rows that will be written and the rejected ones.
4. **Import.** Click **Commit import**. The work runs in the background, and you can leave the page.

New prices are used from the next call.

### If a row fails validation

| Choice | What happens |
|---|---|
| **Abort the import** (default) | One bad row stops everything. Nothing is written |
| **Import the valid rows and report the rest** | Good rows are written. Bad rows are kept under **Import > Rejected Rows** |

With the second choice, the preview checks the first 5,000 rows of a large file. Bad rows further down are found during the import.

### Add or replace

| Choice | What happens |
|---|---|
| **Add new and update changed rates** | Rates in the file are added or updated. Other rates stay |
| **Replace: remove rates not in the file** | After the import, the plan or trunk has only the rates of the file. You must confirm this |

An updated rate takes all its values from the file and from the terms below. If the file has no column for a jurisdiction price, that price is no longer set. If it has no connection fee or billing steps, the terms are used. A disabled rate becomes active again. So put every value you want to keep in the file.

Prefix prices and NPA-NXX prices are separate. **Replace** removes only prices of the kind you import.

Check the plan name twice before you replace.

### Terms for columns that are not in the file

Under **Targets and billing terms** you set values for files without these columns:

| Field | Default |
|---|---|
| **Initial block (seconds)** | 0 |
| **Increment (seconds)** | 60 |
| **Connection fee** | 0. Not for buying prices |
| **Effective from**, **Effective to** | Empty: valid at once, no end. For the file as a whole, not for buying prices |

Do not import future prices over prices in use. Each prefix exists once in a plan, so a price with a later **Effective from** replaces today's price and the prefix has no price until that day.

## Import Rates: columns

Columns marked * are required. The order in the tables is the order for files without column names.

### Prefix

| Column | Also recognised as | Meaning |
|---|---|---|
| prefix * | code, dial code, destination code | Digits, at most 20 |
| description | destination, country, name | At most 80 characters |
| rate * | price, sell, sell rate, rate per minute | Price per minute, 0 to 1000 US dollars, or that much in your currency |
| inter | interstate, interstate rate | Interstate price |
| intra | intrastate, intrastate rate | Intrastate price |
| indet | indeterminate, indeterminate rate | Indeterminate price |
| connect_fee | connection fee, setup fee | Per answered call |
| increment | billing increment, step, interval | 1 to 3600 seconds |
| min_seconds | initial block, minimum | 0 to 3600 seconds |

Capitals, spaces and underscores in names do not matter.

```csv
prefix,description,rate,connect_fee,increment,min_seconds
1,United States and Canada,0.0100,0,6,30
1212,New York,0.0150,0,6,30
44,United Kingdom,0.0200,0,60,0
447,United Kingdom mobile,0.0450,0.01,60,60
```

### NPA-NXX + Jurisdiction

| Column | Meaning |
|---|---|
| npanxx, or npa and nxx * | Six digits together, or three and three in two columns. Each part starts with 2 to 9 |
| description | |
| inter * | Interstate price |
| intra | Intrastate price |
| indet | Indeterminate price |
| connect_fee, increment, min_seconds | As above |

Without column names, the first column must be the six digits together.

```csv
npa,nxx,inter,intra,indet
212,555,0.0080,0.0120,0.0120
310,555,0.0075,0.0140,0.0140
```

**Country code to strip** removes the `1` from codes such as 1212555.

The plan also needs a normal prefix price that covers these numbers, for example for `1`. See [Plans and rates](plans-and-rates.md#npanxx-rates).

### Provider buy prices

Columns: prefix *, description, rate *, increment, min_seconds. The target is a trunk.

```csv
prefix,description,rate,increment,min_seconds
1,United States and Canada,0.0060,6,6
44,United Kingdom,0.0110,1,1
```

Buying prices are used for the margin in reports, for trunk groups that choose the cheapest carrier, and to [skip carriers that cost too much](price-calculation.md#protection-from-loss-making-calls).

The page is titled **Import Provider Rates** for all three methods. The method you choose decides whether the file sets selling or buying prices, so check it before you commit.

## Import Surcharges: columns

| Column | Values |
|---|---|
| name * | Unique in the file, at most 80 characters |
| amount * | Money, or a percentage such as `5%` |
| type | `per minute` (default), `percent` or `per call` |
| mode | `additive` (default) or `override` |
| priority | -1000 to 1000, default 0 |
| origin_country_code | Country code of the caller |
| destination_country_code | Country code of the called number |
| destination_prefix | First digits of the called number |
| npa, nxx | Three digits each |
| jurisdiction | `inter`, `intra`, `indeterminate`, or empty for any |
| billing_type | `prefix`, `npanxx`, or empty for any |
| effective_from, effective_to | Dates like 2027-01-31 |

```csv
name,amount,type,mode,priority,origin_country_code,destination_country_code
Regulatory fee,0.002,per minute,additive,0,,1
Calls from 44,0.015,per minute,additive,10,44,1
Per call fee,0.01,per call,additive,0,,
```

**If you start from the Example CSV on this page**, set the column `destination_code` to **Destination country code** by hand in step 2. It is not recognised by its name. While it is ignored, the rules apply to all destinations.

Choose a **Target annexe**, or leave it on **New annexe…** and type a **New annexe name**. Then choose what **The new version starts from**:

- **The live version's rules, updated by the file**
- **The file's rules only**

**Import and publish** makes a new version and publishes it at once. For plans that use this annexe, it applies from the next call. **Revert import** in the history below brings the earlier version back.

## Jurisdiction data (LERG)

Jurisdiction data says in which state each North American exchange is. The switch needs it to tell intrastate from interstate calls. **The data does not come with the switch.** You get it from a supplier of numbering data, under their licence terms.

| Column | Meaning |
|---|---|
| npa, nxx, or npanxx * | The exchange |
| state * | Two letters. `XX` is refused |
| country | Two letters, `US` or `CA`. USA and CAN are also understood |
| ocn, company, rate_center, lata, type | Optional details |
| effective_from, effective_to | Optional. Stored and shown, but not used when a call is priced |

```csv
npa,nxx,state,country,rate_center
212,555,NY,US,NWYRCYZN01
310,555,CA,US,LSAN DA 01
416,555,ON,CA,TORONTO
```

1. Open **Import > Import Jurisdiction (LERG)** and choose the file.
2. Give the **Dataset name**, for example the supplier and month.
3. Set **Country when the file has none**: US, CA, or reject such rows.
4. Preview, then click **Load dataset**.

A new file adds and updates exchanges. It does not remove old ones. **Remove** on the newest load undoes it. Check the result with **Look up an exchange** and **Coverage by state**.

## Jobs, history and rejected rows

### Import Jobs

**Import > Import Jobs** shows running and recent imports. It refreshes by itself while something runs.

- **Cancel** stops a waiting or running import. Rows already written stay. Reverse the import to remove them.
- An import continues after a restart of the switch.
- **worker not running** means that nothing works on the queue. Check that the switch service is running, see [Server tools](server-tools.md).

### Import History

**Import > Import History** lists every import with its result. **Reverse** puts everything back as it was: added rows are removed, changed and removed rows return.

Only the newest import of a kind for a plan, trunk or other target can be reversed. To go back two imports, reverse the newest first, then the one before it. An import that was stopped by a bad row counts too, although it wrote nothing: reverse it first.

### Rejected Rows

**Import > Rejected Rows** shows every refused row with the reason and the original line. Filter by error code, search and export.

1. Export the rows, or click **Download rejected rows** in the preview.
2. Correct them in your file.
3. Import the corrected file with **Add new and update changed rates**.

| Code | What is wrong |
|---|---|
| MISSING_PREFIX, BAD_PREFIX | The prefix is empty, has other characters than digits, or more than 20 digits |
| MISSING_RATE, BAD_RATE | The price is empty or not a number. Check for a decimal comma |
| NEGATIVE_RATE, RATE_TOO_HIGH | The price is below 0 or above 1000 US dollars, or that much in your currency |
| BAD_INCREMENT, BAD_INITIAL_BLOCK | Not a whole number in the allowed range |
| BAD_NPANXX, BAD_NPA, BAD_NXX | Not three or six digits, or a part starts with 0 or 1 |
| DUPLICATE_KEY | The same prefix, exchange or rule name is in the file twice. In a large file, not every repeat is found, and then the later line counts |
| TOO_LONG | A name is longer than 80 characters |
| MISSING_STATE, BAD_STATE, SENTINEL_STATE | The state is empty, not two letters, or a placeholder such as XX |
| MISSING_COUNTRY, BAD_COUNTRY | The country is empty or not two letters |
| MISSING_NAME, BAD_AMOUNT, BAD_TYPE, BAD_MODE, BAD_PRIORITY | A wrong value in a surcharge file |
| BAD_JURISDICTION, BAD_BILLING_TYPE, BAD_DATE | A wrong value. Dates look like 2027-01-31 |

## Prices on the plan page

A plan's tab **Selling prices** also has **Import CSV**. It is quick for small files, but stricter:

- The order is fixed: prefix, description, rate, connect_fee, increment, min_seconds. Column names are skipped, not read.
- Separate with commas. Up to 50 MB.
- One bad prefix or price refuses the whole file. A wrong fee, increment or minimum is not reported: fee 0, increment 60 or minimum 0 is used.
- Jurisdiction prices and dates cannot be imported here.
- It cannot be reversed. **Replace all** deletes all prices of the plan first.

Use **Import > Import Rates** for anything important.

## Customers and SIP accounts

These simple imports always add rows. They never update existing ones, and they cannot be reversed.

- The first line must have the column names **as spelled below**. Capitals do not matter. One unknown name refuses the file, and the message lists the allowed names.
- Separate with commas, not semicolons.
- Keep files below 20 MB. A larger file is cut off without a warning.
- Good rows are saved even when others fail. The window **Import finished with problems** lists up to 50 problems by line number.

If you correct a file, import only the failed lines, or the good ones are added twice.

### Customers

On **Clients > Customers**, click **Import**. Only `name` is required.

| Column | Values |
|---|---|
| name, email, company, phone, address, city, country, vat_number | Text |
| telegram_chat_id, telegram, whatsapp | Text |
| billing | `prepaid` or `postpaid` |
| credit_limit, low_balance_alert | Amounts |
| currency | For example `USD` |
| rate_plan_id | The ID number of the plan, not its name |
| max_channels, cps_limit, max_sip_accounts | Whole numbers, 0 for no limit |
| expires_on | A date like 2027-12-31 |
| restriction | `off`, `block_listed` or `only_listed` |
| account_manager_id | The ID number of the staff member |
| status | `active` or `suspended` |

```csv
name,email,billing,max_channels
Example Shop,shop@example.com,prepaid,5
Example Office,office@example.com,prepaid,10
```

The balance cannot be imported. Add money on [Billing](billing.md). The portal needs a password for each customer, so turn it on afterwards. To set the plan without knowing its ID, import first, then tick the customers and change **Rate plan** together.

### SIP accounts

On **Clients > SIP Users**, click **Import**. `customer_id` and `username` are required. The customer's ID is at the top of the customer's page.

| Column | Values |
|---|---|
| customer_id, username | Required |
| secret | The password, at least 8 characters. Always fill it in for password sign-in: an empty one is not filled for you, and the phone cannot sign in |
| auth_type | `password` or `ip` |
| ip_allow | Addresses for IP sign-in. Put several in quotes: `"203.0.113.10,203.0.113.11"` |
| callerid, alias, tech_prefix | Digits. `alias` is the short number |
| max_channels, max_contacts, qualify_seconds | Whole numbers |
| codecs | For example `"ulaw,alaw"` |
| nat | `yes` or `no` |
| dtmf_mode | `rfc4733`, `inband`, `info` or `auto` |
| permit, deny | Networks |
| description | A note |
| status | `active` or `disabled` |

```csv
customer_id,username,secret,callerid,max_channels
12,shop01,choose-a-strong-one,12125550101,2
12,shop02,choose-another-one,12125550102,2
```

Use a different, long password for each line, and delete the file afterwards.

### Other lists

| Page | Columns |
|---|---|
| Customer page, tab **Rates** | prefix, description, rate, connect_fee, increment, min_seconds |
| Customer page, tab **Security**, **Caller IDs** | number, name, description, status |
| Customer page, tab **Security**, **Number rules** | prefix, description |
| **Rates > Prefix Dictionary** | prefix, name |

A row that already exists is reported as "could not be saved (duplicate or invalid link)".

## Next

- [Plans and rates](plans-and-rates.md)
- [Price calculation](price-calculation.md)
- [Routing](routing.md)
- [Customers](customers.md)
