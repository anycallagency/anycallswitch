# Plans and rates

A rate plan holds your selling prices and decides which trunks carry the calls. This page covers plans and all their options, prefix rates, NPA-NXX and jurisdiction prices, caller-ID prices, surcharges, the prefix dictionary and AI plans.

How the cost of a call is worked out from a price is on [Price calculation](price-calculation.md).

## The pages

| Page | What it is for |
|---|---|
| **Rates > Plans** | Plans, their prices and rules |
| **Rates > Prefix Rates** | All prices of all plans in one list, with more options for each price |
| **Rates > Prefix Dictionary** | Names for prefixes |
| **Rates > Surcharges** | Extra charges |

A plan is shared. When you change it, the change applies to every customer on it, from the next call.

## Create a plan

1. Make a trunk group first, see [Routing](routing.md).
2. Open **Rates > Plans** and click **Create plan**.
3. Fill in the fields and click **Create**. The plan opens.
4. Open the tab **Selling prices** and add prices, one by one or from a file.
5. Give the plan to customers: field **Rate plan** on the customer.

| Field | Meaning |
|---|---|
| **Name** | Up to 80 characters. Customers see it in the portal |
| **Route group** | The trunk group that carries the calls. With **None (calls cannot route)** calls fail, unless a price or a routing rule names a group |
| **Tech prefix** | Digits. A customer who dials these digits first gets this plan for that call. See below |
| **Starting credit** | Money given once to each new customer who is created on this plan |

### Tech prefix

With a tech prefix, one customer can use several plans. Example: plan "Premium" has tech prefix `99`. A customer on another plan dials 9912125550123. The switch removes `99`, calls 12125550123 and uses the prices and routes of "Premium".

This works for every customer of the switch, not only for those you choose. It also catches normal numbers that start with the same digits. Do not use digits that start a real country code. A longer prefix is safer.

## The tabs of a plan

| Tab | What it does |
|---|---|
| **Overview** | Counts, and **Test a call** |
| **Details** | The four fields above |
| **Selling prices** | Prices by prefix |
| **Change all prices** | Raise or lower prices by a percentage |
| **Billing** | Surcharge profile, NPA-NXX prices, prices by caller ID |
| **Security** | Which security lists apply to this plan |
| **Jurisdiction** | Allow or block states and provinces |
| **Prefix routing** | Send some prefixes to another trunk group |
| **Caller ID routing** | Send calls with some caller IDs to another trunk group |
| **STIR/SHAKEN** | Signing for this plan, which caller IDs it accepts, and the check of incoming calls. See [STIR/SHAKEN](stir-shaken.md#rules-for-one-plan) |
| **Customers** | Who uses the plan |

### Test a call

On **Overview**, enter a number and optionally a caller ID, and click **Check**. The answer is **Routes**, **Refused: jurisdiction**, **Refused: no price** or **Cannot route**. Nothing is dialled. The test does not look at a customer's own prices, balance or security lists, or at **Require A/B attestation**.

### Selling prices

Click **Add price**.

| Field | Default | Meaning |
|---|---|---|
| **Prefix** | | The first digits of the number, digits only |
| **Destination** | | The name shown on call records |
| **Rate per minute** | | |
| **Connect fee** | 0 | Charged once for each answered call |
| **Billing step (seconds)** | 60 | Time is rounded up to this step |
| **Minimum seconds** | 0 | The shortest time charged |
| **Free seconds** | 0 | Calls this short are not charged |
| **Route group for this prefix** | | Empty uses the plan's group |
| **Status** | Active | A disabled price is not used |

A disabled price does not block the prefix. The next shorter prefix prices the call instead. To stop calls to a destination, use the customer's number rules or the plan's security and jurisdiction rules.

### Change all prices

1. Enter **Change by percent**, from -90 to 1000.
2. To change only some prices, fill in **Only prefixes starting with**.
3. Click **Change prices** and confirm.

Only the normal rate per minute changes. Connection fees and the interstate, intrastate and indeterminate prices stay the same. There is no undo button, so export the prices first with **Deck overview** on **Rates > Prefix Rates**. The exported sheet holds the active prices with prefix, destination, rate and billing steps. It does not hold connection fees or jurisdiction prices, so note those yourself.

### Jurisdiction rules

These rules allow or block calls to states and provinces of the United States and Canada. They need [jurisdiction data](imports.md#jurisdiction-data-lerg).

1. Set **Jurisdiction rules** to **On**.
2. Choose what happens for **States with no rule** and when the **Exchange** is **not in the LERG**.
3. Click **Add state rule** and enter the state or province, for example `AK`, and **Allow** or **Block**.

Only 11-digit numbers that start with 1 are checked.

### Routing rules

**Prefix routing** and **Caller ID routing** each send matching calls to another trunk group. The group for a call is chosen in this order: caller ID rule, prefix rule, the group of the price, the group of the plan. See [Routing](routing.md).

### Security

Each security list can be **Default**, **On** or **Off** for this plan. A setting on the customer wins over the plan, and the plan wins over the switch. See [Security](security.md).

## Prefix rates

**Rates > Prefix Rates** shows every price. Use it for prices with dates, jurisdiction prices and caller-ID prices.

Click **Add rate** and choose how to narrow the rate. This cannot be changed later.

| Kind | The price is for |
|---|---|
| **PREFIX** | Numbers that start with these digits |
| **NPANXX** | One North American exchange: area code and next three digits |
| **CALLERID** | A prefix, but only when the caller's number belongs to a group |

Other buttons:

| Button | What it does |
|---|---|
| **Deck overview** | Totals for each plan, and rate sheets as CSV |
| **Price a call** | Shows the price for a plan, caller ID and called number, with jurisdiction and surcharges |
| **Caller-ID groups** | Groups of caller numbers for CALLERID rates |
| **Import provider rates** | Opens the import page |

Tick rows to enable, disable or delete many at once. CALLERID rates can be enabled and disabled this way, but not deleted.

### PREFIX rates

These have the fields from [Selling prices](#selling-prices) and also:

| Field | Meaning |
|---|---|
| **Effective from**, **Effective to** | The first day the price is used, and the day it stops. On the **Effective to** day it is no longer used |
| **Interstate**, **Intrastate**, **Indeterminate** | Prices by jurisdiction. Empty or 0 means not set |
| **Trunk group for this prefix** | Empty uses the plan's group |

A price with a later start date shows as **Scheduled**, then **Active**, then **Expired**. The change happens by itself within about a minute.

A plan can hold each prefix only once, so it cannot hold today's price and next month's price for the same prefix. **If you give an existing price a start date in the future, it stops being used until that day.** Change such prices on the day itself.

### NPANXX rates

An NPA-NXX is the area code and exchange of a North American number. In 12125550123, the NPA is 212 and the NXX is 555.

| Field | Meaning |
|---|---|
| **NPA**, **NXX** | Three digits each, starting with 2 to 9 |
| **Interstate rate** | Required |
| **Intrastate rate** | 0 uses the interstate rate |
| **Indeterminate rate** | 0 uses the higher of the other two |
| Billing fields and dates | As above |

Two things to know:

- **The plan also needs a prefix price that covers the number**, for example a price for `1`. Without it the call is refused with "No price for this number", even when the NPA-NXX is in the plan. This prefix price is also used for exchanges that are not in your NPA-NXX list, so set it high enough.
- Load jurisdiction data. Without it every such call is indeterminate.

### CALLERID rates

1. Click **Caller-ID groups**, then **New group**. Enter the first digits of the caller numbers, one per line.
2. Click **Add rate**, choose **CALLERID**, the plan, the group, the destination prefix and the price.

Example: calls to `44` cost 0.02, but 0.01 for callers whose number starts with `44`.

The number that counts is the one the phone sends, not a caller ID that the switch puts in later.

## How a price is chosen

1. **Own price of the customer**, longest matching prefix. If there is one, go to step 5. The exception is below.
2. **Prefix price of the plan**, longest matching prefix. If there is none, the call is refused.
3. **Caller-ID price.** If the caller is in a group and the prefix of the caller-ID price is at least as long as the one found in step 2, it replaces the price. The longest prefix wins, then the lowest price. Go to step 5.
4. **North American numbers.** If the plan has an NPA-NXX price for the number, it replaces the rate, connection fee and billing. If not, and the prefix price has jurisdiction prices, one of these replaces the rate.
5. **Surcharges** are added.

Free seconds always come from the prefix price.

The exception in step 1: when the plan also has caller-ID prices, a caller-ID price can replace the customer's own price. This happens for numbers outside North America. It also happens for North American numbers when no plan on the switch has NPA-NXX or jurisdiction prices. Do not use caller-ID groups on a plan whose customers have their own prices, or check with a test call.

### Example

A plan has these prefix prices:

| Prefix | Rate |
|---|---|
| 1 | 0.010 |
| 1212 | 0.015 |
| 44 | 0.020 |
| 447 | 0.045 |

| Number dialled | Price used |
|---|---|
| 12125550123 | 1212, 0.015 |
| 13055550123 | 1, 0.010 |
| 442079460123 | 44, 0.020 |
| 447700900123 | 447, 0.045 |
| 33155550123 | No price, refused |

## Jurisdiction settings

**Import > Import Jurisdiction (LERG)** has two settings for calls that cannot be placed:

| Setting | Choices |
|---|---|
| **When the origin cannot be placed** | **Price it indeterminate** (default) or **Price it interstate** |
| **Calls between two NANP countries** | **Unresolved — indeterminate** (default) or **Treat as interstate** |

NANP is the shared numbering of the United States, Canada and some other countries, with country code 1.

The page also shows which states your data covers and has **Look up an exchange**.

## Surcharges

A surcharge adds to a price. Typical uses are regulatory fees or higher costs for some caller countries. Rules are kept in an **annexe**, and an annexe is linked to plans. Each plan can have one.

### Make a surcharge

1. Open **Rates > Surcharges** and click **New annexe**. Enter a name.
2. The annexe has an empty draft. Click **Edit rules** and add rules.
3. Click **Validate**. It lists problems.
4. Click **Publish**.
5. Under the plan bindings, choose this annexe for the plan. Nothing is charged before this step.

| Rule field | Meaning |
|---|---|
| **Rule name** | Shown when you price a call |
| **Type** | **Fixed per minute**, **Percentage of the rate** or **Per call** |
| **Amount** | Money, or a percentage |
| **Mode** | **Additive**: added together with other rules. **Override**: only this rule is added |
| **Priority** | Among several override rules, the highest number wins |
| Conditions | Origin country code, destination country code, destination prefix, NPA, NXX, jurisdiction and billing type. Empty matches everything. All filled ones must match |
| **Effective from**, **Effective to** | On the **Effective to** day the rule no longer applies |
| **Active** | An inactive rule is ignored |

### Versions

A published version cannot be edited. To change a few rules, click **Duplicate**, which copies the rules into a new draft. **New draft** starts without rules. Edit the draft and publish it. The old version is kept.

Publishing is refused when:

- there is no active rule
- a percentage is above 100
- two override rules have the same priority and the same conditions

Amounts are not converted. Use the currency you bill in, whatever the annexe's **Currency** field says.

Examples with numbers are on [Price calculation](price-calculation.md#surcharges).

## Prefix dictionary

**Rates > Prefix Dictionary** gives names to prefixes, for example `4420` London. The longest matching prefix wins. A name from here is used on call records when the price has no **Destination** of its own. It has no effect on prices or routes.

Add names one by one or import a CSV with the columns `prefix` and `name`.

## What customers see

Customers see their own plan and prices in the portal. To let them see or choose other plans, tick them on **System > Settings > Customer portal**, card **Plans customers can see**. See [Customer portal](customer-portal.md#changing-plan).

## AI plans

AI plans are separate from rate plans. They sell AI calling for a monthly fee. You find them on **AI > AI plans**.

| Field | Meaning |
|---|---|
| **Monthly fee ($)** | Charged when the plan is given to a customer, then every month |
| **Included minutes / month** | Minutes covered by the fee |
| **Per-minute rate ($)** | After the included minutes, for each started minute |
| **Concurrent AI calls** | 0 means no limit |
| **Customers may subscribe themselves** | Shows the plan in the portal |
| **Enabled** | A disabled plan keeps its customers but takes no new ones |

If the balance cannot pay the next month, the plan pauses until money is added. There is no refund when a customer changes or cancels a plan. See [AI calling](ai-calling.md).

## Delete a plan

Deleting a plan deletes its prices, and its customers can no longer call. Move the customers to another plan first: on **Clients > Customers**, filter by plan, tick the rows and change **Rate plan**.

## Common problems

| Problem | Reason |
|---|---|
| "No price for this number in the customer's rate plan." | No active prefix price matches |
| "The rate plan has no route group." | Choose a **Route group** on the plan |
| A new price is not used | It is **Scheduled** or disabled, a longer prefix exists, or the customer has an own price |
| NPA-NXX price is not used | The number is not 11 digits starting with 1, or the plan has no prefix price for `1` |
| All North American calls are indeterminate | Load jurisdiction data, and check the caller number the phone sends |
| The surcharge is not charged | The version is not published, or the annexe is not linked to the plan |

## Next

- [Imports](imports.md)
- [Price calculation](price-calculation.md)
- [Routing](routing.md)
- [Customers](customers.md)
