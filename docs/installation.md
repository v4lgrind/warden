# Installation

Warden ships as one Docker image (`ghcr.io/v4lgrind/warden`, amd64 and arm64) and a `compose.yaml`. You only need that file, no clone. It needs a Linux machine with Docker Engine and the Compose plugin 2.23 or later (`docker compose version`).

## 1. Get the files and prepare the data folder

```sh
mkdir warden && cd warden
curl -fsSLO https://github.com/v4lgrind/warden/releases/latest/download/compose.yaml

mkdir data
```

Warden and the Minecraft servers run as user `1000:1000`. If `id -u` shows another number, give them the folder (`sudo chown 1000:1000 data`), or make them run as you (see `WARDEN_DATA_UID` below).

`data` holds everything Warden manages:

```
data/
  warden.yaml                      Warden's settings (created on first start)
  warden.db                        servers, tasks, activity log, account
  servers/<id>/data/               each Minecraft server's files
  servers/<id>/compose.yaml        to run that server without Warden
  backups/<id>/*.tar.zst           backups
```

Warden sees this folder as `/data` inside its container and asks Docker where it lives on the host, so the server containers it creates mount the right folders. To keep it elsewhere, change `source: ./data` in `compose.yaml`. The folder must exist: if it does not, `docker compose up` stops with `bind source path does not exist`.

## 2. Settings for compose

Nothing is required. Compose reads optional values from `.env` next to `compose.yaml`:

| Variable | Default | What it does |
|---|---|---|
| `WARDEN_HTTP_BIND` | `127.0.0.1` | Address the web interface is published on. Use `0.0.0.0` **only** behind HTTPS |
| `WARDEN_HTTP_PORT` | `8080` | Port the web interface is published on |
| `WARDEN_DOMAIN` | `localhost` | Domain for the bundled Caddy (HTTPS) |
| `WARDEN_IMAGE` | `ghcr.io/v4lgrind/warden:latest` | Image to run. Pin a version with e.g. `ghcr.io/v4lgrind/warden:0.1` |

Warden's container starts as root only to join the group that owns the Docker socket (its number differs between machines), then runs as `1000:1000`. To make Warden and the Minecraft servers run as another user, owner of `data`, add to the `warden` service in `compose.yaml`:

```yaml
    environment:
      WARDEN_DATA_UID: 1001
      WARDEN_DATA_GID: 1001
```

Set both, and through the environment rather than `data.uid` in `warden.yaml`: Warden reads them before it starts, to choose its own user. With rootless Docker, set both to `0`.

## 3. Start Warden

Choose one:

**Behind the bundled Caddy (automatic HTTPS).** Point your domain's DNS at the machine, open ports 80 and 443, then:

```sh
echo "WARDEN_DOMAIN=warden.example.org" >> .env
docker compose --profile proxy up -d
```

**Behind your own reverse proxy**, or just locally:

```sh
docker compose up -d
```

Then open the interface and create the admin account, the only one. Warden asks for a **setup code**, so that nobody else can create it before you. It is in the logs:

```sh
docker compose logs warden | grep "setup code"
```

The code changes each time Warden restarts, until the account exists.

Finally, in **Settings › General**, set the **public URL** (e.g. `https://warden.example.org`): sign-in with SSO and the links in notifications need it.

## Your own reverse proxy

Proxy to `127.0.0.1:8080` (or `WARDEN_HTTP_PORT`). Warden needs:

- **WebSockets** (console and live vitals);
- `X-Forwarded-Proto: https`, so the session cookie is marked `Secure`;
- the original `Host`, or `X-Forwarded-Host`;
- `X-Forwarded-For` **set by the proxy**, with the visitor's address last. Sign-in attempts are limited per address: a proxy that passes on the visitor's own header lets an attacker guess passwords without limit.

Caddy (it sets all of them by itself):

```
warden.example.org {
	reverse_proxy 127.0.0.1:8080
}
```

nginx:

```nginx
location / {
    proxy_pass http://127.0.0.1:8080;
    proxy_http_version 1.1;
    proxy_set_header Upgrade $http_upgrade;
    proxy_set_header Connection "upgrade";
    proxy_set_header Host $host;
    proxy_set_header X-Forwarded-Proto $scheme;
    proxy_set_header X-Forwarded-For $remote_addr;
    proxy_read_timeout 1h;
}
```

**Coming from Warden 0.2.1 or earlier with nginx:** the example had no `X-Forwarded-For` line. Add it to your own configuration; updating Warden does not.

Warden believes these headers from any private address. If other machines or containers can reach its port directly, name your proxy in `warden.yaml` so that only it is believed: see `server.trusted_proxies` in [configuration.md](configuration.md).

## Players and firewall

Players connect **directly** to each Minecraft server, not through Warden. Each server gets a host port from the range `25565–25664` (change it in Settings › General). Open the ports you use in your firewall or router. The web interface port never needs to be reachable by players.

## Updating

```sh
cd warden
docker compose pull
docker compose up -d
```

With a pinned `WARDEN_IMAGE`, change the version in `.env` first. Read the [release notes](https://github.com/v4lgrind/warden/releases) for changes to `compose.yaml` itself.

To check that an image was really built by this repository (releases after 0.2.1), with the [GitHub CLI](https://cli.github.com):

```sh
gh attestation verify oci://ghcr.io/v4lgrind/warden:latest --repo v4lgrind/warden
```

Database migrations run on start. Your Minecraft servers keep running while Warden restarts.

**Coming from an install that cloned the repository** (data in `/srv/warden`): download the new `compose.yaml` into an empty folder, then replace `source: ./data` with `source: /srv/warden` before `docker compose up -d`. Stop the old one first with `docker compose -f deploy/compose.yaml down` in the clone.

## Backing up Warden itself

Warden backs up your worlds into `data/backups`, **on the same disk**. To survive a disk failure, copy the whole data folder elsewhere from time to time (`warden.db` and `warden.yaml` included; both are readable by their owner only).

## Running a server without Warden

Each server folder has a `compose.yaml`, a readable copy of what Warden gives Docker (also downloadable in **Configuration › Warden**). With Warden stopped, `docker compose up -d` in `servers/<id>/` runs that server on its own.

## Building from source

Clone the repository, then `docker build -f deploy/Dockerfile -t warden:local .` and set `WARDEN_IMAGE=warden:local` in `.env`.

## Uninstalling

```sh
docker compose --profile proxy down
```

This stops Warden only. Your Minecraft containers are named `warden-<id>` and labelled `warden.managed=true`; stop or remove them with Docker, then delete the data folder if you no longer need the worlds and backups.
