# Web Dialer

The Web Dialer makes calls from a browser, with no phone or extra software. This page covers the dialer for staff and for customers, and the Any Call apps with the page **Overview > App users**.

## What you need

- A computer or phone with a microphone and a current browser.
- The panel or portal opened over `https://`. Browsers do not give access to the microphone otherwise. The installer sets this up, see [Install guide](install.md).
- An active SIP account of an active customer. Its username may be up to 36 characters long. Longer names work in phones but not in the Web Dialer.

## Where to find it

| Who | Where |
|---|---|
| Staff | **Overview > Web Dialer**, or the round phone button on every page |
| Customers | Portal, **Client > Web Dialer**, or the round phone button |

The phone button opens a small dialer. A call goes on while you move between pages in the same browser tab. **Open full dialer** opens the full page. The small dialer has no plan card and no list of recent calls. While a call is up in it, the full page asks you to finish that call first. Reloading or closing the tab ends the call.

## Make a call

1. Open the dialer and choose the SIP account.
2. Click **Allow microphone** if the dialer shows it, and allow the microphone when the browser asks.
3. Wait until the status is **Registered**.
4. Type the full number with country code, digits only, for example 12125550123. Or use the keypad.
5. Click **Call**.
6. Click **End call** when you are done. While it still rings, the button is called **Cancel**.

The call is a normal call of that SIP account. It is charged to the customer, uses the customer's plan, and counts for all limits. This is also true when a staff member calls: **you spend the customer's money**. For tests, make a customer of your own.

### During a call

| Button | What it does |
|---|---|
| **Mute** | The other side does not hear you |
| **Hold**, **Resume** | Pauses the call. Works once the call is answered |
| **Transfer** | Type a number or extension and click **Transfer call** |
| Keypad | Sends key presses, for menus such as "press 1" |

The field **They pressed** shows keys the other person presses.

**Recent calls** lists earlier calls. Click one to put its number in the box.

## The three cards

### SIP account

Search and choose the line. Only active lines of active customers are listed. The status is **Registered**, **Connecting…**, **Not registered** or **Offline**.

The browser has its own connection to the line with its own password. The line's SIP password is not sent to the browser, and a desk phone on the same line stays registered. **Reconnect** makes a new password for the browser connection and signs in again. Use it when the status stays on **Not registered**.

The dialer is for making calls. An incoming call to a number rings the phone registered on the SIP account, not the browser.

### Plan

Shows the plan that prices the call.

- **Staff** with the right to edit customers can change it here. This changes the plan of the whole customer, for all of their lines, at once. It is not only for the next call.
- **Customers** can change it only as far as you allow. See [Customer portal](customer-portal.md#changing-plan).

The plan cannot be changed during a call.

### Caller ID

Type 2 to 20 digits and click **Save**. The number is saved on the SIP account, so phones on this line use it too. With an empty field, the call uses the first number on the customer's **Caller IDs** list. If that list is empty too, no caller ID is chosen, and many carriers refuse such calls. So set one.

The switch **Hide** asks for the caller ID to be hidden. It is remembered in this browser only.

The customer's **Caller IDs** list still applies: a number that is not on it is replaced. Use only numbers you have the right to use, and follow the rules of the countries you call.

## Messages and what to do

| Message | Meaning | What to do |
|---|---|---|
| **Secure connection required.** | The page is not open over `https://` | Open the `https://` address |
| **Microphone blocked.** | The browser denies the microphone | Allow the microphone in the browser's site settings, then click **Try again** |
| "The phone system refused the call." | There is not enough money, or a rule blocks the call | Check the balance, then look at **Reports > Blocked Calls** |
| "That number was not found." | The switch has no price or no trunk for this number, or the number is wrong | Check the number, the rate plan's price, and its trunk group |
| "No route to that number right now." | A limit of calls at once or new calls per second is reached, or no carrier completed the call | Check the limits and the trunks |
| "Nobody answered.", "The line is busy." | The called person did not answer or is talking | Try later |
| "The phone system could not agree on audio with this browser." | No common sound format | Try another current browser |

The exact reason of a failed call is on its record, see [Call records](call-records.md).

If the status never becomes **Registered**, click **Reconnect** once. If it still fails for everybody, look at [Panel problems](troubleshooting-panel.md).

If the call connects but there is no sound, see [Problems with sound](troubleshooting-audio.md).

## Server settings

**AI > AI Setup** has a section **Web Dialer and call events**. Leave its fields empty on a normal installation: browsers then connect through the panel's own address.

| Field | When you need it |
|---|---|
| **Browser WebSocket address** | Only when browsers must connect through another address |
| **Asterisk WebSocket address** | Only when the phone system does not run in its normal place |
| **STUN / TURN servers** | When users in strict office networks connect but have no sound. You need your own server for this. See [Problems with sound](troubleshooting-audio.md#connected-but-no-sound-in-the-browser) |
| **Address Asterisk reports call events to** | Only when the phone system does not run in its normal place |

## Any Call apps

Customers can use the Any Call app instead of the browser. The app signs in to your switch, not to an account at Any Call.

App support depends on the version of the app. The Android app can sign in to a switch from version 0.2.8, and the Windows app from version 1.0.4. The iPhone app cannot do it yet. If your app shows no place for the server address, use a normal softphone, see [SIP users](sip-users.md#connection-details).

### Sign in

1. The customer opens the portal, page **Account > Security**, card **Use the Any Call app**.
2. They scan the QR code with the app, or type the **Server address** by hand.
3. They sign in with their portal **email** and portal password. The username does not work here.

The portal must be on for this customer, and the customer must be active. A sign-in lasts 90 days.

If the address in the card is wrong, set **System > Settings > General > Portal address**.

### What the app can offer

The switch gives the app the balance, calls, live calls, rates, plan, numbers and caller ID, and the customer's lines that use password sign-in. Lines with IP sign-in are not offered. SMS and eSIM are offered only when you have switched them on. AI is offered when customers may use AI agents and at least one AI plan is enabled. To add money, the customer uses the portal in a browser.

### App users

**Overview > App users** lists the customers who signed in with an app.

- The tiles show, for each platform, how many are signed in and how many were active in the last 7 days.
- Search by name or email, or filter by app platform and by **Signed in**.
- Each row shows the app version, devices, last seen, calling plan and balance. **Subscription** always says "Not available".

To sign out a lost phone:

1. Click the customer.
2. Click **Sign out** on the device, or **Sign out all devices**.
3. If the password may be known to someone else, also make a new portal password. This signs out every device too.

## Next

- [SIP users](sip-users.md)
- [Customer portal](customer-portal.md)
- [Problems with sound](troubleshooting-audio.md)
- [Call records](call-records.md)
