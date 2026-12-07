# Warden — Spécification v1

> Panel web auto-hébergé pour déployer, configurer et exploiter des serveurs Minecraft Java sur une machine, via Docker.
> Statut : validée le 2026-12-02 (session de cadrage). Mise à jour J4 (2026-12-04) : mods et modpacks passent par l'image Docker ; la gestion complète des mods dans Warden est une version ultérieure.

## 1. Objectifs et périmètre

**Objectif :** un outil perso, sur mesure et d'apprentissage, qui rend la gestion d'un serveur Minecraft la plus simple possible, y compris depuis un téléphone. Aucun fichier ne doit être édité à la main dans l'usage normal.

**Dans le périmètre (v1)**
- Un seul administrateur, une seule machine, plusieurs serveurs Minecraft en parallèle
- Minecraft **Java Edition**, types Vanilla, Paper, Fabric et NeoForge
- Configuration complète via formulaires ; mods, plugins et modpacks Modrinth et CurseForge installés par l'image Docker (§ 3.8)
- Console, monitoring temps réel, logs, sauvegardes, tâches planifiées, notifications Discord
- Interface FR + EN, responsive

**Hors périmètre (v1)**
- Bedrock Edition
- Multi-machines (agents distants), multi-utilisateurs et droits, facturation
- Historique de métriques (graphiques 24 h / 7 j)
- Forge (ancien loader) et proxy Velocity / routage par nom de domaine (mc-router)
- Gestion des mods par Warden lui-même (téléchargement, recherche CurseForge, badges de mise à jour, rapport de compatibilité) : version ultérieure « mods dans Warden »

## 2. Architecture

```
            Navigateur (PC / téléphone)
                      │ HTTPS
          ┌───────────▼───────────┐
          │ Reverse proxy         │  Caddy (profil compose « proxy », optionnel)
          └───────────┬───────────┘
                      │ HTTP
          ┌───────────▼───────────┐
          │ warden (conteneur)    │  binaire Go + SPA Vue embarquée (go:embed)
          │  - API REST + WS      │
          │  - SQLite (WAL)       │
          └──┬─────────────┬──────┘
             │ docker.sock │ réseau Docker « warden » (RCON)
   ┌─────────▼──┐   ┌──────▼─────┐
   │ mc-srv-1   │   │ mc-srv-2   │   itzg/minecraft-server
   │ :25565     │   │ :25566     │   (ports joueurs exposés sur l'hôte)
   └────────────┘   └────────────┘
```

### 2.1 Choix techniques

| Sujet | Choix | Raison |
|---|---|---|
| Backend | **Go** (dernière version stable), `net/http` (routeur standard) | SDK Docker officiel, ~15 Mo de RAM, binaire unique |
| Docker | `github.com/docker/docker/client` | SDK officiel |
| Base | **SQLite en mode WAL**, driver pur Go `modernc.org/sqlite` | Plus rapide et plus léger que Postgres pour un seul admin. Sans cgo, donc binaire statique |
| Accès base / migrations | `sqlc` + `goose` | SQL typé, migrations versionnées |
| WebSocket | `github.com/coder/websocket` | Console et monitoring en direct |
| OIDC | `github.com/coreos/go-oidc` + `golang.org/x/oauth2` | Standard, compatible Pocket ID |
| Planification | `github.com/robfig/cron/v3` | Expressions cron pour les tâches et les sauvegardes |
| Frontend | **Vue 3 + TypeScript + Vite**, Pinia, Vue Router, vue-i18n, xterm.js | Choix utilisateur. Bibliothèque de composants à décider en J0 |
| Exécution MC | Image **`itzg/minecraft-server`**, un conteneur par serveur | Gère téléchargement, loaders, versions Java et RCON |
| Déploiement | Image Docker unique + `compose.yaml` | Caddy dans un profil optionnel |

### 2.2 Données et volumes

- Un répertoire de données hôte unique `WARDEN_DATA_DIR` (ex. `/srv/warden`), monté **au même chemin** dans le conteneur Warden. Les bind mounts créés pour les serveurs pointent ainsi vers des chemins valides sur l'hôte.
  ```
  /srv/warden/
    warden.db
    servers/<server-id>/data/      → monté en /data dans le conteneur MC
    servers/<server-id>/compose.yaml  copie lisible du conteneur (0600), réécrite à chaque recréation
    backups/<server-id>/*.tar.zst
  ```
- Warden tourne avec l'UID/GID des conteneurs itzg (1000:1000 par défaut, configurable) pour éviter les problèmes de permissions.
- `warden.db` est inclus dans une sauvegarde « Warden » exportable.

### 2.3 Réseau

- **Joueurs :** un port hôte par serveur, attribué automatiquement dans une plage configurable (défaut `25565–25664`) après vérification qu'il est libre. Il reste modifiable dans le formulaire.
- **RCON :** jamais exposé, ni sur l'hôte ni sur un réseau. Warden envoie les commandes avec `docker exec <conteneur> rcon-cli …` (outil fourni par l'image itzg), ce qui marche que Warden tourne en conteneur ou sur l'hôte. Le mot de passe RCON est généré par serveur et stocké en base.
- **Interface web :** Warden écoute en HTTP (défaut `:8080`), publié sur `127.0.0.1` par défaut. Le Caddy intégré (profil `proxy`) ou le reverse proxy de l'utilisateur sur le même hôte y accède ; `WARDEN_HTTP_BIND=0.0.0.0` seulement derrière HTTPS.

### 2.4 Sécurité

- L'accès à `docker.sock` équivaut à un accès root sur l'hôte : l'interface doit être protégée et ne jamais être exposée sans HTTPS.
- Mots de passe hachés en **argon2id**. Session par cookie `HttpOnly`, `Secure`, `SameSite=Lax`, avec protection CSRF sur les requêtes mutantes.
- Limitation du débit des tentatives de connexion (ex. 5 / min / IP).
- Secrets (clé CurseForge, secret OIDC, webhook Discord) : stockés dans `warden.yaml` (§ 2.5) ou passés en variables d'environnement. `warden.yaml` et `warden.db` sont en `0600`.

### 2.5 Configuration de Warden : `warden.yaml`

La configuration de l'instance Warden vit dans un **fichier YAML**, `WARDEN_DATA_DIR/warden.yaml`, et non en base. Elle reste modifiable au terminal, versionnable et pré-remplissable.

- **Fichier par défaut fourni :** `internal/config/warden.example.yaml` (embarqué dans le binaire), commenté, avec toutes les clés et leurs valeurs par défaut. Au premier lancement, s'il n'y a pas de `warden.yaml`, Warden le crée à partir de ce modèle.
- **Contenu :**
  - `server` : port, URL publique
  - `data` : UID/GID
  - `ports` : plage de ports MC
  - `defaults` : RAM par type, rétention des sauvegardes
  - `curseforge` : clé API, réservée à la version « mods dans Warden » : en J4, CurseForge passe par l'image (Modrinth n'en demande pas : pas de section `modrinth`)
  - `oidc` : fournisseur SSO (issuer, client, secret, nom affiché, `allowed_subject` facultatif)
  - `notifications` : langue des messages et destinations (Discord, ntfy, Gotify, webhook JSON signé), chacune avec ses événements ; l'ancienne clé `discord.webhook_url` reste lue
  - `journal` : rétention du journal
  - `monitoring` : intervalle de vérification des MAJ de mods (version « mods dans Warden »)
- **Ce qui reste en base :** l'état géré par l'app (serveurs, mods installés, tâches, audit, comptes, sessions).
- **Priorité :** valeurs par défaut < `warden.yaml` < variables d'environnement `WARDEN_*`. L'UI affiche une valeur forcée par variable d'environnement comme verrouillée.
- **La page Réglages** (J5) modifie la connexion SSO, les notifications et les réglages généraux (adresse publique, ports, mémoire par défaut, rétention). Les secrets (secret OIDC, URL de webhook Discord, jetons ntfy/Gotify, secret du webhook) ne sortent jamais de Warden : l'API dit seulement s'ils sont posés ; un champ laissé vide garde la valeur, « Effacer » la retire. `server.listen` et `data` restent dans le fichier (redémarrage requis).
- **L'UI réécrit `warden.yaml`** quand un réglage change. L'écriture passe par l'API `Node` de `gopkg.in/yaml.v3`, ce qui **préserve les commentaires, l'ordre et les clés inconnues**. Elle est atomique (fichier temporaire puis `rename`).
- **Rechargement à chaud :** Warden surveille le fichier (fsnotify). Une modification faite au terminal est appliquée sans redémarrage quand c'est possible, sinon l'UI affiche « redémarrage de Warden requis ». Un YAML invalide est rejeté avec une erreur claire et la config précédente reste active.
- **Validation** au chargement (types, bornes, plage de ports cohérente), avec un message d'erreur qui indique la ligne fautive.

## 3. Fonctionnalités

### 3.1 Authentification
- **Premier lancement :** assistant de création du compte admin (identifiant et mot de passe).
- **Login / mot de passe** toujours disponible, ce qui sert de secours si le fournisseur SSO est en panne.
- **SSO OIDC** générique (issuer, client ID, secret, nom affiché — « Pocket ID » par défaut), réglé dans la page Réglages. Flux code avec PKCE, `state` et `nonce` dans un cookie court chiffré ; adresse de retour `<server.public_url>/api/auth/oidc/callback` (adresse publique obligatoire, derrière le reverse proxy HTTPS).
- **Lier le compte :** connecté par mot de passe, l'admin clique « Lier mon compte <nom> » ; Warden enregistre l'issuer et le `sub` du compte. Seul ce compte ouvre une session ; un autre est refusé (message clair, ligne d'audit). Si `oidc.allowed_subject` est rempli dans `warden.yaml`, il fait foi et le bouton disparaît.
- La page de connexion propose « Se connecter avec <nom> » en premier quand le SSO est activé, configuré et lié ; le formulaire mot de passe reste dessous. Les échecs SSO comptent dans la même limite d'essais que le mot de passe.

### 3.2 Gestion des serveurs
- **Créer** : « Serveur vide » (type Vanilla, Paper, Fabric ou NeoForge, version MC récupérée en ligne) ou « Depuis un modpack » (lien, identifiant ou fichier Modrinth / CurseForge : le pack apporte son loader et sa version) ; puis nom, RAM, port et case **EULA Mojang** obligatoire. Un serveur Fabric, NeoForge ou Paper démarre avec le loader seul ; les mods s'ajoutent ensuite (§ 3.8).
- **RAM préremplie selon le type et modifiable :** Vanilla/Paper **2 Go**, Fabric **3 Go**, NeoForge **4 Go**, modpack **6 Go**. La valeur s'applique à la JVM (`MEMORY`) et à la limite mémoire du conteneur (+ ~25 % de marge).
- **Démarrer, arrêter, redémarrer, supprimer.** La suppression demande une confirmation ; tout le dossier est archivé (sauvegarde `deleted`, visible dans la page Sauvegardes).
- **Nom et RAM modifiables après création** (Configuration › Warden). Une nouvelle RAM s'applique au prochain démarrage.
- **Démarrage auto :** option « Démarrer avec la machine » par serveur, cochée d'office. Chaque serveur a un état voulu (en marche ou arrêté) fixé par les actions de l'admin. Au lancement, Warden réconcilie cet état avec les conteneurs portant `warden.managed=true` ; un conteneur sorti pendant que Warden était arrêté (reboot) n'est pas un crash, sauf manque de mémoire.
- **Redémarrage auto sur crash :** c'est Warden qui relance, sans politique Docker. Il écoute les événements Docker ; un arrêt non demandé avec un code ≠ 0, un manque de mémoire ou un serveur figé (`unhealthy` 5 min après avoir été `healthy`, affiché « Ne répond plus » entre-temps) est un crash. Jusqu'à 3 essais, compteur remis à zéro après 10 min sans problème. Chaque crash est enregistré (cause, essai, fin du log) et affiché sur la page du serveur jusqu'à « Vu », avec un badge sur sa carte. Notification Discord en J5.
- **Ports :** Warden tient compte des ports publiés par tous les conteneurs Docker, pas seulement les siens.

### 3.3 Configuration (100 % formulaire)
- **`server.properties` complet :** toutes les clés sont décrites par un schéma versionné embarqué. Chaque clé a un type, une valeur par défaut, des bornes ou des valeurs possibles, une catégorie, un libellé et une aide en FR et EN, ainsi que des versions MC min et max.
- Une clé présente dans le fichier mais absente du schéma s'affiche comme champ texte générique : rien ne se perd.
- Warden écrit lui-même `server.properties`. Sans variable d'environnement de propriétés, l'image itzg laisse les valeurs existantes intactes (vérifié sur un vrai serveur 26.3, test `TestConfigPersistsAcrossRestart`). Seules les clés qu'elle gère (`enable-rcon`, `rcon.password`, `rcon.port`, `server-port`) sont en lecture seule dans le formulaire.
- **Aucune clé ne doit être perdue.** L'écriture suit ces règles :
  - **Lecture-modification-écriture**, jamais de régénération du fichier à partir du schéma. Seules les clés modifiées changent.
  - Les clés inconnues, l'ordre des lignes, les commentaires et les lignes vides sont conservés tels quels.
  - L'échappement suit le format Java `.properties` (`\uXXXX`, `\:`, `\=`, valeurs multilignes), car Minecraft le relit ainsi. C'est important pour le `motd` avec les codes couleur `§`.
  - L'écriture est atomique (fichier temporaire puis `rename`), et une copie `server.properties.bak` de la version précédente est conservée.
  - Si le fichier a changé sur le disque depuis l'ouverture du formulaire (Minecraft le réécrit au démarrage), Warden détecte le conflit, relit le fichier et réapplique uniquement les modifications de l'utilisateur.
- Les mêmes règles s'appliquent aux YAML Paper et Spigot (API `Node` de `yaml.v3`).
- **Paper / Spigot :** formulaire des réglages principaux de `paper-global.yml`, `paper-world-defaults.yml`, `spigot.yml` et `bukkit.yml` (view/simulation distance, anti-xray, limites d'entités…).
- **Listes :** whitelist, ops et bans (joueurs et IP) éditables en liste. La résolution pseudo → UUID se fait via l'API Mojang.
- **Éditeur de secours** pour les configurations propres aux mods et plugins (YAML, TOML, JSON), avec validation de syntaxe avant d'enregistrer.
- Les changements qui nécessitent un redémarrage sont signalés par une bannière « Redémarrer pour appliquer ».

### 3.4 Console
- Flux en direct des logs du conteneur via WebSocket, affiché dans xterm.js.
- Envoi de commandes via **RCON**, avec historique des commandes saisies.

### 3.5 Monitoring temps réel (léger)
- Carte Vitals de la page serveur, rafraîchie toutes les ~2 s par WebSocket : **thread principal** (temps moyen d'un tick sur sa cible via `tick query`, 1.20.3+, avec le P95 ; avertissement au-delà de 40 ms), **TPS** (`tps` sur Paper, sinon déduit du temps de tick), **CPU en cœurs** (« 1,2 cœur sur 4 », stats Docker), **RAM** utilisée sur la limite, **joueurs** avec leurs pseudos (RCON `list`). Une valeur indisponible s'affiche « n/d ».
- **Aucun historique stocké.** Une seule collecte par serveur regardé, partagée entre les onglets ; rien ne tourne quand personne ne regarde.

### 3.6 Logs
- **Onglet Logs (le passé) :** lecture directe de `logs/latest.log` et des archives `*.log.gz` via `os.Root`, sans suivre de lien et sans copie en base. Choix du fichier, filtre par niveau (Info, Avertissement, Erreur, lignes de suite rattachées), recherche texte, saut à l'erreur suivante, chargement par pages. Les lignes de connexion RCON sont masquées, comme dans la console.
- **Détection d'erreurs** en continu pour chaque serveur qui tourne : une exception survenue une fois le serveur en ligne crée un événement et un badge (une fois par erreur distincte et par session) ; les exceptions du démarrage vont au journal sans badge ; un nouveau rapport dans `crash-reports/` et « Can't keep up! » répété (3 fois en 5 min) créent un événement et un badge. Le badge disparaît quand l'admin ouvre l'onglet Logs.
- **Alertes sur motif** (J5) : dans l'onglet Logs, jusqu'à 20 expressions régulières par serveur (200 caractères), essayées sur les lignes affichées avant d'enregistrer. Une ligne qui correspond crée un événement « Motif détecté » (envoyé aux destinations qui l'ont coché), une fois toutes les 5 minutes au plus par motif, avec le nombre de correspondances tues entre-temps.
- **Journal** (menu du haut) : « Événements des serveurs » (crashs, relances, erreurs détectées, sauvegardes, restaurations, démarrages par réconciliation) et « Tes actions » (l'audit, enregistré depuis J1), filtrables par serveur, les plus récents d'abord. Rétention de 30 jours, réglable dans `warden.yaml`, purge automatique.

### 3.7 Sauvegardes
- **Types :** `auto` (planifiée), `manual` (bouton, avec une note facultative), `safety` (avant une restauration), `deleted` (archive de suppression).
- **Contenu :** tout `data/` sauf `logs/`, les caches et le code téléchargé (`cache/`, `libraries/`, `versions/`, `.fabric/`) et les fichiers temporaires. Les liens symboliques ne sont jamais suivis. Archive `tar.zst` vérifiée avant d'être renommée.
- **À chaud :** RCON `save-off`, `save-all flush`, archive, puis `save-on` garanti même en cas d'échec ; aucune annonce aux joueurs. Une seule sauvegarde ou restauration à la fois par serveur ; démarrer ou arrêter pendant ce temps est refusé avec un message clair.
- **Planning par serveur** (onglet Sauvegardes, et dès la création) : Désactivé, Toutes les 6 h, Chaque nuit à [heure], Chaque semaine, ou cron « Avancé » ; heure locale de la machine (`/etc/localtime` monté dans le conteneur Warden, ou `TZ`). Défaut : **chaque nuit à 4 h, 7 gardées**. Une sauvegarde planifiée est sautée si le serveur n'a pas tourné depuis la dernière ; un créneau manqué (Warden éteint) est rattrapé une seule fois au démarrage.
- **Rotation :** seulement les `auto`, on garde les N dernières (défaut `defaults.backup_retention`, 7). Les autres restent jusqu'à leur suppression.
- **Restauration** depuis l'UI, confirmée dans la ligne sans fenêtre : l'archive est vérifiée, le serveur arrêté, une sauvegarde `safety` faite, tout `data/` remplacé, puis le serveur rallumé s'il tournait. L'extraction refuse chemins absolus, `..` et liens.
- **Téléchargement** de l'archive en flux, avec un nom parlant.
- **Disque :** espace libre affiché, avertissement sous 10 %, sauvegarde refusée si l'espace manque (une sauvegarde planifiée refusée crée un événement).
- **Page globale Sauvegardes :** espace libre, et pour chaque serveur le nombre, la taille, la dernière et la prochaine ; section « Serveurs supprimés » avec leurs archives à télécharger ou effacer.

### 3.8 Mods, plugins et modpacks (via l'image)
- **Warden demande, l'image installe.** Chaque serveur a une liste de mods demandés ; Warden la passe à l'image itzg (`MODRINTH_PROJECTS`, `CURSEFORGE_FILES`), qui télécharge à chaque démarrage la version compatible avec Minecraft et le loader, avec les dépendances requises. Warden ne télécharge aucun `.jar` lui-même.
- **Ajouter :** recherche Modrinth intégrée (sans clé, User-Agent générique `warden/<version>`), ou lien / identifiant Modrinth ou CurseForge collé. Un lien vers une version précise la fige : elle ne suivra pas un changement de version de Minecraft. Plugins pour Paper, mods pour Fabric et NeoForge ; un serveur Vanilla n'en prend pas.
- **CurseForge :** passe par la clé de l'image ; Warden ne demande pas de clé et ne journalise jamais celle de l'image.
- **Voir ce qui tourne :** chaque `.jar` du dossier `mods/` ou `plugins/` est décrit à partir de ses propres métadonnées (nom, version, auteurs, description, icône, dépendances), groupé par origine : ajouté dans Warden, dépendance, modpack, ajouté à la main. Les `.jar` ajoutés à la main ne sont jamais supprimés par Warden. Le nombre de mods apparaît sous le nom du serveur partout.
- **Désactiver, réactiver, retirer** une entrée (prise en compte au prochain démarrage) ; un fichier ajouté à la main se désactive par renommage en `.jar.disabled` ou se supprime. Désactiver un mod dont d'autres dépendent le dit avant.
- **Modpacks :** création depuis un modpack Modrinth (lien, identifiant ou `.mrpack`) ou CurseForge (lien ou `.zip` serveur, avec la version de Minecraft du pack, qui choisit Java). Ses mods sont listés en lecture seule.
- **Erreurs de l'image en clair :** si le conteneur s'arrête avant que Minecraft ait ouvert `logs/latest.log`, c'est l'image qui n'a pas pu préparer le serveur. Ce signal ne dépend d'aucun texte. Le serveur reste arrêté : Warden ne le relance pas, ni tout de suite ni au redémarrage de la machine. Une dépendance manquante signalée par Fabric compte aussi. Quand le log contient un message connu, la page nomme le mod et propose l'action qui débloque :
  - un mod introuvable ou sans version compatible : le retirer ;
  - une dépendance manquante : l'ajouter ;
  - après un changement de version : revenir à la version d'avant ;
  - des fichiers CurseForge que leurs auteurs interdisent de télécharger automatiquement : la liste des fichiers, avec le lien de chaque page de téléchargement. Pour un modpack, on les dépose à la main dans `servers/<id>/downloads`, que l'image lit. Les envoyer depuis Warden viendra plus tard.

  Sans message connu, la page dit que l'image n'a pas pu préparer le serveur et renvoie aux logs.
- **`compose.yaml` par serveur :** copie lisible de ce que Warden donne à Docker, visible (mots de passe masqués) et téléchargeable dans Configuration › Warden. Elle permet de lancer le serveur sans Warden (`docker compose up -d` dans son dossier, Warden arrêté).

### 3.9 Changer de version de Minecraft (ou du modpack)
1. L'utilisateur choisit la version cible (ou la version du pack).
2. Warden dit ce qui va se passer : sauvegarde d'abord, mods à version figée qui ne suivront pas, mods ajoutés à la main qu'il ne peut pas vérifier.
3. Après confirmation, Warden arrête le serveur, fait une sauvegarde `upgrade`, change la version et recrée le conteneur ; l'image retélécharge les mods pour la nouvelle version.
4. **« Revenir à … »** restaure la sauvegarde `upgrade` et l'ancienne version en un clic, après une confirmation qui dit ce qui sera perdu.
5. Une **descente** de version affiche un avertissement fort (risque pour le monde) et propose plutôt « Revenir à … » quand la sauvegarde existe.

### 3.10 Tâches planifiées
- Dans Configuration › Warden : expression cron par serveur (préréglages ou cron libre). Actions : **redémarrage** ou **commande** (les sauvegardes ont leur propre planning, §3.7).
- Avertissements en jeu réglables avant l'échéance (5 au plus, de 5 s à 1 h ; par défaut 5 min, 1 min et 10 s) avec un texte modifiable contenant `{delay}`. Le redémarrage a lieu même si des joueurs sont connectés.
- Un serveur qui n'est pas en ligne à l'heure dite : la tâche est sautée (événement au journal). Pas de rattrapage des créneaux manqués pendant que Warden était arrêté. Un redémarrage planifié n'est pas une action de l'admin : il n'entre pas dans l'audit.

### 3.11 Actions joueurs rapides
- Section « En ligne » de l'onglet Joueurs (et liens depuis les pseudos de la carte Vitals) : pour chaque joueur connecté, une initiale colorée, ses infos (mode de jeu, position, vie quand le serveur les donne, sinon « n/d ») et les actions : message privé, mode de jeu, téléporter vers un autre joueur connecté, op/deop, whitelist, kick et ban avec raison facultative (confirmés dans la ligne).
- Le nom doit être exactement celui d'un joueur connecté ; le texte libre tient sur une ligne, sans caractère de contrôle ni `§`. Chaque action entre dans l'audit, jamais le texte d'un message.

### 3.12 Notifications
- **Destinations** réglées dans la page Réglages : Discord (embed, aucune mention possible), ntfy, Gotify, et un **webhook JSON signé** (HMAC-SHA256, format dans `docs/webhooks.md`). Chacune choisit ses événements parmi 13 catégories ; par défaut les problèmes seulement (plantage, relances abandonnées, échec de l'image, de sauvegarde, de restauration, de changement de version, motif détecté). Démarré/arrêté ne sont signalés que quand ce n'est pas l'admin qui l'a fait. Bouton « Envoyer un test ».
- **Rien ne se perd :** chaque destination suit le journal des événements avec son propre curseur en base. Une destination en panne réessaie (10 s, 30 s, 1 min, 2 min, 5 min, puis toutes les 10 min) pendant une heure sans bloquer les autres, puis abandonne avec un événement au journal ; un refus définitif (4xx) abandonne tout de suite. Une destination nouvelle part de maintenant, sans l'historique.

### 3.13 Interface
- Vue 3 + TypeScript, **responsive simple** (utilisable sur téléphone, pensée d'abord pour le bureau).
- **FR + EN complets dès J0** via vue-i18n. Le backend renvoie des codes d'erreur, jamais des textes traduits.
- Le design (écrans, système visuel, bibliothèque de composants) se décide **avec l'utilisateur** en J0, via le skill `impeccable`.

## 4. Déploiement

- **`compose.yaml`** :
  - service `warden` : monte `docker.sock` et `WARDEN_DATA_DIR` au même chemin, rejoint le réseau `warden` ;
  - service `caddy` dans le **profil `proxy`**, activé par `docker compose --profile proxy up -d`.
- **Configuration de Warden** : `warden.yaml` pré-rempli (§ 2.5). Les variables d'environnement `WARDEN_*` peuvent surcharger n'importe quelle clé. Seul `WARDEN_DATA_DIR` est obligatoirement une variable d'environnement, puisqu'il indique où se trouve le YAML.
- **Mise à jour de Warden :** `docker compose pull && docker compose up -d`. Les migrations de base s'appliquent au démarrage.

## 5. Tests

| Niveau | Outil | Portée |
|---|---|---|
| Round-trip config | `testing` + corpus de fichiers réels | `server.properties`, YAML Paper et `warden.yaml` : lire puis écrire sans modification donne un fichier **identique à l'octet près** ; modifier une clé ne change que sa ligne ; les clés inconnues et les échappements sont conservés |
| Unitaires Go | `testing` | Écrits en **TDD** : schéma de config, parsing des logs, allocation de ports, résolution des dépendances de mods, rétention des sauvegardes… |
| Intégration Go | **testcontainers-go**, vrai Docker | Cycle de vie d'un serveur itzg réel, RCON, sauvegarde et restauration, base SQLite |
| APIs externes | Fixtures HTTP enregistrées | Modrinth, CurseForge, Mojang : pas d'appels réseau en CI |
| Frontend | **Vitest** + Vue Test Utils | Composants, stores, i18n (aucune clé manquante entre FR et EN) |
| E2E | **Playwright** | Parcours clés : premier lancement, login, création de serveur, démarrage, console, modification de config, installation d'un mod |
| CI | **GitHub Actions** | Lint (`golangci-lint`, `eslint`, `vue-tsc`), tests unitaires, tests d'intégration, E2E, build de l'image |

> Le dépôt n'a pas encore de remote GitHub : la CI tournera une fois le dépôt poussé.

## 6. Structure du dépôt

```
cmd/warden/              point d'entrée
internal/
  api/                   handlers HTTP + WebSocket
  auth/                  sessions, argon2id, OIDC
  store/                 SQLite, requêtes sqlc, migrations goose
  docker/                wrapper du SDK Docker (conteneurs, stats, événements)
  servers/               cycle de vie, réconciliation, ports
  mcconfig/              schéma server.properties + Paper, lecture/écriture
  rcon/                  client RCON
  console/               streaming logs + commandes
  monitor/               CPU/RAM/joueurs/TPS
  logs/                  lecture, recherche, détection de motifs
  backups/               archive, rétention, restauration
  mods/                  Modrinth, CurseForge, dépendances, MAJ
  scheduler/             tâches cron
  notify/                Discord
  audit/                 journal des actions
web/                     SPA Vue (embarquée via go:embed au build)
deploy/                  compose.yaml, Caddyfile, Dockerfile
docs/                    spec, décisions
```

## 7. Jalons

Les estimations supposent un travail à temps partiel, hors apprentissage de Go. Chaque jalon est livrable et utilisable.

| Jalon | Contenu | Critère « terminé » | Durée |
|---|---|---|---|
| **J0** Socle + design | Design de l'UI avec `impeccable` ; squelette Go + Vue ; `go:embed` ; chargement de `warden.yaml` (modèle par défaut, surcharges env, validation) ; SQLite + migrations ; compose (avec profil proxy) ; Dockerfile ; CI ; i18n FR/EN en place | `docker compose up` sert une page FR/EN ; la CI est verte | ~1 sem. |
| **J1** Premier serveur | Premier lancement + login/mdp ; créer, démarrer, arrêter et supprimer un serveur **Vanilla** ; console live (logs + RCON) ; audit enregistré | Je crée un serveur Vanilla depuis l'UI, je m'y connecte en jeu et je tape une commande dans la console | ~1,5 sem. |
| **J2** Configuration | Formulaire `server.properties` complet + réglages Paper/Spigot ; listes whitelist/ops/bans ; types Paper, Fabric, NeoForge ; RAM préremplie ; ports auto ; EULA ; éditeur de secours | Je change la difficulté et le nombre de joueurs max depuis mon téléphone, sans toucher à un fichier | ~1,5 sem. |
| **J3** Exploitation | Monitoring temps réel ; logs (historique, recherche, détection d'erreurs) ; écran d'audit ; sauvegardes manuelles et planifiées + restauration ; redémarrage auto sur crash ; démarrage auto et réconciliation | Je provoque un crash, le serveur redémarre seul et je vois l'erreur ; je restaure une sauvegarde | ~1,5 sem. |
| **J4** Mods & versions | Mods par l'image : recherche Modrinth, lien Modrinth / CurseForge collé, dépendances auto, activer/désactiver, lecture des `.jar` ; création depuis un modpack ; changement de version avec sauvegarde et « Revenir à … » ; erreurs de l'image en clair ; `compose.yaml` par serveur | J'installe un mod Fabric avec ses dépendances, puis je passe le serveur à la version suivante avec une sauvegarde auto | ~2 sem. |
| **J5** Confort | SSO OIDC (Pocket ID) avec liaison du compte ; page Réglages qui écrit `warden.yaml` (rechargement à chaud) ; notifications Discord, ntfy, Gotify et webhook signé, sans perte ; alertes sur motif ; tâches planifiées ; actions joueurs rapides | Je me connecte via Pocket ID et je reçois une notification Discord quand le serveur crash | ~1,5 sem. |
| **Ultérieur** Mods dans Warden | Téléchargement par Warden, recherche CurseForge, badges de MAJ, rapport de compatibilité avant changement de version | — | — |

**Total v1 : ~9 semaines.**

## 8. Hypothèses à valider en cours de route

1. Pas d'upload de `.jar` dans l'interface en v1 : un `.jar` copié à la main dans `mods/` est lu et listé (§ 3.8), jamais supprimé par Warden. Un modpack peut être envoyé en fichier (`.mrpack`, `.zip`).
2. La compression des sauvegardes utilise zstd (`.tar.zst`).
3. Les sauvegardes sont stockées dans `WARDEN_DATA_DIR/backups`, sur le même disque que les serveurs.
