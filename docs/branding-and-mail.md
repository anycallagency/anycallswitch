# Branding, mail and announcements

This page covers the screens that shape how your company looks and speaks to customers: Branding, Mail, Email templates, Announcements, Promotions, Lead Promo Email and Telegram. All are in the **System** menu.

## Branding

Open **System > Branding**. Fill in the fields and click **Save changes**.

| Field | Meaning |
|---|---|
| **Company name** | Shown on the panel, the portal, invoices and emails. Required. Keep it under 120 characters |
| **Browser / page title** | The text in the browser tab. Optional, up to 160 characters |
| **Accent colour** | The colour of buttons and highlights, as a code such as `#1f6feb`. Empty means the default amber |
| **Support email** | Shown to customers in the portal. New support tickets are also sent here |

### Logo and favicon

| Picture | Best size | Largest file |
|---|---|---|
| **Logo** | Square, 256 × 256 pixels. At least 64 × 64 | 1 MB |
| **Favicon** (the small picture in the browser tab) | 64 × 64 pixels | 256 KB |

PNG, JPEG, GIF and WEBP are accepted. A favicon can also be an ICO file. SVG files are refused.

1. Choose a file.
2. Click **Upload this file**.
3. If you do not see it at once, reload the page.

**Remove** brings back the default picture.

People can choose a colour theme for themselves. Someone who picked another theme than **Amber Minimal** sees that theme's colour, not yours.

## Mail

The switch sends receipts, low-balance warnings, portal invitations, ticket replies and alarms by email. It needs a mail server (SMTP) from your mail provider. Without a server and a sender address, no email is sent.

### Set it up

1. Open **System > Mail** and click **Add SMTP server**.
2. Fill in the fields and save.
3. Click **Test connection**. This signs in to the server and sends nothing.
4. Under **Sender**, fill in **From address**, **From name** and, if you want, **Reply-to**. Click **Save settings**.
5. Use **Send a test email** and check that it arrives, also in the spam folder.

| Field | Meaning | Default |
|---|---|---|
| **Label** | A name for you | |
| **Host** | For example `smtp.example.com` | |
| **Port** | 587 for STARTTLS, 465 for TLS | 587 |
| **Encryption** | STARTTLS, TLS or None | STARTTLS |
| **Username**, **Password** | Your account on the mail server. Enter `-` as the password to remove the saved one | |
| **Enabled** | Off keeps the server in the list without using it | Yes |
| **Use for promo mail** | Lead promo emails go only through servers marked here | Yes |
| **Promo emails per day** | Limit for promo emails on this server. 0 means no limit | 0 |

### Several servers

You can add up to 10 servers. The first enabled one is marked **PRIMARY**. Change the order with the arrows. With **Automatic failover** on (the default), the next server is tried when one fails.

### Recent mail

The page lists the last 100 emails with their result and shows how many were sent and failed in 24 hours. **Export** saves the list.

| Problem | What to check |
|---|---|
| Test connection fails | Host, port and encryption must belong together. Some hosting providers block outgoing mail ports |
| Sign-in refused | Many mail providers want an app password instead of your normal one |
| Emails land in spam | Use a **From address** on your own domain, and set SPF and DKIM the way your mail provider describes |

## Email templates

Open **System > Email templates** to change the texts. All emails are plain text. A few emails have a fixed text and are not in the list, for example the result of an identity check.

| Template | Sent when | Fields you can use |
|---|---|---|
| **Payment receipt** | A payment or a voucher adds money to a balance. Not for corrections, refunds or bonuses | `{name}` `{amount}` `{balance}` `{company}` `{portal_url}` |
| **Low balance** | A balance drops below the customer's alert | `{name}` `{balance}` `{company}` `{portal_url}` |
| **Portal welcome** | You email a customer their portal access. The password is not in it | `{name}` `{company}` `{portal_url}` |
| **Alarm** | An alarm goes off | `{alarm}` `{value}` `{time}` `{company}` |
| **Ticket reply** | Staff answer a ticket | `{name}` `{ref}` `{subject}` `{message}` `{company}` `{portal_url}` |
| **Ticket solved or closed** | A ticket is solved or closed | `{name}` `{ref}` `{subject}` `{status}` `{company}` `{portal_url}` |
| **New ticket or reply** | A customer writes. Goes to your support email | `{event}` `{ref}` `{name}` `{subject}` `{fault}` `{priority}` `{message}` `{company}` |
| **Lead introduction** | You send a lead promo email | `{name}` `{lead_company}` `{company}` `{portal_url}` `{unsubscribe}` |

To change one:

1. Open the template.
2. Edit **Subject** (up to 200 characters) and **Message** (up to 10,000). Type the fields exactly as shown, with the brackets. The switch fills them in. A field that does not belong to the template is refused.
3. Click **Preview** to see it with example data, or **Send test**.
4. Click **Save**.

Untick **Send this email** and click **Save** to stop that email completely.

**Revisions** keeps the last 20 earlier versions. Click **Restore** to go back to one. **Restore default text** puts the original text in the editor, and you still have to click **Save**. **Reset to default** brings the original back at once.

**New promo template** makes an extra text for lead emails.

## Announcements

An announcement is a card at the top of the customer portal, for example for maintenance or a new price.

1. Open **System > Announcements**.
2. Fill in the fields.
3. Click **Post announcement**.

| Field | Meaning |
|---|---|
| **Title** | Up to 120 characters |
| **Message** | Up to 4,000 characters |
| **Button link**, **Button label** | An optional button. The link must start with `https://` or `http://` |
| **Style** | News, Good news or Warning |
| **Picture** | Optional, up to 1 MB |
| **Show from (optional)**, **Hide after (optional)** | Optional start and end, in the switch's [time zone](settings.md#time-zone) (your local time until you choose one) |
| **Pin to top** | Keeps it above the others |
| **Active** | Off hides it |

The list shows whether each one is Active, Scheduled, Ended or Off, and how many customers have read it. A customer closes an announcement with **Got it**, and then it does not come back for them.

## Promotions

### Promo codes

A promo code adds bonus credit to a customer's balance. Customers enter it in the portal, on the page **Balance**, under **Voucher or promo code**.

1. Open **System > Promotions** and click **New promo code**.
2. Fill in the fields and click **Make code**.
3. Copy the code and send it to your customers.

| Field | Meaning |
|---|---|
| **Code** | 3 to 32 letters, digits, dashes or underscores. It cannot be changed later |
| **Label** | A note for you |
| **Bonus credit** | The amount each customer gets, up to 1,000 |
| **Uses allowed** | How many customers may use it. 0 means no limit |
| **Expires on** | The last day. Empty means no end |
| **Active** | Off: customers are told that the code is not valid |

Each customer can use a code once. Click **Customers** on a row to see who used it.

To stop a code, set **Active** to off instead of deleting it. A delete also removes the list of who used it. Customers keep the credit they already got.

A code with no limit and no end date can cost you a lot if it spreads on the internet. Set both.

### Signup bonus

**Signup bonus** is credit for every new customer, paid once, up to 1,000. 0 means off. It goes to active customers who were created after you switched it on, including those who sign up by themselves. It is added within about a minute.

## Lead Promo Email

This sends an introduction email to companies that are not customers yet.

**Follow the law.** In many countries you may send such emails only with permission. Send only to people you may contact, and use honest sender details. You are responsible for what you send. A bad list can also get your mail server blocked.

You need a working mail server marked **Use for promo mail**, and a **Portal address** in [Settings](settings.md).

### Send

1. Open **System > Lead Promo Email**, tab **Send**.
2. Choose the people: **Saved leads**, **Paste** a list, or **Upload file** (CSV or text, up to 2 MB).
3. Choose the template and the **Sign-up URL**. The URL must start with `https://`. If it is empty, your portal address is used.
4. Check which mail servers are used and their daily limits.
5. Start with a few addresses, look at the result, then send the rest.

| Setting | Meaning |
|---|---|
| **At most** | How many saved leads to take. 200 by default. Do not enter more than 5,000 |
| **Send delay (ms)** | Waiting time between emails, 0 to 60,000 milliseconds |
| **Pause**, **Resume** | Stops and continues the queue |

The switch sends up to 30 emails a minute.

### Unsubscribe

Every email contains an unsubscribe link. If your text has none, it is added at the end. People who unsubscribe never get a lead email again, even if you import them again.

On the tab **Do not mail** you can add addresses yourself. You can remove those again, but not people who unsubscribed themselves.

The tab **History** shows what was sent, and **Leads** holds your saved contacts.

## Telegram

The switch can send alerts to a Telegram chat. It only sends: it does not read messages or take commands.

1. In Telegram, open @BotFather and make a new bot. Copy its token.
2. Add the bot to your group, or start a chat with it.
3. Open **System > Telegram** and paste the token in **Bot token**.
4. Enter the **Admin chat ID**: the number of the chat, or `@channelname`. The number of a group starts with a minus sign.
5. Click **Save**, then **Check the token** and **Send a test message**.
6. Switch on the alerts you want. Each switch is saved at once.

| Alert | Sent when | Default |
|---|---|---|
| **Announce new customers** | A customer is created or signs up | Off |
| **Support tickets** | A customer opens or answers a ticket | Off |
| **Critical system events** | A critical event is logged, for example when the disk is nearly full | Off |

Call alarms have their own chat ID: see [Alarms](settings.md#alarms). Enter `-` as the token to remove it. Keep the token private, because anyone who has it can write as your bot.

## Next

- [Settings](settings.md)
- [Customer portal](customer-portal.md)
- [Billing](billing.md)
- [Any Call link](any-call-link.md)
