# Configuration

Most settings live in the interface: each server's settings in its **Configuration** tab, and Warden's own settings in the **Settings** page. Behind the Settings page is a plain YAML file you can also edit by hand.

## `warden.yaml`

Warden creates `$WARDEN_DATA_DIR/warden.yaml` on first start from a commented template ([`internal/config/warden.example.yaml`](../internal/config/warden.example.yaml)). It is readable by its owner only (`0600`), since it can hold secrets.

| Key | Default | Meaning |
|---|---|---|
| `server.listen` | `:8080` | Address Warden listens on inside its container (restart needed) |
| `server.public_url` | empty | Public URL, e.g. `https://warden.example.org`. Needed for SSO and for links in notifications. Must start with `http://` or `https://` |
| `server.trusted_proxies` | empty | Reverse proxies whose `X-Forwarded-*` headers are believed: addresses or networks, comma separated, e.g. `172.18.0.1, 10.0.0.0/8`. Empty: any private address. Give the address **Warden** sees: for a proxy on the host, with Warden in Docker, that is the gateway of Warden's Docker network |
| `data.uid`, `data.gid` | `1000` | Owner of the Minecraft server files (restart needed). Set them with `WARDEN_DATA_UID` / `WARDEN_DATA_GID`: Warden itself then runs as that user too |
| `ports.min`, `ports.max` | `25565`, `25664` | Port range handed to new servers |
| `defaults.memory_mb.<type>` | 2048 / 2048 / 3072 / 4096 / 6144 | Memory offered when creating a Vanilla / Paper / Fabric / NeoForge / modpack server |
| `defaults.backup_retention` | `7` | Scheduled backups kept per server |
| `oidc.*` | off | Sign-in with an OpenID Connect provider: see [sso.md](sso.md) |
| `notifications.language` | `fr` | Language of notification messages: `fr` or `en` |
| `notifications.destinations` | `[]` | Where notifications go: see [notifications.md](notifications.md) |
| `journal.retention_days` | `30` | How long the activity log is kept |
| `curseforge.api_key` | empty | Your CurseForge API key (free, [console.curseforge.com](https://console.curseforge.com)): CurseForge search and update checks, and the key servers download CurseForge files with. A secret. See below |
| `monitoring.mod_update_interval` | `6h` | How often Warden checks for mod updates |

### Editing by hand

Warden watches the file. When you save it:

- a valid change applies right away, without a restart, except `server.listen` and `data.*`: the Settings page then says Warden must be restarted;
- an invalid file is **rejected**: Warden keeps the previous settings and the Settings page shows the error and its line.

When the Settings page saves, it changes only the lines concerned. Your comments, key order and any keys Warden does not know stay as they are.

## Environment variables

Any single value can be forced with an environment variable named `WARDEN_` + its path in capitals, dots replaced by underscores:

| Key | Variable |
|---|---|
| `ports.min` | `WARDEN_PORTS_MIN` |
| `server.public_url` | `WARDEN_SERVER_PUBLIC_URL` |
| `oidc.client_secret` | `WARDEN_OIDC_CLIENT_SECRET` |
| `defaults.memory_mb.paper` | `WARDEN_DEFAULTS_MEMORY_MB_PAPER` |

Precedence: built-in defaults < `warden.yaml` < environment. A value forced by the environment shows as locked in the Settings page. Lists (notification destinations) can only be set in the file or the page.

One variable is not a key: `WARDEN_DATA_DIR` says where `warden.yaml` and everything else live, and must be set. The Docker image sets it to `/data`.

To pass a variable with compose, add it under `environment:` of the `warden` service in `compose.yaml`:

```yaml
    environment:
      WARDEN_OIDC_CLIENT_SECRET: ${OIDC_SECRET}
```

## CurseForge key

Set it in **Settings › General › CurseForge** (with a **Test the key** button), or with `WARDEN_CURSEFORGE_API_KEY`. Servers receive it as `CF_API_KEY` when they next start (Warden rebuilds each container then, after a change from Settings or after starting with `WARDEN_CURSEFORGE_API_KEY` set; the world folder stays); the `compose.yaml` Warden writes for each server holds `CF_API_KEY: ${CF_API_KEY}`, never the key itself.

CurseForge keys start with `$2a$10$`. In a compose file or a compose `.env` file, `$` starts a variable: **double every `$`** (`$$2a$$10$$…`), or set the key from the Settings page instead.

To run a server's `compose.yaml` without Warden, give it the key the same way: `CF_API_KEY='…' docker compose up -d` in its folder, or a `.env` file next to it (with every `$` doubled).

## Time zone

Scheduled backups and tasks follow the machine's local time, through `/etc/localtime` mounted into the container. To use another zone, add `TZ: Europe/Paris` (for example) under `environment:`.

## Secrets

The OIDC client secret, Discord webhook URLs, ntfy and Gotify tokens and webhook signing secrets are stored in `warden.yaml` (or come from the environment). The interface never sends them back to the browser: it only shows that one is saved. Leave the field empty to keep it; use **Clear** to remove it.
