# Warden

**A self-hosted web panel to run Minecraft Java servers with Docker.** One admin, every setting a form, and it works from your phone.

[![CI](https://github.com/v4lgrind/warden/actions/workflows/ci.yml/badge.svg)](https://github.com/v4lgrind/warden/actions/workflows/ci.yml)
[![License: AGPL-3.0](https://img.shields.io/badge/license-AGPL--3.0-blue)](LICENSE)

![Warden dashboard: three servers, two online, one stopped](docs/images/dashboard.png)

> **Status: early release (0.x).** The author uses it every day on their own servers. Expect rough edges, and changes between 0.x versions.

## What it does

Warden runs each Minecraft server in its own [`itzg/minecraft-server`](https://github.com/itzg/docker-minecraft-server) container and gives you one place to create, configure and watch them all. You should never need to edit a file or open a terminal in normal use.

- **Servers** — Vanilla, Paper, Fabric and NeoForge, or straight from a modpack you search by name on Modrinth or CurseForge. Start, stop, restart, delete; ports and memory picked for you.
- **Configuration as forms** — every `server.properties` key and the main Paper/Spigot settings, with help text. Comments, order and unknown keys in your files are never lost. Whitelist, ops and bans as lists.
- **Mods and plugins** — search Modrinth or CurseForge (with your free CurseForge key), or paste a link; Warden pins every mod and dependency to an exact version. Update badges and one-click updates with a backup first, jars you copied by hand recognised, a `.jar` or a `.zip` of jars imported from the page, and a per-mod compatibility report before a version change. A modpack server lists every mod of its pack, says which ones failed, and lets you exclude one or put it back. See what actually runs, disable or remove a mod, and get a plain explanation when one breaks the start.
- **Version changes** — move to another Minecraft version with an automatic backup and a one-click "Go back".
- **Live view** — console with RCON commands, tick time, TPS, CPU, memory and players, plus log history with search and error detection.
- **It keeps running** — restarts a crashed server on its own (and tells you why it crashed), starts servers again after a reboot, takes nightly hot backups and restores them in one click.
- **Comfort** — sign in with Pocket ID (or any OpenID Connect provider), notifications to Discord, ntfy, Gotify or a signed webhook, alerts on log patterns, scheduled restarts and commands with in-game warnings, quick player actions (message, game mode, teleport, kick, ban…).
- **Phone first-class** — the whole interface works on a phone; actions sit under your thumb. French and English, light and dark.

| Server page and console | On a phone |
|---|---|
| ![Server page with vitals and console, dark theme](docs/images/server.png) | ![Server page on a phone](docs/images/phone.png) |

| Create from a modpack | Notifications |
|---|---|
| ![Creating a server: modpack search results for "cobblemon"](docs/images/modpacks.png) | ![Notification destinations in Settings](docs/images/settings.png) |

## What it is not

A hosting panel. There is one admin account, one machine, no tenants, quotas or billing. Bedrock, Forge (the old loader) and proxies such as Velocity are out of scope for now.

## Requirements

- A Linux machine with **Docker Engine** and the **Compose plugin** 2.23 or later (`docker compose version`).
- Enough memory for your servers: 2–4 GB each is typical, more for modpacks.
- Minecraft **Java Edition** players.

## Quick start

```sh
mkdir warden && cd warden
curl -fsSLO https://github.com/v4lgrind/warden/releases/latest/download/compose.yaml

# Where Warden keeps everything (servers, backups, warden.yaml, database).
mkdir data

docker compose up -d
```

Open <http://127.0.0.1:8080> on that machine and create your admin account, with the setup code shown by `docker compose logs warden`. On a remote machine, put Warden behind HTTPS first: the bundled Caddy does it in one line (see [Installation](docs/installation.md)).

> [!WARNING]
> Warden controls Docker, which is **root-equivalent access to the host**. Never expose its web interface without HTTPS, and keep your admin password strong.

## Documentation

- [Installation](docs/installation.md) — compose, HTTPS with the bundled Caddy or your own proxy, updates, backups of Warden itself
- [Configuration](docs/configuration.md) — `warden.yaml`, `WARDEN_*` environment variables, what needs a restart
- [Sign in with Pocket ID (SSO)](docs/sso.md)
- [Notifications](docs/notifications.md) — Discord, ntfy, Gotify and the [signed JSON webhook](docs/webhooks.md)
- [Development](docs/development.md) — build, tests, project layout
- [Specification](docs/spec.md) — what v1 does and why

## Built with

Go (single static binary, SQLite, the Docker SDK) and a Vue 3 + TypeScript interface embedded in it. Minecraft itself runs in the excellent [`itzg/minecraft-server`](https://github.com/itzg/docker-minecraft-server) image.

## Contributing and security

Issues and pull requests are welcome: see [CONTRIBUTING.md](CONTRIBUTING.md). Please report security problems privately, as described in [SECURITY.md](SECURITY.md).

## License

[GNU Affero General Public License v3.0](LICENSE). You may use, change and share Warden; if you offer a modified version to others over a network, you must share its source too.

Minecraft is a trademark of Mojang AB. Warden is not affiliated with Mojang or Microsoft.
