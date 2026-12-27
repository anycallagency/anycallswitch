# Update

This page explains how to update the switch, what the updater does, and what to do if it fails.

## Before you update

- **Calls in progress are cut.** The updater restarts the switch and Asterisk. The calls get their record and are charged for the time they lasted. Only the first update from a version that did not save calls in progress (see the changelog) still loses the records of calls in progress. Choose a quiet hour.
- Read `CHANGELOG.md` in the downloaded folder to see what is new.
- Open **System > Backup**, click **Back up now** and download the copy. See [Backup](backup.md).
- If someone changed files in `/etc/asterisk` by hand, keep a copy of those changes. The updater replaces the files that come with the switch.

## Update the switch

Sign in to the server as root. Go to the folder where you ran `git clone` during the installation, and run:

```bash
cd anycallswitch && git pull
bash install/update.sh
```

When it has finished, it prints `Updated to` and the version, and then a line that starts with `Backups:`.

If the folder is gone, download it again:

```bash
git clone https://github.com/anycallagency/anycallswitch.git && cd anycallswitch
bash install/update.sh
```

## What the updater does

1. It builds the new program. If this fails, it says **The build failed; nothing was changed** and stops. Then it checks that the disk has room for a copy of the database.
2. It saves the database, the Asterisk configuration and the old program to `/var/backups/anycall-switch`.
3. It stops the switch, installs the new program and updates the database.
4. It installs the new Asterisk configuration, with your server's own IP address and passwords.
5. It restarts the switch and Asterisk, and starts fail2ban if it was stopped. If the new version does not answer or does not keep running, it puts the old program and the old Asterisk configuration back.
6. It sets up HTTPS on an old installation that did not have it yet.

If your connection drops after the copy has started, the updater carries on by itself. Sign in to the server again and read `/var/log/anycall-switch-update.log`. If the server itself loses power during an update, run the update again.

What stays: customers, balances, prices, call records, settings, your keys, your uploads and your certificate.

What is replaced: the Asterisk configuration files that come with the switch. The file with the manager password (`manager.conf`) and files that you added yourself in `/etc/asterisk` stay.

## Copies made by the updater

Each update makes three files in `/var/backups/anycall-switch`, all with the same date and time in the name:

| File | Content |
|---|---|
| `anycall-….sql.gz` | The database |
| `asterisk-etc-….tgz` | The folder `/etc/asterisk` |
| `anycall-switch-…` | The old program |

The last 5 of each are kept; old ones are removed only after an update that worked. These are separate from the daily backups on **System > Backup** and do not show there. Only root can open the folder.

## After the update

1. Sign in and look at the version at the bottom of the page.
2. Open **System > System Health** and check that every line says **OK**. **Calls** shows a warning until the first call arrives after a restart. That is normal.
3. Make a test call.
4. If the page looks wrong, reload it with **Ctrl + F5** (**Cmd + Shift + R** on a Mac).

## If the update fails

**The build failed.** Nothing was changed and the old version still runs. The reason is on the screen. Common causes are a full disk or no internet connection.

**"Run this from an updated checkout (git pull first) …"** You are not in the downloaded folder. Go to it with `cd anycallswitch` and start again.

**"Any Call Switch is not installed here yet."** The installation did not finish on this server. Run the installer again, see the [Install guide](install.md).

**The database update failed.** The updater puts the old program back, starts it, and prints where the database copy is. The database itself is not put back for you, so part of the update may already be in it. Do not delete the copy. Calls and payments made after the copy are not in it, so never load it without saving the current database first. Read the messages before you run the updater again.

**"Another update is still running."** Wait until it is finished. This also happens when your connection dropped and the first update carries on.

**"Not enough free disk space for a safe copy of the database"** Nothing was changed. Free some space and start again.

**"The new version did not run well, so the old one is running again."** Your switch works as before, and no data was removed. Look at the log for the reason:

```bash
journalctl -u anycall-switch -n 100 --no-pager
```

**"The old program is back, but Asterisk does not answer, so calls do not work."** Look at the reason with `journalctl -u asterisk -n 100 --no-pager`. The message also names the copy of the old Asterisk configuration.

The log of the update is in `/var/log/anycall-switch-update.log`. It starts after the build, so messages from the build are only on your screen. Remove addresses, names and keys before you share a log with anyone.

## Next

- [Backup](backup.md)
- [Server tools](server-tools.md)
- [Panel problems](troubleshooting-panel.md)
