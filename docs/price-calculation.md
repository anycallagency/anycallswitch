# Price calculation

This page shows exactly how the switch works out what a call costs, how long a call may last, and how it protects balances. All examples can be checked with a calculator.

## Words used here

| Word | Meaning |
|---|---|
| Rate per minute | The price of one minute |
| Connection fee, or connect fee | A fixed amount for every answered call |
| Billing step, or billing increment | Time is charged in steps of this many seconds |
| Minimum seconds, or initial block | The shortest time that is charged |
| Free seconds | Calls this short or shorter are not charged |

Billing is often written as two numbers, minimum and step. `30/6` means at least 30 seconds, then in steps of 6. `60/60` means full minutes. `1/1` means every second.

## What a call costs

Only answered calls cost money. Ringing time is free.

**Step 1. Billed seconds**

1. Take the talk time in seconds.
2. If it is less than the minimum, use the minimum.
3. Round up to a full billing step.

**Step 2. Price**

> price = connection fee + (billed seconds × rate per minute ÷ 60)

If the talk time is not longer than the free seconds, the price is 0, and the connection fee is not charged either.

Amounts are kept with 6 decimals. The time part is rounded up to the next 0.000001.

### Examples

| Rate per minute | Connection fee | Minimum/step | Talk time | Billed | Price |
|---|---|---|---|---|---|
| 0.02 | 0 | 0/60 | 61 s | 120 s | 0.04 |
| 0.02 | 0 | 30/6 | 10 s | 30 s | 0.01 |
| 0.02 | 0 | 30/6 | 61 s | 66 s | 0.022 |
| 0.02 | 0 | 1/1 | 61 s | 61 s | 0.020334 |
| 0.10 | 0.05 | 60/60 | 95 s | 120 s | 0.25 |
| 0.013 | 0 | 1/1 | 7 s | 7 s | 0.001517 |

The third row in full: 61 seconds is more than the minimum of 30. The next multiple of 6 is 66. Then 66 × 0.02 ÷ 60 = 0.022.

The fourth row: 61 × 0.02 ÷ 60 = 0.0203333…, rounded up to 0.020334.

### Minimum and step together

The step applies to the whole time, counted from zero, not only to the time after the minimum. With minimum 30 and step 60, a call of 10 seconds is first raised to 30 and then rounded up to 60. If you want 30 seconds first and then steps, choose a step that fits into 30, such as 6, 10 or 30.

### Free seconds

With free seconds 5 and a rate of 0.02 at 60/60:

- 5 seconds of talk: 0.
- 6 seconds of talk: a full minute, 0.02. The free seconds are not taken off longer calls.

## Which price is used

The switch looks for a price in this order.

1. **The customer's own price** (customer page, tab **Rates**), longest matching prefix.
2. **The plan's price**, longest matching prefix.

If neither exists, the call ends as **NO ROUTE** and costs nothing.

A plan price can then be replaced by a more exact one in the same plan, a price for a caller-ID group or for an NPA-NXX, or changed by [jurisdiction](#jurisdiction). [Plans and rates](plans-and-rates.md#how-a-price-is-chosen) shows how these work together.

Last, [surcharges](#surcharges) are added.

### Jurisdiction

For calls between North American numbers, a price can depend on where the caller and the called number are:

| Result | When |
|---|---|
| Intrastate | Both numbers are in the same state |
| Interstate | They are in different states of the same country |
| Indeterminate | One of them cannot be placed, or they are in different countries |

This works only after you have loaded jurisdiction data and set intrastate, interstate or indeterminate prices.

| Result | Price used |
|---|---|
| Intrastate | The intrastate price. If not set, the interstate price. If that is not set, the normal rate |
| Interstate | The interstate price. If not set, the normal rate |
| Indeterminate | The indeterminate price. If not set, the higher of interstate and intrastate |

Example. Normal rate 0.02, interstate 0.015, intrastate 0.03, indeterminate not set:

- Same state: 0.03.
- Different states: 0.015.
- Caller cannot be placed: the higher of 0.015 and 0.03, so 0.03.

The caller number used here is the one the phone sends. In the Web Dialer it is the caller ID of the SIP account. A later change of the caller ID, such as a random one, does not change the price.

## Surcharges

Surcharges are extra charges linked to a plan. There are three types:

| Type | Effect |
|---|---|
| **Fixed per minute** | Added to the rate per minute |
| **Percentage of the rate** | A percentage of the rate before any surcharge, added to the rate per minute |
| **Per call** | Added to the connection fee |

Example. Rate 0.02, billing 60/60, and three rules that all match: 0.002 per minute, 10 percent, and 0.01 per call.

- 10 percent of 0.02 is 0.002.
- New rate: 0.02 + 0.002 + 0.002 = 0.024 per minute.
- New connection fee: 0 + 0.01 = 0.01.
- A call of 61 seconds: 120 seconds billed, 0.01 + 0.048 = 0.058.

If one of the matching rules is an **Override**, only that rule is added and the others are left out. The rate itself still counts.

Surcharges also apply to a customer's own prices, as long as the call has a plan.

## How long a call may last

Before dialling, the switch works out how many seconds the customer can pay for. The phone system cuts the call at that point.

1. **Available money** = balance, plus the credit limit for postpaid customers, minus the money held for the customer's other live calls.
2. **Seconds** = (available money − connection fee) × 60 ÷ rate per minute.
3. Round down to a full billing step.
4. If the result is 0 or below the minimum seconds, the call is refused as **NO CREDIT**.
5. The result is never more than **Longest call (seconds)** in **System > Settings > Calls & records**. The default is 7200, which is 2 hours. Enter 1 or more. The help text says 0 means no limit, but 0 is not accepted.

### Examples

| Available | Rate | Connection fee | Minimum/step | Longest possible call |
|---|---|---|---|---|
| 1.00 | 0.02 | 0 | 60/60 | 3000 s, 50 minutes |
| 1.00 | 0.15 | 0.05 | 60/60 | 0.95 × 60 ÷ 0.15 = 380 s, rounded down to 360 s |
| 0.01 | 0.02 | 0 | 60/60 | 30 s, rounded down to 0: refused |
| 0.01 | 0.02 | 0 | 30/6 | 30 s |
| 100.00 | 0.02 | 0 | 60/60 | 300000 s, limited to 7200 s |

A customer with nothing available is refused also when the destination is free. Only calls between the customer's own lines still work.

When a call is cut for this reason, its record says "Answered; cut at the money/time limit."

## Money held for live calls

A customer can have many calls at once. So that they cannot all spend the same money, the switch holds the cost of the longest possible call for each live call. The hold ends with the call, and only the real price is charged. Holds also survive a restart of the switch.

Campaign calls to an AI agent hold money for their AI minutes too, until those are charged. See [AI calling](ai-calling.md).

Money that is held cannot be spent on numbers, eSIMs, texts or plan fees. A monthly fee that finds only held money waits until the calls are charged; the number or plan stays active meanwhile.

Example 1, a small balance. Balance 10.00, rate 0.10 per minute, longest call 7200 seconds.

- The first call may last 6000 seconds and holds 6000 × 0.10 ÷ 60 = 10.00.
- A second call at the same time finds 0.00 available and is refused as **NO CREDIT**.

Example 2, a low rate. Balance 10.00, rate 0.01 per minute.

- Each call may last 7200 seconds and holds 1.20.
- Eight calls hold 9.60. The ninth finds 0.40 and may last 2400 seconds. The tenth is refused.

If customers with small balances need several calls at once, lower **Longest call (seconds)**. With 1800 seconds in example 1, each call holds 3.00, so three full calls fit and a fourth may last 600 seconds. The setting applies to all customers, and it also cuts every call at that length.

## Incoming calls

Numbers have their own price per minute, see [Numbers](numbers.md).

- Incoming calls are billed for every second, without a minimum.
- A custom price for one customer wins over the number's own price. It can also have a connection fee.
- Money is held and calls are cut in the same way as for outgoing calls.
- If the price per minute is 0, the call is not limited by money.

Example: price 0.01 per minute, 95 seconds of talk: 95 × 0.01 ÷ 60 = 0.015834 after rounding up.

### Incoming calls forwarded to a phone number

These are two calls, and the customer pays for both: the incoming call at the number's price, and the outgoing call at the customer's normal price for the destination. The call may last as long as the money covers both together.

Example: incoming 0.01 and outgoing 0.02 at 60/60. A talk of 95 seconds costs 0.015834 for the incoming part and 0.04 for the outgoing part, together 0.055834.

Surcharges and jurisdiction prices do not apply to forwarded calls.

### Incoming calls to an IVR

An [IVR](ivr.md) answers the call itself. The incoming price runs from that moment until the caller is gone, also during messages, in a queue and in voicemail. A forward to a phone number adds an outgoing call, for its talk time only.

Example with the same prices: 155 seconds in the IVR, 95 of them talk with the forwarded number. The incoming part costs 0.025834 and the forward 0.04, together 0.065834.

## Protection from loss-making calls

**Skip carriers that cost more than the price** in **System > Settings > Calls & records** is on by default. A carrier is skipped when its buying rate per minute is higher than the customer's rate per minute, surcharges included.

Example: you sell at 0.01. Carrier A costs 0.012 and carrier B costs 0.008. A is skipped and B gets the call. If all carriers are skipped, the call ends as **NO ROUTE**, and the record names the reason, for example "Costs $0.012000/min, more than the selling price $0.010000/min."

What it does not do:

- It compares only the rates per minute, not connection fees, minimums or billing steps. If you buy at 60/60 and sell at 1/1, short calls can still lose money.
- A carrier without a buying price is not skipped, because the switch cannot know its cost. In a trunk group that orders carriers by lowest price, carriers without a buying price are left out. See [Routing](routing.md).

## Check a price before you call

- **Rates > Prefix Rates**, button **Price a call**: enter the plan, caller ID and called number. It shows the price with jurisdiction and surcharges. No call is made.
- **Rates > Plans**, open a plan, tab **Overview**, **Test a call**: shows whether the plan has a price and a route.

Both look at the plan, not at a customer's own prices or balance.

## Order of the checks

An outgoing call passes these checks in this order. The first one that fails ends the call.

1. The switch's Any Call key is valid.
2. The line and the customer are active, and the account end date has not passed.
3. Calls to another line of the same customer connect here, free.
4. The customer's number rules.
5. The plan prefix, if one was dialled.
6. Security lists and the plan's state rules.
7. The price.
8. Calls at once for the customer, then for the line, then new calls per second.
9. Money.
10. Caller ID, route and carrier.

## Next

- [Plans and rates](plans-and-rates.md)
- [Billing](billing.md)
- [Routing](routing.md)
- [Call records](call-records.md)
