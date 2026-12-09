# Webhook JSON de Warden / Warden's JSON webhook

Une destination de type `webhook` reçoit un `POST` JSON pour chaque événement coché.
A `webhook` destination receives a JSON `POST` for each ticked event.

## Corps / Body

```json
{
  "version": 1,
  "event": "crash",
  "category": "crash",
  "serverId": "survie",
  "serverName": "Survie",
  "title": "Survie a planté",
  "message": "Le serveur a manqué de mémoire.\nRelance 1 sur 3.",
  "severity": "critical",
  "at": "2026-12-07T03:12:00Z",
  "url": "https://warden.example.org/servers/survie",
  "details": { "cause": "oom", "attempt": 1, "maxAttempts": 3 }
}
```

- `version` : format du corps ; un changement incompatible l'augmente. / body format; bumped on breaking changes.
- `event` : le type d'événement du journal (`crash`, `gave_up`, `image_failed`, `backup_failed`, `backup_done`, `restore_failed`, `version_failed`, `log_pattern`, `autostart`, `task_done`, `stopped_ingame`, `lag`, `log_error`, `crash_report`, `task_failed`, ou `test` pour le bouton « Envoyer un test »). / the journal event kind.
- `category` : la case cochée dans Réglages qui l'a fait partir. / the ticked category that sent it.
- `severity` : `critical`, `warning` ou `info`.
- `title`, `message` : texte prêt à afficher, dans la langue réglée (`notifications.language`). / ready-to-show text.
- `url` : page du serveur, vide sans `server.public_url`. / server page, empty without a public URL.
- `details` : les données brutes de l'événement ; leur forme peut évoluer. / raw event data; may change.

## En-têtes / Headers

- `X-Warden-Event` : comme `event`.
- `X-Warden-Signature: sha256=<hex>` : HMAC-SHA256 du corps brut avec le `secret` de la destination, seulement si un secret est réglé. / HMAC-SHA256 of the raw body with the destination's `secret`, only when one is set.

## Vérifier la signature / Verify the signature

```python
import hashlib, hmac

def valid(secret: bytes, body: bytes, header: str) -> bool:
    expected = "sha256=" + hmac.new(secret, body, hashlib.sha256).hexdigest()
    return hmac.compare_digest(expected, header)
```

## Livraison / Delivery

Warden envoie les événements dans l'ordre, une fois chacun. Une réponse 2xx vaut réception. Une erreur réseau, un 5xx, un 408 ou un 429 (avec `Retry-After`) sont retentés pendant une heure ; un autre 4xx abandonne tout de suite. Un abandon est noté au journal (`notify_failed`).
Warden sends events in order, once each. A 2xx answer means received. Network errors, 5xx, 408 and 429 (honouring `Retry-After`) are retried for an hour; any other 4xx gives up at once. Giving up is logged in the journal (`notify_failed`).
