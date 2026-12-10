# Sign in with Pocket ID (SSO)

Warden can sign you in through an OpenID Connect provider. It is tested with [Pocket ID](https://pocket-id.org); other providers with discovery and the authorization code flow (Authelia, Authentik, Keycloak…) should work but are not tested.

The username and password **always keep working**, so you can still get in when the provider is down.

## Before you start

- Warden is reachable over **HTTPS** at a public URL, and that URL is set in **Settings › General** (e.g. `https://warden.example.org`).
- Warden's container can reach your provider's address (the issuer). If both run on the same machine, check that the provider's domain resolves from inside containers.

## 1. Create the client in Pocket ID

In Pocket ID, as an admin, open **OIDC Clients** and add one:

- **Name:** Warden
- **Callback URL:** the address shown in Warden under **Settings › Sign-in › Callback address to give the provider**. It is your public URL followed by `/api/auth/oidc/callback`, e.g. `https://warden.example.org/api/auth/oidc/callback`.
- **Public client:** off (Warden keeps a client secret).

Save, then copy the **client ID** and the **client secret**.

## 2. Fill in Warden's settings

In **Settings › Sign-in**:

1. Tick **Enable SSO sign-in**.
2. **Provider address (issuer):** your Pocket ID URL, e.g. `https://id.example.org`.
3. **Display name:** the name on the sign-in button (`Pocket ID` by default).
4. **Client ID** and **Client secret:** from step 1.
5. **Save.**

The secret is stored in `warden.yaml` and never shown again: the field then says "Saved secret". Leave it empty to keep it.

## 3. Link your account

Still signed in with your password, click **Link my Pocket ID account** in the same section. Warden sends you to Pocket ID and back, then says "Linked to your Pocket ID account."

From now on the sign-in page shows **Sign in with Pocket ID** first, with the password form below. Only the linked account can sign in: any other Pocket ID account is refused, and the attempt is recorded in the activity log.

To change accounts, click **Unlink**, then link again.

### Setting the account in the file instead

If you prefer, put the account's identifier (its `sub`) in `warden.yaml`:

```yaml
oidc:
  allowed_subject: "d028c6cf-64ce-4889-abb9-4920b664118a"
```

It then wins over linking, and the Link button disappears.

## If it does not work

| Message on the sign-in page | What to check |
|---|---|
| SSO sign-in is not available: check the settings. | Warden cannot reach the issuer, or a field is missing. Open Settings › Sign-in: the problem is shown there. |
| SSO sign-in needs Warden's public URL. | Set the public URL in Settings › General. |
| This account is not the one linked to Warden. | You signed in to Pocket ID with another account. Use that account, or sign in with the password and link the right one. |
| Signing in took too long or was started elsewhere. | Start again from Warden's sign-in page (the round trip must finish within 10 minutes, in the same browser). |
| Too many attempts. | SSO failures count towards the same limit as wrong passwords (5 per minute). Wait a minute. |

Pocket ID itself refuses the request with "invalid callback URL" when the callback in its client does not match Warden's exactly, scheme and path included.

## Turning it off

Untick **Enable SSO sign-in** and save. The password form is all that remains; the link is kept for when you turn it back on.
