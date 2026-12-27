# Firewall

This page explains which ports are open, how attackers are blocked, how to let a blocked customer in again, and how to avoid locking yourself out.

Two programs protect the server:

- **nftables** closes all ports that are not needed.
- **fail2ban** reads the sign-in logs and blocks addresses that try wrong passwords.

The installer sets up both.

## Open ports

| Port | Protocol | Use |
|---|---|---|
| 22 | TCP | SSH, for server access |
| 80 | TCP | Sends browsers to HTTPS, and certificate checks |
| 443 | TCP | Panel, portal, API and Web Dialer |
| 5060 | UDP and TCP | SIP: phones and carriers |
| 10000 to 20000 | UDP | Call audio |

Ping is answered. All other incoming traffic is dropped. Outgoing traffic is not limited.

The database, the call engine and the control ports of Asterisk listen only inside the server. Never open them.

If your hosting company has a firewall of its own, open the same five entries there. A missing audio range there is the most common cause of calls without sound. See [Problems with sound](troubleshooting-audio.md).

The panel shows the ports on **System > Security Center**, tab **Firewall**. That page is for reading only: you change firewall rules on the server.

## Change the rules

The rules are in `/etc/nftables.conf`. An update of the switch does not touch this file.

**Before you change anything, open a second SSH window and keep it open.** If the new rules lock you out, you can repair them there.

1. Make a copy:

   ```bash
   sudo cp /etc/nftables.conf /root/nftables.conf.bak
   ```

2. Edit `/etc/nftables.conf`.
3. Check the file. No output means that it is correct:

   ```bash
   sudo nft -c -f /etc/nftables.conf
   ```

4. Load it, and restart fail2ban:

   ```bash
   sudo systemctl restart nftables
   sudo systemctl restart fail2ban
   ```

5. Open a third SSH window. If you can sign in, all is well.

Restart fail2ban every time. Loading the rules clears all rules first, including the ones fail2ban made.

### Examples

**Allow SSH only from your office.** Take 22 out of the line `tcp dport { 22, 80, 443 } accept` and add this line below it, with your own address:

```
ip saddr 203.0.113.10 tcp dport 22 accept
```

Do this only if your office has a fixed address. Otherwise you lock yourself out.

**Use another SSH port.** First add the new port to the line `tcp dport { 22, 80, 443 } accept` and load the rules. Then change the SSH server, test the new port, and remove 22 last. If you change the SSH server first, you cannot get in.

fail2ban must know the new port too, or its SSH bans have no effect. Create the file `/etc/fail2ban/jail.d/ssh-port.local`, here for port 2222, and restart fail2ban:

```
[sshd]
port = 2222
```

**Block an address for good.** Bans in the panel end after a while. For a lasting block, add a line above `ct state established,related accept`:

```
ip saddr 198.51.100.23 drop
```

**Allow SIP only from known addresses.** This works when all your customers and carriers have fixed addresses. Replace the two lines for port 5060:

```
ip saddr { 203.0.113.0/24, 198.51.100.20 } udp dport 5060 accept
ip saddr { 203.0.113.0/24, 198.51.100.20 } tcp dport 5060 accept
```

Remember every carrier, every number provider and Any Call. An address you forget cannot call you.

## Bans by fail2ban

| Jail | Watches | Blocks after | For |
|---|---|---|---|
| `asterisk` | Wrong SIP passwords and SIP scans | 5 failures in 10 minutes | 1 hour |
| `sshd` | Wrong SSH sign-ins | The default of fail2ban on your system, usually 5 failures in 10 minutes | Usually 10 minutes |

A ban closes only the ports of that service: the SIP ports for `asterisk`, the SSH port for `sshd`. The panel stays reachable.

A "jail" is one set of these rules. The panel's own sign-in page is not a jail. It has its own limits, see [Security](security.md).

### See and lift bans in the panel

There are two places. Both show the same bans.

- **System > Settings > Blocked IPs**: the list of blocked addresses with **Unblock**, and **Block an address**.
- **System > Security Center**: the card **Active Bans** with **Unban**, and **Manual block**.

To help a customer who is blocked:

1. Ask for the public IP address of their network. Any "what is my IP" website shows it.
2. **First** correct the password on the phone or phone system. If you skip this, the address is blocked again within minutes.
3. Open **System > Settings > Blocked IPs**, find the address and click **Unblock**.

One wrong phone blocks the whole office, because all phones there share one public address.

### See and lift bans on the server

```bash
sudo fail2ban-client status asterisk
sudo fail2ban-client status sshd
sudo fail2ban-client set asterisk unbanip 203.0.113.7
sudo fail2ban-client set sshd unbanip 203.0.113.7
```

### Block an address by hand

In the panel, use **Block an address** or **Manual block**, enter the address, choose **SIP** or **SSH**, and confirm.

- You cannot block your own address or the server itself: "You cannot block this server or your own address."
- The block uses the same jail as the automatic bans. It ends after the time of that jail, 1 hour for SIP, even if the panel shows "Until unblocked". For a lasting block use the firewall rules, see above.

## Trusted addresses

**System > Security Center** has a card **Trusted IPs & Carriers**. Add an address or a range and a description. The largest range is /16 for IPv4 and /112 for IPv6.

Know what this list does: the Security Center then refuses to block these addresses by hand. "This address is on the trusted list (…). Remove it from Trusted IPs first." It does **not** stop fail2ban from banning them after wrong passwords, and **System > Settings > Blocked IPs** does not look at it.

To make sure that fail2ban never bans an address, set it on the server:

1. Create the file `/etc/fail2ban/jail.d/trusted.local` with your own addresses:

   ```
   [DEFAULT]
   ignoreip = 127.0.0.1/8 ::1 203.0.113.10 198.51.100.0/24
   ```

2. Restart fail2ban:

   ```bash
   sudo systemctl restart fail2ban
   ```

Add only addresses you control, for example your office. A guessed password from such an address is never blocked.

The addresses from which Any Call sends calls for your numbers are allowed by the switch by itself, and a ban on them is lifted.

## You are locked out

| You cannot | Likely cause | What to do |
|---|---|---|
| Open an SSH session, but the panel works | Your address is banned for SSH | Unblock it on **System > Settings > Blocked IPs**, or wait |
| Open SSH or the panel | A mistake in the firewall rules, or your hosting company's firewall | Use the console in your hosting company's control panel, restore the copy of the rules, and restart nftables and fail2ban |
| Sign in to the panel: "Too many failed sign-ins. Wait 15 minutes and try again." | Too many wrong passwords from your address | Wait 15 minutes |
| Register phones, but the panel works | Your address is banned for SIP | Correct the password, then unblock |

A quick test: use another network, for example your mobile phone without Wi-Fi. If it works there, your address is blocked.

## fail2ban does not run

**System > Settings > Blocked IPs** shows an error message when the panel cannot reach fail2ban. On the server:

```bash
systemctl status fail2ban --no-pager
journalctl -u fail2ban -n 50 --no-pager
sudo systemctl restart fail2ban
```

While it is stopped, nobody blocks password guessers. Phones and calls still work.

## Servers behind a web proxy

A web proxy such as Cloudflare can stand in front of the panel, but it does not carry SIP or audio. Phones and carriers must reach the server's own address on port 5060 and on the audio ports. See **SIP address for customers** in [Settings](settings.md).

## Next

- [Security](security.md)
- [Server tools](server-tools.md)
- [Problems with sound](troubleshooting-audio.md)
- [Panel problems](troubleshooting-panel.md)
