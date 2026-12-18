# Warden — v1 specification

> Self-hosted web panel to deploy, configure and run Minecraft Java servers on one machine, through Docker.
> Status: agreed on 2026-12-02 (scoping session). M4 update (2026-12-04): mods and modpacks go through the Docker image; full mod management inside Warden is a later version. M6 update: that version is done, Warden now pins, searches, updates and checks every mod (§ 3.8, § 3.9), which the image still installs. Translated from French and checked against the code on 2026-12-10.

## 1. Goals and scope

**Goal:** a personal, tailor-made tool, also a learning project, that makes running a Minecraft server as simple as possible, including from a phone. Normal use never requires editing a file by hand.

**In scope (v1)**
- One administrator, one machine, several Minecraft servers side by side
- Minecraft **Java Edition**: Vanilla, Paper, Fabric and NeoForge
- Full configuration through forms; Modrinth and CurseForge mods, plugins and modpacks installed by the Docker image (§ 3.8)
- Console, live monitoring, logs, backups, scheduled tasks, notifications
- French and English interface, responsive

**Out of scope (v1)**
- Bedrock Edition
- Several machines (remote agents), several users and permissions, billing
- Metrics history (24 h / 7 d charts)
- Forge (the old loader) and Velocity proxy / routing by domain name (mc-router)

## 2. Architecture

```
            Browser (PC / phone)
                      │ HTTPS
          ┌───────────▼───────────┐
          │ Reverse proxy         │  Caddy (optional compose profile "proxy")
          └───────────┬───────────┘
                      │ HTTP
          ┌───────────▼───────────┐
          │ warden (container)    │  Go binary + embedded Vue SPA (go:embed)
          │  - REST API + WS      │
          │  - SQLite (WAL)       │
          └──┬─────────────┬──────┘
             │ docker.sock │ docker exec rcon-cli (RCON)
   ┌─────────▼──┐   ┌──────▼─────┐
   │ mc-srv-1   │   │ mc-srv-2   │   itzg/minecraft-server
   │ :25565     │   │ :25566     │   (player ports published on the host)
   └────────────┘   └────────────┘
```

### 2.1 Technical choices

| Topic | Choice | Why |
|---|---|---|
| Backend | **Go** (latest stable), `net/http` (standard router) | Official Docker SDK, ~15 MB of RAM, single binary |
| Docker | `github.com/moby/moby/client` | Official SDK |
| Database | **SQLite in WAL mode**, pure-Go driver `modernc.org/sqlite` | Faster and lighter than Postgres for one admin. No cgo, so a static binary |
| Database access / migrations | `database/sql` + `goose` | Plain SQL, versioned migrations |
| WebSocket | `github.com/coder/websocket` | Live console and monitoring |
| OIDC | `github.com/coreos/go-oidc` + `golang.org/x/oauth2` | Standard, works with Pocket ID |
| Scheduling | `github.com/robfig/cron/v3` | Cron expressions for tasks and backups |
| Frontend | **Vue 3 + TypeScript + Vite**, Pinia, Vue Router, vue-i18n | Own component set, documented in `DESIGN.md` |
| Running Minecraft | **`itzg/minecraft-server`** image, one container per server | Handles downloads, loaders, Java versions and RCON |
| Deployment | One Docker image + `compose.yaml` | Caddy in an optional profile |

### 2.2 Data and volumes

- One data directory, `WARDEN_DATA_DIR` (`/data` in the image, `./data` next to `compose.yaml` on the host). Warden reads its own container's mounts from Docker to find that folder's host path, and gives host paths to the bind mounts of the servers.
  ```
  data/
    warden.yaml
    warden.db
    servers/<server-id>/data/          → mounted as /data in the Minecraft container
    servers/<server-id>/compose.yaml   readable copy of the container (0600), rewritten on every re-creation
    backups/<server-id>/*.tar.zst
  ```
- Warden runs with the UID/GID of the itzg containers (1000:1000 by default, configurable) to avoid permission problems.

### 2.3 Network

- **Players:** one host port per server, picked automatically in a configurable range (default `25565–25664`) after checking it is free. It can be changed in the form.
- **RCON:** never exposed, neither on the host nor on a network. Warden sends commands with `docker exec <container> rcon-cli …` (a tool shipped with the itzg image), which works whether Warden runs in a container or on the host. The RCON password is generated per server and stored in the database.
- **Web interface:** Warden listens on HTTP (default `:8080`), published on `127.0.0.1` by default. The bundled Caddy (profile `proxy`) or the user's reverse proxy on the same host reaches it; `WARDEN_HTTP_BIND=0.0.0.0` only behind HTTPS.

### 2.4 Security

- Access to `docker.sock` is root access to the host: the interface must be protected and never exposed without HTTPS.
- Passwords hashed with **argon2id**. Session cookie `HttpOnly`, `Secure`, `SameSite=Lax`, with CSRF protection on state-changing requests.
- Creating the admin account needs the setup code Warden prints in its logs.
- Login attempts are rate limited (5 failures per minute per IPv4 address or IPv6 /64), counted before the password is checked; at most two passwords are hashed at once (64 MiB each).
- A session ends after 30 days without use, and 90 days after signing in at the latest. Changing the password closes the other sessions; open consoles check theirs every 30 s.
- Responses carry a Content-Security-Policy (own scripts only, no framing), `nosniff`, a referrer policy, and HSTS on an HTTPS `public_url`.
- Minecraft containers run with `no-new-privileges`, only the six capabilities the image needs to start, and a process limit.
- Secrets (OIDC secret, notification webhooks and tokens): stored in `warden.yaml` (§ 2.5) or passed as environment variables. `warden.yaml` and `warden.db` are `0600`.

### 2.5 Warden's configuration: `warden.yaml`

The Warden instance's configuration lives in a **YAML file**, `WARDEN_DATA_DIR/warden.yaml`, not in the database. It stays editable from a terminal, can be versioned and pre-filled.

- **Default file:** `internal/config/warden.example.yaml` (embedded in the binary), commented, with every key and its default. On first start, when there is no `warden.yaml`, Warden creates it from this template.
- **Contents:**
  - `server`: listen address, public URL
  - `data`: UID/GID
  - `ports`: Minecraft port range
  - `defaults`: memory per server type, backup retention
  - `curseforge`: the user's API key (free, console.curseforge.com). Warden uses it to search CurseForge and pin its files, and passes it to the servers as `CF_API_KEY` (written as `${CF_API_KEY}` in `compose.yaml`, never the key). Without it, CurseForge mods still go through the image's own key, unpinned. Modrinth needs no key, so there is no `modrinth` section
  - `oidc`: SSO provider (issuer, client, secret, display name, optional `allowed_subject`)
  - `notifications`: message language and destinations (Discord, ntfy, Gotify, signed JSON webhook), each with its events; the old `discord.webhook_url` key is still read
  - `journal`: activity log retention
  - `monitoring`: how often mod updates are checked (`mod_update_interval`, 6 h by default)
- **What stays in the database:** state managed by the app (servers, requested mods, tasks, audit, account, sessions).
- **Precedence:** defaults < `warden.yaml` < `WARDEN_*` environment variables. The interface shows a value forced by an environment variable as locked.
- **The Settings page** (M5) edits the SSO sign-in, notifications and general settings (public URL, ports, default memory, retention, the CurseForge key with a "Test the key" button). Secrets (OIDC secret, Discord webhook URL, ntfy/Gotify tokens, webhook signing secret, CurseForge key) never leave Warden: the API only says whether they are set; a field left empty keeps the value, "Clear" removes it. `server.listen` and `data` stay in the file (they need a restart).
- **The interface rewrites `warden.yaml`** when a setting changes. Writing goes through the `Node` API of `gopkg.in/yaml.v3`, which **keeps comments, order and unknown keys**. It is atomic (temporary file, then `rename`).
- **Hot reload:** Warden watches the file (fsnotify). A change made in a terminal applies without a restart when possible; otherwise the interface says "Warden restart required". Invalid YAML is rejected with a clear error and the previous configuration stays active.
- **Validation** on load (types, bounds, coherent port range), with an error message that points to the faulty line.

## 3. Features

### 3.1 Authentication
- **First start:** a wizard creates the admin account (setup code from the logs, username and password).
- **Username / password** always available, which is the fallback when the SSO provider is down.
- **Generic OIDC SSO** (issuer, client ID, secret, display name — "Pocket ID" by default), set in the Settings page. Code flow with PKCE, `state` and `nonce` in a short encrypted cookie; callback `<server.public_url>/api/auth/oidc/callback` (public URL required, behind the HTTPS reverse proxy).
- **Linking the account:** signed in with the password, the admin clicks "Link my <name> account"; Warden stores the issuer and the account's `sub`. Only that account opens a session; any other is refused (clear message, audit entry). When `oidc.allowed_subject` is set in `warden.yaml`, it wins and the button disappears.
- When SSO is enabled, configured and linked, the sign-in page offers "Sign in with <name>" first; the password form stays below. SSO failures count towards the same attempt limit as passwords.

### 3.2 Server management
- **Create**: "Empty server" (Vanilla, Paper, Fabric or NeoForge, Minecraft version fetched online) or "From a modpack" (searched by name on Modrinth or CurseForge, or by link or file: the pack brings its loader and version); then name, memory, port and the mandatory **Mojang EULA** box. A Fabric, NeoForge or Paper server starts with the loader only; mods are added afterwards (§ 3.8).
- **Memory pre-filled by type and editable:** Vanilla/Paper **2 GB**, Fabric **3 GB**, NeoForge **4 GB**, modpack **6 GB**. The value applies to the JVM (`MEMORY`) and to the container memory limit (+ ~25 % headroom).
- **Start, stop, restart, delete.** Deleting asks for confirmation; the whole folder is archived (a `deleted` backup, visible in the Backups page).
- **Name and memory editable after creation** (Configuration › Warden). New memory applies on the next start.
- **Autostart:** a "Start with the machine" option per server, on by default. Each server has a desired state (running or stopped) set by the admin's actions. On start, Warden reconciles that state with the containers labelled `warden.managed=true`; a container that exited while Warden was down (reboot) is not a crash, unless it ran out of memory.
- **Automatic restart on crash:** Warden restarts the server itself, with no Docker restart policy. It listens to Docker events; an exit that was not asked for with a non-zero code, an out-of-memory kill, a frozen server (`unhealthy` for 5 minutes after having been `healthy`, shown as "Not responding" meanwhile), or a server that wrote a crash report while starting and still runs 30 seconds later (a mod's thread keeps the JVM alive: Warden stops it) is a crash. Up to 3 attempts, counter reset after 10 minutes without trouble. Each crash is recorded (cause, attempt, end of the log) and shown on the server page until "Seen", with a badge on its card, and notified (§ 3.12).
- **Ports:** Warden accounts for ports published by every Docker container, not only its own.

### 3.3 Configuration (100 % forms)
- **Full `server.properties`:** every key is described by an embedded, versioned schema. Each key has a type, a default, bounds or allowed values, a category, a label and help in French and English, and minimum and maximum Minecraft versions.
- A key present in the file but missing from the schema is shown as a generic text field: nothing is lost.
- Warden writes `server.properties` itself. Without property environment variables, the itzg image leaves existing values untouched (checked on a real 26.3 server, test `TestConfigPersistsAcrossRestart`). Only the keys the image manages (`enable-rcon`, `rcon.password`, `rcon.port`, `server-port`) are read-only in the form.
- **No key is ever lost.** Writing follows these rules:
  - **Read-modify-write**, never regenerating the file from the schema. Only changed keys change.
  - Unknown keys, line order, comments and blank lines are kept as they are.
  - Escaping follows the Java `.properties` format (`\uXXXX`, `\:`, `\=`, multi-line values), because Minecraft reads it that way. This matters for a `motd` with `§` colour codes.
  - Writing is atomic (temporary file, then `rename`), and a `server.properties.bak` copy of the previous version is kept.
  - If the file changed on disk since the form was opened (Minecraft rewrites it on start), Warden detects the conflict, reads the file again and re-applies only the user's changes.
- The same rules apply to Paper and Spigot YAML (`Node` API of `yaml.v3`).
- **Paper / Spigot:** form for the main settings of `paper-world-defaults.yml`, `spigot.yml` and `bukkit.yml` (anti-xray, entity limits, redstone engine…). Paper 26.4 moved the last two into `paper-world-defaults.yml`: the form follows the files present on disk.
- **Lists:** whitelist, ops and bans (players and IPs) edited as lists. Name → UUID resolution goes through the Mojang API.
- **Fallback editor** for mod and plugin configuration files (YAML, TOML, JSON), with a syntax check before saving.
- Changes that need a restart are flagged by a "Restart to apply" banner.

### 3.4 Console
- Live container logs over WebSocket.
- Commands sent through **RCON**, with a history of typed commands. The input waits for the connection, so no command is lost.

### 3.5 Live monitoring (lightweight)
- Vitals card on the server page, refreshed every ~2 s over WebSocket: **main thread** (average tick time against its target through `tick query`, 1.20.3+, with the P95; warning above 40 ms), **TPS** (`tps` on Paper, otherwise derived from the tick time), **CPU in cores** ("1.2 cores of 4", Docker stats), **memory** used against the limit, **players** with their names (RCON `list`). An unavailable value shows "n/a".
- **No history is stored.** One collection per watched server, shared between tabs; nothing runs when nobody is looking.

### 3.6 Logs
- **Logs tab (the past):** reads `logs/latest.log` and the `*.log.gz` archives directly through `os.Root`, without following links and without copying into the database. File picker, level filter (Info, Warning, Error, attached continuation lines), text search, jump to next error, paging. RCON connection lines are hidden, as in the console.
- **Error detection** runs for each running server: an exception raised once the server is online creates an event and a badge (once per distinct error and per session); exceptions during startup go to the activity log without a badge; a new report in `crash-reports/` and a repeated "Can't keep up!" (3 times in 5 minutes) create an event and a badge. The badge clears when the admin opens the Logs tab.
- **Pattern alerts** (M5): in the Logs tab, up to 20 regular expressions per server (200 characters), tried against the displayed lines before saving. A matching line creates a "Pattern matched" event (sent to the destinations that ticked it), at most once every 5 minutes per pattern, with the number of matches held back meanwhile.
- **Activity** (top menu): "Server events" (crashes, restarts, detected errors, backups, restores, starts by reconciliation) and "Your actions" (the audit, recorded since M1), filterable by server, newest first. Kept 30 days, configurable in `warden.yaml`, purged automatically.

### 3.7 Backups
- **Kinds:** `auto` (scheduled), `manual` (button, with an optional note), `safety` (before a restore), `upgrade` (before a version change), `deleted` (archive of a deleted server).
- **Content:** all of `data/` except `logs/`, caches and downloaded code (`cache/`, `libraries/`, `versions/`, `.fabric/`) and temporary files. Symbolic links are never followed. The `tar.zst` archive is verified before it is renamed into place.
- **Hot backups:** RCON `save-off`, `save-all flush`, archive, then `save-on`, guaranteed even on failure; nothing is announced to players. One backup or restore at a time per server; starting or stopping meanwhile is refused with a clear message.
- **Schedule per server** (Backups tab, and at creation): Off, Every 6 h, Every night at [time], Every week, or "Advanced" cron; the machine's local time (`/etc/localtime` mounted into the Warden container, or `TZ`). Default: **every night at 4:00, keep 7**. A scheduled backup is skipped if the server has not run since the last one; a slot missed while Warden was off is caught up once at start.
- **Rotation:** only `auto` backups; the last N are kept (default `defaults.backup_retention`, 7). Others stay until deleted.
- **Restore** from the interface, confirmed in the row without a dialog: the archive is verified, the server stopped, a `safety` backup taken, all of `data/` replaced, then the server started again if it was running. Extraction refuses absolute paths, `..` and links.
- **Download** of the archive as a stream, with a meaningful file name.
- **Disk:** free space shown, a warning under 10 %, a backup refused when space is short (a refused scheduled backup creates an event).
- **Global Backups page:** free space and, for each server, the count, size, last and next backup; a "Deleted servers" section with their archives to download or remove.

### 3.8 Mods, plugins and modpacks (through the image)
- **Warden pins, the image installs.** Each server has a list of requested mods. Warden picks the exact version of each one and of each required dependency (transitively, newest compatible release, else beta, never alpha) and passes the exact list to the itzg image (`MODRINTH_PROJECTS=slug:versionId`, `CURSEFORGE_FILES=slug:fileId`, `MODRINTH_DOWNLOAD_DEPENDENCIES=none`), which installs exactly those files. Warden never downloads a `.jar` itself. A dependency already installed from the other site (Fabric API from Modrinth and from CurseForge) is installed once. Servers created before J6 are pinned to the jars they already run, in the background.
- **Adding:** built-in search over Modrinth (no key, generic User-Agent `warden/<version>`) or CurseForge (with the user's key), chosen with a selector the browser remembers; or a pasted Modrinth or CurseForge link or ID. A link to a specific version locks it: no update is offered and it stays on a Minecraft version change. A CurseForge mod whose author forbids downloads by other tools is marked and cannot be added. Plugins for Paper, mods for Fabric and NeoForge; a Vanilla server takes none.
- **CurseForge:** goes through the user's key when it is set (searches, pinned files, `CF_API_KEY` for the image); without it, through the image's own key, unpinned. Warden never logs either key.
- **Updates:** Warden checks Modrinth and CurseForge in the background (every `monitoring.mod_update_interval`) and on "Check now" (at most once a minute). A mod with a newer compatible version gets a badge ("Update: 0.9.4 (3 days ago)"); locked mods and dependencies do not. The server card says "3 updates"; a modpack says "New pack version: X". "Update" (or "Update all (n)") shows the dependencies added or removed, re-pins, and applies at the next start; a cold backup is taken before that start, and "Go back to …" restores the previous list. No notification is sent.
- **Jars added by hand:** recognised by their fingerprint (Modrinth hashes, CurseForge fingerprints) during the check, with their project and update badge; one Warden cannot tell can be linked to a project through the search. "Update" on such a jar disables it (renamed, never deleted) and adds the project as a pinned entry.
- **Seeing what runs:** each `.jar` in `mods/` or `plugins/` is described from its own metadata (name, version, authors, description, icon, dependencies), grouped by origin: added in Warden, dependency, added by hand (a modpack's jars are in its own card, below, or grouped as "modpack" when its list cannot be read). Jars added by hand are never deleted by Warden. The mod count appears under the server name everywhere.
- **Disable, re-enable, remove** an entry (applies on the next start); a file added by hand is disabled by renaming it to `.jar.disabled`, or deleted. Disabling a mod others depend on says so first.
- **Modpacks:** found by name or link on Modrinth or CurseForge, then created in a version picked from a list (the latest release by default); the Minecraft version comes with it and picks Java. A server is only created from a modpack that was found, or from its file: a `.mrpack` for Modrinth, the main `.zip` for CurseForge (not the server one, which has no manifest). That zip is required when the author forbids automatic downloads, and such a pack cannot change version from Warden. Without a CurseForge key, the link and Minecraft version are typed and not checked.
- **A modpack's content:** a card lists every mod of the pack (read from its manifest with HTTP Range requests, never the whole file) and what became of it: installed, download refused by the site, missing after an image failure, ready (its file waits in `downloads/`), at the next start, left out by the image (client mods), or excluded. Problems come first, then the excluded mods, then the rest folded with a filter. A mod can be **excluded** or **put back**; it applies at the next start (`CF_EXCLUDE_MODS` with project ids, `MODRINTH_EXCLUDE_FILES` with file names) and that start alone forces the image to resynchronise the pack (`CF_FORCE_SYNCHRONIZE`, `MODRINTH_FORCE_SYNCHRONIZE`), without which the image ignores a new exclusion. Excluding a mod others need asks first. A jar carried in the pack's zip (`overrides/mods/`) is excluded by its file name (`CF_OVERRIDES_EXCLUSIONS`, `MODRINTH_OVERRIDES_EXCLUSIONS`); a new pack version that renames it drops the exclusion from its line, and the card keeps it listed to put back. Exclusions outlive a pack version change and its rollback. Without a CurseForge key the card invites to add one and a mod can be excluded by its slug.
- **Importing a mod file:** a `.jar`, or a `.zip` of jars (taken out flat; at most 100 jars, 10,000 entries, 512 MiB), dropped or picked in the Add card. Only jars Warden reads as a mod or plugin for the server's loader are accepted, nothing is overwritten, and a jar already on the server under another name is refused. A jar that is a CurseForge pack's missing file (same fingerprint) goes to `downloads/` under the pack's file name, where the image takes it instead of downloading it; a failed row of the pack card offers that import directly.
- **Image errors in plain words:** if the container stops before Minecraft opened `logs/latest.log`, the image could not prepare the server. This signal depends on no text. The server stays stopped: Warden does not restart it, neither right away nor when the machine reboots. A missing dependency reported by Fabric counts too. When the log holds a known message, the page names the mod and offers the action that unblocks it:
  - a mod not found or without a compatible version: remove it;
  - a missing dependency: add it;
  - after a version change: go back to the previous version;
  - CurseForge files whose authors forbid automatic downloads: the list of files, with each download page's link. For a modpack, they are imported from the pack card (or dropped by hand into `servers/<id>/downloads`, which the image reads), or the mod is excluded;
  - a download the site refused (HTTP 403 after the image's retries): import its file, or exclude it from the pack.

  Without a known message, the page says the image could not prepare the server and points to the logs.
- **Per-server `compose.yaml`:** a readable copy of what Warden gives Docker, shown (passwords masked) and downloadable in Configuration › Warden. It lets you run the server without Warden (`docker compose up -d` in its folder, with Warden stopped).

### 3.9 Changing the Minecraft version (or the modpack's)
1. The user picks the target version (or the pack version, from the list of its versions).
2. Warden says what will happen: a backup first, then a compatibility report, one line per mod: moves to version X, no compatible version (will be disabled), stays (locked), stays but may crash (locked on a version not made for the target), cannot be checked (a jar added by hand Warden does not know), or site unreachable (keeps its version). Jars added by hand are reported, never changed. The confirm button says how many mods will be disabled.
3. After confirmation, Warden stops the server, takes an `upgrade` backup, re-pins the mods that follow and their dependencies, disables those with no version for the target ("Disabled: no version for Minecraft 26.4", turned back on in one click once a version exists), changes the version and re-creates the container.
4. **"Go back to …"** restores the `upgrade` backup, the previous version and the previous mod list (disabled mods back on) in one click, after a confirmation that says what will be lost.
5. A **downgrade** shows a strong warning (risk for the world) and suggests "Go back to …" instead when the backup exists.

### 3.10 Scheduled tasks
- In Configuration › Warden: a cron expression per server (presets or free cron). Actions: **restart** or **command** (backups have their own schedule, § 3.7).
- In-game warnings before the time (up to 5, from 5 s to 1 h; by default 5 min, 1 min and 10 s) with editable text containing `{delay}`. The restart happens even with players online.
- A scheduled restart succeeds once the server is back online (up to 15 minutes); otherwise it is a `task_failed` event.
- A server that is not online at the scheduled time: the task is skipped (event in the activity log). Slots missed while Warden was off are not caught up. A scheduled restart is not an admin action: it does not go into the audit.

### 3.11 Quick player actions
- "Online" section of the Players tab (and links from the names in the Vitals card): for each connected player, a coloured initial, their details (game mode, position, health when the server gives them) and actions: private message, game mode, teleport to another connected player, op/deop, whitelist, kick and ban with an optional reason (confirmed in the row).
- The name must be exactly that of a connected player; free text fits on one line, with no control character and no `§`. Each action goes into the audit, never the text of a message.

### 3.12 Notifications
- **Destinations** set in the Settings page: Discord (embed, no mention possible, game text escaped), ntfy, Gotify, and a **signed JSON webhook** (HMAC-SHA256, format in `docs/webhooks.md`). Each picks its events among 13 categories; by default problems only (crash, restarts given up, image failure, backup, restore or version change failure, pattern matched). Started/stopped are only sent when the admin did not do it. A "Send a test" button.
- **Nothing is lost:** each destination follows the event log with its own cursor in the database. A failing destination retries (10 s, 30 s, 1 min, 2 min, 5 min, then every 10 min) for an hour without blocking the others, then gives up with an event in the activity log; a permanent refusal (4xx) gives up at once. A new destination starts from now, without the history.

### 3.13 Interface
- Vue 3 + TypeScript, **simple responsive** (usable on a phone, designed for the desktop first).
- **Full French and English** through vue-i18n. The backend returns error codes, never translated text.
- The design (screens, visual system, components) was decided with the user and is documented in `DESIGN.md`.

## 4. Deployment

- **`deploy/compose.yaml`**:
  - service `warden`: image `ghcr.io/v4lgrind/warden`, mounts `docker.sock` and `./data` at `/data`;
  - service `caddy` in the **`proxy` profile**, enabled with `docker compose --profile proxy up -d`.
- **Warden's configuration**: pre-filled `warden.yaml` (§ 2.5). `WARDEN_*` environment variables can override any key. Only `WARDEN_DATA_DIR` must be an environment variable, since it says where the YAML lives.
- **Updating Warden:** pull the new image (or the new source and rebuild) and `docker compose up -d`. Database migrations run on start.

## 5. Tests

| Level | Tool | Scope |
|---|---|---|
| Config round-trip | `testing` + corpus of real files | `server.properties`, Paper YAML and `warden.yaml`: reading then writing without a change gives a **byte-identical** file; changing a key changes only its line; unknown keys and escapes are kept |
| Go unit tests | `testing` | Written **test-first**: config schema, log parsing, port allocation, mod dependencies, backup retention… |
| Go integration | `go test -tags integration`, real Docker | Lifecycle of a real itzg server, RCON, backup and restore, scheduled restart, Pocket ID sign-in |
| External APIs | Recorded HTTP fixtures in unit tests | Modrinth, CurseForge, Mojang |
| Frontend | **Vitest** + Vue Test Utils | Components, stores, i18n (no key missing between French and English) |
| E2E | **Playwright**, real Docker | Key journeys: first start, sign-in, server creation, console, configuration, mods, version change, backups, crash, SSO + notification |
| CI | **GitHub Actions** | Lint (`golangci-lint`, `eslint`, `vue-tsc`), unit tests, integration tests, E2E, image build |

## 6. Repository layout

```
cmd/warden/              entry point
internal/
  api/                   HTTP + WebSocket handlers
  audit/                 admin action log
  auth/                  sessions, argon2id, OIDC
  config/                warden.yaml: load, validate, write, hot reload
  console/               live logs + commands
  diskspace/             free disk space
  docker/                Docker SDK wrapper (containers, stats, events) and a fake for tests
  imagelog/              reading the image's errors
  mcconfig/              server.properties + Paper/Spigot schema, read/write
  mclog/                 Minecraft log parsing
  mcversions/            Minecraft version catalogue
  modmeta/               metadata read from .jar files
  modrinth/              Modrinth client
  mods/                  requested mods
  mojang/                name → UUID lookup
  notify/                destinations (Discord, ntfy, Gotify, webhook) and dispatcher
  pocketidtest/          Pocket ID container for integration tests
  servers/               lifecycle, reconciliation, ports, backups, logs, tasks, players
  store/                 SQLite and goose migrations
web/                     Vue SPA (embedded through go:embed at build time)
deploy/                  compose.yaml, Dockerfile
docs/                    guides, this specification, design notes
```

## 7. Milestones

Estimates assume part-time work, not counting learning Go. Each milestone is shippable and usable. All seven are done.

| Milestone | Content | "Done" criterion | Time |
|---|---|---|---|
| **M0** Foundation + design | UI design; Go + Vue skeleton; `go:embed`; `warden.yaml` loading (default template, env overrides, validation); SQLite + migrations; compose (with proxy profile); Dockerfile; CI; French/English i18n | `docker compose up` serves a French/English page; CI is green | ~1 wk |
| **M1** First server | First start + username/password sign-in; create, start, stop and delete a **Vanilla** server; live console (logs + RCON); audit recorded | I create a Vanilla server from the UI, join it in game and type a command in the console | ~1.5 wk |
| **M2** Configuration | Full `server.properties` form + Paper/Spigot settings; whitelist/ops/bans lists; Paper, Fabric, NeoForge; pre-filled memory; automatic ports; EULA; fallback editor | I change the difficulty and max players from my phone, without touching a file | ~1.5 wk |
| **M3** Operations | Live monitoring; logs (history, search, error detection); activity screen; manual and scheduled backups + restore; automatic restart on crash; autostart and reconciliation | I cause a crash, the server restarts on its own and I see the error; I restore a backup | ~1.5 wk |
| **M4** Mods & versions | Mods through the image: Modrinth search, pasted Modrinth / CurseForge link, automatic dependencies, enable/disable, reading `.jar` files; create from a modpack; version change with a backup and "Go back to …"; image errors in plain words; per-server `compose.yaml` | I install a Fabric mod with its dependencies, then move the server to the next version with an automatic backup | ~2 wk |
| **M5** Comfort | OIDC SSO (Pocket ID) with account linking; Settings page that writes `warden.yaml` (hot reload); Discord, ntfy, Gotify and signed webhook notifications, without loss; pattern alerts; scheduled tasks; quick player actions | I sign in through Pocket ID and get a Discord notification when the server crashes | ~1.5 wk |
| **M6** Mods in Warden | The user's CurseForge key (Settings, `CF_API_KEY` for the servers); every mod and dependency pinned by Warden, installed by the image; CurseForge search; update badges and one-click updates with a backup before the next start; jars added by hand recognised, linked and updated; per-mod compatibility report before a version change, incompatible mods disabled | I add a CurseForge mod from the search, update a mod in one click, and change version with a mod disabled, the server starting each time | ~2 wk |

**v1 total: ~9 weeks.**

## 8. Assumptions to check along the way

1. A `.jar` (or a `.zip` of jars) can be imported from the interface (§ 3.8); a `.jar` copied by hand into `mods/` is read and listed too, never deleted by Warden. A modpack can be uploaded as a file (`.mrpack`, `.zip`).
2. Backups are compressed with zstd (`.tar.zst`).
3. Backups are stored in `WARDEN_DATA_DIR/backups`, on the same disk as the servers.
