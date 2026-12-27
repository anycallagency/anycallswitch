# Customer portal

The portal is the website your customers use. They see their balance, calls and prices there, add money and manage their lines. This page explains how to open it, every page in it, sign-up, hiding pages and plan changes.

The address is your panel address followed by `/portal`, for example `https://panel.example.com/portal`.

## Give a customer access

The portal is off for each customer until you turn it on.

1. Open the customer under **Clients > Customers**. The customer needs an email.
2. On the tab **Portal access**, click **Turn on and make a password**.
3. Copy the password and send it to the customer with the portal address.

Customers who create their own account on the sign-up page have access at once.

### Sign-in

The customer signs in with their email and portal password. Customers who signed up themselves can also use their username.

- After 5 wrong tries from one internet address, sign-in from there waits 15 minutes. After 20 wrong passwords for one account, from any address, that account waits too.
- A sign-in lasts 12 hours.
- There is no "forgot password" email. The page tells customers to ask you. Make a new password on the tab **Portal access**.
- A suspended customer cannot sign in.

To see the portal as a customer sees it, use **Log in as customer** on the customer's page.

## Portal settings

Open **System > Settings** and choose **Customer portal** on the left. It has five cards.

| Card | What it does |
|---|---|
| **New customer sign-up** | Lets people create their own account |
| **Sections customers see** | Shows or hides portal pages |
| **Customer portal** | What customers may change themselves |
| **Plans customers can see** | Plans offered on **Change Plan** and at sign-up |
| **Plan requests** | Requests that wait for your decision |

## Let people sign up

Sign-up is off by default.

1. Under **New customer sign-up**, switch on **Customers can create an account**.
2. Choose the **Plan for new sign-ups**. With **No plan (staff give one later)** and no other plan to choose from, new customers cannot call until you give them one.
3. Set **Telegram and WhatsApp** to **Required**, **Optional** or **Not asked**. The default is Required.
4. Copy the **Sign-up link** and put it on your website.

The portal sign-in page then also has a **Create account** tab.

What the customer fills in:

| Step | Fields |
|---|---|
| 1 | Username (4 to 32 letters, digits or underscores), email, password (at least 10 characters, different from the email and username), password again |
| 2 | Full name, company, phone, country, Telegram, WhatsApp, and a plan |

The plan list holds your sign-up plan and the plans ticked under **Plans customers can see** that have at least one active price.

The account works at once: active, prepaid and signed in. The customer makes their own SIP account next.

Before you switch sign-up on, note:

- **The email address is not checked.** Nobody has to click a link. Look at new accounts yourself.
- If the plan has a **Starting credit**, or you set a **Signup bonus** on **System > Promotions**, every new account gets this money. A person can sign up more than once with different emails. Keep free money small or at zero.
- One internet address can try 5 times in 15 minutes.
- In many countries you must know who your customers are. Follow the rules that apply to you.

## Hide pages

Under **Sections customers see**, each page has a switch. When it is off, the page leaves the menu and customers cannot open it. Information that other pages also need still shows there. **Dashboard**, **Profile** and **Security** cannot be hidden.

Hide **My SIP Users** if customers should not create or change lines themselves. The dashboard and the Web Dialer still show their lines. It is on by default.

**IVR** and **Voicemail** have their own switches. Hiding **IVR** does not stop IVRs: numbers that already use one keep using it. While **Voicemail** is hidden, messages are still recorded, and only staff can listen to them.

Some pages are also hidden by themselves while the service is off, for example **SMS**, **eSIM** and the AI pages.

The switches apply to all customers. You cannot hide a page for one customer.

## Changing plan

Under **Customer portal**, set **Customers changing their plan**:

| Choice | What happens |
|---|---|
| **They ask, staff approve** (default) | The customer sends a request. You approve or decline it |
| **They switch themselves** | The new plan works at once for new calls |
| **Not allowed** | Customers see their plan but cannot change it |

Then under **Plans customers can see**, tick **Show** for each plan and click **Save plan list**. A plan without an active price is never offered. The customer's own plan is always shown.

Customers can compare prices of all the plans you show, so tick only plans that everybody may see.

### Plan requests

Requests wait under **Plan requests**. **Approve** changes the plan at once. **Decline** can carry a reason that the customer sees. A customer can have one waiting request at a time and can cancel it.

**Customers editing their contact details** decides whether they can change company, phone, address, city, country and VAT number. They can never change their name or email.

## Every portal page

The top bar shows live calls and the balance, a search box, the translate button, colours, and light or dark mode. News from **System > Announcements** appears above the pages.

### Overview and client

| Page | What the customer can do |
|---|---|
| **Dashboard** | See balance, plan, calls and spending for today, this month and all time, recent calls, and warnings such as no funds or no plan |
| **Web Dialer** | Call from the browser. See [Web Dialer](web-dialer.md) |
| **My SIP Users** | Create and manage lines |
| **Live Calls** | See calls in progress, with the SIP user or the IVR and its step. It updates every 5 seconds. They cannot hang up calls here |

**My SIP Users** in detail:

- **Create SIP account** asks for a username, the IP mode, a password, a caller ID and whether the line is on. **Dynamic** means a phone that signs in. **Dedicated IP** means one fixed public address that no other line uses.
- **View details** shows everything needed for a phone: server, port, username, password and caller ID.
- Customers can edit, enable, disable and delete lines and reset the password.
- The number of lines is limited by **Most SIP accounts** on the customer. They cannot raise their calls at once.

### Numbers

| Page | What the customer can do |
|---|---|
| **Buy Number** | Search numbers and buy one. The set-up fee and the first month are charged at once. Numbers that need an identity check are kept for the customer until you approve |
| **My Numbers** | Choose where calls go: a SIP user, an IVR, an IP address or another phone number, with a failover number. Upload identity documents. Give a number back |
| **IVR** | Make voice menus for their numbers, try them with a test call, and upload recordings |
| **Voicemail** | Listen to messages callers left in an IVR, download them, mark them as heard or new, and delete them |

See [Numbers](numbers.md) and [IVR and voicemail](ivr.md).

### Billing

| Page | What the customer can do |
|---|---|
| **Balance** | Add money by card or PayPal, use a voucher or promo code, and see payments |
| **Wallet** | See all money movements except calls, open and print invoices, and export a CSV |
| **Payment Info** | Read your bank or crypto details and report a payment |

To report a bank or crypto payment, the customer:

1. Sends the money first, using the details on **Payment Info**.
2. Clicks **Record a payment** and enters the amount, the method and the reference or transaction ID.
3. Waits for you to approve it under **Billing > Payments**.

They can cancel a waiting report. See [Billing](billing.md#approve-payments).

### AI, SMS and eSIM

| Page | What the customer can do |
|---|---|
| **AI plans**, **AI subscription** | Take an AI plan and see its monthly charges |
| **AI agents**, **Campaigns**, **AI call history** | Set up agents, run call lists, see the calls |
| **SMS** | Send single and bulk messages, read replies, ask for a sender name, see prices |
| **eSIM** | Buy an eSIM and install it with a QR code |

See [AI calling](ai-calling.md), [SMS](sms.md) and [eSIM](esim.md).

### Rates and calls

| Page | What the customer can do |
|---|---|
| **My Plan** | See their plan and the plans you show, with prefixes and prices |
| **Change Plan** | Ask for or switch to another plan |
| **My Rates** | See their own prices, the connection fee and billing steps, and export them |
| **CDR** | See and export their calls with duration and price, and play recordings when there are any |
| **Failed Calls** | See calls that did not connect, with the reason |
| **Blocked Calls** | See calls stopped by a rule |

Customers never see your carriers or your buying prices.

### Support and account

| Page | What the customer can do |
|---|---|
| **Tickets** | Report a problem, add up to 6 example numbers, and answer you. See [Support tickets](#support-tickets) |
| **Profile** | See account details, and change contact details if you allow it |
| **Security** | Change the password, see the browsers that are signed in and sign them out, and connect the Any Call app |
| **Delete account** | Ask you to close the account. You decide on **System > Deletion requests** |

A new password needs at least 10 characters. When the customer changes it here, other browsers are signed out, but apps stay signed in. If a phone is lost, sign it out on **Overview > App users**, or make a new password yourself on the tab **Portal access**. That signs out the apps too.

Some fields say **Not available**, for example the registration status of a line on the dashboard. That does not mean there is a fault.

## Support tickets

A ticket is a conversation with one customer about one problem. Customers open tickets on the portal page **Tickets**. You answer them on **Support > Tickets** in the staff panel.

### What the customer does

1. Opens **Tickets** and clicks **Open a ticket**.
2. Chooses **All calls failing**, **A single number** or **Calls to a destination**.
3. Chooses the **Fault**, for example **Fails to connect**, **One-way audio** or **Billing question**.
4. Enters the numbers they called and when. At least one number is needed, unless all calls fail.
5. Describes the problem in 5 to 1,000 characters and clicks **Create ticket**.

A customer can have 5 open tickets at a time. They can click **Mark as solved** themselves.

### Answer a ticket

1. Open **Support > Tickets**. Tickets with the status **Open** come first, and urgent ones before the others.
2. Click the ticket. The table **Sample numbers** shows the customer's call records for the reported numbers, with the result and the SIP code.
3. Choose who works on it, the priority and the status at the top.
4. Write your answer and click **Send reply**. The customer gets it by email and sees it in the portal.

Tick **Internal note (desk only)** to write something that only staff can see.

| Status | Meaning |
|---|---|
| **Open** | New, or the customer answered |
| **In progress** | You set this while you work on it |
| **Waiting on customer** | You replied. Set by itself |
| **Resolved** | Solved. If the customer writes again, the ticket opens again |
| **Closed** | Finished. The customer must open a new ticket |

To open a ticket for a customer, for example after a phone call, click **New ticket**. Your first message is emailed to the customer.

Click **Settings** on this page for two settings:

| Field | Meaning | Default |
|---|---|---|
| **Support email** | New tickets and customer replies are sent here. It is the same field as on **System > Branding** | Empty |
| **Close solved tickets after (days)** | Closes a resolved ticket that nobody answered. 0 never closes them | 7 |

Emails need a working [mail server](branding-and-mail.md#mail). Telegram can also tell you about new tickets, see [Telegram](branding-and-mail.md#telegram).

## Common problems

| Problem | Reason |
|---|---|
| "I cannot sign in" | The portal is off for the customer, the customer is suspended, or the address is blocked for 15 minutes after wrong tries |
| No way to pay | No payment method is **Shown to customers** |
| **Change Plan** is empty | No plan is ticked under **Plans customers can see**, or the ticked plans have no active price |
| A page is missing | It is off under **Sections customers see**, or its service is off |
| Links in emails go to a wrong address | Set **Portal address** in **System > Settings > General** |

## Next

- [IVR and voicemail](ivr.md)
- [Customers](customers.md)
- [Billing](billing.md)
- [Web Dialer](web-dialer.md)
- [Branding and mail](branding-and-mail.md)
