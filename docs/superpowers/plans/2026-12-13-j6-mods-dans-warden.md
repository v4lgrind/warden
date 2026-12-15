# J6 — Mods dans Warden : plan d'implémentation

> **Pour les agents :** SOUS-SKILL REQUIS : superpowers:subagent-driven-development (recommandé) ou superpowers:executing-plans. Étapes en cases à cocher (`- [ ]`).

**Objectif :** avec la clé CurseForge de l'utilisateur, chercher des mods CurseForge, figer la version exacte de chaque mod et dépendance, proposer les mises à jour en un clic, et dire avant un changement de version de Minecraft quels mods suivront.

**Critère « terminé » :** j'ajoute un mod CurseForge par la recherche ; plus tard un badge me propose sa mise à jour, je clique, le serveur redémarre avec la nouvelle version ; avant de passer à une version de Minecraft plus récente, Warden me dit quels mods suivront et désactive ceux qui ne peuvent pas.

**Architecture :**
- **Clients API** : un nouveau `internal/curseforge` (clé dans l'en-tête `x-api-key`, empreinte murmur2) et le client `internal/modrinth` étendu (versions, recherche par empreinte SHA-1, projets).
- **Résolution pure** (`internal/modres`) : choisit la version exacte (stable d'abord) et résout les dépendances requises transitivement, derrière une interface `Source` que les deux clients implémentent ; testée sans réseau.
- **Versions figées** : `mod_entries` gagne version exacte, type (`entry` / `dependency`) et cache de mise à jour ; `modEnv` passe `slug:version` à l'image et coupe sa résolution de dépendances. Warden ne télécharge toujours aucun `.jar`.
- **Passage en douceur** : chaque serveur existant est figé sur les jars qui tournent déjà (empreintes) avant que son environnement change.
- Une branche `j6-mods`, une PR.

**Stack :** Go (net/http, SQLite/goose, moby, déjà présents ; aucune nouvelle dépendance : murmur2 écrit à la main), Vue 3 + TS + Pinia + vue-i18n, Vitest, Playwright. API : `https://api.modrinth.com/v2`, `https://api.curseforge.com/v1`.

**Spec :** `docs/superpowers/specs/2026-12-13-j6-mods-dans-warden-design.md` (fait foi ; écarts avec `docs/spec.md` en §5). Design : `DESIGN.md`.

## Contraintes globales

- Toutes celles de J0 à J5 restent valables :
  - TDD strict ; `make test`, jamais `go test ./...` ; `set -o pipefail` dans les chaînes de vérification ;
  - FR/EN complets ; le backend renvoie des codes, jamais des textes ; chaque nouveau code entre dans `errors.*` (vérifié par `i18n.spec.ts`) ;
  - orange réservé à ce qui se presse, pas de modale, confirmations dans la ligne (`InlineConfirm`) ;
  - tout accès sous `servers/<id>/data` passe par `os.Root` (`Service.dataRoot`).
- Style front écrit à la main, guillemets simples, sans point-virgule. **Ne jamais lancer `prettier --write`.**
- **Clé CurseForge = secret** : jamais dans un log, l'audit, un événement, une erreur, une réponse d'API, la vue compose ni le `compose.yaml` écrit sur disque (qui porte `CF_API_KEY: ${CF_API_KEY}`). Une erreur HTTP Go est réduite à sa cause (`timeout`, `dns`, `refused`, `tls`, `http_<code>`), comme en J5.
- **Warden ne télécharge aucun `.jar`.** Il lit les jars présents (métadonnées, empreintes) et passe des références exactes à l'image.
- Choix de version : la plus récente **stable** compatible (Minecraft + loader) ; Modrinth `version_type == "release"`, CurseForge `releaseType == 1`. Sans stable : la plus récente bêta (`beta` / `2`), marquée bêta. Une version actuelle bêta accepte une bêta plus récente comme mise à jour. Jamais d'alpha.
- Seules les dépendances **requises** (Modrinth `dependency_type == "required"`, CurseForge `relationType == 3`) sont résolues.
- API : délai 10 s, un seul réessai sur erreur réseau, 429 → `Retry-After` respecté (sinon 5 s) avant ce réessai ; User-Agent `warden/<version>` (Modrinth).
- Vérification des mises à jour : toutes les `monitoring.mod_update_interval` (6 h par défaut) ; « Vérifier maintenant » : au plus 1 par minute et par serveur (code `mods.check_too_soon`).
- Codes d'erreur nouveaux : `curseforge.key_missing`, `curseforge.key_refused`, `mods.api_unreachable`, `mods.no_compatible_version`, `mods.distribution_forbidden`, `mods.check_too_soon`, `mods.not_recognized`.
- Tests CurseForge réels : clé lue dans `WARDEN_TEST_CURSEFORGE_API_KEY`, `t.Skip` sans elle ; **jamais en CI** (choix de l'utilisateur) ; la clé n'est jamais écrite dans le dépôt ni affichée par un test.
- La migration `00009_mods_pinned.sql` n'est pas publiée avant la fin de J6 : chaque tâche qui a besoin d'une colonne l'y ajoute.
- Point de design avec l'utilisateur sur captures réelles (impeccable) avant les tests de bout en bout.

## Points de vigilance (Review Focus)

1. **Un serveur moddé d'avant J6, déjà démarré** : au premier redémarrage après J6, l'image installe exactement les mêmes fichiers qu'avant, même si des versions plus récentes existent. Test : Task 8 `TestPinKeepsRunningVersions`.
2. **Une dépendance partagée par deux mods** : retirer l'un la garde, retirer le second la retire (et la confirmation le dit). Test : Task 7 `TestSharedDependencyKeptUntilLastUser`.
3. **Une clé CurseForge réelle commence par `$2a$10$`** : elle arrive intacte dans le conteneur (aucune interpolation), et n'est écrite nulle part. Tests : Task 4 `TestCFKeyWithDollarsPassedVerbatim`, `TestCFKeyNeverWritten`.
4. **API injoignable ou 429 au milieu d'un ajout, d'une vérification ou d'un aperçu** : l'ajout échoue avec `mods.api_unreachable` sans laisser un mod sans ses dépendances ; la vérification garde l'ancien cache ; l'aperçu marque la source « injoignable » et laisse changer de version. Tests : Task 7 `TestAddIsAtomicWhenADependencyFails`, Task 9 `TestCheckKeepsCacheOnError`, Task 13 `TestPreviewMarksUnreachableSource`.
5. **« Revenir à … » après une mise à jour de mods ou un changement de version** : les versions figées d'avant reviennent exactement, et les mods désactivés pour incompatibilité sont réactivés. Tests : Task 10 `TestRollbackAfterModUpdateRestoresPins`, Task 13 `TestRollbackRestoresIncompatibleMods`.

---

## Partie 0 — Vérifier l'image

### Task 1: Hypothèses sur vrai Docker (avant de construire dessus)

**Fichiers :** test jetable hors dépôt (dans le dossier temporaire du job) ; résultat consigné dans le design §4 « Hypothèses à vérifier ».

- [ ] Avec l'image `itzg/minecraft-server` actuelle, un serveur Fabric, `MODRINTH_PROJECTS=fabric-api:<versionId>,sodium:<versionId>` et `MODRINTH_DOWNLOAD_DEPENDENCIES=none` : les jars installés sont exactement ces deux versions.
- [ ] `CURSEFORGE_FILES=<slug>:<fileId>` d'un mod CurseForge **qui a une dépendance requise**, avec `CF_API_KEY` exportée depuis `WARDEN_TEST_CURSEFORGE_API_KEY` (passée par `docker run -e CF_API_KEY` **sans** l'afficher) : noter si l'image ajoute la dépendance d'elle-même, laquelle, et s'il existe une variable pour l'en empêcher. Puis lister explicitement la dépendance à une version plus ancienne : vérifier qu'aucune autre version n'est ajoutée.
- [ ] Une clé contenant `$` passée par l'API Docker (pas par compose) arrive intacte (`docker exec … printenv CF_API_KEY | sha256sum` comparé au hash local, sans afficher la valeur).
- [ ] Empreinte murmur2 d'un vrai jar CurseForge (algorithme de Task 2) == `fileFingerprint` renvoyé par l'API pour ce fichier.
- [ ] **Si l'image ajoute des dépendances CurseForge qu'on ne peut ni empêcher ni fixer : s'arrêter et demander à l'utilisateur** (la promesse « ce qui est affiché est ce qui sera installé » en dépend).
- [ ] **Commit :** `docs(j6): image behaviour checked on real Docker`

## Partie 1 — Clé et clients API

### Task 2: Client CurseForge (`internal/curseforge`)

**Fichiers :** Créer `internal/curseforge/client.go`, `fingerprint.go` + tests, `testdata/*.json` (réponses enregistrées, sans clé)

**Interfaces :**
```go
type Client struct { BaseURL, Key string; HTTP *http.Client }  // Key "" → ErrKeyMissing sans appel réseau
var ErrKeyMissing, ErrKeyRefused, ErrUnavailable error           // codes curseforge.key_missing, curseforge.key_refused, mods.api_unreachable
type Mod struct { ID int64; Slug, Name, Summary, LogoURL, PageURL string; Downloads int64; AllowDistribution bool; ClassID int }
type File struct { ID, ModID int64; DisplayName, FileName string; ReleaseType int; Date time.Time; GameVersions []string; RequiredDeps []int64; Fingerprint uint32; Available bool }
func (c *Client) Test(ctx context.Context) error                                       // GET /v1/games/432
func (c *Client) Search(ctx context.Context, query, loader, mc string, plugins bool, limit int) ([]Mod, error)
func (c *Client) Mod(ctx context.Context, idOrSlug string) (Mod, error)
func (c *Client) Mods(ctx context.Context, ids []int64) ([]Mod, error)                // POST /v1/mods
func (c *Client) Files(ctx context.Context, modID int64, loader, mc string) ([]File, error)
func (c *Client) File(ctx context.Context, modID, fileID int64) (File, error)
func (c *Client) ByFingerprints(ctx context.Context, fps []uint32) (map[uint32]File, error) // POST /v1/fingerprints/432
func Fingerprint(r io.Reader) (uint32, error)                                           // murmur2, graine 1, sans les octets 9, 10, 13, 32
```
- Recherche : `gameId=432`, `classId=6` (mods) ou `5` (plugins Bukkit, quand `plugins`), `modLoaderType` 4 Fabric / 6 NeoForge (0 pour les plugins), `gameVersion`, `sortField=2` (popularité), `sortOrder=desc`. `Mod(slug)` : recherche par `slug` exact.
- 403 → `ErrKeyRefused` ; 429, 5xx, réseau → `ErrUnavailable` (après le réessai des contraintes globales). Aucune erreur ne contient l'URL complète ni la clé.
- [ ] **Tests :** `TestFingerprintKnownVectors` (vecteurs relevés en Task 1, plus un buffer avec espaces / retours chariot qui doit donner la même empreinte que sans) ; `TestSearchQuery` (paramètres envoyés, réponse enregistrée) ; `TestFilesParsesRequiredDeps` (seul `relationType == 3` retenu) ; `TestKeyHeaderAndNeverInErrors` (serveur `httptest` qui vérifie `x-api-key`, puis 403 → `ErrKeyRefused`, `err.Error()` ne contient ni la clé ni l'URL) ; `TestMissingKeyNoCall` ; `TestRetryOn429` ; `TestRealCurseForge` (clé réelle, `t.Skip` sans `WARDEN_TEST_CURSEFORGE_API_KEY` : `Test` OK, recherche « jei » non vide).
- [ ] **Commit :** `feat(curseforge): API client and file fingerprint`

### Task 3: Client Modrinth étendu

**Fichiers :** Modifier `internal/modrinth/client.go` + tests, `testdata/`

**Interfaces :**
```go
type Version struct { ID, ProjectID, Number, Type, FileName, SHA1 string; Date time.Time; GameVersions, Loaders []string; RequiredDeps []Dep }
type Dep struct { ProjectID, VersionID string } // VersionID "" : la dépendance n'impose pas de version
type Project struct { ID, Slug, Title, IconURL, PageURL, ProjectType string }
func (c *Client) Versions(ctx context.Context, idOrSlug, loader, mc string) ([]Version, error) // GET /project/{id}/version?loaders=&game_versions=
func (c *Client) Version(ctx context.Context, id string) (Version, error)
func (c *Client) ByHashes(ctx context.Context, sha1s []string) (map[string]Version, error)     // POST /version_files, algorithm sha1
func (c *Client) Projects(ctx context.Context, ids []string) ([]Project, error)               // GET /projects?ids=
```
- `FileName` et `SHA1` : ceux du fichier `primary` (sinon le premier). Erreurs : `ErrUnavailable` partagée avec le sens de Task 2 (réseau, 429, 5xx) ; 404 → `ErrNotFound`.
- [ ] **Tests :** `TestVersionsQuery` (loaders et game_versions encodés en JSON dans la requête) ; `TestVersionPrimaryFile` ; `TestByHashes` ; `TestRequiredDepsOnly` ; `TestUnavailableOn429`.
- [ ] **Commit :** `feat(modrinth): versions, hash lookup and projects`

### Task 4: Clé CurseForge (réglages, conteneurs, masquage)

**Fichiers :** Modifier `internal/api/wardensettings.go` (+ test), `internal/api/router.go`, `internal/servers/service.go` (`spec`), `internal/servers/compose.go`, `internal/docker/compose.go` (+ tests), `cmd/warden/main.go`, `internal/config/warden.example.yaml`, `docs/configuration.md`

**Interfaces :**
- `curseforge.api_key` devient un champ `kindSecret` des réglages (même contrat que `oidc.client_secret` : jamais renvoyé, `""` garde, `null` efface, verrouillé si forcé par l'environnement).
- `POST /api/settings/curseforge/test` → `{ "status": "ok" | "refused" | "unreachable" | "missing" }` (teste la clé enregistrée, ou une clé passée dans le corps sans l'enregistrer).
- `Service.CurseForge func() *curseforge.Client` : client construit avec la clé **courante** de `config.Live` (changement à chaud).
- `spec()` ajoute `CF_API_KEY` quand une clé est réglée. `writeCompose` écrit `CF_API_KEY: ${CF_API_KEY}` précédé du commentaire `# FR : à fournir dans l'environnement / EN: provide it in the environment` ; `MaskSecrets` la masque dans la vue (la regex `KEY` la couvre déjà : vérifier).
- Audit `settings.curseforge_key` sans valeur. `docs/configuration.md` : la clé et le doublement des `$` dans compose / `.env`.
- [ ] **Tests :** `TestCFKeyIsSecretSetting` (GET n'a que `set: true`) ; `TestCFKeyTestEndpoint` (client factice : ok / refused / unreachable / missing) ; `TestCFKeyWithDollarsPassedVerbatim` (clé `$2a$10$abc$def` → `Spec.Env["CF_API_KEY"]` identique) ; `TestCFKeyNeverWritten` (après création : `compose.yaml`, vue compose masquée, audit, journal ne contiennent pas la clé ; le fichier contient `${CF_API_KEY}`) ; `TestNoCFKeyNoVariable`.
- [ ] **Commit :** `feat(settings): CurseForge key, passed to servers and never written`

## Partie 2 — Versions figées

### Task 5: Schéma figé

**Fichiers :** Créer `internal/store/migrations/00009_mods_pinned.sql` ; modifier `internal/servers/modlist.go` (`ModEntry`, `selectModEntry`, `scanModEntry`)

**Interfaces :**
```sql
ALTER TABLE mod_entries ADD COLUMN kind TEXT NOT NULL DEFAULT 'entry' CHECK (kind IN ('entry','dependency'));
ALTER TABLE mod_entries ADD COLUMN project_id TEXT NOT NULL DEFAULT '';
ALTER TABLE mod_entries ADD COLUMN version_id TEXT NOT NULL DEFAULT '';    -- '' : non figé (ancien mode)
ALTER TABLE mod_entries ADD COLUMN version_label TEXT NOT NULL DEFAULT '';
ALTER TABLE mod_entries ADD COLUMN version_type TEXT NOT NULL DEFAULT '';  -- release | beta
ALTER TABLE mod_entries ADD COLUMN file_name TEXT NOT NULL DEFAULT '';
ALTER TABLE mod_entries ADD COLUMN incompatible_for TEXT NOT NULL DEFAULT ''; -- version de Minecraft qui l'a désactivé
ALTER TABLE mod_entries ADD COLUMN update_version_id TEXT NOT NULL DEFAULT '';
ALTER TABLE mod_entries ADD COLUMN update_label TEXT NOT NULL DEFAULT '';
ALTER TABLE mod_entries ADD COLUMN update_date TEXT NOT NULL DEFAULT '';
CREATE TABLE mod_requires (dependency_id INTEGER NOT NULL, entry_id INTEGER NOT NULL, PRIMARY KEY (dependency_id, entry_id));
CREATE TABLE jar_ids (server_id TEXT NOT NULL, sha1 TEXT NOT NULL, source TEXT NOT NULL DEFAULT '', project_id TEXT NOT NULL DEFAULT '',
  version_id TEXT NOT NULL DEFAULT '', linked INTEGER NOT NULL DEFAULT 0, update_version_id TEXT NOT NULL DEFAULT '',
  update_label TEXT NOT NULL DEFAULT '', update_date TEXT NOT NULL DEFAULT '', checked_at TEXT NOT NULL, PRIMARY KEY (server_id, sha1));
ALTER TABLE servers ADD COLUMN mods_pinned INTEGER NOT NULL DEFAULT 0;     -- migration par empreinte faite
ALTER TABLE servers ADD COLUMN mods_checked_at TEXT;
ALTER TABLE servers ADD COLUMN mods_backup_pending INTEGER NOT NULL DEFAULT 0;
ALTER TABLE version_changes ADD COLUMN kind TEXT NOT NULL DEFAULT 'version' CHECK (kind IN ('version','mods'));
```
- `ModEntry` gagne `Kind, ProjectID, VersionID, VersionLabel, VersionType, IncompatibleFor string`, `Update *ModUpdate` (`{VersionID, Label string; Date time.Time}`, nil sans MAJ), `RequiredBy []int64`. `Fixed` garde son nom en Go, affiché « verrouillé ». `Down` complet (comme `00007`).
- `mods_before` (JSON de `version_changes`) inclut les nouvelles colonnes et `mod_requires` ; `rollback` les réinsère.
- [ ] **Tests :** `TestMigration00009UpAndDown` (le schéma de `00008` revient) ; `TestModEntryRoundTrip` ; `TestModsBeforeIncludesPins`.
- [ ] **Commit :** `feat(mods): schema for pinned versions and update cache`

### Task 6: Résolution (`internal/modres`, pur)

**Fichiers :** Créer `internal/modres/resolve.go`, `sources.go` + tests

**Interfaces :**
```go
type Candidate struct { Source, ProjectID, Slug, Title, PageURL, VersionID, Label, Type, FileName string; Date time.Time; Deps []string; Distributable bool }
type Source interface {
    Candidates(ctx context.Context, project, loader, mc string) ([]Candidate, error) // versions compatibles, plus récente d'abord
    Exact(ctx context.Context, project, versionID string) (Candidate, error)
}
func Pick(cands []Candidate, allowBeta bool) (Candidate, bool)       // règle des contraintes globales
type Want struct { Source, Project, VersionID string }                // VersionID "" : choisir
type Plan struct { Entries, Deps []Candidate; RequiredBy map[string][]string } // clé : Source+":"+ProjectID
func Resolve(ctx context.Context, srcs map[string]Source, want []Want, have []Candidate, loader, mc string) (Plan, error)
func NewModrinthSource(c *modrinth.Client) Source
func NewCurseForgeSource(c *curseforge.Client) Source
```
- `Resolve` : dépendances requises transitives, toujours à la plus récente compatible ; une dépendance est satisfaite par une entrée de même slug quelle que soit la source (design §4) ; une dépendance déjà dans `have` (ou déjà résolue) n'est pas dupliquée ; deux versions demandées pour un même projet → la plus récente compatible ; aucune version compatible pour un mod voulu → `ErrNoCompatible{Project}` (code `mods.no_compatible_version`) ; un fichier CurseForge non distribuable → `ErrDistribution` (code `mods.distribution_forbidden`) ; boucle de dépendances sans fin interdite (ensemble visité).
- [ ] **Tests :** `TestPickPrefersRelease` ; `TestPickBetaOnlyWhenNoRelease` ; `TestPickNeverAlpha` ; `TestResolveTransitiveDeps` ; `TestResolveDedupesSharedDep` ; `TestResolveNewestWinsOnConflict` ; `TestResolveNoCompatible` ; `TestResolveDependencyCycle` ; `TestResolveCrossSourceDedupBySlug` (une dépendance CurseForge `fabric-api` est satisfaite par l'entrée Modrinth `fabric-api`) ; `TestResolveDepAlwaysNewest` ; `TestResolveDistributionForbidden` ; `TestSourcesMapClients` (sources branchées sur des serveurs `httptest` avec les réponses enregistrées des Tasks 2-3).
- [ ] **Commit :** `feat(modres): pick exact versions and resolve required dependencies`

### Task 7: Ajouter et retirer en mode figé

**Fichiers :** Modifier `internal/servers/modlist.go` (+ tests), `internal/api/mods.go` (+ tests)

**Interfaces :**
- `Service.Sources(ctx) map[string]modres.Source` (CurseForge absent sans clé).
- `AddMod(ctx, id, ref, label) (ModEntry, error)` : si la source est disponible, résout (`Resolve` avec `have` = entrées du serveur) et écrit **dans une transaction** l'entrée, les dépendances nouvelles ou mises à jour et `mod_requires` ; sinon (CurseForge sans clé) garde l'ancien comportement non figé et renvoie l'entrée avec `VersionID == ""`.
- `RemoveMod` retire les dépendances plus demandées par personne. `PreviewRemove(ctx, id, entryID) ([]string, error)` : noms des dépendances qui partiront (pour la confirmation).
- `modEnv` : entrée figée → `slug:versionId` (Modrinth) / `slug:fileId` (CurseForge), dépendances comprises ; `MODRINTH_DOWNLOAD_DEPENDENCIES=none` quand toutes les entrées Modrinth actives sont figées, sinon `required` comme avant ; CurseForge : chaque dépendance figée est listée dans `CURSEFORGE_FILES` (l'image ne les résout pas, vérifié en Task 1).
- [ ] **Tests :** `TestAddPinsExactVersionAndDeps` ; `TestAddIsAtomicWhenADependencyFails` (une dépendance en erreur → aucune ligne écrite, code `mods.api_unreachable`) ; `TestAddNoCompatibleVersion` ; `TestAddCurseForgeWithoutKeyStaysUnpinned` ; `TestSharedDependencyKeptUntilLastUser` ; `TestPreviewRemoveListsOrphans` ; `TestModEnvPinned` ; `TestModEnvMixedKeepsRequired` ; `TestLockedLinkKeepsItsVersion` (lien vers une version précise → cette version, `Fixed`).
- [ ] **Commit :** `feat(mods): pin exact versions and dependencies when adding`

### Task 8: Passage des serveurs existants (empreintes)

**Fichiers :** Créer `internal/servers/pinning.go` (+ tests) ; modifier `internal/servers/installed.go` (empreintes SHA-1 et murmur2 en cache avec les métadonnées), `internal/servers/service.go` (démarrage)

**Interfaces :**
```go
func (s *Service) PinServer(ctx context.Context, id string) error // idempotent ; met servers.mods_pinned = 1 quand tout ce qui peut l'être est figé
func (s *Service) pinAll(ctx context.Context)                   // au démarrage de Warden, en arrière-plan, serveurs moddés non figés
```
- Jars installés → `ByHashes` (Modrinth) puis `ByFingerprints` (CurseForge, si clé) ; chaque entrée retrouvée est figée sur **la version du jar installé** ; un jar reconnu classé « dépendance » devient une ligne `dependency` figée ; une entrée sans jar (jamais démarré) est résolue comme un ajout ; une entrée CurseForge sans clé reste non figée (`mods_pinned` reste 0 et `pinAll` réessaie quand une clé arrive).
- Tant que `mods_pinned = 0`, `modEnv` d'un serveur ne change pas. API injoignable → rien d'écrit, nouvel essai au prochain passage.
- Un jar à la main n'est jamais modifié ; ses empreintes remplissent `jar_ids`.
- [ ] **Tests :** `TestPinKeepsRunningVersions` (jars installés = versions plus anciennes que la dernière : figées sur les installées) ; `TestPinNeverStartedResolves` ; `TestPinIdempotent` ; `TestPinWithoutCFKeyLeavesCurseForge` ; `TestPinLeavesEnvUntilDone` ; `TestPinUnreachableWritesNothing` ; `TestPinNeverTouchesManualJars`.
- [ ] **Commit :** `feat(mods): pin existing servers to the jars they already run`

## Partie 3 — Mises à jour et jars à la main

### Task 9: Vérification des mises à jour

**Fichiers :** Créer `internal/servers/modupdates.go` (+ tests) ; modifier `internal/servers/service.go` (boucle), `internal/servers/modlist.go` (`ModsSummary.Updates int`)

**Interfaces :**
```go
func (s *Service) CheckModUpdates(ctx context.Context, id string, manual bool) error // manual : refus mods.check_too_soon si < 1 min
func (s *Service) checkAllMods(ctx context.Context)                                 // toutes les mod_update_interval
```
- Pour chaque entrée figée non désactivée : `Candidates` puis `Pick(allowBeta = version actuelle bêta)` ; plus récente que la version figée → `update_*` ; sinon effacé. Entrée `incompatible_for != ""` : une version compatible existe → `update_*` (« Une version compatible existe »). Jars reconnus ou liés (`jar_ids`) : même chose dans `jar_ids`. Modpack : nouvelle version du pack (Modrinth `Versions` du pack, CurseForge `Files` du pack) dans `ModsSummary.Pack.NewVersion` (`string`, `""` sans).
- Appels groupés par source (un `Versions` / `Files` par projet, en série, pas en parallèle). Erreur d'API → **rien n'est modifié** pour la source en erreur. `mods_checked_at` mis à jour.
- `ModsSummary.Updates` : entrées non verrouillées avec MAJ (affiché sur la carte).
- [ ] **Tests :** `TestCheckFindsNewerRelease` ; `TestCheckIgnoresBetaForReleasePin` ; `TestCheckBetaPinSeesNewerBeta` ; `TestCheckClearsWhenUpToDate` ; `TestCheckKeepsCacheOnError` ; `TestCheckTooSoon` ; `TestCheckIncompatibleBecomesAvailable` ; `TestSummaryCountsUpdatesNotLocked` ; `TestPackNewVersion`.
- [ ] **Commit :** `feat(mods): check for updates in the background`

### Task 10: Appliquer une mise à jour

**Fichiers :** Modifier `internal/servers/modupdates.go`, `internal/servers/version.go` (sauvegarde au démarrage suivant, `kind = 'mods'`), `internal/servers/service.go` (hook de démarrage) + tests

**Interfaces :**
```go
type UpdatePlan struct { Changes []ModChange; AddedDeps, RemovedDeps []string } // ModChange{Name, From, To}
func (s *Service) PreviewModUpdate(ctx context.Context, id string, entryIDs []int64) (UpdatePlan, error) // vide = toutes les non verrouillées
func (s *Service) UpdateMods(ctx context.Context, id string, entryIDs []int64) error
```
- `UpdateMods` : re-résout avec les nouvelles versions voulues (dépendances ajoutées / mises à jour / orphelines), écrit en une transaction, efface `update_*`, met `mods_backup_pending = 1` et `mods_before` dans un `version_changes` (`kind = 'mods'`) ; au **démarrage suivant**, avant de créer le conteneur, une sauvegarde `upgrade` est prise et rattachée ; `Rollback` fonctionne comme pour une version.
- Un serveur en marche : l'API renvoie `restartNeeded: true` (l'interface propose « Redémarrer maintenant »).
- [ ] **Tests :** `TestUpdateModChangesPinAndDeps` ; `TestUpdateAllSkipsLocked` ; `TestUpdateTakesBackupAtNextStart` ; `TestRollbackAfterModUpdateRestoresPins` ; `TestUpdateUnreachableWritesNothing`.
- [ ] **Commit :** `feat(mods): one-click updates with a backup before the next start`

### Task 11: Jars à la main (reconnus, liés)

**Fichiers :** Modifier `internal/servers/installed.go` (+ tests), `internal/servers/modupdates.go`

**Interfaces :**
- `InstalledMod` gagne `Project *JarProject` (`{Source, ProjectID, Title, VersionLabel string; Linked bool; Update *ModUpdate}`) pour les jars `manual` reconnus ou liés ; `Pinned string` sur les jars d'entrée : version figée (badge « installé : X » si le jar diffère).
- `LinkJar(ctx, id, file, source, project string) error` / `UnlinkJar(ctx, id, file string) error` (lien par SHA-1 dans `jar_ids`, `linked = 1` ; Warden ne vérifie pas la correspondance).
- `AdoptJar(ctx, id, file string) error` : jar reconnu ou lié + MAJ → renomme le jar en `.jar.disabled` (jamais supprimé) et ajoute une entrée figée sur la nouvelle version (dépendances comprises) ; refus `mods.not_recognized` sinon.
- [ ] **Tests :** `TestManualJarRecognized` ; `TestLinkJarThenUnlink` ; `TestAdoptJarDisablesFileAndAddsEntry` ; `TestAdoptUnknownJarRefused` ; `TestPackJarsNeverGetProject` ; `TestInstalledDiffersFromPin`.
- [ ] **Commit :** `feat(mods): recognise, link and update jars added by hand`

### Task 12: API mods et recherche CurseForge

**Fichiers :** Modifier `internal/api/mods.go`, `router.go`, `internal/servers/modlist.go` (`SearchMods`) + tests

**Interfaces :**
- `GET /api/servers/{id}/mods/search?q=&source=modrinth|curseforge` : résultats communs `{source, projectId, slug, title, author, description, iconUrl, downloads, added, distributable}` ; CurseForge sans clé → `curseforge.key_missing`.
- `POST /api/servers/{id}/mods/check` (vérifier maintenant) ; `POST /api/servers/{id}/mods/updates/preview` et `POST /api/servers/{id}/mods/updates` (`{entryIds: []}`, vide = tout) → `{restartNeeded}` ; `GET /api/servers/{id}/mods/entries/{eid}/remove-preview` ; `PUT|DELETE /api/servers/{id}/mods/files/{file}/link` (`{source, projectId}`) ; `POST /api/servers/{id}/mods/files/{file}/adopt`.
- `GET /api/servers/{id}/mods` renvoie aussi `checkedAt`, `cfKey: bool`.
- Chaque action dans l'audit (sans clé, sans URL d'API).
- [ ] **Tests :** `TestSearchCurseForgeSource` ; `TestSearchCurseForgeNoKey` ; `TestCheckNowRateLimited` ; `TestUpdatesEndpointRestartNeeded` ; `TestLinkAndAdoptEndpoints` ; `TestModsAuditHasNoSecrets`.
- [ ] **Commit :** `feat(api): CurseForge search, updates and jar links`

## Partie 4 — Compatibilité

### Task 13: Rapport de compatibilité et changement de version

**Fichiers :** Modifier `internal/servers/version.go` (+ tests), `internal/api/versions.go`

**Interfaces :**
```go
type ModCompat struct { Name string; EntryID int64; File, From, To string; Status string } // follows | none | locked | unchecked | unreachable
// VersionPreview gagne : Mods []ModCompat ; Unreachable []string (sources injoignables)
```
- `PreviewVersion` résout chaque entrée figée non verrouillée et ses dépendances pour la cible (`Resolve` avec `mc` cible) ; verrouillées → `locked` ; jars à la main reconnus / liés → vérifiés ; autres → `unchecked` ; source en erreur → `unreachable` pour ses mods (ils gardent leur version).
- `ChangeVersion` applique les nouvelles versions et désactive les `none` (`enabled = 0`, `incompatible_for = <cible>`) dans la même transaction que le changement ; `mods_before` couvre tout ; `Rollback` restaure et réactive.
- `FixedMods` disparaît au profit de `Mods` (statut `locked`) ; adapter `web/src/api/versions.ts`.
- [ ] **Tests :** `TestPreviewReportsFollowsAndNone` ; `TestPreviewLockedStays` ; `TestPreviewMarksUnreachableSource` ; `TestChangeVersionDisablesIncompatible` ; `TestChangeVersionRepinsFollowers` ; `TestRollbackRestoresIncompatibleMods`.
- [ ] **Commit :** `feat(versions): per-mod compatibility report, incompatible mods disabled`

## Partie 5 — Interface et finition

### Task 14: Onglet Mods (versions, badges, recherche, liens)

**Fichiers :** Modifier `web/src/components/ModsSection.vue`, `ModRow.vue`, `ServerCard.vue`, `web/src/api/mods.ts`, `web/src/i18n/locales/{fr,en}.json` + specs Vitest

- Ligne de mod : nom, version figée (« bêta » si bêta), badge « Mise à jour : X (il y a n j) » + **[Mettre à jour]** (confirmation dans la ligne listant dépendances ajoutées / retirées) ; verrouillé : MAJ discrète ; « désactivé : pas de version pour X » + « Une version compatible existe » + **[Réactiver]** ; jar à la main reconnu : projet + badge + **[Mettre à jour]** (adopt) ; non reconnu : « non vérifiable » + **[Lier à un mod…]** (ouvre la recherche pré-remplie avec le nom du jar) ; « installé : X » si écart.
- En tête : **[Tout mettre à jour (n)]**, « Vérifié il y a … » + **[Vérifier maintenant]** ; après une MAJ sur serveur en marche : **[Redémarrer maintenant]**.
- Recherche : sélecteur **Modrinth | CurseForge** au-dessus du champ (dernier choix en `localStorage`) ; sans clé : « Ajoute une clé CurseForge dans les Paramètres » (lien `/settings#general`) ; résultat non distribuable : marqué, non ajoutable, lien vers la page.
- Retirer un mod : confirmation qui nomme les dépendances qui partiront.
- Carte serveur : « n MAJ » à côté du nombre de mods ; modpack : badge « Nouvelle version du pack : X » dont le bouton ouvre le parcours de changement de version existant.
- [ ] **Tests :** `ModRow.spec.ts` (badge, verrouillé discret, incompatible, non vérifiable, écart installé) ; `ModsSection.spec.ts` (sélecteur et mémoire, sans clé, tout mettre à jour avec n, redémarrer maintenant) ; `ServerCard.spec.ts` (compteur) ; `i18n.spec.ts` vert.
- [ ] **Commit :** `feat(web): pinned versions, update badges, CurseForge search and jar links`

### Task 15: Rapport de version et Paramètres CurseForge (interface)

**Fichiers :** Modifier `web/src/components/config/VersionPanel.vue`, `web/src/components/settings/GeneralSettings.vue`, `web/src/api/{versions,wardenSettings}.ts`, i18n + specs

- Aperçu de version : une ligne par mod avec son statut (« passera en X », « pas de version compatible : sera désactivé », « reste en X (verrouillé) », « non vérifiable », « source injoignable : garde sa version ») ; le bouton de confirmation dit combien seront désactivés.
- Paramètres › Général : section CurseForge (champ secret, « Clé enregistrée », **[Tester la clé]** avec résultat parlé, verrouillé si forcé par l'environnement, lien vers console.curseforge.com).
- [ ] **Tests :** `VersionPanel.spec.ts` (chaque statut, compteur désactivés) ; `GeneralSettings.spec.ts` (clé jamais affichée, test ok / refusée / injoignable).
- [ ] **Commit :** `feat(web): compatibility report and CurseForge key settings`

### Task 16: Point de design avec l'utilisateur

- [ ] Démo vrai Docker (serveur Fabric avec mods Modrinth et CurseForge figés, une MAJ disponible, un jar à la main reconnu et un non reconnu, un aperçu de version avec un mod incompatible) ; captures téléphone + bureau, clair + sombre, FR + EN, publiées sur une page d'artefact privée ; retours via AskUserQuestion en français ; corrections ; `DESIGN.md` mis à jour.
- [ ] **Commit :** `feat(web): J6 design review fixes`

### Task 17: Bout en bout, critère et documentation

**Fichiers :** `internal/servers/mods_integration_test.go`, `web/e2e/mods-updates.spec.ts`, `docs/spec.md`, `docs/configuration.md`, `README.md`

- [ ] **Intégration vrai Docker :** `TestPinnedModsInstallExactly` (Fabric, un mod Modrinth figé sur une version ancienne + sa dépendance : les jars installés sont exactement ceux affichés) ; `TestModUpdateThenRollback` ; `TestVersionChangeDisablesIncompatible` ; `TestCurseForgePinned` (clé réelle, `t.Skip` sans `WARDEN_TEST_CURSEFORGE_API_KEY`).
- [ ] **E2E (bureau + téléphone, Modrinth seulement en CI) :** ajouter par la recherche → version affichée ; badge de MAJ (version figée ancienne) → mettre à jour ; aperçu de version avec statut par mod.
- [ ] **Critère (local, clé réelle) :** ajouter un mod CurseForge par la recherche, MAJ en un clic, changement de version avec un mod désactivé ; captures jointes à la PR.
- [ ] **Docs :** `docs/spec.md` (§2.5, §3.8, §3.9, §7 selon le design §5) ; `docs/configuration.md` (clé, `$$`) ; README (fonction « mises à jour de mods »).
- [ ] **Commit :** `test(e2e): pinned mods, updates and compatibility; docs`
