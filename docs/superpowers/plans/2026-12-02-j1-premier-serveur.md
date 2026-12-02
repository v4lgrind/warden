# J1 — Premier serveur : plan d'implémentation

> **Pour les agents :** SOUS-SKILL REQUIS : utiliser superpowers:subagent-driven-development (recommandé) ou superpowers:executing-plans pour exécuter ce plan tâche par tâche. Les étapes utilisent des cases à cocher (`- [ ]`).

**Objectif :** depuis l'interface, créer un compte admin, se connecter, créer un vrai serveur Vanilla (conteneur `itzg/minecraft-server`), le démarrer, le suivre jusqu'à « en ligne », taper une commande dans la console en direct, l'arrêter et le supprimer (avec archive). Chaque action est journalisée.

**Architecture :**
- Le backend Go gagne quatre couches :
  - authentification : un admin, mot de passe argon2id, sessions en base ;
  - service `servers`, qui pilote Docker via une interface `docker.Engine` (implémentation réelle sur le SDK Docker, fausse implémentation pour les tests) ;
  - catalogue des versions Mojang ;
  - WebSocket de console.
- Les commandes Minecraft passent par `docker exec <conteneur> rcon-cli …` : RCON n'est jamais exposé, et ça marche que Warden tourne dans un conteneur ou sur l'hôte.
- Le front remplace les données de démo par l'API (rafraîchie toutes les 5 s, 2 s pendant une transition) et ajoute quatre écrans : installation, connexion, création, suppression.

**Stack ajoutée :**
- `golang.org/x/crypto/argon2`
- SDK Docker Go (module `github.com/docker/docker/client`, ou `github.com/moby/moby/client` selon le module en cours)
- `github.com/coder/websocket`
- `github.com/klauspost/compress/zstd`

**Spec :** `docs/spec.md` (§ 2.2, § 2.3, § 2.4, § 3.1, § 3.2, § 3.4, § 7 J1). Design : `DESIGN.md`. Produit : `PRODUCT.md`.

## Décisions de cadrage (2026-12-02)

| Sujet | Décision |
|---|---|
| Création | Formulaire court sur une page : nom, version (dernière stable pré-sélectionnée), RAM et port pré-remplis, case EULA. Le serveur démarre aussitôt. |
| Suppression | Le dossier du serveur est archivé en `.tar.zst` dans `backups/<id>/`, puis supprimé. Confirmation en retapant le nom. |
| Versions | Liste officielle Mojang, versions stables seulement. Une case « afficher les snapshots » montre les versions de test. |
| Session | 30 jours, prolongée à l'usage. |

## Contraintes globales

- Toutes les contraintes de J0 restent valables : pas de cgo, `make test` (jamais `go test ./...`), FR/EN complets, codes d'erreur et pas de textes côté backend, contraste AA vérifié par `tokens.spec.ts`, orange réservé aux éléments cliquables, pas de modale pour une tâche qui n'en exige pas.
- **Image et Java :**
  - Image : `itzg/minecraft-server:java<N>`, où N est la plus petite version de Java disponible ≥ `javaVersion.majorVersion` de la fiche Mojang de la version choisie.
  - Tags disponibles : 8, 11, 16, 17, 21, 24, 25.
  - Repli : `latest`.
- **Variables d'environnement du conteneur :**
  - `EULA=TRUE`, `TYPE=VANILLA`, `VERSION=<id>`, `MEMORY=<n>M`
  - `UID`/`GID` = `data.uid`/`data.gid` de `warden.yaml`
  - `ENABLE_RCON=true`, `RCON_PASSWORD=<32 octets aléatoires en hex, stocké en base>`
- **Ressources du conteneur :**
  - limite mémoire = `n × 1,25` Mo ;
  - port hôte `<port>` → 25565/tcp.
  - healthcheck : `mc-health`, intervalle 5 s, `start_period` 300 s, 3 essais.
- **Nommage :** conteneur `warden-<id>`, labels `warden.managed=true` et `warden.server=<id>`.
- **Données :** dossier hôte `<WARDEN_DATA_DIR>/servers/<id>/data` monté en `/data`. Archives dans `<WARDEN_DATA_DIR>/backups/<id>/`.
- **Arrêt :** `docker stop` avec un délai de 70 s (`STOP_DURATION` vaut 60 s par défaut dans l'image).
- **Manifeste des versions :** `https://piston-meta.mojang.com/mc/game/version_manifest_v2.json` (clés `latest.{release,snapshot}`, `versions[].{id,type,url,releaseTime}`), mis en cache 1 h. Fiche d'une version : `javaVersion.majorVersion`, mise en cache sans expiration.
- **Sécurité :**
  - Mot de passe : 10 caractères minimum, haché en argon2id (t=3, m=64 Mio, p=2, sel de 16 octets).
  - Session :
    - cookie `warden_session`, valeur = 32 octets aléatoires en base64url ; la base ne stocke que son SHA-256 ;
    - `HttpOnly`, `SameSite=Lax`, `Secure` si la requête est en HTTPS ou si `X-Forwarded-Proto=https` ;
    - durée 30 jours, prolongée quand la dernière prolongation date de plus de 24 h.
  - Requêtes mutantes : en-tête `X-Warden: 1` obligatoire et `Origin` (si présent) identique à l'hôte. Sinon 403 `csrf_failed`.
  - Connexion : 5 essais par minute et par IP (`RemoteAddr`). Au-delà, 429 `rate_limited`.
- **Codes d'erreur API :** `{"error":{"code":"…","field":"…"}}`. Le champ `field` est présent pour les erreurs de formulaire.

## Points de vigilance (Review Focus)

1. **Création qui échoue en tâche de fond** (téléchargement de l'image impossible, port déjà pris sur l'hôte, version inconnue) : le serveur passe à l'état « en panne » avec une cause lisible. Pas de serveur bloqué « en démarrage » pour toujours. → Tâches 4 et 6.
2. **Deux créations simultanées** avec le même nom ou le même port : une seule réussit, l'autre reçoit `name_taken` ou `port_taken`. → Tâche 4.
3. **Suppression d'un serveur en marche :** arrêt propre, puis archive, puis suppression. L'archive existe et se décompresse avant que le dossier ne soit effacé. → Tâche 4.
4. **Session expirée pendant l'usage**, ou cookie volé et rejoué après déconnexion : la déconnexion invalide le jeton côté serveur. Une API qui répond 401 ramène l'interface à l'écran de connexion sans écran blanc. → Tâches 2 et 8.
5. **Console :** une commande sur un serveur arrêté renvoie `server_not_running`, sans exception. Une ligne de log avec des codes ANSI ou `§` s'affiche nettoyée. Le WebSocket refuse une `Origin` étrangère. → Tâche 6.

---

## Structure des fichiers

```
internal/store/migrations/00002_auth_servers.sql   users, sessions, servers
internal/auth/{password.go,sessions.go,ratelimit.go,middleware.go}(+_test)
internal/audit/audit.go(+_test)                    Record(ctx, actor, action, target, details)
internal/docker/engine.go                          interface Engine + types
internal/docker/moby.go                            implémentation SDK Docker
internal/docker/fake/fake.go                       faux moteur pour les tests (package de test)
internal/docker/integration_test.go                //go:build integration
internal/mcversions/mcversions.go(+_test, testdata/)
internal/servers/{service.go,state.go,slug.go,players.go,archive.go}(+_test)
internal/console/console.go(+_test)                WebSocket logs + commandes, nettoyage ANSI
internal/api/{auth.go,servers.go,versions.go,console.go}(+_test)
cmd/warden/main.go                                  câblage
web/src/api/client.ts(+spec)                       fetch + X-Warden + codes d'erreur
web/src/stores/{auth.ts,servers.ts}(+spec)
web/src/views/{SetupView,LoginView,CreateServerView}.vue(+spec)
web/src/components/{DangerZone,ConsolePanel,UserMenu}.vue(+spec)
web/e2e/{auth.spec.ts,server-lifecycle.spec.ts}
deploy/compose.yaml, .github/workflows/ci.yml
```

---

### Task 1: Compose prêt pour Docker + port local

**Fichiers :**
- Modifier : `deploy/compose.yaml`, `deploy/smoke.sh`
- Modifier : `docs/spec.md` § 2.3 (exécution des commandes via `docker exec rcon-cli`)

- [ ] **Étape 1 : modifier le compose**
  - Ports : `"${WARDEN_HTTP_BIND:-127.0.0.1}:${WARDEN_HTTP_PORT:-8080}:8080"`. Ajouter un commentaire : avec ton propre reverse proxy sur un autre hôte, mettre `WARDEN_HTTP_BIND=0.0.0.0` derrière HTTPS.
  - Montage : `/var/run/docker.sock:/var/run/docker.sock`.
  - `group_add: ["${DOCKER_GID:-999}"]`, avec un commentaire expliquant d'obtenir la valeur par `stat -c %g /var/run/docker.sock`.
- [ ] **Étape 2 : adapter `smoke.sh`**
  - Exporter `DOCKER_GID=$(stat -c %g /var/run/docker.sock)`.
  - Vérifier que `curl` sur `127.0.0.1:${WARDEN_HTTP_PORT}` répond.
  - Vérifier que `docker compose port warden 8080` renvoie une adresse `127.0.0.1`.
- [ ] **Étape 3 : vérifier** avec `sg docker -c "bash deploy/smoke.sh"`. Attendu : `SMOKE OK`.
- [ ] **Étape 4 : commit** `build(deploy): bind web port to localhost by default, mount docker socket`

---

### Task 2: Authentification (admin unique, sessions, CSRF, limite de débit)

**Fichiers :**
- Créer : `internal/store/migrations/00002_auth_servers.sql`
- Créer : `internal/auth/*.go` (+ tests), `internal/audit/audit.go` (+ test), `internal/api/auth.go` (+ test)
- Modifier : `internal/api/router.go`

**Interfaces :**
- Migration 00002 :
  - `users(id INTEGER PK, username TEXT NOT NULL UNIQUE, password_hash TEXT NOT NULL, created_at TEXT NOT NULL)`
  - `sessions(token_hash TEXT PK, user_id INTEGER NOT NULL REFERENCES users ON DELETE CASCADE, created_at TEXT, expires_at TEXT NOT NULL, renewed_at TEXT NOT NULL)`
  - `servers(id TEXT PK, name TEXT NOT NULL UNIQUE, type TEXT NOT NULL, mc_version TEXT NOT NULL, port INTEGER NOT NULL UNIQUE, memory_mb INTEGER NOT NULL, rcon_password TEXT NOT NULL, last_error TEXT, created_at TEXT NOT NULL)`
- Paquet `auth` :
  - `auth.HashPassword(pw string) (string, error)` : format PHC `$argon2id$v=19$m=65536,t=3,p=2$<salt>$<hash>`
  - `auth.VerifyPassword(encoded, pw string) (bool, error)`
  - `type Store struct{ DB *sql.DB; Now func() time.Time }` avec les méthodes :
    - `NeedsSetup(ctx) (bool, error)`
    - `CreateAdmin(ctx, username, pw) error` : erreurs `ErrAlreadySetUp`, `ErrWeakPassword`
    - `Login(ctx, username, pw) (token string, expires time.Time, err error)` : erreur `ErrInvalidCredentials`
    - `Authenticate(ctx, token) (User, renewedExpiry *time.Time, err error)`
    - `Logout(ctx, token) error`
  - `auth.NewLimiter(n int, per time.Duration)` avec `.Allow(key string) bool`
  - `auth.Middleware(store) func(http.Handler) http.Handler` : place l'utilisateur dans le contexte et prolonge le cookie.
  - `auth.CSRF(next) http.Handler`
- Paquet `audit` : `audit.Recorder{DB}` avec `.Record(ctx, actor, action, target string, details map[string]any) error`
- Routes (dans `api.Deps`, ajouter `Auth *auth.Store`, `Audit *audit.Recorder`, `Limiter`) :

| Route | Comportement |
|---|---|
| `GET /api/setup` | `{"needsSetup":bool}` |
| `POST /api/setup` | `{username,password}` → 201 + cookie. 409 `already_set_up`. 422 `password_too_short` ou `username_required` (avec `field`). |
| `POST /api/auth/login` | 200 + cookie. 401 `invalid_credentials`. 429 `rate_limited`. |
| `POST /api/auth/logout` | 204 |
| `GET /api/auth/me` | `{"username":…}`, ou 401 `unauthenticated` |

  Toute autre route `/api/*`, sauf `GET /api/health` et `GET /api/setup`, exige une session (401 `unauthenticated`). La SPA statique reste publique.

- [ ] **Étape 1 : écrire les tests qui échouent**

```go
TestHashVerifyRoundTrip / TestVerifyRejectsWrongPassword / TestHashIsSaltedAndPHC   // deux hachages du même mdp diffèrent ; préfixe "$argon2id$v=19$m=65536,t=3,p=2$"
TestSetupOnlyOnce                     // 2e CreateAdmin → ErrAlreadySetUp ; NeedsSetup false après
TestSetupRejectsShortPassword         // 9 caractères → ErrWeakPassword
TestLoginIssuesSessionStoredHashed    // la table sessions ne contient pas le jeton en clair
TestAuthenticateRenewsAfter24h        // Now avancé de 25 h → renewedExpiry = Now+30j ; avancé de 1 h → nil
TestSessionExpiresAfter30DaysIdle     // Now avancé de 31 j sans usage → ErrInvalidSession
TestLogoutInvalidatesToken            // Authenticate(token) après Logout → ErrInvalidSession
TestLimiter                           // 5 Allow ok, 6e refusé, ok à nouveau après 1 min (horloge injectée)
// API (httptest + SQLite temporaire)
TestProtectedRouteRequiresSession     // GET /api/servers sans cookie → 401 {"error":{"code":"unauthenticated"}}
TestSetupThenMe                       // POST /api/setup → Set-Cookie warden_session HttpOnly SameSite=Lax ; GET /api/auth/me → username
TestLoginWrongPasswordAndRateLimit    // 5 × 401 invalid_credentials puis 429 rate_limited
TestMutationWithoutHeaderIs403        // POST /api/auth/logout sans X-Warden → 403 csrf_failed
TestForeignOriginIs403                // Origin: https://evil.example → 403 csrf_failed
TestSecureCookieBehindHTTPSProxy      // X-Forwarded-Proto: https → cookie Secure
TestAuditRecordsLoginAndSetup         // audit_events contient auth.setup et auth.login (succès et échec)
```

- [ ] **Étape 2 : vérifier l'échec**, puis **implémenter**, puis vérifier avec `make test && make lint`. Attendu : PASS, 0 problème.
- [ ] **Étape 3 : commit** `feat(auth): single admin setup, argon2id login, sliding sessions, CSRF and rate limit`

---

### Task 3: Moteur Docker (interface, implémentation réelle, faux moteur)

**Fichiers :**
- Créer : `internal/docker/engine.go`, `internal/docker/moby.go`, `internal/docker/fake/fake.go`, `internal/docker/integration_test.go` (`//go:build integration`)

**Interfaces :**
```go
type ContainerSpec struct {
    Name, Image string; Env map[string]string; Labels map[string]string
    HostPort int; ContainerPort int; DataDir string /* monté en /data */
    MemoryLimitMB int; Health HealthSpec
}
type HealthSpec struct{ Cmd []string; Interval, StartPeriod time.Duration; Retries int }
type State struct {
    Exists, Running bool; Health string /* "", "starting", "healthy", "unhealthy" */
    ExitCode int; StartedAt, FinishedAt time.Time; OOMKilled bool
}
type Engine interface {
    EnsureImage(ctx context.Context, image string) error
    Create(ctx context.Context, s ContainerSpec) error
    Start(ctx context.Context, name string) error             // erreur ErrPortInUse si le port hôte est pris
    Stop(ctx context.Context, name string, timeout time.Duration) error
    Remove(ctx context.Context, name string) error            // idempotent : absent = nil
    Inspect(ctx context.Context, name string) (State, error)  // absent = State{Exists:false}, pas d'erreur
    Exec(ctx context.Context, name string, cmd ...string) (string, error)
    Logs(ctx context.Context, name string, tail int, follow bool) (io.ReadCloser, error) // flux texte démultiplexé
}
func NewMoby() (Engine, error) // client.FromEnv + négociation de version
```
- `fake.Engine` : en mémoire, avec des transitions pilotables par le test, par exemple `SetHealth(name, "healthy")`, `FailStart(name, err)` ou `SetExecOutput(...)`.

- [ ] **Étape 1 : écrire le test d'intégration qui échoue** (vrai Docker, image `busybox`, rapide)

```go
TestMobyLifecycle   // EnsureImage busybox ; Create (cmd "sh -c 'echo hello; sleep 300'", label) ; Start ; Inspect.Running ;
                    // Logs(tail 10) contient "hello" ; Exec("echo","hi") == "hi\n" ; Stop(2s) ; Inspect.Running false ; Remove ; Inspect.Exists false
TestMobyPortInUse   // deux conteneurs sur le même HostPort → 2e Start renvoie ErrPortInUse
```

`ContainerSpec` accepte un champ `Cmd []string`, optionnel et vide pour itzg, nécessaire pour ce test.

- [ ] **Étape 2 : vérifier l'échec** avec `sg docker -c "go test -tags integration ./internal/docker/..."`, puis **implémenter**, puis vérifier. Attendu : PASS.
- [ ] **Étape 3 : commit** `feat(docker): engine interface, Docker SDK implementation and fake`

---

### Task 4: Catalogue des versions + service `servers`

**Fichiers :**
- Créer : `internal/mcversions/mcversions.go`, `internal/mcversions/mcversions_test.go`, `internal/mcversions/testdata/{manifest.json,26.3.json,1.16.5.json}`
- Créer : `internal/servers/{service.go,state.go,slug.go,players.go,archive.go}` + tests

**Interfaces :**
- Paquet `mcversions` :
  - `type Version struct{ ID, Type string; ReleaseTime time.Time }`
  - `type Catalog struct{ BaseURL string; HTTP *http.Client; Now func() time.Time }`
  - `(*Catalog) List(ctx, includeSnapshots bool) (latest string, versions []Version, err error)` : versions triées de la plus récente à la plus ancienne. Seuls les types `release`, et `snapshot` si demandé.
  - `(*Catalog) JavaMajor(ctx, id string) (int, error)` : erreur `ErrUnknownVersion`.
  - `ImageFor(javaMajor int) string` : tags 8, 11, 16, 17, 21, 24, 25 ; choisit le plus petit tag ≥ javaMajor, sinon `latest`.
- Paquet `servers` :
  - `type Server struct{ ID, Name, Type, MCVersion string; Port, MemoryMB int; CreatedAt time.Time; LastError string }`
  - `type View struct{ Server; State string /* online|starting|stopping|stopped|crashed */; Players *Players; Since time.Time }`
  - `type Players struct{ Online, Max int; Names []string }`
  - `type CreateInput struct{ Name, Version string; MemoryMB, Port int; EULA bool }`
  - `type Service struct{ DB; Engine; Catalog; Config *config.Config; DataDir string; Audit *audit.Recorder; Now func() time.Time }`, avec les méthodes :

| Méthode | Comportement |
|---|---|
| `List(ctx) ([]View, error)` | |
| `Get(ctx, id) (View, error)` | erreur `ErrNotFound` |
| `Defaults(ctx) (memory map[string]int, port int, error)` | port = premier libre de la plage |
| `Create(ctx, CreateInput) (View, error)` | valide, insère en base, puis en arrière-plan : `EnsureImage`, `Create`, `Start` ; un échec écrit `last_error` |
| `Start` / `Stop` / `Restart(ctx, id)` | |
| `Delete(ctx, id, confirmName string) error` | arrêt, `Remove`, archive, suppression du dossier, puis de la ligne |
| `Command(ctx, id, cmd string) (string, error)` | `Exec rcon-cli <cmd>` ; erreur `ErrNotRunning` |

  - Erreurs de validation : `type FieldError struct{ Field, Code string }`. Codes possibles : `name_required`, `name_too_long` (> 40), `name_taken`, `version_unknown`, `memory_invalid` (< 512 ou > 65536), `port_out_of_range`, `port_taken`, `eula_required`.
  - `DeriveState(st docker.State, lastError string, transition string) string` (fonction pure) :
    - une transition en cours (`stopping`) l'emporte ;
    - absent avec `lastError` → `crashed` ; absent sans erreur → `stopped` ;
    - en marche : `healthy` → `online` ; `starting` ou `""` → `starting` ; `unhealthy` → `crashed` ;
    - sorti avec un code ≠ 0 ou `OOMKilled` → `crashed` ; sorti avec 0 → `stopped`.
  - `Slugify(name string) string` : minuscules, accents retirés, caractère non alphanumérique → `-`, 32 caractères maximum. En cas de collision, ajout de `-2`, `-3`…
  - `ParseList(out string) (Players, bool)` : format `There are 2 of a max of 20 players online: Alex, Noor`. Accepte 0 joueur, des noms vides et un préfixe de couleur `§`.
  - `Archive(srcDir, dst string) error` : tar + zstd. L'archive est vérifiée en la relisant entièrement avant de supprimer la source.
  - Joueurs : `List` appelle `ParseList(Exec rcon-cli list)` seulement pour les serveurs `online`, avec un cache de 10 s par serveur.

- [ ] **Étape 1 : écrire les tests qui échouent** (faux moteur, SQLite temporaire, catalogue sur `httptest` avec les fichiers de `testdata`)

```go
TestCatalogListReleasesOnly / TestCatalogListWithSnapshots / TestCatalogCachesOneHour
TestJavaMajorAndImageFor          // 26.3 → 25 → "itzg/minecraft-server:java25" ; 1.16.5 → 8 → ":java8" ; 22 → ":java24" ; 30 → ":latest"
TestDeriveStateTable              // ≥ 9 lignes couvrant chaque branche
TestSlugify                       // "Survie des potes !" → "survie-des-potes" ; "Créatif" → "creatif" ; "" → "server" ; 50 car. → 32
TestParseList                     // 0 joueur, 2 joueurs, préfixes §e, sortie inattendue → ok=false
TestCreateValidation              // chaque FieldError ci-dessus, dans l'ordre des champs
TestCreateConcurrentSameName      // deux Create en parallèle → exactement une erreur name_taken (contrainte UNIQUE)
TestCreateStartsContainerWithSpec // spec du faux moteur : image java25, env EULA/TYPE/VERSION/MEMORY=2048M/UID/GID/ENABLE_RCON/RCON_PASSWORD (64 hex),
                                  // labels, HostPort, DataDir=<data>/servers/<id>/data, MemoryLimitMB=2560, healthcheck mc-health 5s/300s/3
TestCreateBackgroundFailureBecomesCrashed // EnsureImage échoue → View.State "crashed", LastError "image_pull_failed"
TestStartPortInUseBecomesCrashed  // FailStart(ErrPortInUse) → crashed, "port_in_use"
TestDefaultsPicksFirstFreePort    // ports 25565 et 25566 pris → 25567
TestDeleteArchivesThenRemoves     // serveur en marche : Stop appelé, archive présente et lisible (contient data/level.dat factice), dossier supprimé, ligne supprimée, audit server.delete
TestDeleteConfirmMismatch         // confirmName différent → FieldError{confirm, confirm_mismatch}, rien supprimé
TestCommandWhenStopped            // → ErrNotRunning
TestCommandRunsRconCli            // Exec reçoit ["rcon-cli","say","salut"] pour "say salut" (découpage shell simple, guillemets respectés)
TestAuditOnLifecycle              // server.create / start / stop / command enregistrés avec la cible
```

- [ ] **Étape 2 : vérifier l'échec**, puis **implémenter**, puis vérifier avec `make test && make lint`. Attendu : PASS.
- [ ] **Étape 3 : commit** `feat(servers): version catalog and server lifecycle service`

---

### Task 5: API serveurs + versions

**Fichiers :**
- Créer : `internal/api/servers.go`, `internal/api/versions.go` + tests
- Modifier : `internal/api/router.go`, `cmd/warden/main.go`

**Interfaces :** toutes les routes sont authentifiées, et les routes mutantes passent par le contrôle CSRF.

| Route | Réponse |
|---|---|
| `GET /api/versions?snapshots=1` | `{"latest":"26.3","versions":[{"id","type","releaseTime"}]}`. 502 `catalog_unavailable` si Mojang ne répond pas. |
| `GET /api/servers` | `[ServerJSON]` |
| `GET /api/servers/defaults` | `{"memoryMb":{"vanilla":2048,…},"port":25567}` |
| `POST /api/servers` | 202 + `ServerJSON`. 422 `{error:{code,field}}`. |
| `GET /api/servers/{id}` | 200, ou 404 `not_found` |
| `POST /api/servers/{id}/start` · `/stop` · `/restart` | 202 |
| `DELETE /api/servers/{id}` | corps `{"confirm":"<nom>"}`. 204, ou 422 `confirm_mismatch`. |

- `ServerJSON` reprend les champs de `ServerSummary` côté web (`id`, `name`, `type`, `mcVersion`, `port`, `state`, `stateSince`, `players{online,max}`, `memory:null`, `cpuPercent:null`, `tps:null`, `crash{reason,attempt,maxAttempts}`). En J1, `crash.reason` est un code (`image_pull_failed`, `port_in_use`, `exited:<code>`, `unhealthy`) traduit côté web.
- `main.go` crée `docker.NewMoby()`. Si Docker est inaccessible, Warden démarre quand même ; les routes serveurs renvoient 503 `docker_unavailable` et le message apparaît dans les logs.

- [ ] **Étape 1 : écrire les tests qui échouent** (`httptest`, faux moteur, session obtenue par `/api/setup`)

```go
TestServersCRUDFlow          // POST 202 → GET liste contient state "starting" → SetHealth healthy → "online" → stop → "stopped" → DELETE 204
TestCreateValidationIs422    // eula false → 422 {"error":{"code":"eula_required","field":"eula"}}
TestUnknownServerIs404
TestVersionsEndpoint         // catalogue httptest → latest "26.3", pas de snapshots sauf ?snapshots=1
TestDockerUnavailableIs503   // Engine nil → GET /api/servers → 503 docker_unavailable ; /api/health reste 200
TestServersRequireAuth       // sans cookie → 401
```

- [ ] **Étape 2 : vérifier l'échec**, puis **implémenter**, puis vérifier avec `make test && make lint`. Attendu : PASS.
- [ ] **Étape 3 : commit** `feat(api): servers and versions endpoints`

---

### Task 6: Console en direct (WebSocket)

**Fichiers :**
- Créer : `internal/console/console.go`, `internal/console/console_test.go`, `internal/api/console.go` + test

**Interfaces :**
- `GET /api/servers/{id}/console` (WebSocket, authentifiée par cookie, `Origin` identique à l'hôte, sinon 403).
- Messages serveur → client :
  - `{"type":"line","text":"…"}` (les 200 dernières lignes, puis le suivi)
  - `{"type":"reply","text":"…"}`
  - `{"type":"error","code":"server_not_running"|"command_failed"}`
- Message client → serveur : `{"type":"command","text":"say salut"}`. Commande vide ignorée, 256 caractères maximum.
- `console.Clean(line string) string` : retire les séquences ANSI CSI et les codes `§x`, garde le texte.
- Le flux de logs reprend après un redémarrage du conteneur tant que le client reste connecté (reconnexion à `Logs(follow)` à la fin du flux, toutes les 2 s si le conteneur est absent).

- [ ] **Étape 1 : écrire les tests qui échouent**

```go
TestCleanStripsAnsiAndSection      // "\x1b[33m[Server] §eHello§r\x1b[0m" → "[Server] Hello"
TestConsoleSendsBacklogThenFollows // faux moteur : 3 lignes en tail puis 1 ligne suivie → 4 messages "line" dans l'ordre
TestConsoleCommandReply            // {"type":"command","text":"list"} → {"type":"reply","text":"There are 0 …"} ; audit server.command
TestConsoleCommandWhenStopped      // → {"type":"error","code":"server_not_running"}
TestConsoleRejectsForeignOrigin    // Origin: https://evil.example → 403
TestConsoleRequiresSession         // sans cookie → 401
```

- [ ] **Étape 2 : vérifier l'échec**, puis **implémenter**, puis vérifier avec `make test && make lint`. Attendu : PASS.
- [ ] **Étape 3 : commit** `feat(console): live logs and RCON commands over WebSocket`

---

### Task 7: Intégration Docker de bout en bout (vrai serveur Minecraft)

**Fichiers :**
- Modifier : `internal/docker/integration_test.go`, ou créer `internal/servers/integration_test.go` (`//go:build integration`)
- Modifier : `.github/workflows/ci.yml` (job `integration`)

- [ ] **Étape 1 : écrire le test**

```go
TestRealVanillaServer // vrai catalogue Mojang + vrai moteur : Create (dernière stable, 1024 Mo, port libre de la plage 25565+)
                      // → état "online" en moins de 5 min (sondage toutes les 3 s) ; Command("list") contient "players online" ;
                      // Stop → "stopped" ; Delete → archive présente, dossier absent, conteneur absent
```

- [ ] **Étape 2 : vérifier**

Lancer : `sg docker -c "go test -tags integration -run TestRealVanillaServer -timeout 10m ./internal/servers/"`. Attendu : PASS.
- [ ] **Étape 3 : ajouter le job CI `integration`**

Contenu du job : setup-go, puis `go test -tags integration -timeout 15m ./internal/...`, avec `needs: [go]`.
- [ ] **Étape 4 : commit** `test(integration): real vanilla server lifecycle against Docker`

---

### Task 8: Front — client API, auth, garde de routes

**Fichiers :**
- Créer : `web/src/api/client.ts` + spec, `web/src/stores/auth.ts` + spec
- Créer : `web/src/views/SetupView.vue`, `web/src/views/LoginView.vue` + specs, `web/src/components/UserMenu.vue`
- Modifier : `web/src/router/index.ts`, `web/src/App.vue`, `web/src/components/AppTopBar.vue`, locales

**Interfaces :**
- Client API :
  - `api<T>(method, path, body?)` : ajoute `X-Warden: 1` et `Content-Type: application/json`, envoie les cookies (`credentials: 'same-origin'`).
  - Lève `ApiError{status, code, field?}`. Un 401 émet l'événement `unauthenticated`.
- Store d'auth : `useAuthStore()`, avec l'état `status: 'unknown'|'setup'|'anonymous'|'authenticated'` et `username`, et les actions `boot()`, `setup()`, `login()`, `logout()`.
- Garde de routes :
  - `/setup` n'est accessible que si `needsSetup` ; toute autre route y redirige tant que l'installation n'est pas faite.
  - Sans session : redirection vers `/login?next=<route>`. Après connexion : retour à `next`.
  - L'événement `unauthenticated` ramène à `/login`.
- Écrans dans le monde de `DESIGN.md` :
  - une carte centrée de 420 px, avec titre, phrase d'explication en clair, champs et bouton orange ;
  - erreurs sous le champ concerné, traduites depuis le code ;
  - pas de bannière de démo.
- Barre du haut : `UserMenu`, un bouton avec le nom de l'admin qui déplie en place un bouton « Se déconnecter » (popover ancré, pas de modale).

- [ ] **Étape 1 : écrire les tests qui échouent** (Vitest, `fetch` simulé)

```ts
it('client : ajoute X-Warden et lève ApiError avec code et champ')
it('client : un 401 émet unauthenticated')
it("garde : needsSetup → toute route mène à /setup")
it("garde : sans session → /login?next=/servers/survie, puis retour après connexion")
it('setup : mot de passe de 9 caractères → message sous le champ, rien envoyé')
it('login : invalid_credentials → message clair ; rate_limited → « Trop d’essais, réessaie dans une minute. »')
it('déconnexion : appelle /api/auth/logout puis /login')
```

- [ ] **Étape 2 : vérifier l'échec**, puis **implémenter**, puis vérifier avec `npx vitest run && npm run type-check && npx eslint . && npx oxlint .`. Attendu : PASS.
- [ ] **Étape 3 : commit** `feat(web): setup and login screens, auth guard, API client`

---

### Task 9: Front — serveurs réels, création, suppression, console

**Fichiers :**
- Modifier : `web/src/stores/servers.ts`, `web/src/domain/server.ts`, `web/src/views/DashboardView.vue`, `web/src/views/ServerView.vue`, `web/src/components/ServerCard.vue`, `web/src/components/AlertCard.vue`
- Créer : `web/src/views/CreateServerView.vue`, `web/src/components/DangerZone.vue`, `web/src/components/ConsolePanel.vue` + specs
- Retirer : `DemoBanner.vue` et `isDemo`. `mocks/` devient `test/fixtures/`.

**Interfaces :**
- Store des serveurs :
  - `refresh()` appelle `GET /api/servers` ;
  - interrogation toutes les 5 s quand l'onglet est visible, toutes les 2 s tant qu'un serveur est `starting` ou `stopping` ;
  - `start/stop/restart(id)` appellent l'API, puis `refresh()` ;
  - `create(input)` renvoie la vue ; `remove(id, confirm)`.
- Domaine :
  - `describeCrash` traduit les codes J1 : `image_pull_failed`, `port_in_use`, `exited:<n>`, `unhealthy` (nouvelles clés `crash.*`) ;
  - la carte « démarrage » n'affiche le grand pourcentage que si `startupProgress` est défini, sinon seulement la phrase « Démarrage en cours… » ;
  - si `memory` vaut `null` sur un serveur en ligne, ni barre ni ligne mémoire. CPU, mémoire et TPS arrivent en J3.
- `CreateServerView` (`/servers/new`), sur une page :
  - nom ;
  - version (`<select>` avec la dernière stable en tête, plus la case « afficher les snapshots ») ;
  - RAM (champ numérique en Go, pré-rempli à 2) ;
  - port (pré-rempli) ;
  - case EULA avec un lien vers https://aka.ms/MinecraftEULA ;
  - bouton orange « Créer et démarrer ».

  Les erreurs 422 s'affichent sous les champs. En cas de succès : redirection vers `/servers/<id>`.
- `DangerZone` (en bas de la vue d'ensemble) : « Supprimer ce serveur » déplie en place une explication (le monde sera archivé dans `backups/`), un champ « retape le nom » et un bouton de confirmation. Pas de modale.
- `ConsolePanel` :
  - WebSocket `/api/servers/:id/console` ;
  - 500 lignes maximum gardées ;
  - défilement automatique sauf si l'utilisateur est remonté ;
  - historique des commandes avec ↑/↓ ;
  - reconnexion automatique (backoff 1 s → 10 s) avec une ligne d'état « Reconnexion… ».

- [ ] **Étape 1 : écrire les tests qui échouent**

```ts
it('tableau de bord : liste issue de GET /api/servers, état vide si [] avec « Créer un serveur »')
it('création : version la plus récente pré-sélectionnée ; snapshots cachés puis visibles via la case')
it('création : EULA décochée → bouton inactif ; 422 port_taken affiché sous le port')
it('création : succès → navigation vers /servers/<id>')
it('suppression : bouton de confirmation inactif tant que le nom ne correspond pas ; confirme → DELETE puis tableau de bord')
it('console : lignes reçues affichées, commande envoyée, réponse affichée, ↑ rappelle la commande précédente')
it('console : erreur server_not_running → message traduit')
it("carte « démarrage » sans startupProgress → pas de grand pourcentage")
```

- [ ] **Étape 2 : vérifier l'échec**, puis **implémenter**, puis vérifier avec Vitest, type-check et lint. Attendu : PASS.
- [ ] **Étape 3 : commit** `feat(web): real servers — create, delete, live console`

---

### Task 10: Point de design avec l'utilisateur

- [ ] **Étape 1 : capturer les nouveaux écrans en clair et en sombre**, aux formats 1440×900 et 390×844 : installation, connexion, création, zone de suppression dépliée, console active.
- [ ] **Étape 2 : lancer le détecteur** `impeccable detect --json --changed` et corriger ce qui est mécanique.
- [ ] **Étape 3 : montrer les captures à l'utilisateur** (chemins absolus) et lui demander de valider (AskUserQuestion). Appliquer ses retours avant de continuer.
- [ ] **Étape 4 : mettre à jour `DESIGN.md`** (écrans d'authentification, formulaire, zone de danger, console) et commit.

---

### Task 11: E2E Playwright

**Fichiers :**
- Créer : `web/e2e/auth.spec.ts`, `web/e2e/server-lifecycle.spec.ts`
- Modifier : `web/playwright.config.ts`, `web/e2e/dashboard.spec.ts` et `web/e2e/theme.spec.ts` (se connecter d'abord, via une fixture `loggedIn`)

- [ ] **Étape 1 : écrire les tests**

```ts
// auth.spec.ts — dossier de données neuf
test('premier lancement : installation, déconnexion, mauvais mot de passe, connexion')
test('route profonde sans session → /login puis retour à la route')
// server-lifecycle.spec.ts — @docker, timeout 6 min
test('créer un serveur Vanilla, attendre « En ligne », taper list dans la console, l’arrêter, le supprimer')
```

La configuration Playwright utilise un dossier de données temporaire neuf à chaque lancement et `reuseExistingServer: false`. Ce dernier point corrige au passage le défaut mineur de J0.

- [ ] **Étape 2 : vérifier**

Lancer : `sg docker -c "cd web && npx playwright test"`. Attendu : tout PASS.
- [ ] **Étape 3 : commit** `test(e2e): auth flow and real server lifecycle`

---

## Critère « J1 terminé »

1. `make test`, `make lint`, `make clean-check`, Vitest, type-check, lint web et Playwright sont verts. Le test d'intégration Docker passe.
2. La CI est verte sur GitHub, job `integration` compris.
3. Démonstration manuelle : `docker compose up` → installation → création d'un serveur Vanilla → connexion en jeu sur `localhost:<port>` → commande `say` dans la console, visible en jeu.
4. Les écrans ont été validés par l'utilisateur (Task 10).
