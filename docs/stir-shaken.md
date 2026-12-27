# STIR/SHAKEN

This page explains how to sign your outgoing calls with STIR/SHAKEN: what you must get first, how to set up the key and certificate, and how to check that calls are signed.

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
- It does **not** check signatures on incoming calls. The **STIR/SHAKEN > Overview** page shows this as "OFF — NOT BUILT".
- It does **not** sign incoming calls that are forwarded to a phone number.
- It does not get a certificate for you.

An unsigned call still goes out. Signing never blocks a call.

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
- The plan can lower the level. See [Rules for one plan](#rules-for-one-plan).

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
| the rate plan does not sign | The plan has **Off for this plan** on its **STIR/SHAKEN** tab |
| certificate expired | Add and activate a new certificate |
| not a North American call | Normal for other countries while **Sign only North American calls** is on. For a call inside North America, check that both numbers have 11 digits, and that the call has a caller ID |
| no caller number | The call had no usable caller ID. Set a caller ID on the SIP account. You see this note only when **Sign only North American calls** is off |
| no live signing key | Make a key live on **Private Keys** |
| no active signing certificate | Activate a certificate |

The signing records are kept for 30 days. You can also filter **Reports > Failed Calls** by **Signed** and **Unsigned**.

## Rules for one plan

On **Rates > Plans**, open the plan and the tab **STIR/SHAKEN**:

| Field | Choices |
|---|---|
| **Signing** | **Use the switch setting**, or **Off for this plan** |
| **Highest attestation** | **As worked out (A, B or C)**, **At most B**, or **Always C** |

Use **At most B** or **Always C** for customers whose caller IDs you do not check, for example other phone companies that send you their calls.

## Renew the certificate

The switch warns you by email 30, 14, 7, 3 and 1 days before the certificate ends, and every day after that. The warning is also on **System > System Events**. For the email you need an address in **Expiry alerts to** and a working [mail server](branding-and-mail.md#mail).

1. Order the new certificate for the same key, or make a new key first.
2. Add the certificate with **Stage it for review**.
3. If you use a new key, click **Make live** first, then activate the new certificate at once. In between, the old certificate does not fit the new key. If you kept the same key, only activate the certificate.
4. Check the overview. It must show **LIVE**.

When the certificate has ended, calls go out unsigned.

## Check a signature you received

**STIR/SHAKEN > Identity Verification** checks the Identity header of a call by hand, for example when a carrier says that your signature is wrong.

1. Paste the header.
2. Paste the certificate of the signer if you have it. The switch does not download it.
3. Set the **Allowed age**, 60 seconds by default. An old header fails this check, which is normal.
4. Click **Verify**.

The result lists each check: the type of signature, the level, the numbers, the time, and whether the signature fits the certificate. The results are kept for 90 days.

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
