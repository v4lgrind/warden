# J6 — Mods dans Warden : design

> Cadrage fait avec l'utilisateur le 2026-12-13 (brainstorming). Complète et remplace en partie `docs/spec.md` §2.5 (`curseforge`), §3.8 et §3.9 ; quand ce document et le spec divergent, ce document l'emporte (écarts listés à la fin). Les choix marqués *(appel du builder)* ont été faits sans l'utilisateur et sont à corriger s'ils ne conviennent pas.

## 1. Intention

L'utilisateur a maintenant sa propre clé API CurseForge. Il veut que Warden gère vraiment les mods de ses serveurs : les trouver sur CurseForge comme sur Modrinth, savoir quand une mise à jour sort et l'appliquer en un clic, savoir avant un changement de version de Minecraft quels mods suivront, et ne plus dépendre de la clé intégrée à l'image.

**Principe directeur (choix de l'utilisateur) : rien ne change sans lui.** Aujourd'hui un mod non épinglé prend la dernière version compatible à chaque redémarrage, ce qui peut casser un serveur par surprise. En J6, chaque mod (et chaque dépendance) a une **version exacte** ; une mise à jour est proposée, jamais appliquée seule.

**Critère de fin (démo) :** j'ajoute un mod CurseForge par la recherche ; plus tard un badge me propose sa mise à jour, je clique, le serveur redémarre avec la nouvelle version ; avant de passer à une version de Minecraft plus récente, Warden me dit quels mods suivront et désactive ceux qui ne peuvent pas.

### Objectifs
1. **Clé CurseForge** saisie dans Paramètres, utilisée par Warden (API) et transmise aux serveurs (`CF_API_KEY`).
2. **Recherche CurseForge** dans l'onglet Mods, à côté de Modrinth.
3. **Versions figées** : chaque mod demandé et chaque dépendance requise a une version exacte, résolue par Warden, installée telle quelle par l'image.
4. **Badges de mise à jour** (Modrinth et CurseForge, mods, plugins et modpacks), mise à jour en un clic, par mod ou pour tout le serveur.
5. **Rapport de compatibilité** avant un changement de version de Minecraft : pour chaque mod, « passera en X » ou « pas de version compatible » (désactivé).
6. **Jars ajoutés à la main** : reconnus par leur empreinte quand c'est possible ; sinon « Lier à un mod… » par une recherche.

### Non-objectifs (J6)
- Warden ne télécharge toujours aucun `.jar` : l'image installe (choix de l'utilisateur, l'approche « Warden télécharge » est écartée).
- Notification « mise à jour disponible » : badge seulement (choix de l'utilisateur), aucun nouvel événement.
- Mises à jour automatiques, même programmées.
- Mises à jour des mods **à l'intérieur** d'un modpack : le pack se met à jour comme un tout (nouvelle version du pack).
- Résultats Modrinth et CurseForge fusionnés dans une même liste : un sélecteur de source (choix de l'utilisateur).
- Envoi depuis Warden des fichiers CurseForge interdits au téléchargement automatique (reste « déposer dans `downloads/` »).
- Dépendances optionnelles : seules les requises sont résolues.

### Anti-objectifs (échec même si « ça marche »)
- Un redémarrage installe une autre version que celle affichée dans Warden.
- Le passage à J6 met à jour un mod d'un serveur existant sans que l'utilisateur l'ait demandé.
- Un jar ajouté à la main est supprimé, ou remplacé sans clic de l'utilisateur.
- La clé CurseForge apparaît dans un log, le journal, une réponse d'API, une erreur, le `compose.yaml` écrit sur disque ou la vue compose.
- Un changement de version se termine sur un serveur qui ne démarre pas à cause d'un mod connu comme incompatible.
- Les appels aux API Modrinth / CurseForge rendent l'onglet Mods lent ou dépassent leurs limites (vérifications en rafale).

## 2. Contraintes et existant

- Go + Vue 3, un binaire ; SQLite (goose, dernière migration `00008_comfort.sql`) ; image `itzg/minecraft-server`.
- **Liste des mods** (`internal/servers/modlist.go`, table `mod_entries`) : `source` (modrinth / curseforge), `ref`, `label`, `page_url`, `fixed` (version épinglée par un lien), `enabled`. `modEnv` produit `MODRINTH_PROJECTS` / `CURSEFORGE_FILES` (+ `MODRINTH_DOWNLOAD_DEPENDENCIES=required`) ; une source vidée est passée vide pour que l'image retire ses fichiers. Le format `projet:version` est déjà utilisé pour les mods épinglés.
- **Mods installés** (`internal/servers/installed.go`) : chaque jar de `mods/` ou `plugins/` est lu (`modmeta`) et classé par origine (`entry`, `dependency`, `pack`, `manual`) d'après les métadonnées et les noms de fichiers. Les jars à la main ne sont jamais supprimés ; désactiver = renommer en `.jar.disabled`.
- **Modrinth** (`internal/modrinth`) : recherche, versions de pack ; sans clé, User-Agent générique `warden/<version>`. Fixtures HTTP enregistrées dans les tests.
- **Changement de version** (`internal/servers/version.go`) : aperçu (`PreviewVersion` : mods épinglés qui ne suivront pas, jars à la main non vérifiables), sauvegarde `upgrade`, « Revenir à … » qui restaure aussi `mod_entries` (copie prise au changement).
- **Erreurs de l'image** en clair (J4) : mod introuvable, dépendance manquante, fichiers CurseForge interdits au téléchargement.
- **Config** : `curseforge.api_key` et `monitoring.mod_update_interval` (6 h) existent, réservés ; la page Paramètres réécrit `warden.yaml` sans perdre de commentaire, les secrets ne sont jamais renvoyés (champ « secret enregistré », vider pour garder, « Effacer »).
- **Vue compose** et `servers/<id>/compose.yaml` : copie lisible de ce que Warden donne à Docker, mots de passe masqués.
- Écrans conçus avec l'utilisateur via impeccable, sur de vraies captures (téléphone + bureau, clair + sombre).

## 3. Décisions

### 3.1 Clé CurseForge
- **Saisie** dans Paramètres › Général, section « CurseForge » : champ secret comme le secret OIDC, bouton **« Tester la clé »** (un appel léger à l'API : clé acceptée / refusée / injoignable). Écrite dans `warden.yaml` (`curseforge.api_key`) ; `WARDEN_CURSEFORGE_API_KEY` la force (champ verrouillé). Changement à chaud, audit sans la valeur.
- **`$` dans la clé :** les clés CurseForge commencent par `$2a$10$`. Dans un fichier compose ou un `.env` de compose, chaque `$` doit être doublé (`$$`). La doc (`docs/configuration.md`) le dit ; la saisie par la page Paramètres évite le problème.
- **Serveurs :** quand une clé est réglée, chaque conteneur reçoit `CF_API_KEY` à sa (re)création ; sinon rien (l'image garde sa clé intégrée, comme aujourd'hui). Changer la clé s'applique au prochain démarrage de chaque serveur. *(appel du builder : pas de redémarrage forcé)*
- **Masquage :** la vue compose montre `CF_API_KEY: ••••••` ; le `compose.yaml` écrit sur disque contient `CF_API_KEY: ${CF_API_KEY}` avec un commentaire « à fournir dans l'environnement », jamais la valeur.
- **Sans clé :** le sélecteur CurseForge, les badges CurseForge et la résolution CurseForge affichent « Ajoute une clé CurseForge dans les Paramètres » (lien). Un lien CurseForge collé reste accepté comme aujourd'hui (non figé, l'image le résout), avec le même message.
- **Secret :** jamais dans un log, le journal, une erreur, un événement ni une réponse d'API (même règle que les autres secrets, testée).

### 3.2 Versions figées (approche A, choix de l'utilisateur)
- **À l'ajout** d'un mod (recherche, lien, ID), Warden choisit la version exacte : la plus récente **stable** compatible avec la version de Minecraft et le loader du serveur (Modrinth : `version_type=release` ; CurseForge : `releaseType=1`). Si aucune stable n'existe, la plus récente bêta, signalée « bêta ». *(appel du builder)* Un lien vers une version précise garde cette version.
- **Dépendances requises** résolues par Warden, transitivement, et ajoutées comme entrées **de type dépendance** (figées elles aussi), rattachées au(x) mod(s) qui les demandent. Une dépendance déjà présente (demandée ou dépendance d'un autre) n'est pas dupliquée ; en cas de versions différentes demandées, la plus récente compatible l'emporte. Une dépendance devient inutile (plus personne ne la demande) : retirée avec le dernier mod qui la demandait, après l'avoir dit dans la confirmation.
- **Vers l'image :** `MODRINTH_PROJECTS=slug:versionId,…`, `CURSEFORGE_FILES=slug:fileId,…`, et `MODRINTH_DOWNLOAD_DEPENDENCIES=none` (Warden a déjà tout listé). Le `compose.yaml` reste utilisable sans Warden.
- **Ce qui est affiché est ce qui sera installé :** l'onglet Mods montre pour chaque entrée sa version exacte ; après démarrage, un écart entre la version figée et le jar installé est signalé (badge « installé : X »).
- **Épinglé par toi :** le drapeau existant `fixed` devient « verrouillé » : exclu de « Tout mettre à jour » et ne suit pas un changement de version (comme aujourd'hui). Tout le reste est figé mais « suivable ». *(appel du builder)*

### 3.3 Passage des serveurs existants
- Au premier démarrage de Warden J6, rien ne change dans les conteneurs tant qu'un serveur n'est pas migré : son environnement reste celui d'avant.
- **Migration par empreinte** *(appel du builder)* : pour chaque serveur moddé, Warden calcule l'empreinte de chaque jar installé (SHA-1 pour Modrinth `POST /v2/version_files` ; empreinte murmur2 de CurseForge pour `POST /v1/fingerprints`) et fige chaque entrée et chaque dépendance **sur la version qui tourne déjà**. Une entrée sans jar (serveur jamais démarré) est résolue comme un ajout (§3.2). Le serveur passe alors en mode figé ; son environnement change au prochain démarrage mais installe les mêmes fichiers.
- Une entrée CurseForge sans clé reste non figée jusqu'à ce qu'une clé soit réglée.
- La migration est rejouable (idempotente) et ne touche jamais un jar à la main.

### 3.4 Badges de mise à jour
- **Vérification** toutes les `monitoring.mod_update_interval` (6 h), en tâche de fond, pour tous les serveurs moddés, en lots (Modrinth : appels groupés par hash ou par projets ; CurseForge : `POST /v1/mods/files` / fichiers par mod). Résultat mis en cache en base (dernière vérification, version proposée) ; l'onglet Mods lit le cache et ne fait aucun appel externe à l'ouverture. Bouton « Vérifier maintenant » par serveur (limité à 1 / minute). *(appel du builder)*
- **Proposée** = la plus récente stable compatible (Minecraft + loader) plus récente que la version figée ; si la version figée est une bêta, une bêta plus récente compte aussi.
- **Affichage** (onglet Mods) : badge « Mise à jour : 0.6.3 (il y a 2 j) » + **[Mettre à jour]** sur la ligne ; **[Tout mettre à jour (n)]** en tête de liste ; compteur sur la carte du serveur (« 3 MAJ ») *(appel du builder)*. Les entrées verrouillées montrent la MAJ en discret, sans les compter.
- **Appliquer :** change la version figée (et résout les dépendances de la nouvelle version, ajoutées ou mises à jour, listées dans la confirmation) ; s'applique au prochain démarrage, avec une **sauvegarde avant** au démarrage qui suit une mise à jour de mods *(appel du builder : réutilise le mécanisme `upgrade` et « Revenir à … »)*. Si le serveur tourne : « Redémarrer maintenant » proposé.
- **Modpacks :** badge « Nouvelle version du pack : X » ; le bouton ouvre le parcours de changement de version existant (pack).
- Aucune notification (choix de l'utilisateur).

### 3.5 Jars ajoutés à la main
- **Reconnus** par empreinte (mêmes appels que §3.3) : la ligne montre le projet (nom, source, version) et le badge de mise à jour s'il y en a une.
- **[Mettre à jour]** sur un jar reconnu : le jar est désactivé (renommé `.jar.disabled`, jamais supprimé) et une entrée figée sur la nouvelle version est ajoutée ; il devient « ajouté dans Warden ». La confirmation le dit.
- **Non reconnus :** « non vérifiable » + **« Lier à un mod… »** : ouvre la recherche (sélecteur de source) pré-remplie avec le nom lu dans le jar ; l'utilisateur choisit le projet. Le lien est mémorisé (fichier → projet) ; le jar est ensuite traité comme un jar reconnu (badge, mise à jour). Lien supprimable. *(appel du builder : Warden ne vérifie pas que le jar correspond au projet choisi, il fait confiance)*
- Dans un modpack, les jars du pack restent en lecture seule (pas de badge par mod).

### 3.6 Recherche CurseForge
- Onglet Mods : un **sélecteur « Modrinth | CurseForge »** au-dessus de l'unique champ de recherche (choix de l'utilisateur). Dernière source utilisée mémorisée par navigateur *(appel du builder)*.
- CurseForge : jeu Minecraft (`gameId=432`), classe mods pour Fabric / NeoForge, plugins Bukkit pour Paper, filtrée par version de Minecraft et loader ; tri par popularité ; même ligne de résultat que Modrinth (icône, nom, résumé, téléchargements, « Ajouté »).
- Un résultat dont l'auteur interdit le téléchargement automatique (`allowModDistribution=false`) est marqué et non ajoutable, avec le lien de sa page (l'image ne pourrait pas l'installer).

### 3.7 Rapport de compatibilité (changement de version)
- L'aperçu du changement de version (`PreviewVersion`) résout, pour la version cible, chaque entrée non verrouillée et chaque dépendance : **« passera en X »** ou **« pas de version compatible »**. Les verrouillées : « reste en X (verrouillé) ». Les jars à la main reconnus ou liés sont vérifiés aussi ; les autres restent « non vérifiables ».
- **Sans version compatible : désactivé** (choix de l'utilisateur) pour le changement, gardé dans la liste avec la mention « désactivé : pas de version pour 1.21.5 » ; la vérification de fond (§3.4) le surveille et un badge « Une version compatible existe » propose de le réactiver.
- À la confirmation, les nouvelles versions figées sont appliquées dans la même opération que le changement de version ; « Revenir à … » restaure versions de Minecraft **et** versions figées (copie de `mod_entries` existante, étendue aux nouvelles colonnes).
- Si une API est injoignable pendant l'aperçu : le rapport le dit pour la source concernée et le changement reste possible (les mods de cette source gardent leur version, avec l'avertissement) *(appel du builder)*.

### 3.8 Erreurs et limites des API
- Codes d'erreur traduits côté interface, jamais de texte brut des API : `curseforge.key_missing`, `curseforge.key_refused`, `mods.api_unreachable`, `mods.no_compatible_version`, `mods.distribution_forbidden`…
- Délais courts (10 s), réessai unique sur erreur réseau ; respect des limites (Modrinth : en-têtes `X-Ratelimit-*` ; CurseForge : 429 → attente) ; cache des réponses de résolution quelques minutes. *(appel du builder pour les valeurs)*

### 3.9 Interface (à valider au point de design)
Écrans concernés, conçus avec l'utilisateur via impeccable sur une démo vrai Docker : onglet Mods (versions, badges, « Tout mettre à jour », sélecteur de source, « Lier à un mod… », message sans clé), confirmation de mise à jour (dépendances ajoutées), aperçu du changement de version (rapport), section CurseForge des Paramètres, compteur sur la carte serveur. Téléphone et bureau, clair et sombre, FR et EN.

### 3.10 Tests
- Fixtures HTTP enregistrées pour Modrinth et CurseForge (recherche, fichiers, dépendances, empreintes, erreurs 403/429) ; empreinte murmur2 testée sur des vecteurs connus.
- Unitaires : résolution (stable / bêta, dépendances transitives, conflit de versions, dépendance devenue inutile), `modEnv` figé, migration par empreinte, masquage de la clé (vue compose, fichier compose, erreurs, journal).
- Intégration vrai Docker : un serveur Fabric avec un mod Modrinth et un mod CurseForge figés, redémarré : les jars installés sont exactement les versions affichées ; mise à jour d'un mod ; changement de version avec un mod désactivé. Les tests CurseForge réels lisent la clé dans `WARDEN_TEST_CURSEFORGE_API_KEY` et sont **ignorés sans elle** (la clé n'est jamais écrite dans le dépôt ni dans un log de test). **Pas de clé en CI** (choix de l'utilisateur) : ils tournent en local seulement, la CI s'appuie sur les fixtures.
- E2E (bureau + téléphone) : ajouter par la recherche, badge et mise à jour, rapport de version.

## 4. Laissé au builder
- Schéma exact des nouvelles colonnes / tables (version figée, type entrée / dépendance, liens dépendance → mod, cache des mises à jour, liens jar → projet) et migration goose `00009`.
- Découpage du client CurseForge (`internal/curseforge`) et extension du client Modrinth.
- Ordre des tâches, à condition que la migration des serveurs existants (§3.3) soit en place avant que `modEnv` passe au mode figé.

### Hypothèses vérifiées sur vrai Docker (2026-12-14, `itzg/minecraft-server:java25`, Fabric 26.3)
- **Modrinth figé :** `MODRINTH_PROJECTS=fabric-api:<versionId>,sodium:<versionId>` + `MODRINTH_DOWNLOAD_DEPENDENCIES=none` installe exactement ces versions (une ancienne `fabric-api` reste ancienne), rien d'autre.
- **`CURSEFORGE_FILES` ne résout pas les dépendances :** l'image installe exactement les fichiers listés (`slug:fileId`) et se contente d'un avertissement « depends on … but it is not listed ». Warden liste donc lui-même les dépendances CurseForge ; aucune variable à couper.
- **Contraintes de version invisibles :** l'API CurseForge ne donne pas la version minimale d'une dépendance (waystones 26.3.0.4 exige balm ≥ 26.3.0.3, une balm plus ancienne fait échouer Fabric). Une dépendance est donc toujours résolue à **la plus récente compatible**, et re-résolue quand le mod qui la demande est mis à jour.
- **Même mod sur les deux sites :** waystones (CurseForge) demande « Fabric API » (CurseForge) alors que `fabric-api` vient déjà de Modrinth. Une dépendance est considérée satisfaite par une entrée de **même slug, quelle que soit la source** ; sinon deux copies du même mod empêcheraient le démarrage.
- **Clé avec `$` :** passée par l'API Docker, elle arrive intacte (empreinte comparée sans l'afficher).
- **Empreinte CurseForge :** murmur2 (graine 1, sans les octets 9, 10, 13, 32) == `fileFingerprint` de l'API sur deux vrais jars.

## 5. Écarts avec `docs/spec.md`
- §2.5 : `curseforge.api_key` n'est plus réservé ; il est utilisé (API + `CF_API_KEY`).
- §3.8 : « l'image télécharge la version qui correspond à Minecraft à chaque démarrage » devient « l'image installe la version exacte figée par Warden » ; les dépendances sont résolues par Warden ; « CurseForge passe par la clé de l'image » devient « par la clé de l'utilisateur quand elle est réglée ».
- §3.9 : l'aperçu devient un rapport de compatibilité par mod ; les mods incompatibles sont désactivés.
- §7 : le jalon « Later — Mods in Warden » devient J6, sans « Warden télécharge » (écarté).

## 6. Approches considérées
- **A. Warden fige toutes les versions, l'image installe** *(retenue par l'utilisateur)* : Warden résout versions et dépendances via les API et passe des références exactes à l'image. Ce qui est affiché est ce qui sera installé ; le rapport de compatibilité réutilise la même résolution. Coût : résolution des dépendances côté Warden.
- **B. L'image choisit, Warden fige après coup** : moins de logique, mais l'ajout reste imprévisible jusqu'au premier démarrage, une dépendance ajoutée par l'image n'est figée qu'au passage suivant, et le rapport de compatibilité a de toute façon besoin des API.
- **C. Warden télécharge lui-même les jars** : le plus de contrôle, mais une réécriture et la fin du `compose.yaml` utilisable sans Warden ; écartée par l'utilisateur.
