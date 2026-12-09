# Pocket ID — facts the SSO tests rely on

Checked on real Docker, image `ghcr.io/pocket-id/pocket-id:v2.19.3` (tags carry a `v`; `latest` was 2.19.3 on 2026-12-07).

- Listens on port 1411; health: `GET /.well-known/openid-configuration` answers 200 once started (~1 s).
- Minimal environment: `APP_URL` (the issuer, e.g. `http://localhost:<port>`), `ENCRYPTION_KEY` (any long random string).
- `STATIC_API_KEY=<key>` enables the admin API without a browser: header `X-API-KEY: <key>`.
- `ANALYTICS_DISABLED=true` and `VERSION_CHECK_DISABLED=true` stop its outbound calls.
- `POST /api/users` `{username, email, firstName, lastName}` → `{id, …}`; `id` is the `sub` of its id_tokens (a UUID).
- `POST /api/oidc/clients` `{name, callbackURLs, isPublic:false}` → `{id, createdSecret:{secret}}`: client id and secret in one call. `skipConsent:true` exists.
- `http://localhost:<port>/…` callback URLs are accepted without `ALLOW_INSECURE_CALLBACK_URLS`.
- Sign-in without a passkey: `POST /api/users/<id>/one-time-access-token` `{}` → `{token}`, then `POST /api/one-time-access-token/<token>` → cookie `access_token` (HttpOnly, **Secure**, SameSite=Lax, 1 h). The CLI `pocket-id one-time-access-token <user>` does the same from inside the container.
- Go's cookie jar does not send that Secure cookie over http: send it by hand. Chromium treats `localhost` as secure and sends it.
- `GET /authorize?...` refuses a `state` under 8 characters (redirects back with `error=invalid_state`).
- A signed-in `GET /authorize` → 302 `/interaction?interaction=<id>`; `GET /api/oidc/interactions/<id>` gives `currentStep` (`consent` for a new client); `POST /api/oidc/interactions/<id>/complete` `{"step":"consent"}` → `{redirectUrl:"/authorize?interaction=<id>"}`; that GET → 302 to the callback with `code`, `state`, `iss` (RFC 9207) and `scope`.
- Token endpoint `POST /api/oidc/token`, client secret by HTTP Basic; id_token RS256 with `iss`, `sub`, `aud` (list), `nonce`, `email`, `email_verified` (false for users made by the API), `preferred_username`, `name`.
- PKCE: `code_challenge_methods_supported` = plain, S256.
