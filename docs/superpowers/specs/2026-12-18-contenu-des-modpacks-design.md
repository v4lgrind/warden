# Contenu des modpacks : design

> Cadrage fait avec l'utilisateur le 2026-12-18, après un serveur bloqué sur le homelab (`homestead`,
> pack CurseForge : `SubtleEffects-fabric-1.20.1-1.15.3.jar` renvoie 403 sur le CDN CurseForge, l'image
> abandonne après 5 essais, aucun moyen dans Warden d'exclure ce mod). Complète J6
> (`2026-12-13-j6-mods-dans-warden-design.md`). Les choix marqués *(appel du builder)* sont à corriger
> s'ils ne conviennent pas.

## 1. Intention

Aujourd'hui l'onglet Mods d'un serveur modpack ne montre que les jars présents sur le disque. Un mod du
pack qui n'a pas pu être téléchargé n'apparaît nulle part, et aucun mod du pack ne peut être exclu.
L'utilisateur veut **voir tout le contenu du pack, avec pour chaque mod s'il est installé ou non, et
pouvoir en exclure un**.

**Critère de fin (démo) :** sur `homestead`, l'onglet Mods liste tous les mods du pack ; Subtle Effects
apparaît « non téléchargé » ; je clique Exclure, je redémarre, le serveur démarre.

### Objectifs
1. **Liste du pack** : tous les mods du manifeste du pack (version installée), avec nom et lien.
2. **Statut par mod** : installé · exclu par toi · non téléchargé (avec la raison quand le dernier
   démarrage la donne : échec du téléchargement, mod client écarté par l'image) · pas encore démarré.
3. **Exclure / réintégrer** un mod du pack d'un clic, appliqué au prochain démarrage.
4. **Jars ajoutés à la main mieux reconnus** : sur un serveur modpack, un jar absent du manifeste est
   « ajouté à la main » (aujourd'hui tout jar inconnu y est classé « pack », `installed.go:329`).
5. **Sans clé CurseForge** (choix de l'utilisateur) : pour un pack CurseForge, liste partielle (les jars
   du disque, comme aujourd'hui) + message « ajoute une clé CurseForge pour voir tout le pack » ;
   l'exclusion par slug saisi à la main reste possible.
6. **Importer un mod** (demande de l'utilisateur) : un `.jar`, ou un `.zip` qui contient des jars, déposé
   dans l'onglet Mods, sur tout serveur à mods (pas seulement les modpacks). Aujourd'hui il faut copier le
   fichier dans le dossier du serveur sur l'hôte. Le jar importé est reconnu comme un jar ajouté à la main
   (empreinte, « Lier à un mod… »). S'il correspond à un fichier du pack que l'image ne peut pas
   télécharger (403, auteur qui interdit le téléchargement automatique), il va là où l'image le prend
   pour ce mod (`downloads/`), et la ligne du pack passe « installé » au démarrage suivant.

### Non-objectifs
- Mettre à jour un mod à l'intérieur du pack (le pack se met à jour comme un tout, comme en J6).
- Ajouter au pack un mod qui n'y est pas : c'est déjà l'ajout de mods classique.
- Warden télécharge un jar : toujours non, l'image installe. Warden lit seulement le manifeste du pack.
- Dépendances optionnelles du pack, ressource packs et shaders du pack : listés seulement si le
  manifeste les range dans `mods/` *(appel du builder)*.

### Anti-objectifs (échec même si « ça marche »)
- Un jar ajouté à la main est supprimé par une exclusion ou une resynchronisation.
- Une exclusion supprimée laisse le mod absent au redémarrage suivant (le changement doit s'appliquer
  dans les deux sens).
- Exclure une bibliothèque dont d'autres mods ont besoin sans avertissement (le serveur ne démarrerait
  plus).
- L'onglet Mods devient lent : le manifeste et les noms sont mis en cache par version du pack, pas
  relus à chaque affichage.
- La clé CurseForge fuit (log, réponse d'API, erreur), comme en J6.

## 2. Existant réutilisé

- `PackInfo` (`servers.pack`, JSON) : source, ref, version, fichier importé.
- `readMrpack` lit déjà `modrinth.index.json` d'un `.mrpack` importé.
- Jars hachés : `jarSums` (sha1 pour Modrinth, empreinte murmur2 pour CurseForge).
- Clients : CurseForge `Mods(ids)`, `File(mod, file)`, `ByFingerprints` ; Modrinth `PackVersion`,
  `Projects(ids)`, `ByHashes`.
- `DependencyOf` (méta des jars sur le disque) pour avertir avant d'exclure une bibliothèque.
- `packEnv` construit l'environnement de l'image ; c'est là qu'entrent les exclusions.

## 3. Design

### 3.1 Lire le manifeste du pack
- **Modrinth** : `modrinth.index.json` du `.mrpack` (importé : sur le disque ; sinon téléchargé depuis
  l'URL du fichier de la version du pack). Chaque fichier : chemin, sha1, URL
  (`cdn.modrinth.com/data/<projet>/versions/<version>/…` donne l'ID du projet), `env.server`
  (`unsupported` = mod client, l'image le saute). Noms via `Projects(ids)`.
- **CurseForge** (clé requise) : le zip du pack (fichier `CF_FILE_ID`, ou la dernière version résolue
  si l'image a pris « la plus récente ») → `manifest.json` lu par requêtes HTTP Range (§4.4) →
  `files[{projectID, fileID, required}]`. Le `.curseforge-manifest.json` que l'image écrit dans `data/`
  ne liste que les fichiers installés : inutilisable pour la liste complète.
  Noms via `Mods(ids)`, empreintes et noms de fichier via les fichiers (`File` / appel groupé).
  Zip importé : lu sur le disque.
- **Cache** : une table `pack_files` par serveur et version du pack (source, ID projet, ID fichier ou
  version, nom de fichier, sha1 / empreinte, nom du mod, côté client/serveur). Rechargée quand la
  version du pack change.

### 3.2 Rapprocher le manifeste du disque
- Par hash : sha1 (Modrinth) ou empreinte (CurseForge) ; repli sur le nom de fichier exact.
- Jar sur le disque qui correspond à une ligne du pack → « pack, installé ».
- Jar sur le disque qui ne correspond à rien → règles actuelles (mod demandé, dépendance), sinon
  « ajouté à la main ».
- Ligne du pack sans jar → exclu (si dans les exclusions) / non téléchargé / pas encore démarré.

### 3.3 Raison d'une absence
Lue dans le log de l'image du dernier démarrage (même source que `imagelog`) :
- `Excluding mod file '<nom>' (<slug>) due to configuration` → « écarté par l'image (mod client) » si
  ce n'est pas une exclusion de l'utilisateur ;
- `Retry #N download of <fichier> @ <nom>` suivi de l'échec → « échec du téléchargement » ;
- sinon « non téléchargé » sans raison.

### 3.4 Appliquer une exclusion
- Stockage : `PackInfo.Exclude` (ID de projet + nom affiché), conservé quand la version du pack change.
- Image : CurseForge `CF_EXCLUDE_MODS=<ids>` ; Modrinth `MODRINTH_EXCLUDE_FILES=<noms de fichier>`.
- Au premier démarrage après un changement d'exclusion (dans un sens ou dans l'autre), Warden ajoute
  `CF_FORCE_SYNCHRONIZE=true` / `MODRINTH_FORCE_SYNCHRONIZE=true` pour que l'image réévalue le pack
  *(appel du builder : seulement ce démarrage-là, pas tous)*.
- Avant d'exclure : si un autre mod installé dépend de celui-ci (`DependencyOf`), confirmation
  « requis par X, le serveur risque de ne pas démarrer ».

### 3.5 Importer un jar ou un zip
- `POST` multipart, même lecture que l'import de pack (`filePart`, `writeBounded`, taille plafonnée).
- `.jar` : écrit dans le dossier des mods (`modsFolder`), sous un nom vérifié par `jarName` ; refusé si
  un fichier du même nom existe (pas d'écrasement silencieux).
- `.zip` : seuls les `*.jar` sont extraits, à plat (le chemin dans le zip est ignoré, pas de `..`),
  taille décompressée et nombre de fichiers plafonnés (zip bomb) ; zip sans jar → erreur claire.
- Le fichier doit être un jar lisible (`modmeta.Read`), sinon refusé : pas de fichier arbitraire dans
  `mods/`.
- Fichier qui correspond (par hash) à une ligne du pack absente du disque → placé dans `downloads/`
  **sous le nom de fichier du manifeste** (l'image fait le lien par le nom, hypothèse 6) ; sinon →
  `mods/`, origine « ajouté à la main ». Un mod qui interdit les outils tiers se trouve souvent sur
  Modrinth (Subtle Effects : même fichier, même nom) ; la ligne du pack peut proposer ce lien.
- Pris en compte au prochain démarrage, comme les autres changements de mods.

### 3.6 Interface
Décidé avec l'utilisateur le 2026-12-18 :
- **Carte dédiée** « Contenu du pack <nom> <version> » sur les serveurs modpack, placée juste après la
  carte Ajouter *(appel du builder)*. Le groupe « pack » de la carte « Sur le serveur » disparaît : cette
  carte ne garde que les mods demandés, les dépendances et les jars ajoutés à la main.
- **Problèmes en haut, le reste replié** : d'abord les mods non téléchargés (avec raison), puis les
  exclus, toujours visibles ; ensuite une ligne repliée « N installés » à déplier, avec une recherche
  par nom.
- **Ligne d'un mod du pack** : nom, lien vers sa page, statut, raison ou « requis par ». Actions :
  Exclure (installé ou absent), Importer le fichier (absent : affiche le nom de fichier attendu et le
  lien Modrinth s'il existe), Réintégrer (exclu).
- **Import** : une zone « Dépose un .jar ou un .zip » dans la carte Ajouter (3e façon, après la
  recherche et le lien), plus le bouton Importer sur les lignes absentes du pack. La zone a aussi un
  bouton qui ouvre le sélecteur de fichier (clavier, mobile).
- Sans clé CurseForge (pack CurseForge) : la carte montre les jars du disque et le message « ajoute une
  clé CurseForge pour voir tout le pack », plus un champ « exclure par slug ».

## 4. Hypothèses vérifiées dans Docker (2026-12-18)

Image `itzg/minecraft-server:java17`, mc-image-helper 1.82.0, packs de test maison (CurseForge :
Fabric API, AppleSkin, FerriteCore, Subtle Effects ; Modrinth : Fabric API, FerriteCore, AppleSkin) sur
Fabric 1.20.1.

1. ✅ `CF_EXCLUDE_MODS` (IDs de projet) **s'ajoute** à la liste par défaut de l'image : AppleSkin reste
   écarté.
2. ✅ CurseForge avec `CF_FORCE_SYNCHRONIZE=true` : le jar d'un mod nouvellement exclu est supprimé
   (« Removing old file »), un mod réintégré est retéléchargé.
3. ✅ CurseForge **sans** force-synchronize : « modpack … is already installed », l'exclusion est
   ignorée. Le flag est donc indispensable pour CurseForge. Modrinth applique une exclusion ajoutée même
   sans le flag ; Warden le passe quand même pour les deux (sans effet de bord constaté).
4. ✅ Les fichiers de modpack CurseForge ont une URL de téléchargement. **Mais le zip peut être gros**
   (Homestead 1.2.0 : 149 Mo à cause des `overrides`) : Warden lit seulement `manifest.json`, avec des
   requêtes HTTP Range (le sommaire du zip est à la fin), sans télécharger tout le fichier.
5. ⚠️ CurseForge : la même ligne `Excluding mod file '<nom>' (<slug>) due to configuration` sert pour
   les exclusions de l'utilisateur et la liste par défaut ; Warden les distingue avec sa propre liste.
   Modrinth : **aucune ligne** de log pour une exclusion ; le côté client vient de `env.server` du
   manifeste. Le 403 donne bien `Retry #N download of <fichier> @ <nom>` puis
   `RetryExhaustedException`.
6. ✅ Un jar posé dans `downloads/` sous le nom de fichier attendu remplace le téléchargement en 403
   (« obtained from downloads repo »).
7. ✅ Un jar posé à la main dans `mods/` survit à un démarrage normal, à l'exclusion et à la
   réintégration avec force-synchronize, pour CurseForge comme pour Modrinth.

**Cause du 403 de `homestead`** : Subtle Effects interdit le téléchargement par des outils tiers
(`allowModDistribution=false`), et l'URL du fichier est nulle dans l'API. Ce n'est pas une panne
passagère. 22 mods de Homestead ont ce drapeau, et certains de leurs fichiers se téléchargent quand même
(`enchanter_fix`) : le 403 dépend du fichier. L'image 1.82.0 tente le téléchargement au lieu d'afficher
son message « Manually download … ». La ligne du pack doit donc proposer **deux** actions : exclure, ou
importer le fichier (§3.5).

## 5. Tests
- Go : lecture des deux manifestes (fichiers de test), rapprochement par hash et par nom, classement
  pack / main, `packEnv` avec exclusions et force-synchronize au bon démarrage seulement, raisons tirées
  des logs (testdata `imagelog`, dont le log 403 de `homestead`).
- Front : statuts et actions de la liste (specs Vitest).
- Go : import (jar valide, jar invalide refusé, nom déjà pris refusé, zip avec jars, zip sans jar,
  zip avec `../`, zip trop gros une fois décompressé).
- E2E Docker réel : un petit pack Modrinth et un petit pack CurseForge ; exclure un mod → redémarrer →
  jar absent, statut « exclu » ; réintégrer → jar revenu ; un jar ajouté à la main survit aux deux ;
  importer un jar sur un serveur Fabric simple → il charge en jeu.
- Démo : `homestead` sur le homelab démarre après exclusion de Subtle Effects.
