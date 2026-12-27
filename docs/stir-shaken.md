# STIR/SHAKEN

This page explains how to sign your outgoing calls with STIR/SHAKEN: what you must get first, how to set up the key and certificate, and how to check that calls are signed. It also explains the rules of one plan, and how to check the signatures of incoming calls.

## What it is

STIR/SHAKEN is a way to prove who is responsible for a caller ID. The switch adds a digital signature to a call. The receiving network can check the signature and see how sure you are about the caller. Networks in the United States and Canada use it, and some mark or refuse calls without it.

Each signature carries a level, the **attestation**:

| Level | Name | You say |
|---|---|---|
| **A** | Full | I know the customer, and they may use this caller ID |
| **B** | Partial | I know the customer, but I cannot confirm the caller ID |
| **C** | Gateway | I only pass this call on |

Never give A to a number you have not checked. You are responsible for the level you sign. Follow the rules of your country and of the authority that gave you the certificate.

What the switch does and does not do:

- It **signs outgoing calls** on the trunks you choose.
- It **checks the signatures of incoming calls** for the plans you choose. See [Check incoming calls](#check-incoming-calls).
- It can **refuse outgoing calls** whose caller ID you have not registered at level A or B. See [Require A or B](#require-a-or-b).
- It does **not** sign incoming calls that are forwarded to a phone number.
- It does not get a certificate for you.

An unsigned call still goes out. Signing itself never blocks a call. Only the two plan rules **Require A/B attestation** and **Inbound verification** can refuse calls, and both are off until you switch them on.

## Do you need it?

Ask your carrier first. Many carriers sign the calls for you, and then you have nothing to do here. You need your own certificate when your carrier or the rules of your country say that you must sign the calls yourself.

## What you must get from outside

You cannot make these yourself:

1. **Permission to sign.** You must be registered as a voice provider with the authority that runs STIR/SHAKEN in your country, and get a service provider code (SPC). Ask the authority what is needed.
2. **A SHAKEN certificate** from an approved certification authority (STI-CA). It is made for your service provider code and for the public key from your switch. It holds a field named TNAuthList. Networks refuse a certificate without it.

A normal website certificate does not work.

The **Test certificate** in the panel is only for a lab. Real networks do not trust it.

## Set it up

### 1. Make a key

1. Open **STIR/SHAKEN > Private Keys** and click **Generate key**.
2. Give it a **Name**. The first key becomes the live key.
3. Open the **Public key** and copy it. Give it to your certification authority when you order the certificate.

The private part stays on the server in encrypted form and is never shown.

If you already have a key that belongs to your certificate, use **Upload key**: paste it, click **Check**, then **Install**. It must be an ES256 key (elliptic curve P-256) without a passphrase.

### 2. Add the certificate

1. Open **STIR/SHAKEN > Certificates** and click **Add certificate**.
2. Paste the **Certificate (PEM)**: your own certificate first, then the rest of the chain.
3. Leave **Certificate URL (x5u)** empty. The switch then publishes the certificate at an address of your panel, where other networks can fetch it. The panel must be reachable from the internet with a trusted HTTPS certificate. If your authority hosts the file, enter its address.
4. Choose **Stage it for review** or **Activate it now**, and save.

A staged certificate waits in the list. Click **Activate** when you are ready. If it cannot be activated, the list shows the reason:

| Reason | What to do |
|---|---|
| Expired. | Get a new certificate |
| A CA certificate cannot sign calls. | You pasted the certificate of the authority. Put your own first |
| Does not pair with the live signing key. | The certificate was made for another key. Make that key live, or order a certificate for the live key |
| There is no live signing key. | Do step 1 |
| No certificate URL (x5u). | Enter the address with **Change URL**, or set **Portal address** in **System > Settings > General** |

"No TNAuthList: real verifiers refuse a SHAKEN certificate without one. Fine for a lab." means that this is not a real SHAKEN certificate.

### 3. Set the level for each number

Open **STIR/SHAKEN > TN / Attestation** and click **Add number**.

| Field | Meaning |
|---|---|
| **Telephone number** | 8 to 15 digits. For the United States and Canada, 10 digits are enough |
| **Belongs to** | The customer who may use the number, or **This switch (no customer)** |
| **Attestation level** | A Full, B Partial or C Gateway |
| **Certificate** | Leave it on **Inherit the signing profile (recommended)**. An override pins the number to one certificate and does not change when you renew. It works only for calls signed at level A, and only when that certificate belongs to the live key. Otherwise the active certificate is used |
| **Note** | For your own use, for example how you checked the right to use the number |

For many numbers, use **Import** with a CSV file. The columns are `number`, `attestation`, `customer_id` and `note`. Up to 20,000 rows are accepted. In **Attestation level for these numbers**, choose one level for all rows, or **Use the level in each row**. A row without a level then gets A, so fill in that column. In **Numbers already in the table**, choose **Update them** or **Skip them**. Click **Check** first, then **Import**.

How the level of a call is chosen:

- The caller ID is on the list and belongs to the customer who calls, or to **This switch (no customer)**: the level from the list.
- Any other caller ID: the level in **Numbers not registered to the caller**, which is B by default and can be C.
- The plan can lower the level, or leave calls with a low level unsigned. See [Rules for one plan](#rules-for-one-plan).

### 4. Choose the trunks

Open **STIR/SHAKEN > Overview**. The card **Trunks** has one switch for each trunk. Turn on **Signs** for the trunks where the carrier wants signed calls. This switch is only here, not in the form of the trunk.

Ask the carrier first. Some carriers sign themselves and do not want a second signature.

### 5. Switch signing on

On the same page, in **Outbound signing settings**:

| Field | Meaning | Default |
|---|---|---|
| **Sign outbound calls** | The main switch | Off |
| **Numbers not registered to the caller** | The level for other caller IDs: B or C | B |
| **Sign only North American calls** | Signs only when both numbers have 11 digits and begin with 1 | On |
| **Expiry alerts to** | An email address for warnings before the certificate ends | Empty |

Changes work within 30 seconds.

"Add a signing key and certificate before switching signing on." means that there is no live key: do step 1. The switch does not check the certificate here, so make sure that step 2 is done as well.

### 6. Check it

1. Look at the card **Outbound signing** on the overview:

   | State | Meaning |
   |---|---|
   | **LIVE** | Everything is in place and calls are signed |
   | **READY — NOT SIGNING** | Key and certificate are fine, but signing or the trunks are off |
   | **EXPIRED** | The certificate has ended |
   | **INCOMPLETE** | Something is missing. The checks below show what |
   | **MISSING** | No key and certificate yet |

2. Open **STIR/SHAKEN > Identity**. Enter two numbers and a level, and click **Run test**. The switch makes a signature without calling anybody.
3. Make a real call over a signing trunk. It appears under **Recent signing** on the overview.
4. Ask your carrier which level they received.

## Why a call was not signed

If the call is not in **Recent signing** at all, turn on **Sign outbound calls**, and **Signs** for the trunk that took the call. While one of them is off, the switch writes nothing there.

The other calls are in the list with a note. These went out without a signature:

| Note | What to do |
|---|---|
| the rate plan does not sign | Signing is disabled on the **STIR/SHAKEN** tab of the plan. Click **Enable signing** there |
| level … is below the plan's level … | The plan signs only higher levels. Register the caller ID on **TN / Attestation**, or choose a lower level on the plan |
| certificate expired | Add and activate a new certificate |
| not a North American call | Normal for other countries while **Sign only North American calls** is on. For a call inside North America, check that both numbers have 11 digits, and that the call has a caller ID |
| no caller number | The call had no usable caller ID. Set a caller ID on the SIP account. You see this note only when **Sign only North American calls** is off |
| no live signing key | Make a key live on **Private Keys** |
| no active signing certificate | Activate a certificate |

The signing records are kept for 30 days. You can also filter **Reports > Failed Calls** by **Signed** and **Unsigned**.

## Rules for one plan

On **Rates > Plans**, open the plan and the tab **STIR/SHAKEN**. Each change is saved at once and works for new calls. Customers do not see these settings.

| Setting | Choices | Default |
|---|---|---|
| **Outbound signing** | **Disable signing** or **Enable signing** | Enabled |
| The three level buttons | **A — Full**, **B — Partial** or **C — Gateway**: the lowest level that is signed | C, all calls |
| **Highest attestation** | **As worked out (A, B or C)**, **At most B**, or **Always C** | As worked out |
| **Require A/B attestation** | **Enable requirement** or **Disable requirement** | Off |
| **Inbound verification** | **Enable verification** or **Disable verification** | Off |
| **If the check fails** | **Record only**, **Refuse with SIP 403** or **Refuse with SIP 503** | Record only |

The rules count for the plan that a call is priced on. This is the customer's plan, or another plan when the customer dials its tech prefix. The check of incoming calls always follows the customer's own plan.

**Plans of resellers.** A reseller buys on one of your plans and makes plans of its own for its customers. A reseller's plan copies these rules once, when it is created. If you change the rules of the plan that the reseller buys on, the reseller's plans keep the old ones. Open each of them on **Rates > Plans** and change it there.

### Which calls are signed

**SIGNING AVAILABLE** means that the switch is ready to sign. **SIGNING NOT AVAILABLE** lists what is missing, for example a certificate. Your choices on the plan are kept, but no call is signed until that is repaired.

The switch first works out the level of a call, as explained in [Set the level for each number](#3-set-the-level-for-each-number). **Highest attestation** may lower it. Then the button decides:

| Button | What happens |
|---|---|
| **A — Full** | Only calls at level A are signed |
| **B — Partial** | Calls at level A or B are signed. C calls are not signed |
| **C — Gateway** | All calls are signed: A, B or C |

A call that is not signed still goes out.

Use **At most B** or **Always C** for customers whose caller IDs you do not check, for example other phone companies that send you their calls.

The two settings must fit together. With **At most B** you cannot choose **A — Full**, because then no call would be signed. The panel tells you so and keeps the old value.

### Require A or B

With **Require A/B attestation** the plan refuses every outgoing call whose caller ID you have not registered.

- The caller ID must be on **TN / Attestation** at level A or B, and belong to the customer who calls or to **This switch (no customer)**.
- A caller ID that is not on the list counts as C here. This is stricter than signing, where **Numbers not registered to the caller** can give it a B.
- The switch looks at the caller ID that is really sent, also when it comes from a caller ID pool.
- The rule works also when signing is disabled.

It applies to calls from phones, the Web Dialer, transfers, campaigns and the API. It does not apply to calls between a customer's own SIP accounts, to calls to an AI agent, or to incoming calls that are forwarded, because there the caller ID belongs to the outside caller.

A refused call gets SIP code 403, costs nothing and is on **Reports > Blocked Calls** as **Caller ID not at A or B**.

**Register the numbers first.** When no caller ID of the plan is registered at A or B, the panel asks before it switches the rule on, because every call on the plan would be refused.

## Renew the certificate

The switch warns you by email 30, 14, 7, 3 and 1 days before the certificate ends, and every day after that. The warning is also on **System > System Events**. For the email you need an address in **Expiry alerts to** and a working [mail server](branding-and-mail.md#mail).

1. Order the new certificate for the same key, or make a new key first.
2. Add the certificate with **Stage it for review**.
3. If you use a new key, click **Make live** first, then activate the new certificate at once. In between, the old certificate does not fit the new key. If you kept the same key, only activate the certificate.
4. Check the overview. It must show **LIVE**.

When the certificate has ended, calls go out unsigned.

## Check incoming calls

The switch can check the signature of a call before the phone rings. You choose this for each plan. It then works for calls to the numbers of all customers on that plan. For other calls nothing changes.

### Set it up

1. Add the [trusted authorities](#trusted-authorities).
2. On **Rates > Plans**, open the plan and the tab **STIR/SHAKEN**. Under **Inbound verification**, click **Enable verification**.
3. Leave **If the check fails** on **Record only** for some days, and look at the results on **STIR/SHAKEN > Identity Verification**.
4. If you want, choose **Refuse with SIP 403** or **Refuse with SIP 503**. With 403 the call is rejected. With 503 the other network may try another way.

### The results

| Result | Meaning | Can be refused |
|---|---|---|
| **PASS** | The signature is right, and a trusted authority issued the certificate of the signer | No |
| **FAIL** | Something is wrong: the signature does not fit, it is older than 60 seconds, it was made for another caller number, the certificate has expired, or no trusted authority issued it | Yes, if you chose so |
| **NO SIGNATURE** | The call came without a signature | No |
| **NOT JUDGED** | The switch could not decide, for example because the certificate of the signer could not be downloaded, or because there are no trusted authorities | No |

Good to know:

- Many calls have no signature. They are always let through, so this check alone does not stop unwanted calls.
- PASS means that you can find out who signed the call. It does not mean that the caller is honest. Look at the level too: with C, the signer says that they do not know the caller.
- A signature for another called number is only noted, because toll-free and forwarded calls change that number.
- The switch downloads the certificate of the signer from the address in the call. The server must be able to open HTTPS addresses on the internet, on ports 443 and 8443. The certificate is kept for up to one hour, or for a shorter time if that server asks for it. When a kept certificate does not fit a call, the switch asks for a newer one, at most once a minute.
- The switch compares the signed number with the number in the SIP header `P-Asserted-Identity`, if the call has one, and with the caller's number (From). One of them must fit. If the two are different, the details say so.
- The switch does not check whether an authority has taken back (revoked) a certificate. Such a signer can still show **PASS** until the certificate ends.
- The first call from a signer can wait a moment longer before it rings, at most 2.5 seconds.
- A refused call costs nothing. It is on **Reports > Blocked Calls** as **Signature check failed**.
- Your number provider must pass the signature on to you, in the SIP header `Identity`. If all calls show **NO SIGNATURE**, ask them.

After "Signature check failed:" the call record gives the reason:

| Reason | Meaning |
|---|---|
| the signer is not trusted | No authority on your list issued the certificate. Check that your list is complete |
| signed for another caller number | The caller's number was changed after signing, or somebody used the signature of another call |
| not signed within the last 60 seconds | An old signature, or a wrong clock. Check that the time of your server is right |
| the signature is wrong | The signature does not belong to the certificate |
| the certificate has expired or is not valid yet, signed with a CA certificate | The signer uses a certificate that may not sign calls |
| malformed token, wrong algorithm, wrong token type, two different certificate addresses | The signature is not written as the rules say |

**STIR/SHAKEN > Overview** shows how many plans check calls, and the results of the last 24 hours. The results are kept for 90 days. On **Identity Verification**, use **Filters** to see only one source or one result.

### Trusted authorities

A signature shows who signed a call only when you trust the authority that issued the certificate. The switch has no list of its own.

Where to get the list: in the United States, the Policy Administrator (STI-PA) keeps the list of approved certification authorities. Phone companies that are registered there can download it. In other countries, ask the authority that runs STIR/SHAKEN. Do not take certificates from other places: a wrong one lets false signatures pass.

1. Open **STIR/SHAKEN > Identity Verification**. On the card **Trusted authorities**, click **Add**.
2. Paste the **Certificates (PEM)**, one below the other, or choose a file. If the list has another form, take the certificates out of it first.
3. Give a **Name** if you add only one. With several, each gets the name in its certificate.
4. Click **Save**.

You can paste a newer list over the old one. Authorities that are on the list already are left out. If one certificate cannot be used, nothing is saved, and the message says which one.

The list changes from time to time, so look at the original every few months. The switch warns you 30, 7 and 1 days before an authority ends, in the same way as for [your own certificate](#renew-the-certificate). An authority that has ended no longer counts.

**Remove** takes one off the list. Calls signed under it then fail the check. When the list is empty, the switch still checks the signature, but a right one shows as **NOT JUDGED**.

| Message | What to do |
|---|---|
| … is not a CA certificate. Add the certificate of the authority, not one that signs calls. | You pasted the certificate of a phone company. Take the one of the authority |
| … expired on … | Get the current list |
| This contains a private key. Paste only the certificates of the authorities. | You pasted something else |
| This authority is already on the list. | Nothing to do |

## Check a signature by hand

**STIR/SHAKEN > Identity Verification** also checks the Identity header of a call by hand, for example when a carrier says that your signature is wrong.

1. Paste the header.
2. Paste the certificate of the signer if you have it, with the others of its file below it. This page does not download it.
3. Set the **Allowed age**, 60 seconds by default. An old header fails this check, which is normal.
4. Click **Verify**.

The result lists each check: the type of signature, the level, the numbers, the time, and whether the signature fits the certificate. The signer must come from one of your [trusted authorities](#trusted-authorities), as for incoming calls. Here the CA certificates on **STIR/SHAKEN > Certificates** count too, so that you can check a signature made with a test certificate. Without any authority, or without a certificate, a header with no fault shows **Not judged**.

The results are in the list below, with the source **This page**.

## Remove keys

| Action | Effect |
|---|---|
| **Shred** | Deletes one old key that is no longer live |
| **Remove keys** | Switches signing off and deletes all keys. The certificates stay, but cannot sign without their key. Type `REMOVE KEYS` |
| **Remove STIR fully** | Switches signing off and deletes all keys and certificates. Your numbers and trunk choices stay. Type `REMOVE EVERYTHING` |

"This is the live signing key. Switch signing off or make another key live first." protects the key in use. A deleted key cannot be brought back, and its certificate is then useless.

If you think that somebody copied your private key, remove it and tell your certification authority the same day.

## Messages when you add a key or certificate

| Message | Meaning |
|---|---|
| STIR/SHAKEN needs an ES256 key (elliptic curve P-256). This key is a different type. | Make the key in the panel, or make a P-256 key |
| The key is protected with a passphrase. Remove the passphrase first … | Upload the key without a passphrase |
| This key does not match the certificate the switch announces. … | Key and certificate do not belong together |
| No private key found … | You pasted something else, or not all of it |
| This is a private key. Upload keys on the Private Keys page, not here. | You used the certificate page |
| This certificate is already on the list. | Nothing to do |
| The certificate URL must start with https://. | Correct the address |

## Next

- [Security](security.md)
- [Routing](routing.md)
- [Call records](call-records.md)
- [Numbers](numbers.md)
