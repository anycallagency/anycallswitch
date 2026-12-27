# The panel

This page explains how to sign in and how to use the menu, lists, filters, export, themes and live figures. It is about the staff panel. Customers have their own [customer portal](customer-portal.md).

## Signing in

Open your panel address in a browser, for example `https://203.0.113.10` or your own domain. Enter your username and password and click **Sign in**.

The first sign-in is described in the [install guide](install.md). You must choose a new password before anything else opens.

- A password needs at least 10 characters.
- When you change your password, your other sessions are signed out.
- A session lasts 12 hours. After that you sign in again.
- After 5 wrong tries from one address, that address must wait 15 minutes.
- After 20 wrong tries on one account, from any addresses, that account must wait 15 minutes.

Lost the root password? Reset it on the server: [Server tools](server-tools.md#reset-the-root-password).

## The menu

The menu is on the left, in groups. Click a group name to fold or unfold it. Your browser remembers this.

You see only the screens your role allows. Staff whose role hides prices do not see costs or the carrier price screens.

On a phone, open the menu with the button in the header.

## The dashboard

**Overview > Dashboard** is the first page after signing in. Its title is **Network Operations**, with a **Switch up** or **Switch down** label.

| Part | What it shows |
|---|---|
| Line at the top | Payments that wait for your approval. Click it to open them |
| Tiles | Customers, SIP accounts, active calls, and the calls, minutes, revenue and margin of today and of this month |
| **Call volume** | Attempts, answered and failed calls for the last hour, 6 hours, 24 hours or 7 days |
| **Top destinations** | Where calls went today |
| **Route health** | The answer rate of each trunk in the last 24 hours |
| **Live call stats** | The most calls at once and the most new calls per second in the last 24 hours |
| **Revenue by customer** | Who called for how much today |
| **Balances at risk** | Customers below zero. **Over limit** means a prepaid customer below zero, or a postpaid customer beyond the credit limit |
| **Customers**, **Recent calls**, **Platform** | Short lists, and the state of Asterisk and the database |

"Today" and "this month" follow the switch's [time zone](settings.md#time-zone) (UTC days until you choose one). Revenue is what calls and number rentals brought in, not the money customers paid you. For that, open **Billing > Transactions**. Cost and margin are hidden from staff whose role hides prices.

## Find a page or a customer

Press `/` or click the search box in the header, then type.

- It lists matching pages. Use the arrow keys and **Enter**, or click one.
- **Search customers for …** opens the customer list with that search.
- **Search calls for …** opens **Reports > CDR**, but does not fill in a filter there.

To find a call by number, open **Reports > CDR** and use the filters **From number** and **To number starts with**.

## The header

| Item | What it does |
|---|---|
| **live** chip | Number of calls in progress. Click it for **Live Calls** |
| Health chip | **Healthy**, **Database down**, **Asterisk down**, **Manager not set** or **Status unavailable** |
| Globe | Translates the page |
| Palette | Changes the colour theme |
| Sun or moon | Switches between light and dark |
| Bell | **Alerts sent**: the last 20 emails and Telegram messages the switch sent, with their result. Needs the settings permission |
| Your name | Change password, light or dark, log out |
| Log out button | Signs you out |

The live and health chips refresh every 10 seconds.

A red bar at the top says **Calls are stopped** when the switch may not carry calls, with the reason and a link to fix it. See [Any Call link](any-call-link.md).

## Open pages as tabs

Pages you visit stay open as tabs under the header, up to 12. Click the x to close one. **Home** always stays. The tabs belong to this browser tab only.

The round phone button opens a small [Web Dialer](web-dialer.md) on any page. A call in it continues while you move between pages.

## Lists

Most screens are a list with the same tools. Not every list has all of them.

| Tool | What it does |
|---|---|
| Search box | Searches this list. The grey text says which fields |
| **Filters** | Opens the filter panel |
| **Columns** | Shows or hides columns. Saved in your browser. **Show all** brings them back |
| **Refresh** | Loads the list again |
| **Export** | Downloads the list as a CSV file |
| **Import** | Adds rows from a CSV file, where offered |
| Page buttons | Move between pages, and choose 25, 50, 100 or 200 rows |

Click a row to open it. The buttons at the end of a row are shortcuts. The **⋯** button holds the rest.

### Filters

1. Click **Filters**.
2. Pick a date range or tick one or more choices. If you tick none, all are shown.
3. Click **Apply**. Nothing changes before that. **Esc** closes the panel without changes.

Active filters show as small labels above the list. Click the x on one to remove it, or **Clear all**.

The filters are kept in the page address. You can reload, go back, or save the page as a bookmark and get the same view.

### Change or delete many rows

1. Tick the boxes at the start of the rows. A bar shows how many are selected.
2. Click **Change selected** to set one field to the same value on all of them, or **Delete selected**.
3. Confirm.

For some deletes you must type a name first. A delete cannot be undone.

### Export

**Export** saves the whole filtered list, not only the page you see, up to 50,000 rows. For more rows, export in parts, for example month by month.

A cell that starts with `=`, `+`, `-` or `@` gets a quote mark in front. This stops a spreadsheet program from running it as a formula. Negative amounts get the quote mark too, so remove it before you add up such a column.

### Import

1. Hold the mouse over **Import** to see the column names. Make a CSV file with these names in the first row.
2. Click **Import** and choose the file. The import starts at once, without a question first.
3. Read the result. If rows were skipped, the window **Import finished with problems** lists up to 200 of them with the reason. Fix those rows and import them again.

Large price files have their own screens: [Imports](imports.md).

## Forms

A star marks a field you must fill in. Errors appear in red at the top of the form, and nothing is saved until they are fixed. **Cancel** or **Esc** closes a form without saving.

Some secrets, such as a new API key, are shown one time only, with a **Copy** button. Save them at once.

## Numbers, money and times

- Phone numbers are shown as digits only, for example 12125550123.
- Lists show times in the switch's [time zone](settings.md#time-zone). Until you choose one, they show times in your browser's time zone.
- **Not available** on a figure means the value could not be read. It does not mean zero.

## Live figures

| Screen | Refresh |
|---|---|
| **Overview > Live Calls** | Every 3 seconds |
| **Active calls** on the dashboard | Every 5 seconds |
| **System > System Health** | Every 10 seconds |

The other figures on the dashboard are read when you open it.

**Live Calls** shows each call with caller, destination, customer, trunk, price, duration and limit. With the right permission you can:

- click **Hang up** to end a call for both sides;
- click **Listen**, choose a SIP account and let its phone ring. The people on the call are not told. In many countries listening without consent is not allowed. Check your law first.

**System Health** checks the database, Asterisk, disk, memory, load, backups, carrier balances and carriers that fail often.

## Themes

Choose **Amber Minimal** (the default), **Ocean Blue**, **Emerald** or **Rose**, in light or dark. The choice is saved in your browser and changes nothing for other people. Your own logo and colour are set in [Branding](branding-and-mail.md#branding).

## Translate

Click the globe and choose a language. The page is translated by Google Translate.

- Nothing is loaded from Google until you open the translate menu or pick a language.
- After that, the text of the pages you open is sent to Google. Keep this in mind for private data.
- **Show original (English)** turns it off again.
- To remove the button for everyone, switch off **Google Translate button** in **System > Settings > General**.

## News from Any Call

A small window, **Any Call news**, can open by itself when there is something new. The round bell button at the bottom of the page opens it again. See [Any Call link](any-call-link.md#news).

## Staff accounts

Open **System > Administrators** to add people. Give each person their own account.

| Role | What it may do |
|---|---|
| Admin | Everything |
| Manager | Everything except staff. Settings can be read but not changed |
| Support | Look only, without staff and settings |

On the tab **Custom roles** you set each area yourself and can hide prices. The tab **API keys** is explained in [API](api.md).

## Next

- [First call](first-call.md)
- [Settings](settings.md)
- [Panel problems](troubleshooting-panel.md)
- [Module overview](module-overview.md)
