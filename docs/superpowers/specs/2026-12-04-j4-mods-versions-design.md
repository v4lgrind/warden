# J4 — Mods & versions : design

> Cadrage fait avec l'utilisateur le 2026-12-04 (brainstorming). Complète et remplace en partie `docs/spec.md` §3.8 et §3.9 ; quand ce document et le spec divergent, ce document l'emporte (écarts listés à la fin). Les choix marqués *(appel du builder)* ont été faits sans l'utilisateur et sont à corriger s'ils ne conviennent pas.

## 1. Intention

L'admin héberge des serveurs moddés pour ses amis. En J4, il ajoute des mods et crée des serveurs depuis un modpack sans toucher au dossier `mods/`, il voit d'un coup d'œil qu'un serveur est moddé et ce qu'il contient, et il change de version de Minecraft avec une sauvegarde et un retour en arrière en un clic.

**Le téléchargement et la mise à jour des fichiers sont confiés à l'image `itzg/minecraft-server`**, qui sait déjà le faire (Modrinth sans clé, CurseForge avec la clé qu'elle embarque sur Java 17+). Warden garde la liste de ce que l'admin a demandé, la passe à l'image, et montre le plus d'informations possible. La gestion complète des mods et modpacks directement dans Warden (recherche CurseForge, badges de mise à jour, rapport de compatibilité, versions figées) viendra dans une version ultérieure.

**Critère de fin (démo) :** j'installe un mod Fabric avec ses dépendances, puis je passe le serveur à la version suivante avec une sauvegarde auto.

### Objectifs
1. Ajouter un mod ou un plugin : recherche Modrinth intégrée (sans clé), ou lien / identifiant Modrinth ou CurseForge collé.
2. Voir ce qui tourne : chaque `.jar` présent décrit à partir de ses propres métadonnées (nom, version, auteurs, description, icône, dépendances), y compris ceux ajoutés à la main.
3. Voir qu'un serveur est moddé partout où il apparaît (« Fabric · 42 mods », nom du modpack).
4. Créer un serveur depuis un modpack Modrinth ou CurseForge (identifiant, lien ou fichier).
5. Désactiver, réactiver et retirer un mod.
6. Changer de version de Minecraft (ou de version du modpack) avec sauvegarde automatique, et « Revenir à … » en un clic.
7. Les erreurs de l'image (téléchargement raté, mod sans version compatible, dépendance manquante) dites en phrases claires.
8. Un `compose.yaml` par serveur, copie lisible de ce que Warden donne à Docker, sur le disque et dans l'interface.

### Non-objectifs (J4)
- Téléchargement par Warden lui-même, recherche CurseForge, badges « MAJ dispo », rapport de compatibilité avant changement de version, versions figées par Warden, reconnaissance des `.jar` par empreinte sur les sources : version ultérieure « mods dans Warden ».
- Saisie d'une clé CurseForge. CurseForge passe par la clé de l'image. (Piste notée : l'utilisateur pourra demander une clé pour le projet Warden.)
- Aider les joueurs à récupérer les mods côté client.
- Changer de loader (Fabric → NeoForge) ou choisir la version du loader : l'image prend le dernier loader stable.

### Anti-objectifs (échec même si « ça marche »)
- Un `.jar` ajouté à la main disparaît parce que Warden ou l'image a fait le ménage.
- Une montée de version perd le monde : pas de sauvegarde, ou une sauvegarde qu'on ne peut pas restaurer avec l'ancienne version.
- Warden lit ou écrit hors du dossier du serveur, ou suit un lien symbolique planté dedans (lecture des `.jar` comprise).
- Un `.jar` malformé ou énorme fait planter ou bloquer Warden pendant sa lecture.
- Un échec de l'image s'affiche comme un crash incompréhensible.
- Un serveur Vanilla se retrouve avec des mods.

## 2. Contraintes et existant

- **Faits vérifiés dans la doc de l'image** (docker-minecraft-server.readthedocs.io, pages mods-and-plugins/modrinth, curseforge-files, mod-platforms/auto-curseforge, modrinth-modpacks) :
  - `MODRINTH_PROJECTS` : liste (virgules ou lignes) de `slug` ou `id`, éventuellement `:version` (id ou numéro) ou `:release|beta|alpha`, préfixe de loader possible (`fabric:`, `forge:`, `paper:`, `datapack:`), fichier liste `@chemin`. Pas d'URL. Au démarrage, l'image prend la version la plus récente compatible avec `TYPE` et `VERSION` ; une version donnée « passe outre les vérifications de compatibilité ». Suffixe `?` : projet facultatif, l'image prévient et continue s'il n'est pas trouvé.
  - `MODRINTH_DOWNLOAD_DEPENDENCIES` : `none` (défaut), `required`, `optional`.
  - Une entrée retirée de la liste est supprimée de `mods/` ou `plugins/` ; les anciennes versions téléchargées sont nettoyées.
  - `CURSEFORGE_FILES` : lien de page (dernier fichier), lien de fichier, slug, id, `slug:fileId`, `slug@nom-partiel`. **Ne résout pas les dépendances** (détecte seulement qu'il en manque). Entrées retirées nettoyées. Clé incluse dans l'image sur Java 17+ ; pas sur `java8`.
  - Modpacks : `TYPE=MODRINTH` + `MODRINTH_MODPACK` (slug, id, lien de page ou de version, URL d'un `.mrpack`, chemin local `.mrpack`), `MODRINTH_VERSION` ; `TYPE=AUTO_CURSEFORGE` + `CF_SLUG` ou `CF_PAGE_URL`, `CF_FILE_ID`, `CF_MODPACK_ZIP`/`CF_MODPACK_MANIFEST` (le slug ou le lien restent obligatoires). Fichiers non distribuables : dossier `/downloads` à remplir à la main.
  - **Non documenté, à vérifier sur vrai Docker avant de construire dessus** : les `.jar` ajoutés à la main sont-ils épargnés par le nettoyage ; que fait l'image quand un projet obligatoire n'a pas de version compatible (arrêt du conteneur ou poursuite) ; texte exact des erreurs dans le log.
- **Backend Go.** `internal/servers` sérialise les opérations par serveur (`runJob`) ; l'environnement d'un conteneur ne change qu'en le recréant (déjà fait pour la RAM en J3). `Server.MCVersion` et l'image Java (`mcversions.ImageFor(JavaMajor)`) sont en base ; une nouvelle version peut demander une autre image.
- **Sauvegardes (J3).** `Backup(kind)`, `Restore` (avec sauvegarde de sécurité) ; l'archive contient `mods/`, `plugins/` et les configs.
- **Sécurité des fichiers.** Tout accès au dossier d'un serveur passe par `os.Root`.
- **« À redémarrer »** (`pendingChanges`) : les changements de liste de mods s'y ajoutent.
- **Crash (J3).** Un conteneur qui s'arrête au démarrage est relancé jusqu'à 3 fois puis « En panne », avec la fin du log.
- **Interface.** Vue 3, DESIGN.md, FR/EN. L'onglet « Mods » existe et affiche « bientôt (J4) ».
- **Processus.** TDD strict. Point de design avec l'utilisateur sur captures réelles (impeccable). Chaque effet vérifié sur un vrai serveur. PR, merge après CI verte.

## 3. Décisions

### 3.1 La liste des mods demandés
- Table en base par serveur : source (`modrinth`, `curseforge`), référence passée à l'image (slug/id, éventuellement `:version` ; pour CurseForge la forme acceptée par l'image), libellé et lien de page quand on les connaît, actif ou non, date d'ajout.
- À chaque création du conteneur, Warden construit `MODRINTH_PROJECTS` (entrées actives, `MODRINTH_DOWNLOAD_DEPENDENCIES=required`) et `CURSEFORGE_FILES` (entrées actives). Changer la liste ne touche pas au conteneur en cours : le serveur passe « à redémarrer » (« Mods ajoutés : Sodium »), et le conteneur est recréé au démarrage suivant (comme la RAM).
- Serveur Paper : mêmes variables, l'image place les fichiers dans `plugins/`.
- Serveur Vanilla : pas de liste ; l'onglet explique qu'il faut un serveur Fabric, NeoForge, Paper ou un modpack.

### 3.2 Ajouter
- **Recherche Modrinth** (API publique, User-Agent générique `warden/<version>`), filtrée par loader et version du serveur, mods ou plugins selon le type. Résultat : icône, nom, auteur, description courte, téléchargements, « Ajouté » s'il est déjà dans la liste. « Ajouter » enregistre le slug sans version : l'image prend la plus récente compatible.
- *(appel du builder)* Les projets Modrinth « client seulement » (`server_side = unsupported`) n'apparaissent pas.
- **Coller un lien ou un identifiant** : lien `modrinth.com/mod/<slug>` (ou `/plugin/`, et `/version/<id>` → `slug:id`), lien CurseForge de page ou de fichier, slug ou id. Warden reconnaît la forme, la convertit pour l'image, refuse ce qu'il ne reconnaît pas avec un exemple de forme valide.
- Un lien de **version précise** est accepté mais marqué « Version fixe » dans la liste : il ne suivra pas un changement de version de Minecraft (l'image passe alors outre la compatibilité).
- **CurseForge** : sans clé côté Warden, pas de recherche ni de vérification ; l'entrée affiche son slug ou son lien jusqu'à ce que le fichier soit présent et lu (§3.3). Une ligne sous le champ rappelle que l'image ne télécharge pas les dépendances CurseForge : à ajouter soi-même.
- La recherche CurseForge rejoindra la même barre quand une clé existera (version ultérieure).

### 3.3 Voir ce qui tourne
- Warden lit, via `os.Root`, chaque `.jar` et `.jar.disabled` de `mods/` ou `plugins/` (pas de lien symbolique ni de fichier spécial ; taille et nombre d'entrées bornés ; un `.jar` illisible est listé « illisible » sans faire échouer la page). Il en extrait :
  - Fabric : `fabric.mod.json` (id, nom, version, description, auteurs, contact/page, icône, `depends`).
  - NeoForge : `META-INF/neoforge.mods.toml` (modId, displayName, version — `${file.jarVersion}` résolu par le manifeste —, description, authors, logoFile, dépendances).
  - Paper : `paper-plugin.yml` ou `plugin.yml` (name, version, description, authors, depend).
  - L'icône est extraite (PNG borné) et servie par l'API.
- Chaque fichier est rattaché à une entrée de la liste quand c'est possible (*appel du builder* : par l'id du mod et le slug, ou le nom de fichier) : « Ajouté par toi », « Dépendance de Sodium », « Fait partie du modpack », ou « Ajouté à la main ».
- La liste est relue à l'ouverture de l'onglet ; les fichiers changent au démarrage (c'est l'image qui télécharge), donc une phrase dit « Liste du dernier démarrage, à 14:02 » et, si des entrées attendent, « 2 mods arriveront au prochain démarrage ».
- **Partout** : la carte du tableau de bord et l'en-tête du serveur montrent « Fabric · 42 mods » ou « Modpack Cobblemon · 186 mods ».

### 3.4 Désactiver, réactiver, retirer
- **Entrée de la liste** : désactiver la retire des variables passées à l'image (l'image supprime le fichier au démarrage suivant) tout en la gardant dans la liste, grisée ; réactiver la remet ; retirer la supprime de la liste.
- **Fichier ajouté à la main** : désactiver renomme en `.jar.disabled`, réactiver renomme en `.jar`, supprimer efface le fichier (confirmation dans la ligne). Via `os.Root`.
- **Fichier d'un modpack** : pas d'action en J4 (le pack le gère) *(appel du builder)*.
- Retirer ou désactiver un mod dont d'autres dépendent (d'après les métadonnées lues) : la confirmation nomme ces mods.
- Serveur en ligne → « à redémarrer ».

### 3.5 Créer depuis un modpack
- Nouveau type « Modpack » dans le formulaire de création, avec la source :
  - **Modrinth** : lien de page ou de version, slug, id, ou fichier `.mrpack` envoyé. Warden lit le pack via l'API Modrinth (ou le `.mrpack` envoyé : `modrinth.index.json`) pour afficher son nom, sa version, la version de Minecraft et le loader, et choisir l'image Java.
  - **CurseForge** : lien de la page du pack ou slug, version (fichier) facultative, ou zip du pack envoyé (le slug ou le lien restent obligatoires, exigence de l'image). Sans clé, Warden ne peut pas lire le pack : le formulaire demande la version de Minecraft (indiquée sur la page du pack) pour choisir l'image Java *(appel du builder)*.
- RAM préremplie à 6 Go pour un modpack *(appel du builder)*.
- L'image installe loader, version, mods et configs. Le serveur porte le nom et la version du pack ; sa version de Minecraft est lue après le premier démarrage si Warden ne la connaissait pas.
- **Fichiers non distribuables (CurseForge)** : l'image liste les fichiers à télécharger à la main. Warden reconnaît ce message et affiche la liste avec les liens, et un bouton « Envoyer les fichiers » qui les dépose dans le dossier que l'image lit (`/downloads`, monté depuis le dossier du serveur).
- On peut ajouter des mods en plus du pack via la liste (§3.1).

### 3.6 Changer de version (Minecraft ou modpack)
- **Où** *(appel du builder, à confirmer au point de design)* : Configuration › Warden, ligne « Version : 26.3 » (ou « Modpack : Cobblemon 1.6.1 ») avec « Changer de version ».
1. L'admin choisit la cible : version de Minecraft dans la liste du loader (serveurs Vanilla, Paper, Fabric, NeoForge) ou nouvelle version du pack (lien ou identifiant de version, ou nouveau fichier).
2. Avant de confirmer, Warden dit ce qu'il sait : « Une sauvegarde sera faite. Les mods de ta liste seront retéléchargés pour 26.4 au démarrage ; 2 mods en version fixe ne suivront pas : Sodium, Lithium. 3 mods ajoutés à la main ne seront pas vérifiés. » Une **descente** affiche un avertissement fort (le monde peut refuser de se charger ou perdre des morceaux) et propose « Revenir à … » à la place s'il s'applique.
3. Confirmation, puis dans un `runJob` : arrêt propre si besoin, sauvegarde de type `upgrade` (hors rotation, comme `safety`), mémorisation de la version et de la liste d'avant, nouvelle version et image Java en base, conteneur recréé, démarrage si le serveur tournait.
4. Si l'image échoue au démarrage (mod sans version compatible, téléchargement raté), Warden le dit en clair (§3.8) et propose « Revenir à 26.3 ».
5. Journal : « Survie est passé de 26.3 à 26.4. »

### 3.7 Revenir à la version d'avant
- Après un changement de version, la page du serveur et Configuration › Warden montrent « Revenir à 26.3 », tant qu'aucun autre changement n'a eu lieu.
- Confirmation dans la ligne : « Tout ce qui a été joué depuis le 4 déc. à 15:02 sera perdu. »
- Effet : restauration de la sauvegarde `upgrade` (chemin J3, avec sa sauvegarde de sécurité), version, image et liste de mods remises, conteneur recréé, démarrage si le serveur tournait. Journal : « Survie est revenu à 26.3. »

### 3.8 Erreurs de l'image en clair
- Warden reconnaît dans le log de démarrage les échecs de l'image et les range en causes : téléchargement raté, projet introuvable, pas de version compatible pour cette version de Minecraft, dépendance CurseForge manquante, fichiers à télécharger à la main.
- La cause s'affiche comme une phrase sur la page du serveur et dans le journal (« Sodium n'existe pas pour 26.4 ») au lieu du crash générique, avec l'action utile (« Revenir à 26.3 », « Retirer Sodium », « Envoyer les fichiers »).
- Ces échecs ne déclenchent pas les 3 relances de J3 : relancer ne changerait rien *(appel du builder)*.
- Les textes exacts sont relevés sur de vraies exécutions et figés en fixtures.

### 3.9 `compose.yaml` par serveur (copie lisible)
- **Rôle** (choix de l'utilisateur) : une copie lisible de la description du conteneur. Elle sert à lire la configuration réelle et à relancer le serveur sans Warden si besoin (`docker compose up`). **La base de Warden reste la source de vérité** : le fichier n'est jamais relu, et ses modifications sont écrasées.
- **Où** : `servers/<id>/compose.yaml`, à côté de `data/` (hors du dossier monté dans le conteneur, donc hors d'atteinte des mods), en `0600` car il contient le mot de passe RCON. Il est réécrit à chaque création ou recréation du conteneur, de façon atomique.
- **Contenu** : généré à partir de la même description que celle envoyée à Docker (`ContainerSpec`), jamais écrit à la main, pour que les deux ne puissent pas diverger : image, `container_name`, variables d'environnement (mods et modpack compris), port, dossier monté sur `/data` (chemin absolu sur la machine), limite mémoire, healthcheck, labels `warden.*`, pas de politique de redémarrage (c'est Warden qui relance).
- **En-tête** : « Généré par Warden le … — ne pas modifier : Warden réécrit ce fichier. Pour lancer ce serveur sans Warden, arrête-le d'abord dans Warden, puis `docker compose up -d` dans ce dossier. »
- **Interface** : Configuration › Warden, « Voir le compose » : le fichier en lecture seule (coloration YAML), « Copier » et « Télécharger ». À l'écran, le mot de passe RCON est masqué (`••••`) ; le téléchargement donne le fichier complet *(appel du builder)*.
- Un serveur créé avant J4 reçoit son fichier à la prochaine recréation de son conteneur, ou dès l'ouverture de « Voir le compose » *(appel du builder)*.

### 3.10 Interface (à valider au point de design)
- **Onglet Mods** : la recherche et le champ « Coller un lien » ; la liste demandée (avec « en attente du prochain démarrage ») ; ce qui tourne, groupé (ajoutés par toi, dépendances, modpack, ajoutés à la main), chaque ligne avec icône, nom, version, auteurs, description repliable, dépendances, interrupteur et retirer (confirmation dans la ligne).
- **Carte et en-tête** : « Fabric · 42 mods », ou le nom du pack.
- **Création** : type « Modpack » à côté de Vanilla, Paper, Fabric, NeoForge.
- **Changement de version** : panneau en étapes dans Configuration › Warden, jamais une fenêtre surgissante.
- **Compose** : « Voir le compose » dans Configuration › Warden.
- Design final avec l'utilisateur sur captures réelles (impeccable), comme en J3.

### 3.11 Tests
- **D'abord, sur vrai Docker** (avant de construire dessus) : un `.jar` ajouté à la main survit au nettoyage de l'image ; comportement et texte du log quand un projet obligatoire n'a pas de version compatible ; texte d'un téléchargement raté et d'une dépendance CurseForge manquante.
- Unitaires (TDD) : génération du `compose.yaml` à partir de la `ContainerSpec` (même image, variables, port, montage, limite, healthcheck, labels), en-tête, droits `0600`, masquage du mot de passe à l'écran, reconnaissance des liens et identifiants, construction des variables d'environnement, lecture des métadonnées (Fabric, NeoForge, Paper, jars malformés ou piégés : zip bombe, chemins `..`, liens), rattachement fichier ↔ entrée, reconnaissance des erreurs de l'image, changement de version et retour.
- Client Modrinth sur réponses enregistrées.
- **Intégration sur vrai Docker et vrai Modrinth** : serveur Fabric, ajout d'un mod qui dépend de Fabric API, démarrage, les deux chargés et décrits ; changement vers la version suivante : sauvegarde `upgrade`, mods retéléchargés, serveur en ligne ; « Revenir à … » : ancienne version et anciens fichiers. Un modpack Modrinth léger créé et en ligne.
- CurseForge réel via la clé de l'image : un mod par lien, un petit modpack.
- **Compose sur vrai Docker** : Warden arrête un serveur, `docker compose up -d` avec le fichier généré démarre le même serveur, en ligne, sur le même monde.

- E2E Playwright : ajouter un mod depuis la recherche sur téléphone, voir « au prochain démarrage » ; changer de version depuis le bureau.

## 4. Laissé au builder
- Schéma des tables et migration 00007, noms des types et des événements de journal.
- Limites de lecture des `.jar` (taille, nombre d'entrées, taille de l'icône), cache des métadonnées lues (par nom de fichier, taille et date).
- Cache et débit des appels Modrinth (300 requêtes/min).
- Phrases FR/EN, dans l'esprit de J3.

## 5. Écarts avec `docs/spec.md`
- §3.8 : téléchargement confié à l'image au lieu de Warden ; pas de recherche CurseForge, pas de badges de mise à jour ni de mise à jour par mod (l'image prend la plus récente compatible au démarrage) ; clé CurseForge non demandée ; métadonnées lues dans les `.jar`. Le reste du §3.8 passe à la version « mods dans Warden ».
- §3.9 : pas de rapport de compatibilité avant changement ; sauvegarde `upgrade`, « Revenir à … » et erreurs de l'image en clair ajoutés.
- Modpacks (prévus en v2) : création depuis un modpack avancée en J4, via l'image.
- Ajout hors spec : un `compose.yaml` lisible par serveur (demandé par l'utilisateur pendant le cadrage).

## 6. Approches considérées
- **A. Warden télécharge et suit lui-même les fichiers.** Contrôle complet (recherche des deux sources, badges, rapport, versions figées), mais clients Modrinth et CurseForge, téléchargement vérifié et clé CurseForge à obtenir. Choisie d'abord, puis reportée à une version ultérieure.
- **B. L'image télécharge, Warden garde la liste et montre (retenue).** L'utilisateur l'a choisie « pour faciliter les choses pour le moment » : la clé CurseForge est difficile à obtenir, l'image sait déjà télécharger mods et modpacks (avec sa clé CurseForge), et une version ultérieure fera le support complet dans Warden. Coûts acceptés : effet au prochain démarrage, pas de badges ni de rapport, dépendances CurseForge à ajouter à la main, comportement de l'image à vérifier sur les points non documentés.
- Extraire la clé CurseForge de l'image pour que Warden appelle l'API : écarté (clé d'un autre projet, révocable).
