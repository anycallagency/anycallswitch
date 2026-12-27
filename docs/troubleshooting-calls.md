# Problems with calls

This page helps you go from "the call does not work" to the cause. It lists the reasons that the switch writes, what they mean and what to do.

## Start here

1. Look at the top of the panel. A red bar with **Calls are stopped.** means that no call can work. Go to [All calls are refused](#all-calls-are-refused).
2. Open **Reports > CDR** and find the call. The page starts with today, in the switch's [time zone](settings.md#time-zone).
3. Click the call. Read the **Result** and the text next to it, then **Carriers tried**.
4. Find the text on this page.

If the call is not in the list, go to [The call is not in the records](#the-call-is-not-in-the-records).

Many failed calls? **Reports > Failed Calls** shows the most frequent reason in the tile **Most frequent**. If only one carrier has trouble, look at **Reports > Carrier Health**.

To check a price and route without calling, use **Test a call** on the plan's **Overview** tab in **Rates > Plans**.

## All calls are refused

The red bar tells the reason:

| Reason | What to do |
|---|---|
| No Any Call API key is connected. Add one in Settings → Default provider. | Connect your key. See [Any Call link](any-call-link.md) |
| Any Call refused the API key: … | The key is no longer accepted, for example because it was deleted. Make a new key with **Full access** in your Any Call portal and enter it |
| Could not reach Any Call to check the API key for 6 hours: … | The server has no way to the internet, or DNS does not work. Repair that. Calls start again after the next successful check |
| Checking the Any Call API key… | The switch started a moment ago. Wait a minute |

The switch checks the key every 5 minutes. If Any Call cannot be reached for a short time, calls go on for up to 6 hours after the last good check.

No red bar, but nothing works? Open **System > System Health**. Look at **Database**, **Asterisk manager** and **Calls**. Then see [Panel problems](troubleshooting-panel.md) for services that do not run.

## The call is not in the records

The switch writes no record when it cannot tell whose call it is, or when the call never arrived.

| What you see on the phone | Likely cause | What to do |
|---|---|---|
| The phone is not registered | Wrong username, password or server address, or a ban | See the next table |
| The phone lost its registration, or asks for the password again | The SIP account or the customer is not active. The switch then no longer knows the account. If the phone keeps trying, its address can be blocked | Set both to active, then check **System > Settings > Blocked IPs** |
| The Web Dialer says that the SIP account or its customer is not active | The same | Set both to active |
| The call is refused with 503 | The switch has no accepted key, or is starting | See the red bar |
| Nothing happens for a long time | The call does not reach the server | Check the server address on the phone and the firewall: port 5060, UDP and TCP |
| A call from an IP line is refused | The call comes from an address that is not in **Allowed IPs** | Correct **Allowed IPs** on the SIP account |

### A phone does not register

| Check | Where |
|---|---|
| Username and password. The password is case-sensitive | **Clients > SIP Users** |
| The account is active, and the customer too | **Clients > SIP Users**, **Clients > Customers** |
| **Sign-in** is **Username and password**. An IP account does not register | The SIP account |
| The address is not covered by **Refuse sign-in from**, or it is also listed in **Allow sign-in only from** | The SIP account. See [SIP users](sip-users.md#phone-connection) |
| The address is not blocked | **System > Settings > Blocked IPs** |
| The phone uses the right server | **SIP address for customers** in **System > Settings > General**. A name behind a web proxy does not work |
| Not too many phones | **Phones at once** on the SIP account. With 1, a second phone pushes the first one out |

Attempts with a wrong password are in `/var/log/asterisk/security.log` on the server.

## Outgoing calls: BLOCKED

A rule on your switch stopped the call. The phone gets SIP code 403.

| Reason | What to do |
|---|---|
| Account expired on … | Change or clear **Account ends on** on the customer |
| Number blocked by the customer's rule … | Remove the rule from the customer's number rules |
| Number is not on the customer's allowed list. | The customer has a list of allowed numbers. Add the number, or remove the list |
| Caller ID … is on the Caller ID Blocklist. | Use another caller ID, or remove the entry |
| Caller ID … is not on the Caller ID Allowlist. | Add the caller ID, or stop enforcing the list |
| Number … matches prefix … on the Calling Number Blocklist. | Remove the prefix, or make an exception for the customer |
| Number … is in NPA-NXX … on the NPA-NXX Blocklist. | Remove the entry |
| Number … is not in an NPA-NXX on the NPA-NXX Allowlist. | Add the exchange, or stop enforcing the list. An enforced list also stops calls to all other countries |
| … The Random Caller ID Pool has no usable number to present instead. | Add numbers to **Security > Random Caller ID Pool** |
| Caller ID pool … has no usable number to present. | Add numbers to that pool in **Security > Caller ID Pools** |
| Caller ID … is not registered at attestation A or B, which this plan requires. | Add the caller ID on **STIR/SHAKEN > TN / Attestation** at level A or B, for this customer or for the switch. Or click **Disable requirement** on the plan's **STIR/SHAKEN** tab. See [Require A or B](stir-shaken.md#require-a-or-b) |
| Jurisdiction: … is set to block on this plan. | The state is blocked on the plan. Change it on the plan's **Jurisdiction** tab |
| Jurisdiction: … has no rule, so the plan default applies. | The plan refuses states without a rule. Add one, or change the default |
| Jurisdiction: the exchange … is not in the LERG, so its state is unknown. | Import a current list on **Import > Import Jurisdiction (LERG)** |

The lists, groups and exceptions are explained in [Security](security.md).

## Outgoing calls: NO ROUTE

The phone gets SIP code 404.

| Reason | What to do |
|---|---|
| Not a phone number: … | Letters were dialled. For a call to another SIP account, that account must belong to the same customer and be active |
| No number was dialled. | Only the plan's tech prefix was dialled, or nothing at all |
| The customer has no rate plan. | Give the customer a plan |
| No price for this number in the customer's rate plan. | Add a price for the prefix. Check that the number has its country code: 12125550123, not 2125550123 |
| The rate plan has no route group. | Choose a route group on the plan |
| The route group has no active carriers. | Add an active trunk to the group on **Routes > Trunk Groups** |
| The only carrier in the route group was skipped: … | Read the rest of the text, and see the table for skipped trunks below |
| All … carriers in the route group were skipped. First reason: … | The same, for several trunks |

### Why a trunk was skipped

These texts are under **Carriers tried**:

| Text | What to do |
|---|---|
| Carrier balance is used up (stop at zero is on). | Enter your payment on the trunk's **Balance** tab, or choose **Keep sending calls** |
| No buy price for this number (cheapest-first needs one). | Add a buy price on **Routes > Provider Rates**, or use a fixed order in the group |
| Costs …/min, more than the selling price …/min. | Raise your price, find a cheaper trunk, or turn off **Skip carriers that cost more than the price** in **System > Settings > Calls & records** |
| Carrier at its limit of … calls at once. | Raise **Max concurrent calls** on the trunk if the carrier allows it, or add a trunk |

If every trunk in the group is at its limit, the result is not **NO ROUTE** but **FAILED**, with "No carrier completed the call."

## Outgoing calls: NO CREDIT

"Not enough money for the first billed block. Available: …" The phone gets SIP code 403.

The customer's money must cover the first billed block, for example the first minute. **Available** is the balance, plus the credit limit for a postpaid customer, minus the money held for calls that are running now.

So a customer with a positive balance can still see this when other calls are in progress. Add money in **Billing > Refill**, or raise the credit limit of a postpaid customer.

## Outgoing calls: CONGESTION

| Reason | What to do |
|---|---|
| Customer limit of … calls at once reached. | Raise **Calls at once** on the customer, if the traffic is normal |
| SIP account limit of … calls at once reached. | Raise **Calls at once** on the SIP account |
| Customer limit of … new calls per second reached. | The customer starts calls too fast. Ask them to slow down, or raise **New calls per second** |
| No carrier completed the call. | All trunks failed. See the next section |

If a limit is reached and the customer did not expect it, check that their account was not stolen. See [Security](security.md).

## Outgoing calls: FAILED before a carrier was tried

| Reason | What to do |
|---|---|
| Database error while checking the attestation of the caller ID. | The plan has **Require A/B attestation** on, and the switch could not read the list of caller IDs. No carrier was tried and nothing was charged. The phone gets SIP code 503. See **System > System Health** |

## The carrier refused the call

The result is **FAILED** or **CONGESTION** with "No carrier completed the call." Look at **Carriers tried**:

| Text | Meaning |
|---|---|
| SIP … is on the failover list: trying the next carrier. | Normal. The next trunk got the call |
| Carrier answered SIP …: trying the next carrier. | The same |
| Carrier failed: trying the next carrier. | The carrier gave no SIP code. Often it did not answer at all |
| SIP … is not on the failover list: stopped here. | The switch did not try another trunk. Add the code in **System > Settings > Calls & records** if you want it to |

What the carrier's code usually means:

| SIP code | Usual cause | What to do |
|---|---|---|
| None | The carrier's address or port is wrong, or a firewall drops the traffic | Check **Host**, **Port** and **Transport**. Look at **Far end** on **Routes > Trunks** |
| 401, 407 | Wrong username or password | Correct them on the trunk |
| 403 | The carrier does not accept your address, your caller ID or the destination, or you have no money there | Ask the carrier. Give them your server's public IP address |
| 404 | The number does not exist, or has another format than the carrier expects | Check **Remove prefix** and **Add prefix** on the trunk |
| 488 | No common codec | Add ulaw and alaw to the trunk |
| 500, 502, 503 | A fault or too much traffic on their side | Add a second trunk to the group. Tell the carrier |
| 603, 607, 608 | The call was declined or blocked, often because of the caller ID | Check that you use a caller ID you own |

When you write to the carrier, give the time in UTC, both numbers and the SIP code.

## The call rings, but ends early

| Text under "Carriers tried" | Meaning |
|---|---|
| The called number was busy or did not answer. | Normal |
| The caller hung up before an answer. | Normal. If it happens after a few seconds on many calls, the caller hears silence. See [Problems with sound](troubleshooting-audio.md) |
| Answered; the called side hung up. | Normal end |
| Answered; the caller hung up. | Normal end |
| Answered; cut at the money/time limit. | The money of the customer was used up, or the call reached **Longest call (seconds)** in **System > Settings > Calls & records** (7200 seconds after installation) |
| Answered; hung up by an operator from Live Calls. | A member of your staff ended the call |

Calls that always end after about 30 seconds are a network problem, not a money problem. See [Problems with sound](troubleshooting-audio.md).

## The wrong caller ID is shown

The switch chooses the caller ID like this:

1. The **Caller ID** on the SIP account. If it is empty, the number that the phone sends.
2. If the customer has a list of caller IDs and the number is not on it, the first number on the list is used.
3. A caller ID pool on the customer or plan, or a random caller ID from a security list, replaces it.
4. The trunk may cut or add digits: **Caller ID: remove first digits** and **Caller ID: add in front**.

**From** in the call record shows the number that was sent. If it is right there and wrong on the called phone, the carrier changed it. Ask the carrier.

## The wrong carrier was used

Look for "Plan caller ID route …" or "Plan prefix route …" under **Carriers tried**. Then a rule on the plan chose the group. Without such a line, the group came from the price, or from the plan. The full order is in [Routing](routing.md).

## Free calls

A call with the result **ON-NET** has the text "Call between the customer's own SIP accounts … Not charged." The customer dialled the username or the short number of another of their SIP accounts. This is correct.

If a short number looks like a normal phone number, calls to that phone number never leave the switch. Use short numbers with 3 or 4 digits.

## Incoming calls

If there is no record at all, the call did not reach your switch, or it came from an address the switch does not know. Check at the number provider that calls are sent to your public IP address, port 5060. Add the provider's addresses on **Numbers > Provider**.

| Reason | What to do |
|---|---|
| Number … is not on this switch. | Add the number on **Numbers > Inventory**, exactly as the provider sends it |
| Database error while looking up the number. | See **System > System Health** |
| Number … is not given to a customer. | Assign it to a customer |
| Number is waiting for KYC approval by staff. | Decide on **Numbers > KYC Review** |
| Number is blocked by staff. | Choose **Unblock** in the inventory |
| Number is suspended (unpaid monthly fee or by staff). | The customer must add money. If staff suspended it, choose **Reactivate** |
| The customer who owns this number is suspended. | Activate the customer |
| Number has no destination. Set one in My numbers. | Set **Forwarding** for the number |
| SIP delivery is switched off for this number; it can only forward to a phone number. | Turn on SIP delivery in **Security / caller-ID…**, or forward to a phone number |
| Signature check failed: … | The call has a wrong STIR/SHAKEN signature, and the customer's plan refuses such calls. If good calls are refused, choose **Record only** on the plan's **STIR/SHAKEN** tab, and check that the list of trusted authorities is complete. See [Check incoming calls](stir-shaken.md#check-incoming-calls) |
| Not enough money for incoming calls. Available: … | The number has a price per minute. The customer must add money |
| Customer limit of … calls at once reached. | Raise **Calls at once** on the customer |
| The SIP account for this number is missing or turned off. | Choose another SIP account, or activate it |
| SIP account … is at its limit of … calls at once. | Raise the limit on the SIP account |
| SIP account … did not answer (…). | The phone rang and nobody answered, or the phone is not registered |
| The IVR of this number is missing or switched off. | Switch the IVR on in **Numbers > IVR**, or choose another destination |
| The caller hung up before the IVR answered. | Normal. Not charged |
| IVR …: … | Not an error. The IVR answered, and the text says how the call ended. See the next table |
| The IP address … did not answer (…). | Check the customer's phone system and its firewall |
| No price for forward number … in the customer's rate plan. | Add a price for that destination to the plan |
| No carrier can take the forward to … | Check the route group. The plan's prefix and caller ID routing is not used for forwarded calls |
| Not enough money to forward the call to … | The forward is a normal outgoing call and needs money |
| Forward to … did not connect (…). | Open the second call record: "Forward of inbound number …" |
| …; answered on the failover number … | Not an error. The first destination did not answer |

### Calls that an IVR answered

The reason starts with the name of the IVR. The lines below it in the call show each step.

| Text | Meaning |
|---|---|
| Connected by … | The caller talked to somebody in this step |
| Ended in voicemail. | The call ended in a voicemail step |
| Ended by the IVR. | A **Hang up** step ended the call |
| The caller hung up in … | The caller left in this step |
| … Hung up by an operator from Live Calls. | Staff ended the call |
| The flow ended. | A line leads nowhere, or to an IVR that is gone or switched off. Look at the last step |
| Ended at the money/time limit. | The customer's money was used up, or the call reached **Longest call (seconds)** |
| …: not called. One call can be forwarded 10 times at most. | A line leads back to a **Forward** step that nobody answers. Send **Nobody answered** somewhere else |
| …: Number blocked by the customer's rule … | The customer's [number rules](customers.md#number-rules) refuse the number. "Jurisdiction: …" means that the plan does not allow its area |
| …: the recording is missing. | The caller heard nothing here. Choose the recording again and save the IVR |
| …: the recording could not be played. | The same, for a file that Asterisk could not get or play. Call again; if it stays, look at **System > System Health** |
| …: no SIP account is active and free. | The accounts are off or at their limit of calls at once |
| …: SIP delivery is switched off for this number. | Turn on SIP delivery in **Security / caller-ID…**, or use a **Forward** step |
| …: … callers waiting already. | The queue was full. Raise **Callers waiting at most** |
| …: nobody free after … seconds. | The caller waited as long as the queue allows |

More in [IVR and voicemail](ivr.md).

## One checklist for "it does not work"

1. Is there a red bar in the panel?
2. Is the customer active, with money and a plan?
3. Is the SIP account active and the phone registered?
4. Does the plan have a price for the number? Use **Test a call**.
5. Is there an active trunk in the route group?
6. What is under **Carriers tried**?
7. Does the same number work through another trunk or phone?

## Next

- [Problems with sound](troubleshooting-audio.md)
- [Routing](routing.md)
- [Security](security.md)
- [Call records](call-records.md)
