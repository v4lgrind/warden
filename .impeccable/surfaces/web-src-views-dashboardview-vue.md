---
version: 1
slug: "web-src-views-dashboardview-vue"
primary_target: "web/src/views/DashboardView.vue"
related_targets: ["web/src/views/ServerView.vue"]
---

# Surface: Warden app shell — dashboard + server overview

**Mode:** Operate. **Scope:** the servers dashboard (`/`) and the server overview page (`/servers/:id`). Every other screen inherits this world.

**Audience and job:** the single admin, either at the desk (configuration sessions) or on a phone (quick fixes). The job is to know within two seconds whether every server is healthy, then act in one tap: restart, open the logs, or type a command. Later readers include homelabbers discovering the open-source project, who arrive without any context.

**States that must jump out:** crash or error, and online with its player count. Transitions (starting, stopping, backup) and update badges are secondary.

**Constraints:**
- FR + EN complete, so layouts must survive longer English and French strings
- simple responsive: designed for desktop first, fully usable on a phone
- no Mojang assets
- the user rejected four looks: Minecraft kitsch, cold cloud console, generic admin template, too dense / too technical

**Chosen sketch:** `.impeccable/mocks/decision/challenger-warm.html`
**Craft bar:** `.impeccable/reference/warm-board.png`, `.impeccable/reference/warm-hero.png`

## Direction contract

THESIS: A server panel that talks like a person. It refuses the category default of a dark sidebar, KPI tiles and gauges everywhere. Health is a sentence, and the only bright colour on screen is always something you can press.

OWN-WORLD:
- warm grey ground `#F1EEE9`, white cards with 22px radii, ink `#22201C`
- one saturated action orange `#E4572E`, used only on pressable things
- state colours: green (online), amber (transition), brick (crash), each used only as pills and short sentences
- a rounded humanist sans, pill-shaped segmented nav, generous padding, no gradients, no shadows beyond a 1px ground line

STORY: The admin opens Warden and reads one sentence: how many players are on, and whether anything needs them. A crash sits first, explained in plain words with its fix beside it. They press the orange button and the server comes back.

FIRST VIEWPORT:
- top bar: wordmark, pill nav (Serveurs / Sauvegardes / Journal / Réglages), orange « Créer un serveur »
- a greeting headline with the plain-language health summary below it
- a full-width alert card when something is wrong: icon, cause in words, « Voir ce qui s'est passé » plus orange « Redémarrer »
- then a 4-column grid of server cards: state pill, name, type and port, players as the large number, memory bar, one sentence of health
- on a phone: a single column; the pill nav on its own row under the top bar (scrolls away), and a compact orange « + Créer » beside the greeting

Signature move: **the spoken status line**. Every server card and the dashboard headline state health as a sentence that is generated from live data (« fluide (19,9 TPS) », « Encore une minute environ », « On a déjà réessayé 2 fois »), and the next action sits beside it.

FORM: challenger digital-design-canon-warm-consumer-app-surface (competitive, chosen by the user over the assigned direction), seed:1f34384839ebd4e4

FINISH: unreviewed and undocumented is unfinished; this build ends with the finish review, the verdict, DESIGN.md, and every shipping raster carrying its provenance

## Unresolved
- Dark theme: not decided. The phone-at-night scene may call for it later.
- Server page layout (tabs vs sections) is decided during the build, in this world.
