# First call

This page takes you from a fresh install to a working, billed call. Do the steps in order: each one uses the step before.

You need an installed switch ([install guide](install.md)), your carrier's connection details, and a phone app that supports SIP.

You must follow the law and the calling rules of your country and of the country you call. Use a caller ID that you are allowed to use.

## Before you start

1. Sign in to the panel and choose your new password.
2. Look at the top of the page. If a red bar says **Calls are stopped**, open the link in it and fix the Any Call key first. See [Any Call link](any-call-link.md).
3. The chip in the header should say **Healthy**.

## 1. Add your trunk

A trunk is the connection to your carrier.

1. Open **Routes > Trunks** and click **Add trunk**.
2. Fill in the fields below. Leave the others as they are.
3. Click **Add trunk**.

| Field | What to enter |
|---|---|
| **Trunk name** | A name you will recognise |
| **Authentication** | **IP** if the carrier knows you by your server address. **AUTH** if they gave you a username and password |
| **Host** | The carrier's address, for example `sip.example.com` |
| **Port** | 5060, unless the carrier says otherwise |
| **Transport** | UDP, unless the carrier asks for TCP |
| **Username**, **Password** | Only for **AUTH** |
| **Register with the carrier** | Only for **AUTH**, and only if the carrier asks for registration |
| **Remove prefix (digits)**, **Add prefix** | Only if the carrier wants numbers in another form |
| **Codecs** | Leave ulaw and alaw |

With **IP** authentication, give the carrier your switch's public IP address. They must allow it before calls work.

Back in the list, look at two columns:

- **Registration** shows **Registered** for a trunk that registers, **IP auth** for a trunk with IP authentication, and **Does not register** for a trunk with a username that has registration switched off.
- **Far end** shows **Avail** and a time in milliseconds when the carrier answers. **Unreachable** means it does not answer. Some carriers do not answer this check even though calls work.

## 2. Make a trunk group

1. Open **Routes > Trunk Groups** and click **New route group**.
2. Enter a **Name** and leave **Order** on **Fixed order**.
3. Click **Create**. The group opens.
4. Under **Add a carrier…**, choose your trunk.
5. Click **Save changes**.

A trunk that is not in a group never gets calls.

## 3. Make a plan and a price

1. Open **Rates > Plans** and click **Create plan**.
2. Enter a **Name** and choose the **Route group** you made. Click **Create**. The plan opens on the tab **Overview**.
3. Open the tab **Selling prices** and click **Add price**.
4. Fill in one price and click **Add price**.

| Field | Example | Meaning |
|---|---|---|
| **Prefix** | `1` | The first digits of the numbers this price is for. Digits only |
| **Destination** | United States and Canada | The name shown on call records |
| **Rate per minute** | `0.02` | What the customer pays |
| **Billing step (seconds)** | 60 | Time is charged in steps of this size |

The longest matching prefix wins. With prices for `1` and `1212`, a call to 12125550123 uses `1212`.

If your price is lower than the carrier's buying price, the carrier is skipped. With only one carrier, the call then fails with **No route**, and the record says that the only carrier was skipped. This only happens when you have entered buying prices. To check a price before you call, use **Price a call** on **Rates > Prefix Rates**.

## 4. Add a customer

1. Open **Clients > Customers** and click **New customer**.
2. Enter a **Name**. Enter an **Email** if they will use the customer portal.
3. Leave **Account type** on **Prepaid**.
4. Choose your plan under **Rate plan**. With **No plan (cannot call)**, their calls are refused.
5. Click **Create customer**. Their page opens.

## 5. Put money on the balance

1. On the customer page, open the tab **Billing**.
2. Under **Add money**, enter an **Amount**, for example `5`.
3. Set **Type**. **Payment** gives an invoice number. **Correction** suits a test.
4. Click **Add to balance**.

A prepaid customer needs enough money for the first charged block of the call. Otherwise the call ends with **No credit**.

## 6. Add a SIP account

1. On the customer page, open the tab **SIP Users** and click **Add SIP account**. You can also use **Clients > SIP Users > New SIP account**.
2. Keep the suggested **Username** and the generated **Password**.
3. Leave **Sign-in** on **Username and password**.
4. Set **Caller ID** to the number your calls should show, for example 12125550100. Many carriers refuse calls without a valid caller ID.
5. Copy the username and password, then click **Create SIP account**.

The phone system knows the new account at once.

## 7. Set up your phone app

Enter these in any SIP phone or app:

| Setting | Value |
|---|---|
| Server, domain or host | Your switch's public IP address, or the name set in **System > Settings > General > SIP address for customers** |
| Port | 5060 |
| Transport | UDP or TCP |
| Username | The SIP account's username |
| Password | The SIP account's password |
| Codecs | G.711 ulaw or alaw (also called PCMU and PCMA) |

The app should say that it is registered.

No phone app at hand? Open **Overview > Web Dialer**, choose the SIP account and wait for **Registered**. Your browser asks for the microphone.

## 8. Make the call

1. Dial the full number with the country code and without any sign in front, for example 12125550123.
2. While it rings, open **Overview > Live Calls**. The call shows **Routing**, then **On trunk**.
3. Answer, and check that both sides can hear each other.
4. Hang up.

## 9. Check the record

1. Open **Reports > CDR**. It shows today's calls.
2. Find your call. **Talk** is how long the call was answered. **Charge** is what the customer paid, with the time rounded up to the billing step.
3. Click the row. You see the price used, the reason if the call failed, and every carrier that was tried with its answer.

The customer's balance is now lower by the charge.

## If it does not work

| What you see | What it means | What to do |
|---|---|---|
| The phone app does not register | Wrong password, wrong address, or your address was blocked after wrong tries | Check the details. Look in **System > Settings > Blocked IPs** and unblock your address |
| The call fails and there is no record | The Any Call key is not accepted, or the customer or the SIP account is not active | Read the red bar, or open **System > Settings > Default provider**. Then check **Status** on the customer and on the SIP account |
| **No route**, "The customer has no rate plan." | No plan on the customer | Choose a plan on the customer |
| **No route**, "No price for this number in the customer's rate plan." | No prefix matches the number | Add a price. Check that you dialled the country code |
| **No credit** | The balance is too low | Add money |
| **Blocked** | A blocking rule stopped the call, or the customer's account has passed its end date | The reason is on the record |
| **Congestion** or **Failed** | A limit on calls was reached, or no carrier completed the call | Open the record and read **Carriers tried** |
| **No route**, "The rate plan has no route group." | The plan does not name a trunk group | Choose one on the plan, tab **Details**, and click **Save details** |
| **No route**, "The route group has no active carriers." | The group is empty, or its trunks are off | Check step 2 |
| The call connects without sound | A network or firewall problem | See [Problems with sound](troubleshooting-audio.md) |

More help: [Problems with calls](troubleshooting-calls.md).

## Next

- [Plans and rates](plans-and-rates.md)
- [Import prices](imports.md)
- [Routing](routing.md)
- [Problems with calls](troubleshooting-calls.md)
