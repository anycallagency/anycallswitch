# Security policy

## Reporting a problem

Please report security problems privately, not in a public issue.
On GitHub, open the **Security** tab of this repository and choose **Report a vulnerability**.

Tell us the version (Settings > About, or `/api/brand`), what an attacker can do, and the steps to show it.
We answer within 3 working days and tell you when a fix is released.

## Supported versions

Only the newest release gets security fixes. Update with `anycall-switch-update`.

## Keeping a switch safe

- Change the first sign-in password (the panel forces this) and give each staff member their own account.
- Serve the panel over HTTPS (see [HTTPS in the install guide](docs/install.md#4-https)) so passwords and session cookies are never sent in clear text.
- Keep the firewall the installer sets up. Open SIP only to the networks that need it.
- Leave fail2ban running: it blocks SIP and panel password guessing.
- Use IP-limited API keys with the least rights they need.
