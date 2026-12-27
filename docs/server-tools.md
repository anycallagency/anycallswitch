# Server tools

This page lists the commands, services, logs, settings and ports on the server. You need root access. For daily work you do not need any of this: use the panel.

## Commands

| Command | What it does |
|---|---|
| `sudo -u anycall anycall-switch reset-password` | Sets the root password of the panel back to the default |
| `sudo -u anycall anycall-switch connect` | Checks and saves an Any Call API key |
| `sudo -u anycall anycall-switch migrate` | Applies database changes. This also happens at every start, so you rarely need it |
| `sudo anycall-switch-https` | Sets up HTTPS. If you use a domain, add its name: see [HTTPS](#https) |
| `bash install/update.sh` | Updates the switch. See [Update](update.md) |

### Reset the root password

```bash
sudo -u anycall anycall-switch reset-password
```

Then sign in with the default password from the [install guide](install.md) and choose a new one at once. Do this right after the command, because the default password is public.

### Change the Any Call key

```bash
read -rsp "Any Call API key: " ANYCALL_API_KEY; echo
printf '%s\n' "$ANYCALL_API_KEY" | sudo -u anycall anycall-switch connect; unset ANYCALL_API_KEY
```

The key is not shown while you paste it. If Any Call does not accept it, the saved key stays as it was. The running switch starts to use the new key within 5 minutes. In the panel this is faster: see [Any Call link](any-call-link.md).

### HTTPS

| Command | Use it to |
|---|---|
| `sudo anycall-switch-https` | Use the server's IP address as the panel address, with a certificate for it |
| `sudo anycall-switch-https panel.example.com` | Use your own domain. Point the domain at the server first |
| `sudo anycall-switch-https renew` | Try again now |

**Do you use a domain?** Always give its name. Without a name, the command changes the panel back to the IP address.

A timer checks the certificate every hour and renews it in time. Port 80 must be reachable from the internet. Until a trusted certificate arrives, the panel uses a temporary one and the browser shows a warning.

This command writes the nginx settings for the panel in `/etc/nginx/conf.d/anycall-switch.conf`. Changes you make in that file are replaced.

## Services

| Service | What it is |
|---|---|
| `anycall-switch` | The panel, the customer portal, the API and the call engine |
| `asterisk` | Carries the calls and the audio |
| `mariadb` | The database |
| `nginx` | HTTPS in front of the panel |
| `nftables` | The firewall |
| `fail2ban` | Blocks addresses that try passwords |
| `anycall-switch-cert.timer` | The hourly certificate check |

See if they run:

```bash
systemctl status anycall-switch asterisk mariadb nginx fail2ban --no-pager
```

Restart the panel and the call engine:

```bash
systemctl restart anycall-switch
```

New calls fail while it restarts, which normally takes a few seconds. Calls that are in progress go on. They still get one record and one charge, also when they end while the program is down. The record then says "The switch restarted during this call." Restarting `asterisk` cuts every call in progress. Those calls are recorded and charged for the time they lasted.

## Logs

| Log | Command or file |
|---|---|
| Panel, billing and call engine | `journalctl -u anycall-switch -n 100 --no-pager` |
| Asterisk service | `journalctl -u asterisk -n 100 --no-pager` |
| Asterisk warnings and errors | `/var/log/asterisk/messages.log` |
| Failed SIP sign-ins | `/var/log/asterisk/security.log` |
| Web server errors | `/var/log/nginx/error.log` |
| Blocked addresses | `/var/log/fail2ban.log` |
| Installation | `/var/log/anycall-install.log` |
| Updates | `/var/log/anycall-switch-update.log` |
| Last certificate attempt | `/etc/anycall-switch/tls/last.log` |

Logs hold phone numbers and IP addresses. Remove them before you share a log.

## The configuration file

`/etc/anycall-switch/anycall.env` holds the few settings that are not in the panel, one `NAME=value` per line. Restart the switch after a change:

```bash
systemctl restart anycall-switch
```

The one setting you may need to change:

| Name | Meaning | Value after install |
|---|---|---|
| `ANYCALL_PUBLIC_IP` | Your server's public IP. Customers see it as the SIP address when **SIP address for customers** is empty. Calls to numbers bought from Any Call are sent to it, and the HTTPS command uses it when you give no domain | Your server's public IP |

Settings to leave alone:

| Name | Why |
|---|---|
| `ANYCALL_LISTEN`, `ANYCALL_TRUST_PROXY` | Set by the HTTPS command. A wrong value can open the panel without HTTPS |
| `ANYCALL_AGI_LISTEN`, `ANYCALL_AMI`, `ANYCALL_AMI_USER` | The connection to Asterisk. A wrong value stops all calls |
| `ANYCALL_FAIL2BAN` | How the panel reads and changes blocked addresses. A wrong value makes **Blocked IPs** stop working |
| `ANYCALL_DATA_DIR` | The folder for uploads, recordings and backups. The service may only write to the folder set at install |
| `ANYCALL_VOICEMAIL_DIR` | The folder in which Asterisk records voicemail messages. The switch and Asterisk must both be able to write there. Not in the file after installation |
| `ANYCALL_DB_DSN`, `ANYCALL_AMI_SECRET` | Passwords. Never share or publish them |

### If the server gets a new IP address

The address is kept in two places. If the one for Asterisk is wrong, calls can connect without sound.

1. Change `ANYCALL_PUBLIC_IP` in `/etc/anycall-switch/anycall.env`.
2. Change the address in `/etc/asterisk/pjsip.conf`, on the lines that start with `external_`.
3. Restart both services at a quiet moment, because this cuts calls: `systemctl restart anycall-switch asterisk`.
4. If you use a domain, point it at the new address first. Then run `sudo anycall-switch-https panel.example.com` with your own name. Without a domain, run `sudo anycall-switch-https`.
5. Tell the carriers that know you by your IP address.

## Ports

Open to the internet:

| Port | Protocol | Use |
|---|---|---|
| 22 | TCP | SSH |
| 80 | TCP | Redirect to HTTPS, and certificate checks |
| 443 | TCP | Panel, customer portal, API and Web Dialer |
| 5060 | UDP and TCP | SIP: phones and carriers |
| 10000 to 20000 | UDP | Call audio |

All other incoming traffic is dropped, except ping. If your hosting provider has its own firewall, open the same ports there.

Used only inside the server:

| Port | Use |
|---|---|
| 8080 | The panel behind nginx |
| 4573 | The call engine |
| 5038 | The Asterisk manager |
| 8088 | The Web Dialer connection to Asterisk |
| 3306 | The database |

Never open these five ports to the internet. More in [Firewall](firewall.md).

## The page Servers & IPs

**System > Servers & IPs** shows the server from the panel. It is for reading only and refreshes every 30 seconds.

| Part | Use it to |
|---|---|
| Tiles | See calls now, calls in the last hour, processor, memory, disk, database and Asterisk |
| **Busiest accounts** | See which SIP accounts called most in the last hour |
| **Addresses on this server** | Find the address to give to carriers and customers: the public one |
| **Ports**, **SIP transports** | See which service uses which port |
| **Carriers on this server** | See the addresses behind each trunk's host name, and how many calls it answered or refused in 24 hours |

Some lines on this page can look bad although everything works. See [Panel problems](troubleshooting-panel.md#system-health).

## Folders

| Folder | Content |
|---|---|
| `/etc/anycall-switch` | Configuration and certificates |
| `/var/lib/anycall-switch` | Uploads, recordings and daily backups |
| `/var/spool/anycall-switch/voicemail` | Voicemail messages for a short time, until the switch puts them into the database |
| `/var/lib/asterisk/moh` | Music for [IVR queues](ivr.md#music-in-the-queue) |
| `/var/backups/anycall-switch` | Copies made by the updater |
| `/etc/asterisk` | Asterisk configuration. Replaced by updates |

## Next

- [Update](update.md)
- [Backup](backup.md)
- [Firewall](firewall.md)
- [Panel problems](troubleshooting-panel.md)
