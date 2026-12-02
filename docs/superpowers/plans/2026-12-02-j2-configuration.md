# J2 — Configuration : plan d'implémentation

> **Pour les agents :** SOUS-SKILL REQUIS : superpowers:subagent-driven-development (recommandé) ou superpowers:executing-plans. Étapes en cases à cocher (`- [ ]`).

**Objectif :** tout régler depuis l'interface, y compris sur téléphone, sans toucher à un fichier :
- les 73 clés de `server.properties`, dans un formulaire typé ;
- les réglages principaux de Paper, Spigot et Bukkit ;
- whitelist, ops et bans ;
- serveurs Paper, Fabric et NeoForge en plus de Vanilla ;
- un éditeur de secours (CodeMirror) pour les fichiers de config de mods et de plugins.

**Critère « terminé » (spec § 7) :** je change la difficulté et le nombre de joueurs max depuis mon téléphone, sans toucher à un fichier.

**Spec :** `docs/spec.md` § 3.3, § 3.2 (types), § 7 J2. Design : `DESIGN.md`.

## Décisions de cadrage (2026-12-02)

| Sujet | Décision |
|---|---|
| Enregistrement | Une barre en bas affiche « N changements » avec « Annuler » et « Enregistrer ». Si le serveur tourne, un bandeau « Redémarrer pour appliquer » apparaît ensuite. |
| Listes | Serveur en ligne : Warden passe par les commandes du jeu via RCON (effet immédiat). Serveur arrêté : Warden édite les fichiers JSON, avec résolution des pseudos via l'API Mojang (ou UUID hors ligne si `online-mode=false`). La lecture se fait toujours depuis les fichiers JSON. |
| Versions par type | Filtrées par type : Paper (Fill v3), Fabric (meta, champ `stable`), NeoForge (métadonnées Maven, versions non bêta uniquement). |
| Éditeur de secours | CodeMirror 6, chargé à la demande (chunk séparé). Coloration YAML, JSON, TOML et properties. Erreur de syntaxe pointée à la ligne avant l'enregistrement. |

## Faits vérifiés (2026-12-02)

- **Minecraft réécrit `server.properties` à chaque démarrage :** il garde les valeurs, supprime les commentaires, ajoute les clés manquantes et échappe `:` en `\:`. Warden n'envoie donc que des **changements** (clé → valeur). Il relit le fichier, applique les changements et réécrit. Pas besoin de verrou optimiste.
- **Schéma de `server.properties` :** 73 clés de la table Java de minecraft.wiki (« as of 26.3 »). `allowed-connection-ids`, `enable-legacy-status`, `key-rotation-period-seconds` et `status-contact-details` n'arrivent qu'en 26.4 (`minVersion: "26.4"`).
- **Paper :** `GET https://fill.papermc.io/v3/projects/paper` → `{"versions":{"<famille>":["26.3","26.3-rc-3",…]}}`. Les versions avec `-rc` ou `-pre` sont exclues.
- **Fabric :** `GET https://meta.fabricmc.net/v2/versions/game` → `[{"version","stable"}]`. Seules les entrées `stable:true` sont gardées.
- **NeoForge :** `https://maven.neoforged.net/releases/net/neoforged/neoforge/maven-metadata.xml`, champ `versioning.versions.version[]`. Correspondance avec Minecraft :
  - premier nombre ≥ 26 (calver) : `a.b.c.build` → `a.b` si `c = 0`, sinon `a.b.c` ;
  - sinon (ancien schéma) : `maj.min.build` → `1.maj` si `min = 0`, sinon `1.maj.min`.

  Les versions suffixées `-beta` ou `-alpha` ne comptent pas.
- **Variables itzg :** `TYPE=PAPER|FABRIC|NEOFORGE` et `VERSION=<mc>`. Les builds par défaut conviennent (dernier build Paper du canal release, dernier loader Fabric, dernier NeoForge non bêta pour cette version de Minecraft).
- **À vérifier pendant l'implémentation (Task 4, intégration) :** sans variables d'environnement de propriétés, itzg laisse-t-il intactes les valeurs éditées par Warden au redémarrage ? Si oui, on garde le comportement par défaut d'itzg (pas de `SKIP_SERVER_PROPERTIES`), et les clés qu'itzg gère sont affichées en lecture seule. Sinon, on passe `SKIP_SERVER_PROPERTIES=true` et Warden écrit lui-même les clés RCON.

## Contraintes globales

- Toutes celles de J0 et J1 restent valables : TDD, `make test`, `set -o pipefail` dans les chaînes de vérification, FR/EN complets, codes d'erreur et pas de textes côté backend, contraste AA, orange réservé aux éléments cliquables, pas de modale.
- **Écriture des fichiers :** lecture-modification-écriture, écriture atomique (fichier temporaire, fsync, rename), copie `<fichier>.bak` de la version précédente. **Aucune clé perdue** : clés inconnues, ordre, commentaires et lignes vides conservés.
- **Clés gérées par Warden** (lecture seule dans le formulaire, avec la mention « géré par Warden ») : `server-port`, `enable-rcon`, `rcon.password`, `rcon.port`, et toute clé qu'itzg force (voir Task 4).
- **Éditeur de secours, sécurité :**
  - chemins relatifs au dossier `data/` du serveur, sans `..` ni chemin absolu, après `filepath.Clean` ;
  - liens symboliques refusés ;
  - extensions autorisées : `.yml`, `.yaml`, `.json`, `.json5`, `.toml`, `.properties`, `.cfg`, `.conf`, `.txt` ;
  - dossiers exclus : `world*/`, `logs/`, `libraries/`, `versions/`, `cache/`, `.fabric/` ;
  - fichiers exclus : `.rcon-cli.env`, `.rcon-cli.yaml`, `*.jar` ;
  - taille maximale : 1 Mio.
- **Mojang :** `GET https://api.mojang.com/users/profiles/minecraft/<pseudo>` → `{"id":"<32 hex>","name"}`, avec un cache de 24 h. UUID hors ligne = UUID v3 de `"OfflinePlayer:<pseudo>"` (MD5, bits de version 3 et de variante).

## Points de vigilance (Review Focus)

1. **`server.properties` réécrit entre l'ouverture du formulaire et l'enregistrement** (redémarrage du serveur entre-temps) : seules les clés modifiées par l'utilisateur changent. Rien d'autre ne bouge et aucune clé n'est perdue.
2. **Valeurs avec caractères spéciaux** (`motd` avec `§`, accents, `:`, `=`, `\`, saut de ligne) : écrites dans un format que Minecraft relit à l'identique. Un aller-retour lecture → écriture sans changement donne un fichier identique à l'octet près.
3. **Éditeur de secours :** `../../warden.yaml`, un chemin absolu, un lien symbolique vers l'extérieur, `.rcon-cli.env` ou un fichier de 50 Mio sont tous refusés avec un code clair, sans fuite de contenu.
4. **Listes avec un pseudo inexistant**, Mojang injoignable ou serveur hors ligne : message clair (`player_not_found`, `mojang_unavailable`), aucune entrée corrompue dans le JSON.
5. **Version introuvable pour un type** (catalogue Paper, Fabric ou NeoForge injoignable) : la création affiche `catalog_unavailable`, sans liste vide silencieuse.

---

### Task 1: Paquet `properties` (Java .properties, préservation totale)

**Fichiers :**
- Créer : `internal/mcconfig/properties.go`, `properties_test.go`, `testdata/server.properties.*` (corpus : fichier réécrit par Minecraft 26.3, fichier avec commentaires et clés inconnues, valeurs échappées)

**Interfaces :**
```go
type Properties struct{ /* lignes d'origine + index clé → ligne */ }
func ParseProperties(b []byte) (*Properties, error)
func (p *Properties) Get(key string) (string, bool)
func (p *Properties) Keys() []string                   // dans l'ordre du fichier
func (p *Properties) Set(key, value string)            // remplace la ligne existante, sinon ajoute en fin
func (p *Properties) Bytes() []byte
```
Règles de lecture (format Java) :
- séparateur `=`, `:` ou espace ;
- échappements `\uXXXX`, `\t`, `\n`, `\:`, `\=`, `\\` ;
- continuation de ligne par `\` en fin de ligne ;
- commentaires `#` et `!`.

Règles d'écriture : seules les lignes touchées sont réécrites. On échappe `\`, `\n`, `\r`, `\t`, `:`, `=`, ainsi que `#` et `!` en tête de valeur. Le non-ASCII reste en UTF-8, ce que Minecraft lit avec `Properties.load(Reader)`.

- [ ] **Tests :**
  - `TestRoundTripIdentical` : pour chaque fichier du corpus, `Bytes()` sans `Set` donne les mêmes octets.
  - `TestSetChangesOnlyThatLine` : diff d'une ligne exactement.
  - `TestUnknownKeysAndCommentsKept`.
  - `TestEscapes` : motd `§aBonjour : « là » = ok\` relu identique ; `minecraft\:normal` lu comme `minecraft:normal`.
  - `TestSetNewKeyAppends`.
  - `TestContinuationLines`.
- [ ] **Commit :** `feat(mcconfig): lossless Java properties reader/writer`

### Task 2: Schéma de `server.properties` et service de config

**Fichiers :**
- Créer : `internal/mcconfig/schema.go`, `internal/mcconfig/serverprops.json`, `internal/mcconfig/files.go` (écriture atomique + `.bak`), `internal/servers/config.go` + tests

**Interfaces :**
- `serverprops.json` : un tableau de `{key, type: "bool"|"int"|"string"|"enum", default, min?, max?, values?[], category, advanced:bool, worldgen:bool, minVersion?, managed:bool}`.
  - 73 entrées, avec les catégories `players`, `world`, `gameplay`, `display`, `performance`, `resourcepack`, `network`, `management`.
  - Par défaut (non avancé), seules sont visibles environ 15 clés courantes : `difficulty`, `gamemode`, `hardcore`, `max-players`, `motd`, `white-list`, `enforce-whitelist`, `online-mode`, `view-distance`, `simulation-distance`, `spawn-protection`, `level-seed`, `level-type`, `allow-flight`, `player-idle-timeout`, `pause-when-empty-seconds`.
- `mcconfig.CompareVersions(a, b string) int` : gère `1.21.11` et `26.3`, et ordonne `1.x` avant `26.x`.
- `mcconfig.Schema(mcVersion string) []Field` : filtré par `minVersion`.
- `mcconfig.Validate(f Field, value string) error` : codes `config.not_a_number`, `config.out_of_range`, `config.not_allowed`, `config.managed`.
- `servers.(*Service).Config(ctx, id) (ServerConfig, error)`.
  - `ServerConfig{Values map[string]string; Fields []Field; Unknown []string; Missing bool /* fichier pas encore généré */}`.
  - Si le fichier est absent (serveur jamais démarré), on renvoie les valeurs par défaut du schéma avec `Missing: true`.
- `servers.(*Service).UpdateConfig(ctx, id string, changes map[string]string) (ServerConfig, error)`.
  - Valide chaque changement (`FieldError{Field: "props.<key>", Code}`).
  - Relit le fichier, applique, écrit de façon atomique avec `.bak`, puis enregistre `config_changed_at`.
  - Audit `server.config` avec les clés modifiées (sans les valeurs des secrets).
  - Une clé inconnue est acceptée comme chaîne.
- `View.NeedsRestart bool` : vrai si `config_changed_at` est postérieur au `StartedAt` du conteneur en marche. Migration 00004 : `ALTER TABLE servers ADD COLUMN config_changed_at TEXT`.

- [ ] **Tests :**
  - `TestSchemaHas73KeysForCurrentVersion` ;
  - `TestSchemaHidesFutureKeys` : 26.3 sans `enable-legacy-status`, 26.4 avec ;
  - `TestValidate` (table) ;
  - `TestUpdateConfigOnlyChangesGivenKeys` ;
  - `TestUpdateConfigSurvivesRewriteBetweenReadAndWrite` (Review Focus 1) ;
  - `TestManagedKeyRefused` ;
  - `TestBakWritten` ;
  - `TestNeedsRestart` ;
  - `TestConfigWhenFileMissing`.
- [ ] **Commit :** `feat(config): server.properties schema and lossless updates`

### Task 3: API de config + bandeau de redémarrage

- Routes :
  - `GET /api/servers/{id}/config` → `{values, fields, unknown, missing}` ;
  - `PATCH /api/servers/{id}/config` avec le corps `{"changes":{"difficulty":"hard","max-players":"10"}}` → 200 + nouvelle config, ou 422 `{error:{code, field:"props.max-players"}}`.
- `ServerJSON.needsRestart`.
- [ ] **Tests :**
  - `TestConfigGetPatch` ;
  - `TestConfigPatchValidation422` ;
  - `TestConfigRequiresAuthAndCSRF` ;
  - `TestNeedsRestartInJSON`.
- [ ] **Commit :** `feat(api): server configuration endpoints`

### Task 4: Vérification itzg + test d'intégration

- [ ] **Test d'intégration `TestConfigPersistsAcrossRestart` :** vrai serveur Vanilla. On fait `UpdateConfig {difficulty: hard, max-players: 7, motd: "§aSalut : là"}` serveur arrêté, puis Start → online, puis on relit le fichier : les trois valeurs sont conservées et `rcon list` répond. Ensuite `UpdateConfig` serveur en ligne, Restart : les valeurs sont toujours conservées.
- [ ] **Si le test échoue** parce qu'itzg réécrit les valeurs : passer `SKIP_SERVER_PROPERTIES=true` dans le spec du conteneur et faire écrire par Warden `enable-rcon=true`, `rcon.password` et `rcon.port=25575` à la création (le conteneur doit alors être recréé : `Start` recrée si l'environnement a changé). Consigner la décision dans le ledger.
- [ ] **Mettre à jour la spec § 3.3** avec le comportement réel.
- [ ] **Commit :** `test(integration): configuration persists across restarts`

### Task 5: Réglages Paper, Spigot et Bukkit (YAML sans perte)

**Fichiers :**
- Créer : `internal/mcconfig/yamlpatch.go` + tests, `internal/mcconfig/papersettings.json`
- Modifier : `internal/servers/config.go`

**Interfaces :**
- `yamlpatch.Get(doc []byte, path []string) (string, bool)`.
- `yamlpatch.Set(doc []byte, path []string, value string) ([]byte, error)` : modifie le scalaire **sur place, à sa position**, en remplaçant seulement le texte de la valeur, et préserve tout le reste à l'octet près. Seuls les scalaires existants sont modifiables (`config.missing_key` sinon).
- `papersettings.json` : `{file, path[], type, min?, max?, values?[], category}`, pour environ 14 réglages :
  - `bukkit.yml` : `spawn-limits.{monsters, animals, water-animals, ambient}`, `ticks-per.monster-spawns` ;
  - `spigot.yml` : `world-settings.default.{mob-spawn-range, entity-activation-range.monsters, entity-activation-range.animals, merge-radius.item}` ;
  - `config/paper-world-defaults.yml` : `anticheat.anti-xray.enabled`, `environment.optimize-explosions`, `misc.redstone-implementation` (`VANILLA` / `EIGENCRAFT` / `ALTERNATE_CURRENT`), `chunks.max-auto-save-chunks-per-tick`, `entities.spawning.per-player-mob-spawns`.

  Un réglage n'est proposé que si son chemin existe dans le fichier, ce qui évite d'inventer une clé renommée par une version.
- `servers.(*Service).PaperSettings(ctx, id)` et `UpdatePaperSettings(ctx, id, changes map[string]string)`, avec les clés `"<file>:<a.b.c>"`. Réservé au type Paper (`ErrNotPaper` → 409 `not_paper`).
- Routes `GET` et `PATCH /api/servers/{id}/paper`.
- [ ] **Tests :**
  - `TestYAMLSetPreservesBytes` : corpus Paper réel, un seul scalaire change ;
  - `TestYAMLSetQuotedAndFlow` ;
  - `TestPaperSettingsOnlyExistingPaths` ;
  - `TestPaperSettingsNotPaper409`.
- [ ] **Commit :** `feat(config): Paper, Spigot and Bukkit settings`

### Task 6: Types Paper, Fabric et NeoForge à la création

**Fichiers :**
- Créer : `internal/mcversions/loaders.go` + tests + `testdata/{paper.json,fabric-game.json,neoforge-metadata.xml}`
- Modifier : `internal/servers/service.go` (type, variable `TYPE`), `internal/api/versions.go`

**Interfaces :**
- `(*Catalog) ListFor(ctx, serverType string, includeSnapshots bool) (latest string, []Version, error)`.
  - `vanilla` : comme en J1.
  - `paper`, `fabric`, `neoforge` : intersection avec le manifeste Mojang (pour `releaseTime` et la version de Java), versions stables seulement, sans snapshots.
  - Cache de 1 h par type. `FetchError` → 502.
- `mcversions.NeoForgeToMC(v string) (string, bool)`.
- `CreateInput.Type` : `vanilla|paper|fabric|neoforge` (`type_invalid`). Valide que la version figure dans `ListFor(type)` (`version_unknown`). La variable `TYPE` vaut `VANILLA|PAPER|FABRIC|NEOFORGE`.
- `GET /api/versions?type=paper`.
- [ ] **Tests :**
  - `TestNeoForgeToMC` (table : `21.1.252` → `1.21.1`, `21.0.167` → `1.21`, `20.4.237` → `1.20.4`, `26.3.0.119` → `26.3`, `26.1.2.130` → `26.1.2`, `21.4.0-beta` → refusé) ;
  - `TestListForPaperExcludesRC` ;
  - `TestListForFabricStableOnly` ;
  - `TestListForNeoForgeNonBetaOnly` ;
  - `TestCreatePaperSetsType` ;
  - `TestCreateRejectsVersionUnsupportedByType` ;
  - `TestVersionsEndpointByType`.
- [ ] **Commit :** `feat(servers): Paper, Fabric and NeoForge servers`

### Task 7: Whitelist, ops et bans

**Fichiers :**
- Créer : `internal/servers/lists.go`, `internal/mojang/mojang.go` + tests

**Interfaces :**
- `mojang.Client{BaseURL, HTTP}` avec `.Lookup(ctx, name) (uuid, canonicalName string, err)` : erreurs `ErrNotFound` et `ErrUnavailable`, cache de 24 h.
- `mojang.OfflineUUID(name) string`.
- `type ListKind string` (`whitelist|ops|bans|ipbans`).
- `type ListEntry struct{ Name, UUID, IP, Reason, Created string; Level int }`.
- `(*Service) List(ctx, id, kind) ([]ListEntry, error)` : lit `whitelist.json`, `ops.json`, `banned-players.json` et `banned-ips.json`. Fichier absent → liste vide.
- `(*Service) AddToList(ctx, id, kind, name /* ou IP */, reason string) error`.
  - **En ligne :** RCON `whitelist add <n>`, `op <n>`, `ban <n> <raison>` ou `ban-ip <ip> <raison>`. La sortie est analysée : « That player does not exist » → `player_not_found`.
  - **Hors ligne :** lookup Mojang (ou UUID hors ligne si `online-mode=false`), puis écriture atomique du JSON. Format exact :
    - ops : `{uuid, name, level: 4, bypassesPlayerLimit: false}` ;
    - bans : `{uuid, name, created: "2026-12-02 15:04:05 +0000", source: "Warden", expires: "forever", reason}`.
- `(*Service) RemoveFromList(...)` : `whitelist remove`, `deop`, `pardon`, `pardon-ip`, ou retrait dans le fichier.
- Le pseudo est validé par `^[A-Za-z0-9_]{1,16}$` et l'IP par `net.ParseIP`, puis passés à `rcon-cli` en un seul argument (pas d'injection de commande).
- Audit `server.list_add` et `server.list_remove`.
- Routes : `GET /api/servers/{id}/lists/{kind}`, `POST /api/servers/{id}/lists/{kind}` (`{name, reason?}`) et `DELETE /api/servers/{id}/lists/{kind}/{name}`.
- [ ] **Tests :**
  - `TestOfflineUUID` (valeur connue pour `Notch` en mode hors ligne) ;
  - `TestLookupCachesAndMapsErrors` (httptest) ;
  - `TestAddWhitelistOnlineUsesRcon` ;
  - `TestAddWhitelistOfflineWritesJSON` ;
  - `TestBanFileFormat` ;
  - `TestPlayerNotFound` ;
  - `TestMojangUnavailable` ;
  - `TestInvalidNameRejected` ;
  - `TestRemove`.
- [ ] **Commit :** `feat(servers): whitelist, ops and bans`

### Task 8: Éditeur de secours (backend)

**Fichiers :**
- Créer : `internal/servers/files.go` + tests, `internal/api/files.go`

**Interfaces :**
- `(*Service) ConfigFiles(ctx, id) ([]FileInfo{Path, Size, Modified}, error)` : parcours de `data/` selon les règles de sécurité, 500 fichiers au maximum.
- `(*Service) ReadFile(ctx, id, path) ([]byte, error)`.
- `(*Service) WriteFile(ctx, id, path string, content []byte) error`.
  - Valide la syntaxe selon l'extension : YAML (yaml.v3), JSON, JSON5 (tolérant : on retire les commentaires puis on valide en JSON), TOML (`github.com/pelletier/go-toml/v2`).
  - Erreur `FieldError{"content", "syntax_error"}` accompagnée de la ligne.
  - Écriture atomique avec `.bak`.
- Codes d'erreur : `path_invalid`, `path_forbidden`, `file_too_large`, `not_found`.
- Routes : `GET /api/servers/{id}/files`, `GET /api/servers/{id}/files/{path...}` et `PUT /api/servers/{id}/files/{path...}` (`text/plain`, 1 Mio maximum).
- [ ] **Tests :**
  - `TestTraversalRefused` (`../`, absolu, `%2e%2e`) ;
  - `TestSymlinkRefused` ;
  - `TestForbiddenFiles` (`.rcon-cli.env`, `world/level.dat`, `*.jar`) ;
  - `TestTooLarge` ;
  - `TestSyntaxErrorWithLine` (YAML, JSON, TOML) ;
  - `TestWriteAtomicWithBak` ;
  - `TestListSkipsExcludedDirs`.
- [ ] **Commit :** `feat(servers): safe config file editor backend`

### Task 9: Front — onglet Configuration (formulaire généré, barre d'enregistrement)

**Fichiers :**
- Créer : `web/src/views/server/ConfigSection.vue`, `web/src/components/config/{ConfigField.vue,SaveBar.vue,RestartBanner.vue}`, `web/src/api/config.ts` + specs
- Modifier : `ServerView.vue` (sections `config` et `players` réelles), locales (libellés et aides des 73 clés en FR et EN : `props.<key>.label` / `.help`, plus les catégories)

**Interfaces :**
- Formulaire généré depuis `fields` :
  - booléen → interrupteur ;
  - entier → champ numérique avec bornes ;
  - enum → `select` aux libellés traduits (`props.difficulty.values.hard`) ;
  - chaîne → texte (`motd` avec aperçu des codes `§`).
- Organisation : groupes par catégorie ; champ de recherche (libellé et clé) ; interrupteur « Afficher les réglages avancés » ; « Autres clés » pour `unknown` ; clés gérées en lecture seule avec la mention « géré par Warden » ; les clés `worldgen` portent l'aide « s'applique aux nouveaux mondes ».
- `SaveBar` (fixe en bas, au-dessus du rail du pouce sur téléphone) : « 2 changements » + « Annuler » + « Enregistrer » (orange). Les erreurs 422 s'affichent sous le champ concerné.
- `RestartBanner` : si `needsRestart`, « Les changements s'appliqueront au prochain démarrage », avec un bouton orange « Redémarrer maintenant ».
- Un sous-onglet Paper n'apparaît que pour les serveurs de type Paper.
- [ ] **Tests (Vitest) :**
  - champs générés par type ;
  - la recherche filtre ;
  - l'option « avancé » révèle les clés ;
  - la barre compte les changements, « Annuler » restaure, « Enregistrer » envoie seulement le diff ;
  - une erreur 422 s'affiche sous le champ ;
  - bandeau puis redémarrage ;
  - clé gérée désactivée ;
  - la parité i18n couvre les 73 clés.
- [ ] **Commit :** `feat(web): configuration form`

### Task 10: Front — Joueurs, Fichiers et type à la création

- Section `players` : trois listes (whitelist, ops, bans joueurs et IP), avec un champ « Ajouter » (pseudo, raison facultative pour les bans) et un bouton « Retirer » par entrée. Une note précise si l'effet est immédiat (serveur en ligne) ou au prochain démarrage.
- Sous-onglet « Fichiers » de Configuration : arborescence plate filtrable, puis l'éditeur CodeMirror chargé à la demande (`@codemirror/lang-yaml`, `lang-json`, `@codemirror/legacy-modes` pour TOML et properties), avec la même barre d'enregistrement. Une erreur `syntax_error` met en évidence la ligne.
- Création : quatre cartes radio pour le type (Vanilla, Paper, Fabric, NeoForge), avec une phrase en clair chacune. La liste des versions est rechargée par type, et la RAM pré-remplie selon le type.
- [ ] **Tests :**
  - ajouter puis retirer dans une liste ;
  - erreur `player_not_found` traduite ;
  - éditeur : chargement, modification, erreur de syntaxe sur la ligne ;
  - création Paper : versions rechargées, RAM 2 Go ; NeoForge : 4 Go.
- [ ] **Commit :** `feat(web): players lists, file editor, server types`

### Task 11: Point de design avec l'utilisateur

- [ ] Captures réelles (vrai Warden + Docker, un serveur Paper) : Configuration (bureau, téléphone, sombre), barre d'enregistrement et bandeau, Joueurs, Fichiers, création avec types. Publication sur une page privée et validation par l'utilisateur. `impeccable detect`. Mise à jour de `DESIGN.md`.

### Task 12: E2E

- [ ] **Projet `mobile`, test `@docker` :** créer un serveur Vanilla, attendre « En ligne », puis dans Configuration régler difficulté = Difficile et joueurs max = 7, Enregistrer, « Redémarrer maintenant », attendre « En ligne ». Vérifier que la Configuration affiche bien `hard` et 7, puis supprimer le serveur.
- [ ] **Desktop :** whitelist (serveur en ligne) ajout puis retrait d'un pseudo réel (`Notch`) ; éditeur avec une erreur de syntaxe affichée.
- [ ] **Commit :** `test(e2e): configure a real server from a phone`

## Critère « J2 terminé »

1. Toutes les suites sont vertes (Go, intégration Docker, Vitest, Playwright, lint, clean-check) et la CI est verte sur la PR.
2. Les écrans sont validés par l'utilisateur.
3. Démonstration : depuis un téléphone, difficulté et joueurs max changés, redémarrage, valeurs effectives en jeu.
