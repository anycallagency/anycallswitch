# Settings

This page explains every field on **System > Settings**, with its meaning and default. You need the settings permission to change anything.

## How the page works

- The tabs are on the left. The box **Find a setting** searches the tabs General, Calls & records, Email and Telegram.
- For an on/off setting, click the switch. For other settings, click **Change**, enter the value and click **Save**.
- A change applies at once to new calls. Calls in progress keep the old values.
- Every change is written to **System > Audit Log** with the name of the person.
- Saved passwords and keys are never shown again.

Some settings have their own screens: [Branding, mail and announcements](branding-and-mail.md), [Backup](backup.md), SMS settings ([SMS](sms.md)), AI settings ([AI calling](ai-calling.md)) and recording, with the days that voicemail messages are kept (**System > Recordings**, see [Call records](call-records.md#recordings)).

## General

| Field | Meaning | Default |
|---|---|---|
| **Company name** | Shown on invoices, emails and the portal | Any Call Switch |
| **Portal address** | Used in emails and when a customer returns from a payment page. Must start with `https://` or `http://` | Filled in when HTTPS is set up |
| **SIP address for customers** | The SIP server shown to customers | Empty: the server's public IP |
| **Company address** | Printed on invoices. Up to 500 characters | Empty |
| **Invoice number starts with** | The first part of every receipt and credit note number | `INV-` |
| **Next invoice number** | The number the next receipt gets | 1 |
| **Low-balance alert for new customers** | New customers are warned once their balance drops below this amount. You can change it per customer | 1 |
| **Time zone** | The clock the whole switch runs on. See [Time zone](#time-zone) | Not chosen |
| **Currency** | The currency of balances, plans, rates and invoices. See [Currency](#currency) | USD |
| **Google Translate button** | Shows the translate button on the panel, the portal and both sign-in pages. When off, the pages load nothing from Google | On |

Two warnings:

- **SIP address for customers:** use a name only if it points straight at this server. A name behind a web proxy such as Cloudflare does not work for phones.
- **Next invoice number:** do not set it back to a number that you have already used. Many countries have rules for invoice numbers. Ask your accountant.

### Time zone

These follow the time zone you choose:

- "today", "this month" and the days in reports and lists
- the monthly fee of numbers
- the limit of texts per day and the limit of marketing emails per day
- the hour of the daily backup
- the calling hours of campaigns
- the times that staff, customers and resellers see, and the times in emails.

Stored records do not change. After you choose another zone, the reports show the same calls on the days of that zone.

Until you choose one, days are counted in UTC, pages show times in the time zone of each browser, and calling hours follow the server's own clock. The office hours of an IVR have their own time zone in the step.

### Currency

Choose the currency before you add customers. **Amounts are never converted**: when you change USD to EUR, a balance of 10.00 USD becomes 10.00 EUR. The same goes for plans, rates, fees and old records. Customers and resellers whose account is in the old currency change to the new one.

Any Call's own prices for numbers, texts and eSIM are in US dollars. For another currency, enter how much 1 US dollar is in it, for example 0.92 for EUR. The switch turns Any Call's prices into your currency with that rate, then adds your markup. The rate does not change by itself: enter a new one when the exchange rate moves. Prices of numbers that customers already have stay as they are.

Your Any Call account itself stays in US dollars. Check that your card or PayPal account accepts the new currency.

## Default provider

The Any Call API key and everything it loads. It has its own page: [Any Call link](any-call-link.md).

## Calls & records

| Field | Meaning | Default |
|---|---|---|
| **Try the next carrier on these SIP codes** | When a carrier refuses with one of these codes, the call goes to the next trunk in the group. Codes from 300 to 699, with commas between | 403,404,408,480,500,502,503 |
| **Longest call (seconds)** | A call is ended after this time | 7200 (2 hours) |
| **Skip carriers that cost more than the price** | A trunk is not used when its buying price is above the customer's selling price | On |
| **Move call records to the archive after (days)** | Older records move to the archive, which keeps the daily screens fast. 0 means never | 90 |
| **Delete call records after (days)** | Older records are deleted for good, from the archive too. Lines in **Sent messages** of the same age are deleted as well | 365 |

Things to know:

- **Codes.** A code that is not in the list ends the call with that answer. Add 486 if a busy answer should also go to the next carrier.
- **Longest call.** Enter 1 or more. The panel does not accept 0. For a very long limit, enter a large number.
- **Skip carriers.** This works only where you entered buying prices. A trunk without a buying price for the number is not skipped by this setting.
- **Delete call records.** Enter 1 or more. The panel does not accept 0. To keep records for many years, enter a large number, for example 3650 for ten years. Your country may have rules on how long you must or may keep call records. Deleted records cannot be brought back from the panel.

To see archived calls, choose **Archive (older)** in the filters of **Reports > CDR**.

## Alarms

An alarm watches your calls and sends an email or a Telegram message. The switch checks every minute and sends at most one message per alarm in each period.

Click **New alarm**, fill in the fields and click **Add alarm**:

| Field | Meaning | Default |
|---|---|---|
| **Watch** | What to look at, see below | Answer rate below |
| **Level** | The limit, in the unit of the watch | 20 |
| **Period (minutes)** | How far back to look. 5 minutes to 7 days | 60 |
| **Only with at least this many calls** | Prevents alarms from a few calls | 10 |
| **Carrier** | One trunk, or all | All carriers |
| **Email to** | Who gets the email | Empty |
| **Telegram chat ID** | Which chat gets the message | Empty |
| **Status** | On or off | On |

| Watch | Goes off when |
|---|---|
| **Answer rate below** | Fewer than this percent of calls are answered |
| **Average call shorter than** | Answered calls last fewer seconds on average |
| **No calls for the period** | No calls in the period. Calls between a customer's own lines, and calls refused for no credit or by a blocking rule, do not count as calls |
| **Carrier failures above** | More than this percent of tries fail |
| **Carrier balance below** | Your prepaid balance with a carrier is under this amount |
| **Failed staff sign-ins above** | More wrong sign-ins than this. Wrong sign-ins to the customer portal count too |

Click **Check now** on a row to test that alarm. Email alarms need a working mail server, and Telegram alarms need a bot token.

## Email

| Field | Meaning | Default |
|---|---|---|
| **Mail server** | For example `smtp.example.com` | Empty |
| **Port** | 587 for STARTTLS, 465 for TLS | 587 |
| **Security** | STARTTLS, TLS or None | STARTTLS |
| **User**, **Password** | Your account on the mail server. Enter `-` as the password to remove the saved one | Empty |
| **Send from** | The sender, for example `Example Telecom <billing@example.com>` | Empty |

**Send a test email** sends one message with the saved settings.

**Use System > Mail instead.** It can hold several servers and shows the result of each email. Once a server is listed there, the switch sends through that list, and changes to the server fields on this tab have no effect. See [Mail](branding-and-mail.md#mail).

## Telegram

| Field | Meaning |
|---|---|
| **Bot token** | The token that @BotFather gives you when you make a bot |

Add the bot to your group. Then use the group's chat ID in alarms and on customers. **Send a test message** checks it. More options are on **System > Telegram**: see [Telegram](branding-and-mail.md#telegram).

## Email texts

The subject and text of each email, and whether it is sent. The same texts, with preview and older versions, are on **System > Email templates**. See [Email templates](branding-and-mail.md#email-templates).

## Customer portal

### New customer sign-up

| Field | Meaning | Default |
|---|---|---|
| **Customers can create an account** | Adds a **Create account** tab to the portal sign-in page | Off |
| **Plan for new sign-ups** | The plan a new customer gets, with its starting credit | No plan |
| **Telegram and WhatsApp** | Whether the form asks for them: Required, Optional or Not asked | Required |
| **Sign-up link** | The address to share. Works only while sign-up is on | |

Think before you switch this on. Anyone on the internet can then make an account. A starting credit or a **Signup bonus** (**System > Promotions**) is given to each new account, so keep it small or leave it at 0. Without a plan, a new customer cannot call until you give them one.

### Sections customers see

One switch for each portal page, for example Web Dialer, Buy Number, IVR, Voicemail, SMS, eSIM or Tickets. A page that is off leaves the menu, and customers cannot reach it another way. Numbers that already use an IVR keep using it while **IVR** is off. Dashboard, Profile and Security always stay.

### Customer portal: what customers may change

| Field | Choices | Default |
|---|---|---|
| **Customers changing their plan** | They ask and staff approve, they switch themselves, or not allowed | They ask, staff approve |
| **Customers editing their contact details** | Allowed or not | Allowed |

### Plans customers can see

Tick the plans that customers may choose, then click **Save plan list**. A plan without prices is never offered. A customer always sees their own plan.

### Plan requests

Customers who ask for another plan are listed here. Click **Approve** or **Decline**. You can add a reason when you decline.

## Blocked IPs

Addresses that fail2ban has blocked because of wrong passwords, for phones (SIP) and for server access (SSH).

- **Unblock** lets an address in again. Use this when a customer's phone was set up with a wrong password.
- **Block an address** blocks one by hand. You cannot block the address you are using.

Correct the password on the phone before you unblock, or it is blocked again. More in [Firewall](firewall.md).

## Sent messages

The list of emails and Telegram messages the switch sent, with **When**, **By**, **To**, **Subject** and **Result**. When a message failed, the reason is under the result.

## Next

- [Any Call link](any-call-link.md)
- [Branding and mail](branding-and-mail.md)
- [Customer portal](customer-portal.md)
- [Firewall](firewall.md)
