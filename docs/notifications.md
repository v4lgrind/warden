# Notifications

Warden tells you outside the interface when something happens to a server: a crash, a failed backup, a log line you care about. Set it up in **Settings › Notifications**.

## Destinations

Add as many destinations as you like with **Add a destination**. Each has a type, a name and its own list of events.

| Type | What to fill in | Notes |
|---|---|---|
| **Discord** | The channel's webhook address (Channel settings › Integrations › Webhooks › New webhook › Copy URL) | Sent as an embed. It can never mention anyone (`@everyone`, roles, users), even if a player types it, and Markdown from the game is shown as plain text |
| **ntfy** | Server (e.g. `https://ntfy.sh`), topic, optional access token | Priority follows severity; tapping the notification opens the server's page |
| **Gotify** | Server address and an application token | Priority follows severity |
| **Webhook** | Any address, optional signing secret | A JSON `POST` per event, signed with HMAC-SHA256 when a secret is set. Format: [webhooks.md](webhooks.md) |

The Discord webhook address and the tokens and secrets are stored in `warden.yaml` and never shown again in the interface.

**Send a test** checks a destination right away, before or after saving. A failure says why (address not found, timeout, refused, HTTP status…) without ever showing the address itself.

## Events

By default a destination gets **problems only**. Tick more if you want them.

| Group | Event | When |
|---|---|---|
| Problems | Crash | A server stopped on its own, ran out of memory or froze |
| | Restarts given up | Warden tried 3 times and stopped trying |
| | Image failure | The Docker image could not prepare the server (a missing mod, a bad version…) |
| | Backup failed / Restore failed | |
| | Version change failed | |
| | Pattern detected | A log line matched one of your [alert patterns](#alerts-on-log-patterns) |
| Activity | Server lagging | "Can't keep up!" repeated |
| | Error in the logs | An exception once the server was online |
| | Scheduled task failed | A scheduled restart or command did not work |
| | Backup done | |
| | Started (not by you) / Stopped (not by you) | Started at boot, by a scheduled task, or stopped from inside the game |

Messages are written in French or English: pick the **Message language** at the top of the section (`notifications.language` in `warden.yaml`). Links to the server's page need the public URL (Settings › General).

## Nothing gets lost

Each destination keeps its own place in the activity log, in the database. If Warden stops, or a destination is down, the notifications go out when it comes back, in order. A failing destination is retried for an hour (10 s, 30 s, 1 min, 2 min, 5 min, then every 10 min) without holding up the others; after that, or at once when the service refuses for good (an HTTP 4xx such as a deleted Discord webhook), Warden gives up and records it in the activity log.

A new destination starts from now: it does not receive past events.

## Alerts on log patterns

In a server's **Logs** tab, **Alerts** lets you watch for any line with a regular expression (up to 20 per server). The pattern is tried against the lines on screen as you type, so you can see what it would catch. A match sends a "Pattern detected" event, at most once every 5 minutes per pattern, with the number of matches held back in between.

Examples:

| Name | Pattern |
|---|---|
| A player joined | `joined the game` |
| Server lagging | `(?i)can't keep up` |
| Someone was made op | `Made \w+ a server operator` |

## In `warden.yaml`

The Settings page writes this for you; you can also write it by hand:

```yaml
notifications:
  language: en
  destinations:
    - id: friends
      name: Friends Discord
      type: discord
      url: https://discord.com/api/webhooks/…
      events: [crash, gave_up, image_failed, backup_failed, restore_failed, version_failed, log_pattern]
    - id: phone
      name: My phone
      type: ntfy
      url: https://ntfy.sh
      topic: my-warden-topic
      token: ""
      events: [crash, gave_up, backup_failed, task_failed]
```

Event names: `crash`, `gave_up`, `image_failed`, `backup_failed`, `restore_failed`, `version_failed`, `log_pattern`, `lag`, `log_error`, `task_failed`, `backup_done`, `started`, `stopped`. A destination without `events` gets the problems.

The older single setting `discord.webhook_url` still works; the Settings page moves it into the list the first time you save notifications.
