# Warden's JSON webhook

A `webhook` destination receives a JSON `POST` for each ticked event. Set it up in **Settings › Notifications** (see [notifications.md](notifications.md)).

## Body

```json
{
  "version": 1,
  "event": "crash",
  "category": "crash",
  "serverId": "survival",
  "serverName": "Survival",
  "title": "Survival crashed",
  "message": "The server ran out of memory.\nRestart 1 of 3.",
  "severity": "critical",
  "at": "2026-12-07T03:12:00Z",
  "url": "https://warden.example.org/servers/survival",
  "details": { "cause": "oom", "attempt": 1, "maxAttempts": 3 }
}
```

- `version`: body format; bumped on breaking changes.
- `event`: the activity log event kind (`crash`, `gave_up`, `image_failed`, `backup_failed`, `backup_done`, `restore_failed`, `version_failed`, `log_pattern`, `autostart`, `task_done`, `stopped_ingame`, `lag`, `log_error`, `crash_report`, `task_failed`, or `test` for the "Send a test" button).
- `category`: the ticked category that sent it.
- `severity`: `critical`, `warning` or `info`.
- `title`, `message`: ready-to-show text, in the configured language (`notifications.language`).
- `url`: the server's page; empty without `server.public_url`.
- `details`: the raw event data; its shape may change.

## Headers

- `X-Warden-Event`: same as `event`.
- `X-Warden-Signature: sha256=<hex>`: HMAC-SHA256 of the raw body with the destination's `secret`, only when a secret is set.

## Verify the signature

```python
import hashlib, hmac

def valid(secret: bytes, body: bytes, header: str) -> bool:
    expected = "sha256=" + hmac.new(secret, body, hashlib.sha256).hexdigest()
    return hmac.compare_digest(expected, header)
```

The signature covers the body only, not the time it was sent: a captured request could be replayed. Check `at` and ignore old events if that matters to you.

## Delivery

Warden sends events in order, **at least once** each. A 2xx answer means received. Network errors, 5xx, 408 and 429 (honouring `Retry-After`) are retried for an hour; any other 4xx gives up at once. Giving up is recorded in the activity log (`notify_failed`).

In rare cases (your endpoint accepted the request but Warden timed out, or Warden restarted mid-send) the same event arrives twice. To ignore duplicates, key on `event` + `serverId` + `at` + `details`.
