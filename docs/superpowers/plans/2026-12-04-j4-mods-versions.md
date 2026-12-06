# J4 — Mods & versions : plan d'implémentation

> **Pour les agents :** SOUS-SKILL REQUIS : superpowers:subagent-driven-development (recommandé) ou superpowers:executing-plans. Étapes en cases à cocher (`- [ ]`).

**Objectif :** ajouter des mods et créer des serveurs depuis un modpack sans toucher à `mods/`, voir d'un coup d'œil ce qu'un serveur moddé contient, changer de version de Minecraft avec sauvegarde et retour en un clic, et lire la configuration réelle de chaque conteneur dans un `compose.yaml`.

**Critère « terminé » :** j'installe un mod Fabric avec ses dépendances, puis je passe le serveur à la version suivante avec une sauvegarde auto.

**Architecture :**
- **L'image itzg télécharge** : Warden garde en base la liste des mods demandés et la traduit, à chaque création du conteneur, en `MODRINTH_PROJECTS` / `CURSEFORGE_FILES` (ou en variables de modpack). Changer la liste marque le conteneur « à recréer » (mécanisme J3 de la RAM).
- **Warden lit les `.jar`** présents (`internal/modmeta`, pur) pour tout afficher, via `os.Root`.
- **Les échecs de l'image** sont reconnus dans le log (`internal/imagelog`, pur) et deviennent une cause claire au lieu d'un crash relancé 3 fois.
- **Changement de version** = sauvegarde `upgrade` + instantané en base + conteneur recréé ; **retour** = restauration J3 + instantané remis.
- **`compose.yaml`** généré depuis la même `docker.ContainerSpec` que celle envoyée à Docker.

**Stack :** Go (net/http, SQLite/goose, moby client, `archive/zip`, `github.com/BurntSushi/toml` ou `pelletier/go-toml/v2` — prendre celui déjà dans `go.mod` s'il y en a un, sinon `pelletier/go-toml/v2` —, `gopkg.in/yaml.v3` déjà présent), Vue 3 + TS + Pinia + vue-i18n, Vitest, Playwright.

**Spec :** `docs/superpowers/specs/2026-12-04-j4-mods-versions-design.md` (fait foi ; écarts avec `docs/spec.md` en §5). Design : `DESIGN.md`.

## Contraintes globales

- Toutes celles de J0 à J3 restent valables :
  - TDD strict ; `make test`, jamais `go test ./...` ; `set -o pipefail` dans les chaînes de vérification ;
  - FR/EN complets ; le backend renvoie des codes, jamais des textes ;
  - orange réservé à ce qui se presse, pas de modale, confirmations dans la ligne, phrases d'état parlées ;
  - tout accès sous `servers/<id>/data` passe par `os.Root` (`Service.dataRoot`), liens symboliques jamais suivis.
- **Warden ne télécharge aucun mod lui-même** en J4. Il n'appelle que l'API publique Modrinth (recherche, projet, version), avec `User-Agent: warden/<version>` et aucune donnée personnelle.
- **Pas de clé CurseForge** côté Warden : CurseForge passe uniquement par la clé de l'image (Java 17+).
- Variables de l'image (vérifiées dans sa doc) :
  - `MODRINTH_PROJECTS` : entrées `slug`, `id`, `slug:versionId` séparées par des virgules ; pas d'URL ; `MODRINTH_DOWNLOAD_DEPENDENCIES=required` toujours posé quand la liste n'est pas vide ;
  - `CURSEFORGE_FILES` : lien de page, lien de fichier, slug, id, `slug:fileId`, séparés par des virgules ; pas de résolution de dépendances ;
  - modpacks : `TYPE=MODRINTH` + `MODRINTH_MODPACK` (+ `MODRINTH_VERSION`) ; `TYPE=AUTO_CURSEFORGE` + `CF_SLUG` ou `CF_PAGE_URL` (+ `CF_FILE_ID`) ; fichiers non distribuables lus dans `/downloads`.
- **Sauvegarde `upgrade`** : hors rotation, comme `safety`.
- **RAM par défaut d'un modpack : 6 Go** (`defaults.memory_mb.modpack: 6144`).
- Lecture d'un `.jar` bornée : 256 Mio par fichier, 20 000 entrées, 1 Mio par fichier de métadonnées, icône PNG 512 Kio.
- Le `compose.yaml` est en `0600`, hors de `data/`, jamais relu.
- Point de design avec l'utilisateur sur captures réelles (impeccable) avant les tests de bout en bout.

## Points de vigilance (Review Focus)

1. **Un `.jar` ajouté à la main** (copié dans `mods/`) ne disparaît jamais : ni au nettoyage de l'image quand une entrée de la liste est retirée, ni quand Warden désactive une autre entrée. Tests : Task 1 `TestImageKeepsManualJars` (vrai Docker), Task 6 `TestDisableEntryLeavesManualJars`.
2. **Un `.jar` piégé ou malformé** (zip bombe, 30 000 entrées, `fabric.mod.json` de 50 Mio, JSON invalide, `icon` qui pointe vers `../../x` ou un fichier absent, lien symbolique dans `mods/`) : réponse bornée, le fichier est listé `unreadable`, la page ne tombe pas, rien n'est lu hors de `mods/`. Test : Task 5 `TestReadHostileJars`, Task 6 `TestInstalledSkipsSymlinks`.
3. **Échec au milieu d'un changement de version** (disque plein à la sauvegarde, erreur à la recréation du conteneur) : version, image et liste inchangées, serveur relancé s'il tournait, cause dans le journal. Test : Task 10 `TestChangeVersionFailureLeavesServerAsBefore`.
4. **Saisies collées inattendues** (lien de version Modrinth, lien de fichier CurseForge, `/` final, `?query`, `#ancre`, majuscules, `www.`, lien d'un autre site, texte vide, slug avec espace) : forme reconnue ou refus `mod_ref_invalid`, jamais une entrée vide ou un lien d'un autre site passé à l'image. Test : Task 3 `TestParseRefTable`.
5. **Mod sans version compatible après une montée** : l'image échoue au démarrage ; aucune boucle de 3 relances, cause `image:no_compatible_version` avec le nom du mod, « Revenir à … » disponible. Test : Task 8 `TestImageFailureIsNotRelaunched`.

---

### Task 1: Vérifier l'image sur vrai Docker (avant de construire dessus)

**Fichiers :**
- Créer : `internal/servers/image_integration_test.go` (tag `integration`), `internal/imagelog/testdata/*.log` (logs réels relevés)

- Ce sont des faits que la doc de l'image ne donne pas. Chaque test démarre un vrai serveur Fabric (dernière version stable, 2 Go) avec `MODRINTH_PROJECTS` posé directement dans la `ContainerSpec` via un `Service` de test, et lit le résultat sur le disque et dans le log.
- [ ] **Tests (vrai Docker, vrai Modrinth) :**
  - `TestImageKeepsManualJars` : un `.jar` minimal valide (un `fabric.mod.json`, généré par le test) copié dans `mods/` ; démarrage avec `MODRINTH_PROJECTS=lithium` ; puis recréation avec la liste vide → `lithium` supprimé, le `.jar` manuel présent.
  - `TestImageDependenciesRequired` : `MODRINTH_PROJECTS=<un mod Modrinth qui dépend de fabric-api, choisi et noté dans le test>` + `MODRINTH_DOWNLOAD_DEPENDENCIES=required` → les deux `.jar` présents, serveur `online`.
  - `TestImageNoCompatibleVersion` : un projet Modrinth réel sans version pour la version du serveur (le choisir et le noter) → noter si le conteneur s'arrête (code de sortie) ou démarre ; enregistrer la fin du log dans `testdata/no_compatible_version.log`.
  - `TestImageUnknownProject` : `MODRINTH_PROJECTS=warden-does-not-exist-xyz` → même relevé, `testdata/unknown_project.log`.
  - `TestImageCurseForgeByLink` : `CURSEFORGE_FILES=<lien de page d'un petit mod Fabric>` sur une image Java 17+ sans `CF_API_KEY` → `.jar` présent (prouve la clé intégrée) ; un mod CF qui dépend d'un autre sans l'ajouter → log relevé dans `testdata/cf_missing_dependency.log`.
- [ ] **Si un fait contredit le design** (le `.jar` manuel est supprimé, ou la clé intégrée n'existe pas) : **arrêter et demander à l'utilisateur** (ça change ce qui se construit). Sinon, noter les faits relevés en tête de `internal/imagelog/testdata/README.md` (une ligne par fait, avec la version de l'image).
- [ ] **Commit :** `test(integration): record itzg mod download behaviour`

### Task 2: Schéma J4

**Fichiers :**
- Créer : `internal/store/migrations/00007_mods.sql` + test dans `internal/store`
- Modifier : `internal/servers/backup.go` (constante, rotation), `internal/config/config.go` + `warden.example.yaml` (`memory_mb.modpack`)

**Interfaces :**
```sql
CREATE TABLE mod_entries (
  id INTEGER PRIMARY KEY, server_id TEXT NOT NULL,
  source TEXT NOT NULL CHECK (source IN ('modrinth','curseforge')),
  ref TEXT NOT NULL,           -- forme passée à l'image
  label TEXT NOT NULL DEFAULT '', page_url TEXT NOT NULL DEFAULT '',
  fixed INTEGER NOT NULL DEFAULT 0,   -- version précise : ne suit pas la version de Minecraft
  enabled INTEGER NOT NULL DEFAULT 1, added_at TEXT NOT NULL,
  UNIQUE (server_id, source, ref));
CREATE TABLE version_changes (
  id INTEGER PRIMARY KEY, server_id TEXT NOT NULL, at TEXT NOT NULL,
  from_version TEXT NOT NULL, to_version TEXT NOT NULL,
  from_image TEXT NOT NULL, from_pack TEXT,   -- JSON du pack d'avant (NULL si pas un modpack)
  mods_before TEXT NOT NULL,                  -- JSON des lignes mod_entries d'avant
  backup_id INTEGER NOT NULL, rolled_back_at TEXT);
ALTER TABLE servers ADD COLUMN pack TEXT;     -- JSON PackInfo (NULL si pas un modpack)
ALTER TABLE servers ADD COLUMN last_start_at TEXT;  -- démarrage du conteneur vu en dernier (liste « du dernier démarrage »)
ALTER TABLE servers ADD COLUMN mod_sources TEXT NOT NULL DEFAULT '';  -- sources déjà passées à l'image ("modrinth,curseforge")
ALTER TABLE servers ADD COLUMN mod_count INTEGER;  -- .jar actifs comptés au dernier démarrage (NULL : jamais compté)
```
- `backups.kind` : la contrainte `CHECK` accepte `upgrade` (SQLite : recréer la table `backups` dans la migration, données copiées, index recréés).
- `servers.type` accepte `modpack` (c'est un `TEXT` libre ; la validation reste dans `Create`).
- `const BackupUpgrade = "upgrade"` ; la rotation (Task 10 J3) ne touche que `auto` : vérifier qu'`upgrade` n'y entre pas.
- [ ] **Tests :** `TestMigration00007UpDown` (sur une base J3 remplie : sauvegardes conservées, `upgrade` accepté, `foo` refusé) ; `TestRotationKeepsUpgrade` ; `TestDefaultModpackMemory` (6144, et `defaults.memory_invalid` si ≤ 0).
- [ ] **Commit :** `feat(store): J4 schema for mod lists, version changes and upgrade backups`

### Task 3: Reconnaître un lien ou un identifiant (`internal/mods`, pur)

**Fichiers :** Créer `internal/mods/ref.go` + test

**Interfaces :**
```go
type Ref struct {
    Source  string // "modrinth" | "curseforge"
    Value   string // forme passée à l'image : "sodium", "sodium:AbCd1234", lien CurseForge normalisé, "jei:4593548"
    Slug    string // si connu
    Fixed   bool   // version précise
    PageURL string // lien de page à afficher, si connu
}
var ErrRefInvalid = errors.New("mods: unrecognised mod reference") // code mod_ref_invalid
func ParseRef(input, defaultSource string) (Ref, error) // defaultSource pour un slug/id nu : "modrinth"
```
- Formes Modrinth : `https://modrinth.com/{mod,plugin,datapack,resourcepack,shader}/<slug>` (+ `/version/<idOuNuméro>` → `Fixed`, `Value=slug:id`), `modrinth.com/...` sans schéma, `www.` toléré ; slug ou id nu (`[a-zA-Z0-9_.-]{2,64}`).
- Formes CurseForge : `https://www.curseforge.com/minecraft/{mc-mods,bukkit-plugins}/<slug>` → `Value` = lien de page normalisé ; `/files/<id>` → `Fixed`, `Value=slug:id` ; `curseforge:<slug>` ou `curseforge:<id>`.
- Normalisation : espaces autour retirés, `?…` et `#…` retirés, `/` final retiré, slug en minuscules. Tout autre hôte, ou un chemin non reconnu → `ErrRefInvalid`.
- [ ] **Tests :** `TestParseRefTable` (une ligne par forme ci-dessus, plus : vide, `https://evil.example/mod/x`, `https://modrinth.com/user/x`, slug avec espace, `HTTPS://Modrinth.com/Mod/Sodium/` → `sodium`).
- [ ] **Commit :** `feat(mods): parse pasted Modrinth and CurseForge references`

### Task 4: Liste des mods demandés et variables de l'image

**Fichiers :** Créer `internal/servers/modlist.go` + test ; Modifier `internal/servers/service.go` (`spec`)

**Interfaces :**
```go
type ModEntry struct {
    ID int64 `json:"id"`; Source, Ref, Label, PageURL string; Fixed, Enabled bool; AddedAt time.Time
} // tags JSON : source, ref, label, pageUrl, fixed, enabled, addedAt
var ErrNotModdable = errors.New("servers: vanilla servers take no mods") // code not_moddable
func (s *Service) ModEntries(ctx context.Context, id string) ([]ModEntry, error)
func (s *Service) AddMod(ctx context.Context, id string, ref mods.Ref, label string) (ModEntry, error) // doublon → l'existante
func (s *Service) SetModEnabled(ctx context.Context, id string, entryID int64, enabled bool) error
func (s *Service) RemoveMod(ctx context.Context, id string, entryID int64) error
func modEnv(entries []ModEntry, everUsed []string) map[string]string // pure
```
- `modEnv` : entrées actives seulement ; `MODRINTH_PROJECTS` et `CURSEFORGE_FILES` joints par des virgules, dans l'ordre d'ajout ; `MODRINTH_DOWNLOAD_DEPENDENCIES=required` si au moins une entrée Modrinth ; variable absente si vide. **Liste devenue vide** : la variable est posée à `""` (l'image retire alors ce qu'elle avait mis) si la source figure dans `servers.mod_sources` ; `AddMod` y ajoute la source. Signature : `modEnv(entries []ModEntry, everUsed []string) map[string]string`.
- `spec()` fusionne `modEnv` dans `Env`.
- Chaque changement de liste : `recreate_pending = 1`, `markConfigChanged(ctx, id, ["mods.<label ou ref>"])` (bandeau J3 « à redémarrer »), audit `server.mods` `{action, ref}`.
- Vanilla → `ErrNotModdable`. Modpack : autorisé (mods en plus du pack).
- [ ] **Tests :** `TestModEnvBuildsImageVariables` (Modrinth + CurseForge + désactivée) ; `TestModEnvEmptyListClearsWhatImageAdded` ; `TestAddModMarksRecreateAndPending` ; `TestAddModDuplicateReturnsExisting` ; `TestVanillaTakesNoMods` ; `TestSpecCarriesModEnv` (via le faux moteur : `Env` du `Create`).
- [ ] **Commit :** `feat(mods): requested mod list passed to the image`

### Task 5: Lire les métadonnées d'un `.jar` (`internal/modmeta`, pur)

**Fichiers :** Créer `internal/modmeta/modmeta.go` + test, `internal/modmeta/testdata/` (jars générés par le test, pas de binaires commités)

**Interfaces :**
```go
type Meta struct {
    Loader      string   // fabric | neoforge | forge | paper | bukkit | "" (inconnu)
    ID, Name, Version, Description string
    Authors     []string
    Homepage    string
    Depends     []string // ids requis (hors minecraft, java, loader)
    Icon        []byte   // PNG, nil si absent ou trop gros
}
type Limits struct{ MaxSize int64; MaxEntries, MaxMetaBytes, MaxIconBytes int }
var DefaultLimits = Limits{256 << 20, 20000, 1 << 20, 512 << 10}
var ErrUnreadable = errors.New("modmeta: unreadable jar")
func Read(r io.ReaderAt, size int64, lim Limits) (Meta, error)
```
- Fabric : `fabric.mod.json` (`id`, `name`, `version`, `description`, `authors` en chaînes ou objets `{name}`, `contact.homepage`, `icon` chaîne ou table de tailles → la plus grande ≤ limite, `depends` clés).
- NeoForge : `META-INF/neoforge.mods.toml` (premier `[[mods]]` : `modId`, `displayName`, `version` — `${file.jarVersion}` remplacé par `Implementation-Version` de `META-INF/MANIFEST.MF` —, `description`, `authors`, `displayURL`, `logoFile`, `[[dependencies.<id>]]` de type `required`). `META-INF/mods.toml` → `forge`, même lecture.
- Paper : `paper-plugin.yml` puis `plugin.yml` (`name`, `version`, `description`, `author`/`authors`, `website`, `depend`).
- Chemins d'icône nettoyés : refus de `..`, d'absolu ; recherche **seulement** dans le zip. Taille réelle décompressée bornée pendant la lecture (`io.LimitReader`), pas seulement l'en-tête.
- [ ] **Tests :** `TestReadFabric`, `TestReadNeoForgeJarVersion`, `TestReadPaperPlugin`, `TestReadUnknownJar` (zip sans métadonnées → `Loader ""`, pas d'erreur) ; `TestReadHostileJars` (zip bombe sur `fabric.mod.json`, 30 000 entrées, métadonnées de 50 Mio, JSON invalide, icône `../../x`, icône absente, fichier qui n'est pas un zip → `ErrUnreadable` ou champs vides, jamais de panique, mémoire bornée).
- [ ] **Commit :** `feat(modmeta): read mod and plugin metadata from jars`

### Task 6: Ce qui tourne, et actions sur les fichiers manuels

**Fichiers :** Créer `internal/servers/installed.go` + test

**Interfaces :**
```go
type InstalledMod struct {
    File     string          `json:"file"`     // nom dans mods/ ou plugins/
    Enabled  bool            `json:"enabled"`  // .jar (true) / .jar.disabled (false)
    Origin   string          `json:"origin"`   // entry | dependency | pack | manual
    EntryID  int64           `json:"entryId,omitempty"`
    DependencyOf []string    `json:"dependencyOf"` // noms des mods qui en dépendent
    Unreadable bool          `json:"unreadable"`
    modmeta.Meta             // sans Icon (servie à part) ; HasIcon bool
}
type ModsView struct {
    Entries   []ModEntry     `json:"entries"`
    Installed []InstalledMod `json:"installed"`
    Pending   int            `json:"pending"`   // entrées ajoutées ou changées depuis le dernier démarrage
    LastStart *time.Time     `json:"lastStart"`
    Folder    string         `json:"folder"`    // mods | plugins
}
func (s *Service) Mods(ctx context.Context, id string) (ModsView, error)
func (s *Service) ModIcon(ctx context.Context, id, file string) ([]byte, error)
func (s *Service) SetFileEnabled(ctx context.Context, id, file string, enabled bool) error // manuels seulement : renommage .jar ↔ .jar.disabled
func (s *Service) DeleteFile(ctx context.Context, id, file string) error                    // manuels seulement
var ErrNotManual = errors.New("servers: file managed by the image") // code mod_managed
```
- Dossier : `plugins/` pour Paper, `mods/` sinon ; lecture via `dataRoot` : fichiers réguliers `*.jar` et `*.jar.disabled` seulement (`Lstat`, liens et spéciaux ignorés). `file` en entrée : nom simple, sans séparateur, sinon `ErrNotFound`.
- Cache des `Meta` en mémoire par (serveur, nom, taille, date de modification).
- **Origine**, dans cet ordre :
  1. `entry` : `Meta.ID` ou le nom de fichier contient le slug de l'entrée (comparaison sans `-`, `_`, casse) ;
  2. `dependency` : un fichier `entry` (ou `dependency`) le déclare dans `Depends` ;
  3. `pack` : serveur modpack, fichier non rattaché par 1 ou 2 ;
  4. `manual` : le reste.
- `DependencyOf` : noms des fichiers actifs dont `Depends` contient `Meta.ID`.
- `last_start_at` et `mod_count` : mis à jour par le superviseur quand il voit un nouveau `StartedAt` (`mod_count` = nombre de `*.jar` réguliers du dossier, simple listing, sans lire les jars) et par `Mods()` ; `Pending` = entrées dont `added_at` (ou dernier changement) > `last_start_at`.
- [ ] **Tests :** `TestInstalledOriginsAndDependents` ; `TestInstalledSkipsSymlinks` (lien vers `/etc/passwd` nommé `x.jar` → absent) ; `TestManualFileDisableEnableDelete` ; `TestImageFilesRefuseManualActions` (`ErrNotManual`) ; `TestDisableEntryLeavesManualJars` (désactiver une entrée ne touche aucun fichier) ; `TestPendingCountsSinceLastStart`.
- [ ] **Commit :** `feat(mods): describe installed jars and manage manual ones`

### Task 7: Recherche Modrinth (`internal/modrinth`)

**Fichiers :** Créer `internal/modrinth/client.go` + test + `testdata/*.json` (réponses enregistrées) ; Modifier `cmd/warden` (injection du client)

**Interfaces :**
```go
type Client struct{ BaseURL string; HTTP *http.Client; UserAgent string }
type Hit struct { Slug, ProjectID, Title, Author, Description, IconURL string; Downloads int64; ServerSide string }
func (c *Client) Search(ctx context.Context, query, loader, mcVersion, projectType string, limit int) ([]Hit, error)
type PackVersion struct { ProjectSlug, ProjectTitle, VersionID, VersionNumber, MCVersion, Loader string }
func (c *Client) PackVersion(ctx context.Context, slugOrID, versionIDOrNumber string) (PackVersion, error) // "" = dernière
```
- `Search` : `GET /v2/search?query=&limit=&facets=[["categories:<loader>"],["versions:<mc>"],["project_type:<mod|plugin>"]]` ; résultats `server_side == "unsupported"` retirés. Loaders : `fabric`, `neoforge`, `paper` (Paper : `["categories:paper","categories:spigot","categories:bukkit","categories:purpur"]` dans une même facette).
- `PackVersion` : `GET /v2/project/{id}` puis `GET /v2/project/{id}/version` (ou `GET /v2/version/{id}`) ; `MCVersion` = premier `game_versions`, `Loader` = premier `loaders` ∈ {fabric, neoforge, forge, quilt}.
- Erreurs réseau → `ErrModrinthUnavailable` (code `modrinth_unavailable`), délai 10 s, réponse bornée à 4 Mio. Cache 5 min par requête.
- `UserAgent` = `"warden/" + version`.
- [ ] **Tests (httptest + fixtures) :** `TestSearchFacetsAndClientOnlyFiltered`, `TestSearchPaperUsesPluginLoaders`, `TestPackVersionLatestAndPinned`, `TestModrinthDownIsAClearError`, `TestUserAgentIsGeneric`.
- [ ] **Commit :** `feat(modrinth): search and modpack lookup`

### Task 8: Échecs de l'image en clair

**Fichiers :** Créer `internal/imagelog/imagelog.go` + test ; Modifier `internal/servers/crashpolicy.go`, `supervisor.go`, `events.go`, `state.go`

**Interfaces :**
```go
type Failure struct {
    Code    string   // download_failed | project_not_found | no_compatible_version | cf_missing_dependency | manual_download_needed
    Subject string   // nom ou slug du mod concerné, si lisible
    Files   []ManualFile // manual_download_needed : fichiers à déposer
}
type ManualFile struct{ Name, URL string }
func Classify(lines []string) (Failure, bool) // pur, sur la fin du log
const EventImageFailed = "image_failed" // {code, subject, files}
```
- Les motifs viennent **uniquement** des logs relevés en Task 1 (`testdata/*.log`) ; un motif sans log réel n'est pas ajouté.
- `observation` gagne `ImageFailure bool` ; à la sortie du conteneur, le superviseur classe `logTail` ; si reconnu : **pas de relance** (nouveau verdict `verdictImageFailed`), `last_error = "image:<code>"`, événement `image_failed`, `crash_attempts` inchangé, désiré inchangé.
- `CrashReason`/`View.Crash` exposent `image:<code>` et `View.ImageFailure *Failure`.
- [ ] **Tests :** `TestClassifyRecordedLogs` (chaque fichier `testdata` → son code et son sujet) ; `TestClassifyIgnoresOrdinaryCrash` (un crash Java ordinaire → `false`) ; `TestImageFailureIsNotRelaunched` (faux moteur : sortie code ≠ 0 avec le log `no_compatible_version` → 0 relance, `image_failed`, état « En panne » avec la cause).
- [ ] **Commit :** `feat(supervisor): explain image download failures instead of relaunching`

### Task 9: Créer depuis un modpack

**Fichiers :** Créer `internal/servers/modpack.go` + test ; Modifier `service.go` (`Create`, `spec`), `internal/docker/engine.go` + `moby.go` + fake (`DownloadsDir`), `internal/api/servers.go`

**Interfaces :**
```go
type PackInput struct {
    Source    string // modrinth | curseforge
    Ref       string // lien, slug ou id (CurseForge : obligatoire même avec un zip)
    Version   string // optionnel : id/numéro de version Modrinth, id de fichier CurseForge
    MCVersion string // CurseForge seulement : version de Minecraft du pack (choix de l'image Java)
    Upload    string // chemin d'un .mrpack ou zip déjà reçu (voir API), optionnel
}
type PackInfo struct { Source, Ref, Version, Name, VersionLabel, Loader string } // JSON dans servers.pack
// CreateInput gagne : Pack *PackInput  (Type "modpack")
// docker.ContainerSpec gagne : DownloadsDir string // monté sur /downloads si non vide
func (s *Service) UploadPackFile(ctx context.Context, id string, name string, r io.Reader) error // fichiers non distribuables → servers/<id>/downloads
```
- `Type == "modpack"` exige `Pack` ; `Version` (Minecraft) n'est plus demandé : Modrinth → `PackVersion` (Task 7) donne nom, version du pack, version de Minecraft et loader ; `.mrpack` envoyé → `modrinth.index.json` lu (`dependencies.minecraft`, loader) ; CurseForge → `MCVersion` obligatoire (`FieldError{"pack.mcVersion","version_unknown"}`), nom = slug.
- Image Java : `JavaMajor(MCVersion)`. RAM par défaut : `defaults.memory_mb.modpack`.
- Env : Modrinth → `TYPE=MODRINTH`, `MODRINTH_MODPACK=<slug ou /data/.warden/pack.mrpack>`, `MODRINTH_VERSION` si donné ; CurseForge → `TYPE=AUTO_CURSEFORGE`, `CF_SLUG` ou `CF_PAGE_URL`, `CF_FILE_ID` si donné, `CF_MODPACK_ZIP=/data/.warden/pack.zip` si envoyé. `VERSION` non posé (le pack décide). `DownloadsDir = servers/<id>/downloads`.
- Après le premier démarrage, si `MCVersion` était inconnu ou différent : lu dans le log (`Starting minecraft server version X`) et enregistré.
- API : `GET /api/modpacks/preview?source=modrinth&ref=&version=` → `PackVersion` (Modrinth seulement ; CurseForge → 422 `preview_unavailable`) ; `POST /api/servers` accepte `type:"modpack"` et `pack:{…}` ; `POST /api/servers/packfile` (multipart, 512 Mio max) renvoie un jeton de fichier temporaire utilisé dans `pack.upload` ; `POST /api/servers/{id}/downloads` (multipart) pour les fichiers non distribuables (noms simples, `.jar`/`.zip`).
- [ ] **Tests :** `TestCreateModrinthPack` (faux Modrinth : env, image Java du `MCVersion`, RAM 6 Go, `pack` en base) ; `TestCreateMrpackUpload` (`.mrpack` minimal généré) ; `TestCreateCurseForgePackNeedsMCVersion` ; `TestPackServerMCVersionLearnedFromLog` ; `TestDownloadsDirMountedAndUploadsConfined` (nom avec `../` refusé) ; `TestCreateModpackAPI`.
- [ ] **Commit :** `feat(modpacks): create a server from a Modrinth or CurseForge modpack`

### Task 10: Changer de version et revenir

**Fichiers :** Créer `internal/servers/version.go` + test ; Modifier `events.go`, `internal/api/servers.go` (+ routes)

**Interfaces :**
```go
type VersionTarget struct { MCVersion string; PackVersion string } // l'un ou l'autre selon le type
type VersionPreview struct {
    From          string   `json:"from"`
    To            string   `json:"to"`
    Downgrade     bool     `json:"downgrade"`
    FixedMods     []string `json:"fixedMods"`    // entrées Fixed : ne suivront pas
    ManualMods    []string `json:"manualMods"`   // fichiers manuels : non vérifiés
    RollbackTo    string   `json:"rollbackTo,omitempty"` // si « Revenir à » s'applique à cette cible
}
func (s *Service) PreviewVersion(ctx context.Context, id string, t VersionTarget) (VersionPreview, error)
func (s *Service) ChangeVersion(ctx context.Context, id string, t VersionTarget) error // 202 : en arrière-plan
func (s *Service) Rollback(ctx context.Context, id string) error                       // 202
func (s *Service) LastVersionChange(ctx context.Context, id string) (*VersionChange, error) // non annulé et le plus récent, nil sinon
const EventVersionChanged, EventVersionRolledBack, EventVersionFailed = "version_changed", "version_rolled_back", "version_failed"
```
- Cible validée : Minecraft dans `Catalog.ListFor(type)` (`version_unknown`) ; même version → `version_same`. Descente = `CompareVersions(to, from) < 0`.
- `ChangeVersion`, sous le verrou de sauvegarde J3 (409 `backup_running`) : arrêt propre si en marche → `Backup(BackupUpgrade)` → ligne `version_changes` (version, image, pack, `mods_before`) → `MCVersion` (ou pack) + image Java (`JavaMajor`) en base, `recreate_pending=1` → `launch` si le serveur tournait. Événement `version_changed {from,to}`, audit `server.version`.
- **Échec** avant la mise à jour en base (sauvegarde refusée, disque plein…) : rien n'est changé, relance si le serveur tournait, `version_failed {reason}`.
- `Rollback` : `LastVersionChange` requis (`no_version_change`) ; `Restore` J3 de `backup_id` (avec sa sauvegarde de sécurité) ; version, image, pack et `mod_entries` remis depuis la ligne ; `recreate_pending=1` ; `rolled_back_at` posé ; relance si le serveur tournait ; `version_rolled_back {from,to}`.
- API : `POST /api/servers/{id}/version/preview`, `POST /api/servers/{id}/version` (202), `POST /api/servers/{id}/version/rollback` (202) ; `GET /api/servers/{id}` gagne `versionChange: {from, to, at} | null`.
- [ ] **Tests :** `TestPreviewListsFixedAndManualMods` ; `TestPreviewDowngradeOffersRollback` ; `TestChangeVersionBacksUpAndRecreates` (faux moteur : sauvegarde `upgrade`, nouvelle image Java si la version l'exige, `Create` avec `VERSION` neuf) ; `TestChangeVersionFailureLeavesServerAsBefore` (disque plein injecté → version, image, liste inchangées, relancé, `version_failed`) ; `TestRollbackRestoresWorldVersionAndMods` ; `TestRollbackOnlyLastChange` (après deux changements, retour vers l'avant-dernière seulement ; rien après un retour) ; `TestVersionAPI`.
- [ ] **Commit :** `feat(versions): change Minecraft or modpack version with an upgrade backup and rollback`

### Task 11: `compose.yaml` par serveur

**Fichiers :** Créer `internal/docker/compose.go` + test ; Modifier `internal/servers/service.go` (`provisionAndStart`), API

**Interfaces :**
```go
func ComposeYAML(s ContainerSpec, generatedAt time.Time) []byte // pur, déterministe (clés triées)
func (s *Service) Compose(ctx context.Context, id string, masked bool) ([]byte, error) // régénère si absent
```
- Contenu : un service nommé `<id>` : `image`, `container_name`, `environment` (trié), `ports: ["<hôte>:<conteneur>"]`, `volumes: ["<DataDir absolu>:/data"]` (+ `/downloads`), `mem_limit: <MemoryLimitMB>m`, `healthcheck` (test, interval, start_period, retries), `labels`, `restart: "no"`. En-tête de commentaires (FR puis EN) : généré par Warden à `<date>`, ne pas modifier, pour lancer sans Warden : l'arrêter dans Warden puis `docker compose up -d` dans ce dossier.
- Écrit dans `servers/<id>/compose.yaml` juste après chaque `Engine.Create` réussi, de façon atomique, mode `0600`. Jamais relu.
- `masked` : la valeur de `RCON_PASSWORD` (et de toute variable dont le nom contient `PASSWORD`, `SECRET`, `KEY`, `TOKEN`) remplacée par `••••••••`.
- API : `GET /api/servers/{id}/compose` (texte masqué), `GET /api/servers/{id}/compose?download=1` (fichier complet, `Content-Disposition: attachment; filename="<id>-compose.yaml"`).
- [ ] **Tests :** `TestComposeMatchesSpec` (une `ContainerSpec` complète → YAML parsé : mêmes image, env, port, volume, limite, healthcheck, labels, `restart: "no"`) ; `TestComposeWrittenAfterCreate0600` ; `TestComposeMasksSecrets` ; `TestComposeGeneratedOnDemandForOldServers` ; `TestComposeAPI`.
- [ ] **Commit :** `feat(compose): readable compose.yaml for each server`

### Task 12: API Mods et résumé sur les vues

**Fichiers :** Créer `internal/api/mods.go` + test ; Modifier `internal/servers/view.go` (ou là où `View` est rempli), `router.go`

**Interfaces :**
- Routes :
  - `GET /api/servers/{id}/mods` → `ModsView` ;
  - `GET /api/servers/{id}/mods/search?q=&limit=` → `[]Hit` + `added` par hit ;
  - `POST /api/servers/{id}/mods` `{input}` → `ParseRef` puis `AddMod` (label = titre Modrinth si connu) → 201 `ModEntry` ; erreurs `mod_ref_invalid` (422, champ `input`), `not_moddable` (409) ;
  - `PATCH /api/servers/{id}/mods/entries/{eid}` `{enabled}` ; `DELETE …/entries/{eid}` ;
  - `PATCH /api/servers/{id}/mods/files/{file}` `{enabled}` ; `DELETE …/files/{file}` ; `GET …/files/{file}/icon` (`image/png`, cache 1 h).
- `View` gagne `Mods *ModsSummary` (nil pour Vanilla) : `{loader, count, pack: {name, version} | null}` ; `count` = `servers.mod_count` (aucune lecture de jar dans `GET /api/servers`) ; `loader` = type du serveur, ou loader du pack.
- [ ] **Tests :** `TestModsAPIRoundTrip` (ajout par lien, liste, désactivation, suppression, icône) ; `TestModsSearchMarksAdded` ; `TestModsAPIErrors` ; `TestViewCarriesModsSummary`.
- [ ] **Commit :** `feat(api): mods endpoints and mods summary on servers`

### Task 13: Front — onglet Mods

**Fichiers :** Créer `web/src/views/ModsSection.vue` + spec, `web/src/api/mods.ts`, `web/src/components/ModRow.vue` ; Modifier `ServerView.vue` (onglet Mods actif), locales

- Suit DESIGN.md et le design §3.10 (la finition visuelle se fait en Task 16) :
  - en tête : recherche (debounce 300 ms) et « Coller un lien » ; un hit : icône, nom, auteur, description, téléchargements, « Ajouter » (secondaire) ou « Ajouté » ;
  - sous le champ : la phrase sur les dépendances CurseForge ;
  - « Demandés » : les entrées, interrupteur, retirer (Inline Confirm), « Version fixe », « au prochain démarrage » ;
  - désactiver ou retirer un mod dont d'autres dépendent (`dependencyOf` non vide) : la confirmation dans la ligne nomme ces mods (« Lithium et Sodium Extra en dépendent. ») ;
  - « Ce qui tourne » groupé (ajoutés par toi, dépendances, modpack, ajoutés à la main), ligne `ModRow` : icône, nom, version, auteurs, description repliable, « Dépendance de … », interrupteur et supprimer pour les manuels seulement ; `unreadable` → « Fichier illisible » ;
  - phrase « Liste du dernier démarrage, à 14:02 » et « N mods arriveront au prochain démarrage » ;
  - Vanilla : phrase seule, pas de recherche.
- Bandeau « à redémarrer » J3 nomme « Mods ».
- [ ] **Tests (Vitest) :** recherche et ajout (POST, « Ajouté ») ; lien invalide → erreur sous le champ ; retrait avec confirmation dans la ligne, qui nomme les mods dépendants ; groupes et « Dépendance de » ; manuel désactivable, mod de l'image sans interrupteur ; Vanilla ; FR/EN.
- [ ] **Commit :** `feat(web): mods tab`

### Task 14: Front — modpack à la création, résumé sur les cartes

**Fichiers :** Modifier `CreateServerView.vue` + spec, `ServerCard.vue` + spec, en-tête de `ServerView.vue`, locales

- Type « Modpack » ajouté à la grille des types (5e carte). Choisi : source (Modrinth / CurseForge, contrôle segmenté), « Lien ou identifiant du pack », « Version du pack » (facultative), pour CurseForge « Version de Minecraft du pack » (sélecteur, obligatoire), « ou envoyer le fichier » (`.mrpack` / `.zip`) ; la version de Minecraft et les snapshots disparaissent ; RAM préremplie depuis `defaults.memoryMb.modpack`. Modrinth : aperçu « Cobblemon 1.6.1 · Minecraft 1.21.1 · Fabric » après saisie (debounce 500 ms, `GET /api/modpacks/preview` de la Task 9).
- Cartes et en-tête : « Fabric · 42 mods », « Paper · 12 plugins », « Modpack Cobblemon · 186 mods ».
- [ ] **Tests :** corps POST d'un modpack Modrinth et CurseForge ; erreur `pack.mcVersion` sous le champ ; aperçu ; carte et en-tête avec le résumé.
- [ ] **Commit :** `feat(web): create from a modpack, mods summary on cards`

### Task 15: Front — version, retour, erreurs de l'image, compose

**Fichiers :** Modifier `WardenSettings.vue` + spec, `ServerView.vue`, `CrashNotice.vue` (ou nouvel `ImageFailureNotice.vue`), `JournalView.vue` (nouvelles phrases), locales

- Configuration › Warden :
  - ligne « Version : 26.3 » (ou « Modpack : Cobblemon 1.6.1 ») + « Changer de version » → panneau en étapes : choix, aperçu (`PreviewVersion` : phrase sauvegarde, mods fixes, manuels, avertissement fort en brique pour une descente avec « Revenir à … » proposé), confirmation (orange) ;
  - « Revenir à 26.3 » quand `versionChange` existe, avec Inline Confirm « Tout ce qui a été joué depuis le 4 déc. à 15:02 sera perdu. » ;
  - « Voir le compose » : bloc en lecture seule (police monospace, coloration YAML de l'éditeur J2 en lecture seule), « Copier », « Télécharger ».
- Page du serveur : un échec de l'image remplace l'encart de crash par une phrase claire (« Sodium n'existe pas pour 26.4. ») et l'action utile : « Revenir à 26.3 », « Retirer Sodium », ou la liste des fichiers à télécharger avec « Envoyer les fichiers ».
- Journal : phrases pour `image_failed`, `version_changed`, `version_rolled_back`, `version_failed` (BAD : `image_failed`, `version_failed`).
- [ ] **Tests :** panneau en étapes (aperçu, descente, confirmation → POST) ; retour avec confirmation ; compose masqué, copie, lien de téléchargement ; chaque code d'échec de l'image → sa phrase et son action ; phrases du journal FR/EN.
- [ ] **Commit :** `feat(web): version change, rollback, image failures and compose viewer`

### Task 16: Point de design avec l'utilisateur

- Comme en J3 (Task 18) : `impeccable` (contexte, détecteur sur les fichiers Vue de J4), démo sur vrai Docker avec un serveur Fabric moddé (dont un `.jar` manuel), un modpack Modrinth léger, un changement de version fait et un échec d'image provoqué ; captures téléphone + bureau, clair + sombre, publiées sur une page privée ; retours via AskUserQuestion en français ; corrections (avec test quand un comportement change) ; `DESIGN.md` mis à jour (Mods tab, Mod Row, Create Form: Modpack, Version Change Panel, Image Failure Notice, Compose Viewer, Mods Summary).
- [ ] **Commit :** `docs(design): J4 screens`

### Task 17: Intégration réelle, E2E et docs

**Fichiers :** Créer `internal/servers/mods_integration_test.go`, `web/e2e/mods-phone.spec.ts`, `web/e2e/version-desktop.spec.ts` ; Modifier `docs/spec.md` §3.8, §3.9 (et mention des modpacks), `README` si la configuration change

- [ ] **Intégration (vrai Docker, vrai Modrinth) :**
  - `TestModWithDependenciesOnRealFabric` : serveur Fabric, `AddMod` d'un mod qui dépend de fabric-api, démarrage → les deux fichiers lus par `Mods()` avec leurs noms, `Origin` `entry` et `dependency` ;
  - `TestUpgradeThenRollbackOnRealFabric` : `ChangeVersion` vers la version stable précédente → suivante selon le catalogue (choisir deux versions supportées par le mod) → sauvegarde `upgrade`, serveur `online`, fichiers retéléchargés ; `Rollback` → ancienne version, anciens fichiers, monde d'avant ;
  - `TestLightModrinthModpack` : un modpack Modrinth léger (noté dans le test) → `online`, `Mods().Installed` non vide, origine `pack` ;
  - `TestImageFailureOnRealServer` : entrée sans version compatible → `image_failed`, aucune relance ;
  - `TestComposeRunsWithoutWarden` : serveur arrêté par Warden, `docker compose -f servers/<id>/compose.yaml up -d` → conteneur en marche sur le même monde, puis `down`.
- [ ] **E2E Playwright :** téléphone : rechercher et ajouter un mod, voir « au prochain démarrage », redémarrer, le voir dans « Ce qui tourne » ; bureau : changer de version, voir la sauvegarde `upgrade` dans l'onglet Sauvegardes, puis « Revenir à … ».
- [ ] **Docs :** `docs/spec.md` §3.8 et §3.9 réécrits selon le design J4, modpacks retirés de la v2 pour la création, `compose.yaml` mentionné.
- [ ] **Commit :** `test: J4 end-to-end and integration`
