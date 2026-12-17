# Contributing to Warden

Thanks for your interest! Warden is a small project with one maintainer, so a short note before a big change saves everyone time.

## Reporting a bug

Open an issue with:

- what you did, what you expected, and what happened;
- your Warden version (at the bottom of the Settings page, or `curl -s http://127.0.0.1:8080/api/health`) or commit, the server type and Minecraft version;
- the relevant lines of `docker logs` for Warden and the server, **with any token, webhook address or password removed**.

Security problems go through [SECURITY.md](SECURITY.md) instead, never a public issue.

## Proposing a change

1. For anything beyond a small fix, open an issue first to agree on the approach.
2. Fork, create a branch, and follow [docs/development.md](docs/development.md) to build and test.
3. Write the test first, then the change. Keep the pull request focused on one thing.
4. Make sure `make test`, `make lint` and `cd web && npx vitest run && npm run type-check && npm run lint` pass. CI also runs the integration and end-to-end tests.
5. Any new visible text needs both its French and English strings.

By contributing, you agree that your contribution is licensed under the [AGPL-3.0](LICENSE).

## Design notes

The [specification](docs/spec.md) describes what v1 does and why. The visual system is in [`DESIGN.md`](DESIGN.md) and the product brief in [`PRODUCT.md`](PRODUCT.md). The plans and design records of each milestone (`docs/superpowers/`) are kept as history and are written in French.
