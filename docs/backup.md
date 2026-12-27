# Backup

The switch copies its database every day. This page explains what a backup holds, what it leaves out, how to keep copies in a safe place, and what is possible when you need one back.

Only staff whose role may **change** settings can see, make, download and delete backups. A backup holds every password and key, so an API key can never reach it.

## Make a backup now

1. Open **System > Backup**.
2. Click **Back up now** and wait until the new file is in the list.
3. Click **Download** and store the file on another computer.

The list shows **File**, **Made** and **Size**. **Delete** removes a copy from the server and cannot be undone.

## Daily backups

Under **Schedule** you set:

| Field | Meaning | Default |
|---|---|---|
| **Daily backup at (hour)** | The hour of the day, 0 to 23, in the switch's [time zone](settings.md#time-zone) (UTC until you choose one) | 3 |
| **Keep this many** | How many files stay on the server | 7 |

Click **Save schedule**.

The daily backup is made during that hour. If the switch is off for the whole hour, there is no daily backup that day.

Old files are deleted only after the daily backup, not after **Back up now**. For a while you can therefore have more files than the number you set. Copies you made by hand count too.

**System > System Health** warns you when there is no backup or when the newest one is more than 36 hours old.

## What a backup holds

One file is the whole database, compressed:

- customers, SIP accounts and balances
- plans, prices, trunks and trunk groups
- call records, payments and invoices
- messages, numbers, eSIM orders and tickets
- IVRs with their recordings, and voicemail messages. Many long messages make the file larger
- staff accounts, settings and email texts
- saved keys and passwords, for example for carriers, email and your Any Call API key

**Treat a backup like a password.** Anyone who has the file can read your customers' data and use your keys. Keep it encrypted or in a private place, and never send it by email.

## What a backup leaves out

| Not in the file | Where it is |
|---|---|
| Uploaded files: logo, announcement pictures, payment receipts, identity documents | `/var/lib/anycall-switch` |
| Call recordings | `/var/lib/anycall-switch/recordings` |
| The server's own configuration, with its database password | `/etc/anycall-switch/anycall.env` |
| HTTPS certificates | `/etc/anycall-switch/tls` |
| Asterisk configuration | `/etc/asterisk` |

If you need these too, copy the folders with your own backup tool or take a snapshot of the whole server at your hosting provider. A snapshot is the easiest way to get everything back together.

## Where the files are

| Folder | Made by |
|---|---|
| `/var/lib/anycall-switch/backups` | The daily backup and **Back up now** |
| `/var/backups/anycall-switch` | The updater, before each update. See [Update](update.md) |

The name holds the date and time, for example `anycall-20270115-030000.sql.gz`. The daily backup and **Back up now** use UTC in the name; the updater uses the server's own clock.

Backups on the same server do not help when the server is lost. Download a copy regularly.

## Restoring

**The panel has no restore button, and there is no restore command.** Plan for this before you need it.

What is true about the files:

- A file is a normal MariaDB export of one database, compressed with gzip. Someone who knows MariaDB can load it with MariaDB's own tools.
- Loading a file replaces what is in the database now. Calls, payments and changes made after the backup are lost.
- The switch must be stopped while a file is loaded, so no calls run during that time.
- The program adds missing database changes by itself each time it starts. A backup from an older version can therefore be used with a newer program. A backup from a newer version does not fit an older program.
- Uploaded files, recordings and the server configuration do not come back with the database.

Our advice:

1. Before you touch the live server, make a new backup of how it is now, even if it is broken.
2. Try the restore on a separate test server first.
3. Do not let a test server with your real data carry calls or send messages to customers.
4. If you are not sure, ask a person with MariaDB experience. A mistake here can cost you all your data.

For one deleted customer or a wrong price, a restore is rarely the right answer. Look in **System > Audit Log** to see what was changed, and enter it again.

## Next

- [Update](update.md)
- [Server tools](server-tools.md)
- [Security](security.md)
