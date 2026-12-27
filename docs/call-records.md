# Call records

This page explains the screens that show your calls: calls in progress, finished calls, failed and blocked calls, the summary report, recordings and the archive.

## Which screen to use

| You want to know | Open |
|---|---|
| Who is on a call now | **Overview > Live Calls** |
| What happened to one call | **Reports > CDR**, then click the call |
| Why calls fail | **Reports > Failed Calls** |
| Which security rule stopped calls | **Reports > Blocked Calls** |
| Totals per day, customer, carrier or destination | **Reports > Summary** |
| Which carrier has trouble | **Reports > Carrier Health**, see [Routing](routing.md) |
| The sound of a call | **System > Recordings** |

CDR means "call detail record": one line for each call.

## Live Calls

The page refreshes every 3 seconds. The tiles show **Active calls**, **Customers on a call**, **On a trunk**, **Choosing a route** and **Longest call**.

Each line shows the caller, the destination, the customer, the SIP account, the trunk, the price per minute, the duration, the time limit and the start. For a call in an [IVR](ivr.md), the SIP account shows the IVR and its step, for example "IVR Main line: Queue". **State** is **On trunk** when a carrier has the call, or **Routing** while the switch is still choosing.

With the right to change live calls, you can do two things in the **Action** column:

- **Hang up** ends the call for both sides.
- **Listen** lets you hear the call. Choose one of your SIP accounts and click **Ring my phone**. That phone rings, and you hear both sides when you answer. They are not told, and they cannot hear you.

In many countries you may not listen to or record a call without telling the people on it, or without their consent. Learn the rules of your country before you use **Listen** or recording.

## Finished calls: CDR

**Reports > CDR** opens with the calls of today. Days start and end at midnight in the switch's [time zone](settings.md#time-zone). Until you choose one, that is midnight UTC, so a call late in the evening may be on the next day.

### Filters

| Filter | Meaning |
|---|---|
| **From**, **To** | The days, both included |
| **In and out** | All calls, **Outbound** or **Inbound** |
| **All customers** | One customer |
| **All calls** | The result: Answered, Not answered, Busy, No answer, Congestion, Blocked, No credit, No route, Between own lines |
| **From number** | Any part of the caller's number |
| **To number starts with** | The first digits of the called number |
| **Recent records** | Recent records, or **Archive (older)** |

The tiles **Calls**, **Answer rate**, **Minutes**, **Charged**, **Cost** and **Profit** count all calls that match the filter, not only the page you see. Staff whose role hides prices do not see the carrier, cost and profit.

**Download CSV** saves the calls to a file. One download holds at most 1,000 calls. For more, download shorter periods. For failed calls, the export on **Reports > Failed Calls** holds up to 50,000.

### Results

| Result | Meaning | Charged |
|---|---|---|
| **ANSWERED** | Somebody answered. For a number with an IVR: the IVR answered | Yes, by the price |
| **BUSY** | The called number was busy | No |
| **NO ANSWER** | It rang and nobody answered | No |
| **CANCEL** | The caller hung up before an answer | No |
| **CONGESTION** | A limit was reached, or the carriers had no capacity | No |
| **FAILED** | No carrier could complete the call | No |
| **NO ROUTE** | No price, no route group or no usable carrier, or an incoming number without a destination | No |
| **BLOCKED** | A rule on this switch refused the call | No |
| **NO CREDIT** | Not enough money for the first billed block | No |
| **ON-NET** | A call between SIP accounts of the same customer | No, it is free |

### Open one call

Click a line. The drawer shows all facts of the call and the reason in plain words. Below is **Carriers tried**: every carrier the switch looked at, in order, with the result, the SIP code and **What happened**.

A call can have several tries. An example:

| # | Carrier | Result | SIP | What happened |
|---|---|---|---|---|
| 1 | Carrier A | SKIPPED | | Carrier balance is used up (stop at zero is on). |
| 2 | Carrier B | CONGESTION | 503 | Carrier answered SIP 503: trying the next carrier. |
| 3 | Carrier C | ANSWER | | Answered; the called side hung up. |

A line can also say which rule of the plan chose the route, for example "Plan prefix route 1212." All texts are explained in [Problems with calls](troubleshooting-calls.md).

For a call through an IVR, the list **Path through the IVR** shows the way the caller took, for example "Menu keys: key 2." Each **Forward** has its own record with its carriers.

You can open the details only for recent records, not for records in the archive.

### Calls during a restart or a crash

Every call leaves one record and one charge, also when the switch was restarted or crashed during the call. The reason then says what happened:

| Reason | Meaning |
|---|---|
| "The switch restarted during this call. The result comes from the phone system." | Exact time and price, as reported by Asterisk |
| "The phone system stopped during this call. Charged for the N seconds that are certain." | Asterisk or the server crashed. Only the time the call was seen is charged. The real call may have been a few seconds longer |
| "The phone system stopped during this call and no answer is known. Not charged." | The same crash, before the switch knew that the call was answered |

Such a record appears a few seconds after the switch and Asterisk are both running again.

### Calls that leave no record

A few calls are refused before the switch knows whose call it is. They are not in the call records:

- calls from an unknown or disabled SIP account, or from a customer who is not active
- all calls while the switch has no accepted Any Call API key. The panel then shows a red bar
- all calls while the call engine is not running

## Failed Calls

**Reports > Failed Calls** opens with the last 7 days. It is a search tool for problems: it shows calls with the SIP code, the cause and the reason together.

- The search box finds a called or calling number by its first digits, or a SIP user name.
- The tile **Most frequent** names the most common failure. Start there.
- **Signed** and **Unsigned** filter on STIR/SHAKEN. See [STIR/SHAKEN](stir-shaken.md).
- The page first lists **all** calls of the period, answered ones too. Set the outcome filter to **Not answered** to see only the calls that failed.

The column **Error / Cause** shows up to three things: the SIP code from the carrier, the telephone cause, and the reason written by the switch.

| Cause | Name | Usual meaning |
|---|---|---|
| 1 | Unallocated number | The number does not exist |
| 16 | Normal clearing | The call ended normally |
| 17 | User busy | Busy |
| 18 | No user responding | The phone cannot be reached |
| 19 | No answer | It rang and nobody answered |
| 21 | Call rejected | The other side refused the call |
| 27 | Destination out of order | The destination has a fault |
| 28 | Invalid number format | The number is not complete or is written wrongly |
| 31 | Normal unspecified | The carrier gave no clear reason |
| 34 | No circuit available | The carrier has no free line |
| 38 | Network out of order | A fault in the carrier's network |
| 41 | Temporary failure | A short fault. Try again |
| 42 | Switching equipment congestion | Too much traffic |

## Blocked Calls

**Reports > Blocked Calls** lists the calls that a rule on your switch refused. The tiles show **Blocked calls**, **Rules triggered** and **Most frequent**.

| Blocked by | What stopped the call |
|---|---|
| **Caller ID Blocklist** | The caller ID is on the list |
| **Caller ID Allowlist** | The caller ID is not on the list |
| **Calling Number Blocklist** | The called number starts with a listed prefix |
| **NPA-NXX Blocklist** | The called area code and exchange are on the list |
| **NPA-NXX Allowlist** | The called area code and exchange are not on the list |
| **Caller ID pool empty** | The call needed a caller ID from a pool without usable numbers |
| **Customer number rule** | A rule on the customer blocked the number |
| **Account expired** | The date in **Account ends on** has passed |
| **Number suspended** | An incoming call to a number that is blocked or suspended |
| **Caller ID not at A or B** | The plan requires a caller ID that is registered at attestation A or B |
| **Signature check failed** | An incoming call with a wrong STIR/SHAKEN signature. The plan refuses such calls |
| **Other** | Another rule, for example a state blocked on the plan |

The lists are explained in [Security](security.md), the rules for caller ID levels and signatures in [STIR/SHAKEN](stir-shaken.md#rules-for-one-plan).

## Summary

**Reports > Summary** adds up calls. It opens with the last 7 days.

1. Choose the days.
2. Choose **Per day**, **Per month** or **Whole period**.
3. Choose what to group by: all traffic, direction, customer, carrier, prefix, destination, account manager or rate plan.
4. Choose recent records or the archive.

If you change the direction, change one of the other filters as well, or the table keeps the old numbers. **Download CSV** saves the table and adds the number of answered calls.

| Column | How it is calculated |
|---|---|
| **Calls** | All calls in the filter, whatever the result |
| **Failed** | Calls that are not answered, busy, no answer, cancelled or on-net |
| **Minutes** | Talk time of the answered calls |
| **ASR** | Answered calls divided by all calls, in percent. ASR stands for "answer-seizure ratio" |
| **ACD** | Talk time divided by answered calls. ACD stands for "average call duration" |
| **Revenue** | What customers paid |
| **Cost** | What the carriers charge you, from your buy prices |
| **Profit** | Revenue minus cost |
| **Markup** | Profit divided by cost, in percent |

Notes on the numbers:

- **ASR** here counts blocked calls, calls without credit and on-net calls too. A customer with many blocked calls therefore has a low ASR although the carriers are fine. For the quality of a carrier, use **Reports > Carrier Health**, which counts tries on that carrier only.
- **Cost** is 0 for a carrier without buy prices, and then the profit looks too high. Enter your buy prices on **Routes > Provider Rates**.
- A low ACD with many answered calls can mean bad sound, or a carrier that answers falsely. Listen to a few test calls.

## Recordings

Recording is off after installation. **System > Recordings** controls it.

### Switch recording on

1. Read the law on call recording in your country and in the countries you call. You are responsible for telling people and for getting consent where that is needed.
2. Check that the server has enough free disk space.
3. Open **System > Recordings** and switch on **Record all calls**.

To record only some customers, leave the main switch off. On the card **Per customer**, choose the customer and **Always record**, then click **Set**. The other way round, **Never record** leaves one customer out while all others are recorded. **Follow the switch** removes the exception.

Only answered **outgoing** calls that go through a trunk are recorded. Incoming calls, forwarded incoming calls and calls between a customer's own SIP accounts are not recorded, even with **Record all calls** on. A new recording appears in the list a minute or two after the call ends. It is a mono WAV file.

### Find and play

The list shows **Time**, **Customer**, **From**, **To**, **Length** and **Size**. Search by number, customer or call ID. Each line has **Play**, **Download** and **Delete**.

"The sound file is not on this server (it may have been removed)." means that the entry is there but the file is gone.

### Disk space

Recordings fill disks quickly. The page helps you in three ways:

| Card | What it does | Default |
|---|---|---|
| **Retention policy** | Deletes recordings after 7, 30, 90 or 365 days, or another number up to 3650. 0 or **Forever** keeps them | 30 days |
| **Retention policy**, field **Voicemail messages of IVRs, in days** | Deletes [voicemail messages](ivr.md#how-long-messages-stay), also those nobody has heard. 0 to 3650, 0 keeps them | 90 days |
| **Disk thresholds** | Writes a system event when the disk is this full. The critical one also goes to Telegram, if you set it up | Warning 85%, critical 95% |
| **Estimated growth** | Shows the growth per day and over 30 days, and how long until the critical level | |

**Forever** will fill the disk one day. A full disk stops the database and with it all calls.

### Delete many recordings

- **Delete recordings by date:** choose the dates, click **Preview** to see how many files and how much space, then **Delete**.
- **Delete all recordings:** click **Preview delete all**, then type `DELETE ALL`.

Deleted recordings cannot be brought back.

## Archive and deletion

The switch moves old call records to an archive so the daily screens stay fast.

| Setting on **System > Settings > Calls & records** | Default |
|---|---|
| **Move call records to the archive after (days)** | 90. 0 means never |
| **Delete call records after (days)** | 365 |

To see archived calls, choose **Archive (older)** on the CDR page, or the archive in the summary. Deleted records are gone for good, so check how long your country requires you to keep them, and how long you may keep them. See [Settings](settings.md).

## Next

- [Problems with calls](troubleshooting-calls.md)
- [Routing](routing.md)
- [Settings](settings.md)
- [Billing](billing.md)
