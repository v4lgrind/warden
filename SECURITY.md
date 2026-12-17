# Security policy

Warden controls Docker on the machine it runs on, which is root-equivalent access to that host. Security reports are taken seriously.

## Reporting a vulnerability

**Do not open a public issue.** Report it privately through GitHub: on this repository, open **Security › Report a vulnerability** ([direct link](https://github.com/v4lgrind/warden/security/advisories/new)).

Please include what an attacker can do, the steps to reproduce, and the Warden version or commit. You should get a first answer within a week. Once a fix is released, the advisory is published with credit to you, unless you prefer otherwise.

## Supported versions

Warden is in early release (0.x): only the latest version gets security fixes.

## What is in scope

- Anything that lets someone without the admin account act on Warden or the host: authentication, sessions, SSO, CSRF, the API and WebSockets.
- Command injection into Minecraft servers or containers (player names, messages, task commands…).
- Secrets leaking (OIDC secret, webhook addresses, tokens) through the API, logs, the activity log or notifications.
- Path traversal in logs, files, backups or restores.

Out of scope: attacks that need the admin account or access to the host, the Docker socket or `WARDEN_DATA_DIR`; denial of service by the admin; vulnerabilities in Minecraft, the `itzg/minecraft-server` image or mods themselves (report those upstream).

## Running Warden safely

- Never expose the web interface without HTTPS (see [docs/installation.md](docs/installation.md)), and keep it published on `127.0.0.1` behind your reverse proxy.
- With your own reverse proxy, make it set `X-Forwarded-For` ([docs/installation.md](docs/installation.md#your-own-reverse-proxy)): the sign-in limit depends on it.
- If you think a session was stolen, change the password in **Settings › Account**: it signs every other device out.
- Use a long admin password, or SSO with a linked account ([docs/sso.md](docs/sso.md)).
- Keep `WARDEN_DATA_DIR` readable by Warden's user only: `warden.yaml` and `warden.db` hold secrets.
