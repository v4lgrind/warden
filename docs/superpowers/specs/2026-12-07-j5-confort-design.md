# J5 — Confort : design

> Cadrage fait avec l'utilisateur le 2026-12-07 (brainstorming). Complète et remplace en partie `docs/spec.md` §3.1, §3.6 (alertes sur motif), §3.10, §3.11 et §3.12 ; quand ce document et le spec divergent, ce document l'emporte (écarts listés à la fin). Les choix marqués *(appel du builder)* ont été faits sans l'utilisateur et sont à corriger s'ils ne conviennent pas.

## 1. Intention

L'admin fait tourner ses serveurs sans les surveiller (J3) et les modde (J4). En J5, il agit sur ses joueurs en un clic, il est prévenu ailleurs que dans Warden quand quelque chose ne va pas, il planifie ses redémarrages et ses commandes, et il se connecte comme sur ses autres services, via Pocket ID, derrière son reverse proxy HTTPS.

**Priorité de l'utilisateur : les actions joueurs.** C'est ce qu'il utilisera le plus au quotidien : la partie la plus soignée, faite en premier.

**Critère de fin (démo) :** je me connecte via Pocket ID et je reçois une notification Discord quand le serveur crash.

### Objectifs
1. Agir sur un joueur connecté depuis l'onglet Joueurs : message privé, mode de jeu, téléporter vers un autre joueur, op / retirer op, whitelist, kick, ban ; voir son mode, sa dimension, sa position et sa santé.
2. Être prévenu sur Discord, ntfy, Gotify ou un webhook JSON des événements choisis, sans en perdre aucun.
3. Alertes sur motif : des regex par serveur qui notifient quand une ligne de log correspond.
4. Tâches planifiées par serveur : redémarrage (avec avertissements en jeu) ou commande.
5. Connexion SSO OIDC (Pocket ID), le mot de passe restant toujours disponible.
6. Une page Réglages qui règle Warden (SSO, notifications, adresse publique, ports, mémoire par défaut, rétention du journal) en réécrivant `warden.yaml`.

### Non-objectifs (J5)
- Agir sur les joueurs déconnectés depuis une liste « vus récemment » : les listes existantes (whitelist, bans) suffisent, on tape le pseudo.
- Téléporter au spawn ou à des coordonnées : seulement vers un autre joueur.
- Vraies têtes de joueurs (service externe) : une initiale colorée.
- Un webhook par serveur : les destinations sont globales, chacune choisit ses événements.
- Sauvegarde comme action de tâche planifiée : les sauvegardes ont déjà leur planning (onglet Sauvegardes, J3).
- Rattrapage d'une tâche manquée pendant que Warden était éteint.
- Plusieurs comptes, rôles, groupes OIDC.
- Notification « MAJ de mod disponible » : elle viendra avec « mods dans Warden ».

### Anti-objectifs (échec même si « ça marche »)
- Un pseudo ou un message tapé dans Warden lance une autre commande que celle voulue (injection RCON).
- Un crash survenu pendant une panne de Discord, ou juste avant un redémarrage de Warden, n'est jamais notifié ; ou une même notification arrive deux fois.
- Un motif d'alerte qui correspond à chaque tick inonde Discord.
- L'admin ne peut plus se connecter parce que Pocket ID est en panne ou mal réglé.
- Un autre compte Pocket ID que celui lié à l'admin ouvre une session.
- La page Réglages efface les commentaires, l'ordre ou les clés inconnues de `warden.yaml`, ou écrit un secret dans un log.
- Un secret (secret OIDC, token ntfy/Gotify, secret du webhook, URL de webhook Discord) est renvoyé en clair par l'API ou apparaît dans le journal.

## 2. Contraintes et existant

- Go + Vue 3, un seul binaire ; SQLite (migrations goose, dernière : `00007_mods.sql`) ; Docker via le socket ; image `itzg/minecraft-server`.
- **RCON** : les commandes passent par `rcon-cli` dans le conteneur (`Engine.Exec`), comme la console et la carte Vitals. `list` est déjà lu (`ParseList`, `internal/servers/players.go`) : pseudos connectés, rafraîchis par la carte Vitals (~2 s, seulement quand quelqu'un regarde, collecte partagée).
- **Onglet Joueurs** (`web/src/views/PlayersSection.vue`, J2) : listes whitelist, ops, bans, bans IP, avec ajout / retrait.
- **Journal des événements** (table `events`, J3) : `crash`, `gave_up`, `image_failed`, `backup_done`, `backup_failed`, `restore_done`, `restore_failed`, `version_changed`, `version_failed`, `version_rolled_back`, `autostart`, `stopped_ingame`, `lag`, `log_error`, `crash_report`, `slow_start`… Rétention 30 jours, purge automatique. L'audit (« Tes actions ») est séparé.
- **Détection dans les logs** (J3) : un suivi continu des logs de chaque serveur qui tourne (`logwatch.go`) ; c'est là que les motifs d'alerte s'accrochent.
- **Planification** : `robfig/cron/v3` et un éditeur de planning (`ScheduleEditor.vue` : désactivé, toutes les 6 h, chaque nuit à…, chaque semaine, cron avancé), heure locale de la machine ; utilisés par les sauvegardes (`internal/servers/schedule.go`).
- **Auth** (`internal/auth`) : un seul admin, argon2id, sessions en base (30 jours, cookie), limitation des essais.
- **Config** (`internal/config`) : `warden.yaml` chargé au démarrage (défauts < fichier < `WARDEN_*`), créé depuis `warden.example.yaml`. Les clés `oidc` (`enabled`, `issuer`, `client_id`, `client_secret`, `allowed_subject`) et `discord.webhook_url` existent, inutilisées. **Pas encore** de réécriture du fichier ni de rechargement à chaud : J5 les construit (spec §2.5).
- La page `/settings` affiche aujourd'hui « bientôt (J5) » (`ComingSoonView`).
- L'utilisateur accède à Warden derrière un reverse proxy HTTPS (adresse publique stable) : l'adresse de retour OIDC et les liens des notifications s'en servent (`server.public_url`).
- Tout le texte visible en français et en anglais (i18n) ; écrans conçus avec l'utilisateur via impeccable, sur de vraies captures.

## 3. Décisions

### 3.1 Actions joueurs (priorité)
- **Où :** une section « En ligne » en tête de l'onglet Joueurs, au-dessus des listes. Un pseudo de la carte Vitals est un lien vers cette section (le joueur visé mis en évidence).
- **Chaque joueur connecté :** une pastille avec l'initiale colorée du pseudo (couleur stable dérivée du pseudo), le pseudo, et ses infos : mode de jeu, dimension, position (x y z arrondis), santé.
- **Infos** lues par RCON (`data get entity <pseudo> playerGameType`, `Dimension`, `Pos`, `Health`) seulement quand l'onglet est ouvert, rafraîchies au rythme de la carte Vitals, rien ne tourne quand personne ne regarde. Une valeur illisible s'affiche « n/d » (serveur moddé ou plugin qui change la sortie). *(appel du builder : une collecte par serveur regardé, partagée, comme Vitals)*
- **Actions :**
  - **Message privé** : champ texte → `tell <pseudo> <message>`.
  - **Mode de jeu** : survie, créatif, aventure, spectateur → `gamemode <mode> <pseudo>`.
  - **Téléporter** vers un autre joueur connecté (liste) → `tp <pseudo> <cible>`.
  - **Op / retirer op** → `op` / `deop` (l'état vient de `ops.json`).
  - **Whitelist** : ajouter → `whitelist add` (l'état vient de `whitelist.json`).
  - **Kick** et **ban** : confirmation dans la ligne (pas de fenêtre), avec une **raison facultative** que le joueur voit → `kick <pseudo> [raison]`, `ban <pseudo> [raison]`.
- **Sécurité :** un pseudo n'est accepté que s'il est dans la dernière lecture de `list` ET correspond à `^[A-Za-z0-9_]{1,16}$` ; les textes libres (message, raison) sont refusés s'ils contiennent un saut de ligne ou un caractère de contrôle, et limités en longueur (256). La commande est passée en un seul argument à `rcon-cli`, comme la console. *(appel du builder : longueur 256)*
- Le serveur doit être en ligne ; sinon les actions sont désactivées avec la raison.
- Chaque action va dans l'audit (« Tes actions »), avec le pseudo et l'action (pas le texte du message privé). *(appel du builder : le contenu d'un message privé n'est pas journalisé)*

### 3.2 Notifications
- **Destinations** : une liste globale dans `warden.yaml`, chacune avec un **type** (`discord`, `ntfy`, `gotify`, `webhook`), un **nom**, ses paramètres et ses **événements cochés**.
  - Discord : URL du webhook (secrète). Message en embed : nom du serveur, ce qui s'est passé, cause / détail, lien vers la page du serveur (`public_url`).
  - ntfy : URL du serveur + topic, token facultatif (secret). Titre, message, priorité selon la gravité, lien cliquable.
  - Gotify : URL + token d'application (secret). Titre, message, priorité, lien.
  - Webhook : URL, **secret facultatif** ; `POST` d'un JSON documenté et stable (`version`, `event`, `serverId`, `serverName`, `title`, `message`, `severity`, `at`, `url`, `details`), en-tête `X-Warden-Signature: sha256=<HMAC-SHA256 du corps>` quand un secret est réglé. Le format est décrit dans la doc du dépôt.
- **Événements notifiables** (chacun cochable par destination) et **défauts** (« les problèmes seulement ») :
  - cochés par défaut : crash (avec relance), abandon après 3 essais, échec de l'image, sauvegarde ratée, restauration ratée, changement de version raté, motif d'alerte détecté ;
  - décochés par défaut : serveur démarré, serveur arrêté, sauvegarde réussie, lag répété, erreur détectée dans les logs, tâche planifiée ratée.
- **Correspondance événements du journal → catégories notifiables** *(appel du builder)* :
  - crash : `crash` ; abandon : `gave_up` ; échec de l'image : `image_failed` ;
  - sauvegarde ratée : `backup_failed` ; réussie : `backup_done` ; restauration ratée : `restore_failed` ;
  - changement de version raté : `version_failed` ; motif : `log_pattern` (nouveau) ;
  - démarré : `autostart` et le redémarrage d'une tâche ; arrêté : `stopped_ingame` ;
  - lag : `lag` ; erreur dans les logs : `log_error`, `crash_report` ; tâche ratée : `task_failed` (nouveau).
  - Les autres événements (`restore_done`, `version_changed`, `slow_start`, `task_done`, `notify_failed`…) ne sont pas notifiables en J5.
- Pas de mention (`@here`, `@everyone`) dans les messages Discord. *(appel du builder)*
- **« Démarré / arrêté »** ne concerne que ce qui arrive **sans l'admin** : démarrage automatique (réconciliation), arrêt fait en jeu (`/stop`), redémarrage par une tâche planifiée. Les boutons cliqués par l'admin ne notifient jamais.
- **Envoi sans perte (choix A de l'utilisateur) :** les notifications partent du journal des événements (table `events`, déjà durable). Un expéditeur garde, par destination, l'identifiant du dernier événement traité ; il relit les événements suivants, envoie ceux que la destination a cochés, et n'avance qu'après un envoi réussi ou abandonné. Échec : nouvel essai avec attente croissante pendant ~1 h, puis abandon noté au journal (un événement `notify_failed`, lui-même jamais notifié). Au démarrage, Warden reprend où il en était ; une destination ajoutée commence à partir de « maintenant » (pas d'historique envoyé). Une destination en panne ne bloque pas les autres ni les serveurs. *(appel du builder : délais et durée des essais)*
- **Bouton « Envoyer un test »** par destination, qui dit le résultat (code HTTP ou erreur) en clair.
- Les secrets ne sortent jamais de l'API en clair (masqués, « laisser vide pour ne pas changer ») et ne sont jamais journalisés.

### 3.3 Alertes sur motif
- Dans l'onglet **Logs** du serveur, un bloc « Alertes » : une liste de motifs (regex Go, validés à l'enregistrement, avec un nom facultatif).
- Chaque ligne de log d'un serveur qui tourne est comparée aux motifs (dans le suivi des logs existant). Une correspondance crée un événement `log_pattern` (nom du motif, ligne trouvée, tronquée) ; il est notifié comme les autres.
- **Anti-spam :** un même motif ne crée qu'un événement toutes les 5 minutes par serveur ; les correspondances entre-temps sont comptées dans le suivant (« et 12 autres fois »). *(appel du builder : le compteur)*
- Les lignes RCON masquées dans la console ne déclenchent rien. Limites : 20 motifs par serveur, 200 caractères par motif. *(appel du builder)*
- Stockés en base, par serveur.

### 3.4 Tâches planifiées
- Dans **Configuration › Warden** du serveur, un bloc « Tâches planifiées » : liste, ajout, modification, activation / désactivation, suppression.
- **Actions :** redémarrer, ou lancer une commande (texte libre, une ligne, comme la console).
- **Quand :** le même éditeur que le planning des sauvegardes (presets + cron avancé), heure locale de la machine.
- **Avertissements avant un redémarrage :** délais et texte réglables par tâche ; valeur proposée : 5 min, 1 min, 10 s, texte « Redémarrage du serveur dans {délai} » (traduit dans la langue de l'interface au moment de créer la tâche, modifiable). Envoyés par `say`. Le redémarrage a lieu même si des joueurs sont connectés.
- Une tâche dont l'heure arrive sur un serveur **arrêté** (ou en cours d'opération) est **sautée** et notée au journal ; un redémarrage planifié ne démarre pas un serveur arrêté.
- **Pas de rattrapage** d'un créneau manqué pendant que Warden était éteint.
- Chaque exécution crée un événement (`task_done` / `task_failed`, avec la sortie de la commande tronquée). Un redémarrage par tâche compte comme « non fait par l'admin » pour les notifications démarré / arrêté.
- Stockées en base, par serveur ; supprimées avec le serveur.

### 3.5 SSO OIDC
- `github.com/coreos/go-oidc/v3` + `golang.org/x/oauth2`, flux code avec **PKCE**, `state` et `nonce` dans un cookie court et signé ; découverte depuis l'`issuer`.
- **Réglages** (page Réglages et `warden.yaml`) : activé, issuer, client ID, secret, **nom affiché** (défaut « Pocket ID »). La page montre l'**adresse de retour** à copier dans Pocket ID (`<public_url>/api/auth/oidc/callback`).
- **Lier le compte :** connecté par mot de passe, l'admin clique « Lier mon compte <nom> » dans Réglages ; aller-retour chez le fournisseur ; Warden enregistre le `sub` (et l'issuer) du compte. « Délier » le retire. Seul ce `sub` de cet issuer ouvre une session ; tout autre compte est refusé avec un message clair et une ligne d'audit. *(La clé `oidc.allowed_subject` de `warden.yaml` reste lue si elle est remplie, pour qui préfère la saisie ; la liaison par bouton est stockée en base.)*
- **Page de connexion** quand le SSO est activé et lié : bouton principal « Se connecter avec <nom> », le formulaire mot de passe reste visible dessous (secours).
- Session identique à celle du mot de passe (30 jours). La connexion SSO passe par la même limitation des essais.
- Fournisseur injoignable ou mal réglé : message clair sur la page de connexion, le mot de passe reste utilisable.

### 3.6 Page Réglages
- Remplace « bientôt (J5) ». Sections : **Connexion (SSO)**, **Notifications** (destinations, événements, test), **Général** (adresse publique, plage de ports, mémoire par défaut par type, rétention du journal).
- **Écrit `warden.yaml`** via l'API `Node` de `yaml.v3` : commentaires, ordre et clés inconnues conservés ; écriture atomique (fichier temporaire puis `rename`), `0600`.
- Une valeur forcée par une variable d'environnement `WARDEN_*` s'affiche **verrouillée** (non modifiable, avec la variable qui la force).
- **Rechargement à chaud** (fsnotify) : une modification faite au terminal est appliquée sans redémarrage quand c'est possible (SSO, notifications, rétention, ports, mémoire par défaut), sinon l'interface dit « redémarrage de Warden requis » ; un YAML invalide est refusé avec la ligne fautive, la config précédente reste active.

### 3.7 Interface (à valider au point de design)
- Conçue avec l'utilisateur via impeccable, sur de vraies captures (téléphone + bureau, clair + sombre), puis DESIGN.md mis à jour — comme J3 et J4.
- Écrans : section « En ligne » de l'onglet Joueurs (avec confirmations kick / ban), bloc Alertes de l'onglet Logs, bloc Tâches planifiées de Configuration › Warden, page Réglages (3 sections), page de connexion avec SSO.

### 3.8 Tests
- Unitaires : construction et échappement des commandes joueurs (pseudos refusés, sauts de ligne refusés), lecture des sorties `data get`, sélection des événements par destination, curseur d'envoi (rien de perdu, pas de doublon, reprise après redémarrage), signature HMAC, anti-spam des motifs, tâches sautées sur serveur arrêté, réécriture de `warden.yaml` (commentaires conservés), valeurs verrouillées, refus d'un autre `sub`.
- Intégration sur vrai Docker : actions joueurs sur un vrai serveur (un joueur simulé n'existe pas : vérifier au moins les commandes acceptées par le serveur, et les infos sur un serveur sans joueur → erreur claire) ; **vrai Pocket ID dans Docker** : configuration, liaison, connexion, refus d'un autre compte ; notifications contre un faux serveur HTTP local (Discord, ntfy, Gotify, webhook), dont une panne puis reprise ; tâche de redémarrage avec avertissements.
- E2E : connexion via Pocket ID ; un crash provoqué arrive sur le faux Discord (critère de fin).

## 4. Laissé au builder
- Schéma exact des tables (motifs, tâches, liaison SSO, curseurs d'envoi), noms des routes API, découpage des paquets (`internal/notify`, `internal/oidc` ou dans `internal/auth`).
- Texte exact des messages de notification (FR/EN : langue réglée dans Réglages, défaut français). *(appel du builder : une langue des notifications dans Réglages)*
- Détail de la couleur des initiales, rythme exact de rafraîchissement des infos joueurs.

### Points réglés à la relecture *(appels du builder)*
- **Ancienne clé `discord.webhook_url`** : retirée du modèle `warden.example.yaml` au profit de `notifications.destinations`. Si un fichier existant la remplit, Warden la lit comme une destination Discord nommée « Discord » avec les événements par défaut, et la page Réglages la réécrit dans la nouvelle forme au premier enregistrement.
- **Variables d'environnement** : les réglages simples (SSO, adresse publique, ports, mémoire, rétention) restent forçables par `WARDEN_*` et s'affichent verrouillés. La liste des destinations ne l'est pas : elle se règle dans `warden.yaml` ou la page.
- **`oidc.allowed_subject` et la liaison par bouton** : si `allowed_subject` est rempli dans `warden.yaml` (ou forcé par l'environnement), il fait foi. La page le montre alors verrouillé, sans bouton « Lier ». Sinon, c'est la liaison en base qui compte.
- **Adresse publique vide** : le SSO ne peut pas être activé, et la page dit pourquoi. Les liens des notifications sont alors omis.
- **Joueur parti entre deux lectures** : l'action renvoie le message de Minecraft (« No player was found »), présenté en clair. Rien n'est inscrit à l'audit.
- **Redémarrage planifié qui échoue** (le serveur ne revient pas) : événement `task_failed`. La surveillance des crashs de J3 s'applique ensuite normalement.

## 5. Écarts avec `docs/spec.md`
- §3.12 : en plus de Discord, ntfy, Gotify et un webhook JSON signé ; plusieurs destinations avec leurs événements. « MAJ de mod disponible » repoussé à « mods dans Warden ».
- §3.10 : l'action « sauvegarde » retirée des tâches (planning des sauvegardes existant) ; avertissements réglables ; pas de rattrapage.
- §3.11 : en plus, mode de jeu, téléporter vers un joueur, infos du joueur ; kick / ban avec raison facultative.
- §3.1 : liaison du compte par bouton (en plus de la saisie dans `warden.yaml`) ; nom affiché réglable.
- `docs/spec.md` est mis à jour en fin de J5 pour refléter ces décisions.

## 6. Approches considérées
- **Envoi des notifications** — A : lire le journal des événements avec un curseur par destination (rien de perdu, pas de doublon, reprise après redémarrage) ; B : envoi direct au moment de l'événement (plus simple, perd la notification si l'envoi échoue au mauvais moment). **Choisi : A** (utilisateur, après un exemple concret : crash à 3 h pendant une panne de Discord).
- **Stockage** — A : réglages de Warden (SSO, destinations et leurs secrets) dans `warden.yaml`, données des serveurs (tâches, motifs, liaison SSO, curseurs) en base ; B : tout en base (plus simple pour la page, mais on ne règle plus Warden au terminal, contraire au spec §2.5). **Choisi : A** (utilisateur).
- **Livraison** — une branche et une PR J5, dans l'ordre actions joueurs → notifications (+ motifs) → tâches → SSO + Réglages ; ou deux PR. **Choisi : une branche** (utilisateur).
- **Accès SSO** — OIDC dans Warden (choisi, conforme au spec) plutôt que la confiance à un en-tête d'un proxy d'authentification (Tinyauth) : l'utilisateur passe par un reverse proxy HTTPS simple.
