# Product

<!-- impeccable:product-schema 1 -->

## Platform

web

## Stack

Vue 3 + TypeScript + Vite (SPA), served by a Go backend via `go:embed`. Pinia, Vue Router, vue-i18n, xterm.js. Component library: to be decided during the J0 design phase. Full technical spec: `docs/spec.md`.

## Users

- **Primary:** the author, a single administrator running Minecraft Java servers on their own machine (homelab / VPS).
- **Secondary (later):** other homelabbers, once the project is published as open source. They arrive without context, so onboarding and wording must make sense to a stranger.
- The interface has exactly one account (admin). No roles, no multi-tenant view.

## Product Purpose

Warden deploys, configures and operates several Minecraft Java servers (Vanilla, Paper, Fabric, NeoForge) on one machine, through Docker, from a web interface. Nothing in normal use should require editing a file or opening a terminal. Success: the admin knows within two seconds whether every server is healthy, and can fix or change anything from the browser, including from a phone.

## Positioning

A lightweight, single-admin panel built around the `itzg/minecraft-server` image. It is not a hosting panel (no tenants, quotas or billing). Every option is editable as a form, never as a raw file, while Warden's own config stays a plain YAML file for terminal users. Changes to config files never lose keys, comments or ordering.

## Operating Context

- **Desktop:** longer configuration sessions (server settings, mods, schedules).
- **Phone:** quick interventions away from the PC (restart, kick a player, see why a server crashed, run a console command).
- **Most frequent job:** see the state of all servers at a glance (online, players, alerts), then act in one tap (restart, command).
- Players connect directly to each server's port. Warden sits behind the user's reverse proxy or the bundled optional Caddy.

## Capabilities and Constraints

- **v1 capabilities:**
  - server lifecycle and console (logs + RCON)
  - real-time monitoring: CPU, RAM, players, TPS (no history)
  - log history, search and error detection, plus an audit log of Warden actions
  - full form-based `server.properties` and main Paper/Spigot settings
  - whitelist, ops and bans
  - mods and plugins from Modrinth and CurseForge, with dependencies and update badges
  - one-click Minecraft version update with automatic backup
  - backups and restore, crash auto-restart, scheduled tasks
  - player quick actions, Discord notifications, password login and OIDC SSO
- **v2:** modpacks.
- **Languages:** French and English, complete, from the start.
- **Responsive:** "simple responsive", i.e. designed for desktop first, fully usable on a phone.
- **Terminology:** server (Minecraft instance), type (Vanilla, Paper, Fabric, NeoForge), mod / plugin, backup, scheduled task.
- **Out of scope:** Bedrock, multi-node, multi-user, metrics history.

## Brand Commitments

- Name: **Warden**.
- Not affiliated with Mojang or Microsoft. No Mojang or Minecraft assets (logo, textures, fonts) are shipped.

## Evidence on Hand

None yet: no logo, screenshots, users or testimonials. Do not fabricate any.

## Product Principles

1. **State first, then action.** Health is visible at a glance, and the fix is one tap away.
2. **No file editing in normal use.** Every setting has a form. Raw editing is a last-resort escape hatch.
3. **Never lose the user's data.** Config writes preserve unknown keys, and risky actions take a backup first.
4. **Light by default.** Nothing runs or polls unless someone is looking.
5. **Understandable by a stranger.** Wording and onboarding assume no prior context, so the project is ready to be open-sourced.
