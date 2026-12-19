# Development

## Prerequisites

- **Go** 1.27 or newer
- **Node.js** 22.18+ (or 24.12+) and npm
- **Docker**, for the integration and end-to-end tests
- [`golangci-lint`](https://golangci-lint.run) for `make lint`

## Build and run

The Vue app is built into `web/dist` and embedded into the Go binary, so build it first:

```sh
make web      # npm ci + type-check + vite build
make build    # bin/warden
```

Run it against a throwaway data folder:

```sh
WARDEN_DATA_DIR=$(mktemp -d) \
WARDEN_SERVER_LISTEN=127.0.0.1:8090 \
WARDEN_DATA_UID=$(id -u) WARDEN_DATA_GID=$(id -g) \
./bin/warden
```

Open <http://127.0.0.1:8090> and create the account with the setup code printed in the terminal. The user running it needs access to the Docker socket. `WARDEN_DATA_UID`/`GID` let Minecraft containers write into a folder you own.

After a change in `web/`, run `cd web && npm run build-only` and restart the binary.

## Tests

| What | Command | Needs |
|---|---|---|
| Go unit tests | `make test` | no network: CI runs them offline, so a real API call fails the job |
| Go linters | `make lint` | golangci-lint |
| Go integration tests | `make integration` | Docker; starts real Minecraft servers and Pocket ID (~35 min) |
| Web unit tests | `cd web && npx vitest run` | — |
| Type check and lint | `cd web && npm run type-check && npm run lint` | — |
| End-to-end | `cd web && npx playwright install chromium && npx playwright test` | Docker; builds and starts Warden on port 8099, and a fake Modrinth on 172.17.0.1:8097 |
| Build from a clean export, as CI does | `make clean-check` | — |

Integration tests are behind the `integration` build tag. `TestCurseForgePinned` needs a real CurseForge key and runs only locally: `WARDEN_TEST_CURSEFORGE_API_KEY='…' make integration` (CI skips it). A real server takes about 30 s to start, nearly all of it Java, so each server type has one world (`TestVanillaWorld`, `TestPaperWorld`, `TestFabricWorld`, `TestModpackWorld`) whose test goes through it in steps: add a step before adding a world. A check on what the image installs uses `SETUP_ONLY` and starts no Minecraft. End-to-end tests run on a desktop and a phone viewport; the long journeys with real servers run on one of the two (see `web/playwright.config.ts`).

End-to-end tests use fakes by default, so a rerun spends no rate limit: a fake Modrinth (`internal/fakemodrinth`, a few Fabric mods with generated jars, reached by Warden through `WARDEN_MODRINTH_URL` and by the server image through `MODRINTH_API_BASE_URL`) and an offline-mode server for the whitelist, so Mojang's profile API is never asked. `REAL_APIS=1 npx playwright test` uses the real Modrinth and Mojang instead. Fake and real must stay interchangeable: a journey that needs a new mod or route gets it in the fake first. The fake listens on the default Docker bridge address; set `E2E_BRIDGE_IP` if Docker uses another.

Everything above runs in CI on every pull request (`.github/workflows/ci.yml`), end-to-end tests with the fakes. On `main` and every night at 03:00 UTC, the same workflow runs with the real APIs. GitHub turns the nightly run off after 60 days without activity on the repository: turn it back on in the Actions tab.

## Project layout

```
cmd/warden/          entry point
internal/api/        HTTP and WebSocket handlers
internal/servers/    server lifecycle, supervisor, backups, logs, tasks, players
internal/config/     warden.yaml: load, validate, write, hot reload
internal/notify/     notification destinations and dispatcher
internal/auth/       accounts, sessions, OIDC
internal/store/      SQLite and migrations (goose)
internal/docker/     Docker SDK wrapper, and a fake engine for tests
internal/…           Minecraft config schema, log parsing, mods, Modrinth, Mojang
web/src/             Vue 3 + TypeScript app (views, components, i18n)
web/e2e/             Playwright tests
deploy/              Dockerfile, compose.yaml (self-contained, published with each release)
docs/                user guides, specification, design notes
```

The full picture is in the [specification](spec.md); the visual system (colours, type, components) is in [`DESIGN.md`](../DESIGN.md).

## Conventions

- Tests come first: a change starts with a test that fails.
- The backend returns error **codes**; the interface translates them. Every visible text exists in French and English (`web/src/i18n/locales/`), and a test checks that no key is missing.
- Configuration files written by Warden (`server.properties`, Paper/Spigot YAML, `warden.yaml`) are edited in place: never regenerate them, never lose a comment or an unknown key.
- No secret (passwords, tokens, webhook addresses) in logs, API responses, events or error messages.
- Code, comments and commit messages in English. Commits follow [Conventional Commits](https://www.conventionalcommits.org) (`feat(scope): …`, `fix(scope): …`).
- Web code style: single quotes, no semicolons (Prettier and ESLint configs in `web/`).

## Releasing

Pushing a tag `vX.Y.Z` runs `.github/workflows/release.yml`: it builds the image for `linux/amd64` and `linux/arm64` (Go cross-compiles, no emulation), pushes it to `ghcr.io/v4lgrind/warden` as `X.Y.Z`, `X.Y` and `latest`, attaches a signed proof of origin, then creates a GitHub release with generated notes.

```sh
git tag v0.1.0
git push origin v0.1.0
```
