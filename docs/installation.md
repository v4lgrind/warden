# Installation

Warden ships as one Docker image and a `compose.yaml`. It needs a Linux machine with Docker Engine and the Compose plugin.

## 1. Get the files and prepare the data folder

```sh
git clone https://github.com/v4lgrind/warden.git
cd warden

sudo mkdir -p /srv/warden && sudo chown 1000:1000 /srv/warden
```

`/srv/warden` holds everything Warden manages:

```
/srv/warden/
  warden.yaml                      Warden's settings (created on first start)
  warden.db                        servers, tasks, activity log, account
  servers/<id>/data/               each Minecraft server's files
  servers/<id>/compose.yaml        to run that server without Warden
  backups/<id>/*.tar.zst           backups
```

Warden mounts this folder **at the same path** inside its container, so the server containers it creates can use the same paths on the host. Use another folder with `WARDEN_DATA_DIR` (below).

## 2. Settings for compose

Compose reads `deploy/.env`. The only required value is the group that owns the Docker socket:

```sh
echo "DOCKER_GID=$(stat -c %g /var/run/docker.sock)" > deploy/.env
```

Other values you can add to `deploy/.env`:

| Variable | Default | What it does |
|---|---|---|
| `WARDEN_DATA_DIR` | `/srv/warden` | Data folder (must exist and be writable by `WARDEN_UID:WARDEN_GID`) |
| `WARDEN_UID`, `WARDEN_GID` | `1000` | User Warden runs as. If you change them, set `data.uid` / `data.gid` in `warden.yaml` to the same values |
| `WARDEN_HTTP_BIND` | `127.0.0.1` | Address the web interface is published on. Use `0.0.0.0` **only** behind HTTPS |
| `WARDEN_HTTP_PORT` | `8080` | Port the web interface is published on |
| `WARDEN_DOMAIN` | `localhost` | Domain for the bundled Caddy (HTTPS) |

## 3. Start Warden

Choose one:

**Behind the bundled Caddy (automatic HTTPS).** Point your domain's DNS at the machine, open ports 80 and 443, then:

```sh
echo "WARDEN_DOMAIN=warden.example.org" >> deploy/.env
docker compose -f deploy/compose.yaml --profile proxy up -d --build
```

**Behind your own reverse proxy**, or just locally:

```sh
docker compose -f deploy/compose.yaml up -d --build
```

The first build takes a few minutes. Then open the interface and create the admin account. That account is the only one; the first visitor to reach a fresh Warden creates it, so do this right away.

Finally, in **Settings › General**, set the **public URL** (e.g. `https://warden.example.org`): sign-in with SSO and the links in notifications need it.

## Your own reverse proxy

Proxy to `127.0.0.1:8080` (or `WARDEN_HTTP_PORT`). Warden needs:

- **WebSockets** (console and live vitals);
- `X-Forwarded-Proto: https`, so the session cookie is marked `Secure`;
- the original `Host`, or `X-Forwarded-Host`.

Caddy:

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
    proxy_read_timeout 1h;
}
```

## Players and firewall

Players connect **directly** to each Minecraft server, not through Warden. Each server gets a host port from the range `25565–25664` (change it in Settings › General). Open the ports you use in your firewall or router. The web interface port never needs to be reachable by players.

## Updating

```sh
cd warden
git pull
docker compose -f deploy/compose.yaml up -d --build
```

Database migrations run on start. Your Minecraft servers keep running while Warden restarts.

## Backing up Warden itself

Warden backs up your worlds into `/srv/warden/backups`, **on the same disk**. To survive a disk failure, copy the whole data folder elsewhere from time to time (`warden.db` and `warden.yaml` included; both are readable by their owner only).

## Running a server without Warden

Each server folder has a `compose.yaml`, a readable copy of what Warden gives Docker (also downloadable in **Configuration › Warden**). With Warden stopped, `docker compose up -d` in `servers/<id>/` runs that server on its own.

## Uninstalling

```sh
docker compose -f deploy/compose.yaml --profile proxy down
```

This stops Warden only. Your Minecraft containers are named `warden-<id>` and labelled `warden.managed=true`; stop or remove them with Docker, then delete the data folder if you no longer need the worlds and backups.
