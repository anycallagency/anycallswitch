# Panel problems

This page helps when the panel does not open, you cannot sign in, a page does not save, mail is not sent, the Any Call key is refused, or a service does not run.

## The panel does not open

| What you see | What to do |
|---|---|
| The browser finds no server, or waits a long time | Check the address. Use `https://`. Check that the server runs, and that ports 80 and 443 are open at your hosting company |
| A certificate warning | See the next section |
| A page from the web server with **502** | The web server runs, but the switch does not. See [Services](#a-service-does-not-run) |
| "Request failed (502)." in the panel | The same. After an update or restart, wait half a minute and try again |
| It works on another network | Your address may be blocked by a firewall. See [Firewall](firewall.md) |

## Certificate warning

The browser says that the connection is not private. The switch then uses a temporary certificate of its own, because it could not get a trusted one yet.

1. Port 80 must reach the server from the internet. Check your hosting company's firewall too. The certificate check needs this port, also when you never use it yourself.
2. If you use a name, it must point at the server's IP address. A name that you changed a moment ago can need some hours.
3. Then run on the server:

   ```bash
   sudo anycall-switch-https renew
   ```

4. Did you install the switch several times on this address? Let's Encrypt gives at most 5 certificates a week for one address. `/etc/anycall-switch/tls/last.log` then says "too many certificates" and when a new one is possible. Just wait: the switch gets it by itself.
5. If it still fails, read what the command shows on the screen. The reason is there.

The switch tries again by itself every hour. To see the result of these tries:

```bash
journalctl -u anycall-switch-cert -n 40 --no-pager
```

If the warning says that the name does not match, you opened the panel with another name than the one in the certificate. Use the right name, or set the new one:

```bash
sudo anycall-switch-https panel.example.com
```

A certificate for an IP address is valid for only about 6 days and is renewed by itself. If port 80 is closed later, the warning comes back within days.

| Message of the command | Meaning |
|---|---|
| Run as root (sudo). | Put `sudo` in front |
| Any Call Switch is not installed here yet. Run install.sh first. | Wrong server, or the installation did not finish |
| HTTPS is not set up yet. Run: sudo anycall-switch-https | Run that command, without `renew` |
| Not an IP address or a host name: … | Give the name only, without `https://` and slashes |
| Another certificate request is still running. | Wait some minutes |
| nginx did not start. See: journalctl -u nginx | Another program may use port 80 or 443 |

## You cannot sign in

| Message | What to do |
|---|---|
| Wrong username or password. | Check the keyboard language and Caps Lock. A disabled account also cannot sign in |
| Too many failed sign-ins. Wait 15 minutes and try again. | 5 wrong passwords came from your address. Colleagues in your office share this address |
| Too many wrong passwords for this account. Wait 15 minutes and try again. | 20 wrong passwords for this account in 15 minutes, maybe from somebody else. Look at **Account Security > Activity Log** afterwards |
| Your session ended. Please sign in again. | Normal after 12 hours, or somebody ended the session, or the password was changed |
| Change your password first. | Set your own password. It needs at least 10 characters |
| Use at least 10 characters for the new password. | Choose a longer one |
| Choose a password different from the current one. | Choose a new one |
| Your current password is not right. | Type the old password again |

**You forgot your password.** Another admin can set a new one on **System > Administrators**.

**Nobody can sign in as admin.** On the server, set the password of `root` back to the default:

```bash
sudo -u anycall anycall-switch reset-password
```

Then sign in as described in the [Install guide](install.md) and choose a new password at once.

**A customer cannot sign in to the portal.** The message "Wrong email, username or password." also appears when portal access is off, when the customer is not active, or when no portal password was set. Open the customer on **Clients > Customers** and check these three things.

## You do not see a page

| What you see | Reason |
|---|---|
| A menu item is missing | Your role does not include it. Some pages are also hidden when your role hides prices |
| Your role cannot open this. | Ask an admin to change your role |
| Your role can view this but not change it. | The same |
| Hidden for your role | You may look at this page but not change it, so passwords, keys and codes are not shown. Ask an admin if you need them |
| This API key cannot be used from your address. | The key has a list of allowed addresses |

Admins change roles on **System > Access control**. See [Security](security.md).

After an update, reload the page once with Ctrl+F5 (Cmd+Shift+R on a Mac) if something looks strange.

## A page does not save

The reason is in the red bar of the form, or in a short message at the edge of the screen. What you typed stays in the form.

| Message | What to do |
|---|---|
| … is required | Fill in this field |
| … must be a whole number | No decimals and no letters |
| … cannot be negative | Use 0 or more |
| … must be an amount like 0.0125 | Use a dot, no comma and no currency sign |
| … must be digits only. | Remove spaces and signs |
| … must be a positive whole number. | Enter 1 or more. 0 is not accepted here |
| … must be 0 (off) or a positive whole number. | No negative numbers |
| That already exists. Use a different name, number or prefix. | Search the list for the old entry |
| This is still in use. Remove what uses it first. | For example a plan that still has customers |
| A linked item does not exist. | Somebody deleted it in the meantime. Reload the page and choose again |
| A value is too long. | Shorten it |
| Username must be 3 to 40 letters, digits, dots, dashes or underscores. | Change the username |
| Use at least 8 characters for the SIP password. | Click **New** for a strong one |
| This customer may have at most … SIP accounts. | Raise **Most SIP accounts** on the customer |
| Another customer already uses this email… | Use another address |
| SIP codes must be numbers between 300 and 699, separated by commas. | Correct the list |
| Enter a valid IP address. | One address, no name |
| Something went wrong on the server. The details are in the server log. | See [Where the logs are](#where-the-logs-are) |

If every page says "Something went wrong on the server.", the database may be down or the disk full. See below.

## Mail is not sent

1. Open **System > Mail**. There must be a server that is **Enabled**, and a **From address**. Without both, the switch sends nothing.
2. Click **Test connection** on the server. It signs in and sends nothing.
3. Use **Send a test email** and look at **Recent mail**. A failed message shows the error.
4. Check that the text is switched on. A template that is off on **System > Email templates** is never sent.

| Message | What to do |
|---|---|
| email is not set up: … | Add a server and a **From address** on **System > Mail** |
| … accepted the connection and the sign-in. | The server is fine. If mail does not arrive, check the sender address and the spam folder |
| … did not accept the connection: … | The rest of the text is the reason: a wrong host, port, username or password |
| the mail server does not offer STARTTLS | Choose TLS with port 465, or ask your mail provider |
| The mail server must be a host name or IP address, like smtp.example.com. | Remove `smtp://`, the port and slashes |
| The port must be a number from 1 to 65535. | Correct the port |
| bad address …, bad sender address … | The recipient or sender is not a valid email address |

More hints:

- A connection that times out often means that your hosting company blocks outgoing mail ports. Ask them, or use port 587.
- Large mail providers often want a special "app password" instead of your normal one.
- If mail lands in spam, set up SPF and DKIM for your domain at your mail provider.

## Telegram messages do not arrive

| Message | What to do |
|---|---|
| Telegram is not set up: add the bot token in Settings | Enter the token on **System > Telegram** |
| Telegram refused the token: … | Copy the token again from @BotFather |
| Telegram refused the message (…): … | The bot is not in the group, or the chat ID is wrong. A person must write to the bot first |
| could not reach Telegram | The server has no way to Telegram. Try again later |
| Enter a Telegram chat ID (digits, may start with -). | Use the number, not the name of the chat |

## The Any Call key is refused

You enter the key on **System > Settings > Default provider**.

| Message | What to do |
|---|---|
| Paste the Any Call API key (it starts with ack_). | The box is empty, or you pasted something else |
| Any Call did not accept this key. Make a key with write access in your Any Call portal (API keys) and paste it here. | Make a new key with **Full access**. Copy the whole key |
| Any Call could not check the key: … | The server cannot reach Any Call. Check its internet connection and DNS |
| A sync is already running. Wait for it to finish. | Wait some minutes |

A red bar with **Calls are stopped.** at the top of the panel means that there is no accepted key. The bar tells the reason. See [Problems with calls](troubleshooting-calls.md) and [Any Call link](any-call-link.md).

Also check the clock of the server with `timedatectl`. A wrong clock can break the key check and certificates.

## System Health

**System > System Health** checks the switch every 10 seconds. **Look at this** is a warning. **Problem** needs action.

| Check | Problem | What to do |
|---|---|---|
| **Database** | It does not answer | Look at the service `mariadb` |
| **Asterisk manager** | "Cannot reach the Asterisk manager. Is Asterisk running?" | Look at the service `asterisk`. Without it, Live Calls cannot hang up or listen |
| **Disk** | Warning at 85%, problem at 95% | Delete old recordings on **System > Recordings**, or get a larger disk |
| **Memory** | Warning at 85%, problem at 95% | Restart the server at a quiet time, or get more memory |
| **Load** | More work than the processors can do | Fewer calls at once, or a larger server |
| **Backups** | None, or older than 36 hours | See [Backup](backup.md) |
| **Carrier balances** | A trunk is skipped until you top up | Enter your payment on the trunk |
| **Carriers last hour** | More than half of the tries on a trunk failed, with at least 10 tries | See **Reports > Carrier Health** |
| **Calls** | No call has reached the switch since it started | Normal on a quiet system. Otherwise check the firewall and the phones |

Some lines on **System > Servers & IPs** look bad although everything works:

- **Public address** may be shown as missing. If phones have sound, ignore it.
- **fail2ban** may be shown as not answering. **System > Settings > Blocked IPs** shows whether it really works.
- **Firewall** is shown as unknown. The page does not read the firewall rules. See [Firewall](firewall.md).

## A service does not run

Sign in to the server and look at the services:

```bash
systemctl status anycall-switch asterisk mariadb nginx fail2ban --no-pager
```

| Service | If it is down |
|---|---|
| `mariadb` | Nothing works |
| `anycall-switch` | The panel shows 502 and calls are refused |
| `asterisk` | No calls and no registrations. The panel works |
| `nginx` | The panel, the portal, the API and the Web Dialer do not open. Calls from phones work |
| `fail2ban` | Everything works, but attackers are not blocked |

Start one again, for example:

```bash
sudo systemctl restart anycall-switch
```

Start `mariadb` first when several are down. A restart of `asterisk` ends all calls in progress.

If a service stops again, look at its log and at the free space on the disk:

```bash
journalctl -u anycall-switch -n 100 --no-pager
df -h
```

A full disk is a common cause. Recordings are often the reason.

## Where the logs are

| What | Command or file |
|---|---|
| Panel and calls | `journalctl -u anycall-switch -n 100 --no-pager` |
| Phone system | `journalctl -u asterisk -n 100 --no-pager` and `/var/log/asterisk/messages.log` |
| Wrong SIP passwords | `/var/log/asterisk/security.log` |
| Web server | `journalctl -u nginx -n 100 --no-pager` |
| Blocked addresses | `journalctl -u fail2ban -n 100 --no-pager` |
| Certificate, hourly tries | `journalctl -u anycall-switch-cert -n 40 --no-pager` |
| Certificate, installation or a full run of `anycall-switch-https` | `/etc/anycall-switch/tls/last.log` |
| Installation | `/var/log/anycall-install.log` |
| Update | `/var/log/anycall-switch-update.log` |

In the panel, look at **System > System Events** for what the switch noticed, and at **System > Audit Log** for what people changed.

Remove phone numbers, names, addresses and keys before you send a log to anybody.

## The installation or an update stops

| Message | What to do |
|---|---|
| Needs Debian 12 or 13 | Use a server with one of these systems |
| At least 2 GB of RAM is needed | Use a larger server |
| An Any Call API key is required… | See step 1 of the [Install guide](install.md) |
| Any Call did not accept this API key… | Make a new key with **Full access** |
| Could not reach Any Call to check the API key … | Check the server's internet connection and DNS |
| Any Call Switch is already installed. To update: … | Use the update instead. See [Update](update.md) |

Correct the cause and run the installer again. It carries on safely.

## Next

- [Server tools](server-tools.md)
- [Problems with calls](troubleshooting-calls.md)
- [Firewall](firewall.md)
- [Security](security.md)
