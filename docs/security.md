# Security

This page explains how to control which calls are allowed, who may use the panel, and how to watch for misuse. Blocking attackers at the network level is on the [Firewall](firewall.md) page.

## Do these first

1. Change the default password at the first sign-in. The [Install guide](install.md) describes it.
2. Give each member of staff their own account with only the rights they need. See [Staff accounts](#staff-accounts-and-roles).
3. Set **Calls at once** and **New calls per second** on every customer. A stolen SIP password then costs less.
4. Keep customers prepaid until you know them.
5. Give prices only for destinations your customers need. A number without a price cannot be called.
6. Open **System > Security Center** and look at the **Checks**.

## Call screening lists

The menu group **Security** has five lists that decide which outgoing calls are allowed. A refused call is not charged and is shown on **Reports > Blocked Calls**.

| List | Compares | Effect when enforced |
|---|---|---|
| **Caller ID Blocklist** | The caller ID | A listed caller ID is refused |
| **Caller ID Allowlist** | The caller ID | Only listed caller IDs may call. The customer's own active numbers count as listed |
| **Calling Number Blocklist** | The start of the called number | Numbers that begin with a listed prefix are refused |
| **NPA-NXX Blocklist** | Area code and exchange of the called number | Listed exchanges are refused |
| **NPA-NXX Allowlist** | Area code and exchange of the called number | Only listed exchanges may be called |

NPA-NXX means the first six digits of a North American number: the area code and the next three digits. For 12125550123 it is 212555.

The switch checks the lists in this order: caller ID blocklist, caller ID allowlist, calling number blocklist, NPA-NXX blocklist, NPA-NXX allowlist. The first refusal ends the call.

The lists work for calls that customers make. They are not used when an incoming call is forwarded to a phone number, or when a customer calls another of their own SIP accounts.

### Fill a list

1. Open the list and click **Create**.
2. Enter the value:

   | List | Value |
   |---|---|
   | Caller ID lists | 3 to 20 digits. The leading 1 of a North American number does not matter |
   | Calling number blocklist | 1 to 20 digits: the start of the number |
   | NPA-NXX lists | Exactly 6 digits, and the country code (default 1) |

3. Add a **Description**, choose a **Group** if you use groups, and save.

For many entries, use **Import CSV**. The first row of the file must name the columns. The file is checked first, and you see a preview before anything is saved.

### Switch a list on: Enforcement

Entries alone do nothing. Each list has an **Enforcement** button.

1. Click **Enforcement**.
2. Choose **Enforced for every customer** or **Not enforced**.
3. Choose what happens **When a call matches**:

   | Choice | Effect |
   |---|---|
   | Refuse the call | The call ends |
   | Present a random toll-free caller ID | The call goes out with a caller ID from the random pool |
   | Present a random local caller ID | The same, with a local number |
   | Present a random caller ID (either type) | The same, with any number of the pool |

4. If one plan or customer needs another rule, click **Add override**.

A rule for a customer wins over a rule for the plan, and the plan wins over the general rule. You can also set the rules of a plan in **Rates > Plans**, on the plan's **Security** tab.

**Warning:** an enforced allowlist without entries matches every call. With **Refuse the call**, nobody can call any more. With one of the random choices, every call goes out with another caller ID. Only the customer's own active numbers still pass the caller ID allowlist. Fill the list first, then enforce it. An enforced NPA-NXX allowlist also matches all calls to countries that are not on it.

You may present only caller IDs that you or your customer have the right to use. Many countries punish false caller IDs. Check your rules before you use random caller IDs.

### Groups

With **Security Groups** you can keep several versions of a list, for example one for each kind of customer.

1. Open the group page of the list, for example **Security Groups > Calling Number Blocklist Groups**, and make a group.
2. Attach it to plans or customers.
3. Put entries into the group with the field **Group**.

The switch then chooses the entries like this:

1. If the customer has active groups, only the entries of these groups count.
2. If not, and the plan has active groups, only the entries of those groups count.
3. If neither has a group, the entries without a group count (**Ungrouped (every customer)**).

So a group **replaces** the ungrouped entries. It does not add to them. If you want the general entries for this customer too, put them into the group.

Two traps:

- Switching a group off switches its entries off as well. If the customer or plan has no other active group, the next step above applies: the plan's groups, or the ungrouped entries.
- Deleting a group makes its entries ungrouped. From then on they count for every customer without a group.

### Random numbers and pools

| Screen | Use |
|---|---|
| **Random Caller ID Pool** | Your numbers for random caller IDs. Each is **Toll-free** or **Local**, and **In pool** or **Excluded** |
| **Caller ID Pools** | Named pools for plans or customers. Each call shows a random number from the pool |

The field **Caller ID pool** on a number decides where it is used. With **Global (random actions)**, the number serves the random choices of the lists. In a named pool, it serves only the plans and customers of that pool.

If both the customer and the plan have a pool, the customer's pool is used. If a pool has no usable number, the call is refused: "Caller ID pool … has no usable number to present."

A pool that is in use cannot be switched off or deleted. Move its plans and customers to another pool first. A pool that still holds numbers cannot be deleted either: move the numbers first.

### Other rules that refuse calls

- **The customer's own number rules**: numbers that this customer may not call, or the only numbers they may call. See [Customers](customers.md).
- **Jurisdiction on the plan**: allows or blocks calls by state. See [Plans and rates](plans-and-rates.md).
- **Account ends on**: the customer's end date.

## Staff accounts and roles

You manage staff on **System > Administrators** or **System > Access control**. Both show the same accounts.

### Add a person

1. Open **System > Administrators**, tab **Staff**, and click **Add staff**.
2. Enter a **Username** (3 to 40 characters), a **Name** and an **Email**.
3. Enter a **First password** of at least 10 characters. The person must change it at the first sign-in.
4. Choose a **Built-in role**, or a **Custom role**.
5. Choose which **Customers** they see: all, or only customers they manage.

| Built-in role | Rights |
|---|---|
| **admin** | Everything |
| **manager** | Everything except staff accounts and backups. Settings can be seen but not changed |
| **support** | Can look, but not change. Sees no passwords and codes. No settings and no staff accounts |

### Make your own role

1. On **System > Administrators**, open **Custom roles**, or use **Add role** on **System > Access control**.
2. For each part of the panel choose **No**, **See** or **Change**.
3. Turn on **Hide prices, carriers and profit** for people who should not see your buying side.

Staff accounts can be managed only by admins, whatever the custom role says. A custom role has no effect on a person whose built-in role is admin. If you delete a role, its people go back to their built-in role.

"Your role can view this but not change it." and "Your role cannot open this." mean that the person needs other rights.

People who may only view a page do not see the passwords, keys and codes on it. They read "Hidden for your role". This covers SIP and trunk passwords, addresses and keys of SMS and eSIM suppliers, voucher codes and eSIM activation codes. Only a role that may change **Settings** can see, make, download or delete backups.

### When somebody leaves

Disable the account the same day. All their sessions end at once. Then check **API keys** and delete keys that this person knew.

### API keys

The tab **API keys** makes keys for other programs. Choose **Read only** or **Read and change**, and enter the addresses that may use the key in **Only from these IPs**. The key is shown once. A key can never manage staff or touch backups, and can only view settings. A **Read only** key does not get stored passwords and codes. See [API](api.md).

## Sign-in protection

These rules are built in:

- After 5 wrong passwords from one address in 15 minutes, that address must wait.
- After 20 wrong passwords for one account in 15 minutes, that account must wait.
- The wait is up to 15 minutes.
- A staff session ends 12 hours after sign-in.
- A new password needs at least 10 characters.
- Changing your password ends your other sessions.

The customer portal limits wrong passwords in the same way.

Two-factor sign-in for staff is not available in this version. Use long passwords and do not use one twice.

## Account Security

| Screen | Shows |
|---|---|
| **Overview** | Today's sign-ups, sign-ins, failed sign-ins, new devices and address changes, and the active sessions. A day is a day in the switch's [time zone](settings.md#time-zone) |
| **Activity Log** | Every sign-in, failed sign-in, sign-out, new device and new address, for staff, customers and app users |
| **Login Devices** | All sessions, with the device and address |

On **Login Devices**, **Logout** ends one session and **All** ends every session of that person. The next click on the other device is refused. You cannot end your own session here: use **Sign out**.

The activity log keeps 180 days.

## Security Center

**System > Security Center** puts the most important things on one page: active bans, failed sign-ins in the last 24 hours, open abuse reports, and a list of **Checks** with a score.

| Check | What to do when it is not fine |
|---|---|
| Default root password changed | Change it now |
| Panel served over HTTPS | See [Panel problems](troubleshooting-panel.md) |
| Brute-force bans (fail2ban) | See [Firewall](firewall.md) |
| API keys limited to known addresses | Add addresses to each key |
| Two-factor sign-in for staff | Not available in this version. It does not count in the score |
| STIR/SHAKEN signing | For information. See [STIR/SHAKEN](stir-shaken.md) |
| Open abuse reports, Pending deletion requests | Work through them |

The card **Failed sign-ins, last 24 hours** shows who tried which names. **Ban** next to an address blocks it from SIP only, not from the panel. Bans and trusted addresses are explained on the [Firewall](firewall.md) page.

## Abuse reports

People who get unwanted calls from your network can report them on a public page: your panel address followed by `/abuse`. Link to it from your website. The form asks what happened, the calling number and details. A picture, recording, PDF or text file up to 2 MB can be attached.

To handle a report:

1. Open **System > Abuse Reports**. The page starts with the open ones.
2. Open the report. If the number belongs to one of your customers, the customer is filled in.
3. Use **Did this call cross our network?** to search your call records. The search starts 7 days before the report and can cover up to 92 days.
4. If the number is not yours, click **Mark not ours**.
5. If it is yours, talk to the customer. If needed, block the number or suspend the customer.
6. Set the **Status** (New, Investigating, Actioned, Not ours, Closed) and write a **Staff note**. The reporter never sees the note.
7. If the reporter left an email address, use **Reply by email**.

Answer quickly. Carriers and authorities may ask what you did, and many countries set a deadline for the answer.

## Deletion requests

A customer can ask to close the account in the portal, under **Account > Delete account**. The portal tells them that they get an answer within 30 days.

1. Open **System > Deletion requests**.
2. Look at the column **What blocks closing it**: money left on the account, numbers still assigned, or unpaid invoices. Settle these first.
3. Choose **Approve** and type `DELETE`, or **Reject** with a reason. The customer sees the reason.

The page lists only requests of customers you may see. **Approve** also needs a role that may change **Customers**.

Approval deletes the customer and cannot be undone. A balance is **not** paid back automatically, and the numbers go back to stock.

| Erased | Stays |
|---|---|
| Name, company, email, phone, address, VAT number, sign-in | Call records with both phone numbers, amounts and times |
| SIP accounts, IVRs, voicemail, contacts, notes, tickets, identity documents, STIR/SHAKEN numbers | Invoices, payments, receipts and transactions with their notes |
| Campaigns: name, message text, audio file, called numbers and names | Campaign results, dates and lengths |
| AI agents and AI calls: name, instructions, phone numbers, summary, transcript | Length and price of each AI call |
| Texts: sender, recipient and message | Date, status and price of each text |
| The name in the switch's own messages, events and audit log | Numbers and eSIMs sold, with their prices, and abuse reports |

What stays shows "Customer #12 (deleted)" instead of the name. Invoices then have no billing details any more, so print them first if your books need them.

Some things you must check yourself:

- Recordings of the customer's calls stay. Delete them on **System > Recordings** if your rules require it.
- Names that you typed into a payment note or a receipt file stay there.
- Your AI provider, text provider, eSIM provider, payment provider and trunks keep their own copies. Delete AI agents and their calls at the AI provider.
- Emails and Telegram messages that were already sent stay in those mailboxes and chats.
- Older backups still hold the old details. Old backups are removed by your [backup schedule](backup.md#daily-backups).

If you deleted the customer earlier, use **Clients > Customers > Deleted > Erase name**. It erases the same things.

Check which privacy rules apply to you.

## Audit log and events

| Screen | Shows |
|---|---|
| **System > Audit Log** | Who changed what, when, and from which address. It shows the newest 300 entries and has a search box |
| **System > System Events** | What the switch itself noticed: disk nearly full, a failed purchase, a certificate that expires. It shows the last 30 days. Events are kept for 90 days |

Look at both when something changed and nobody knows why.

## If an account was stolen

You see many expensive calls, or calls at night to countries your customer never calls.

1. Suspend the customer, or disable the SIP account. New calls stop at once.
2. End the running calls on **Overview > Live Calls** with **Hang up**.
3. Give the SIP account a new password: click **New** next to **Password**.
4. If the customer has a fixed address, let the line sign in from there only: set **Refuse sign-in from** to `0.0.0.0/0` and **Allow sign-in only from** to that address. One field alone is not enough. See [SIP users](sip-users.md#phone-connection).
5. Lower **Calls at once** and **New calls per second**.
6. Remove prices for destinations the customer does not need, or add them to the calling number blocklist.
7. Tell the customer to check the phone system the password was stored on.

## Next

- [Firewall](firewall.md)
- [STIR/SHAKEN](stir-shaken.md)
- [Customers](customers.md)
- [Call records](call-records.md)
