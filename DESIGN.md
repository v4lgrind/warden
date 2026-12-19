---
name: Warden
description: A warm, plain-spoken panel for running Minecraft Java servers, where health is a sentence and orange means press.
colors:
  action: "#c8461f"
  action-hover: "#b03d1a"
  action-press: "#9a3516"
  action-ring: "rgb(200 70 31 / 0.35)"
  ground: "#f1eee9"
  surface: "#ffffff"
  surface-sunk: "#e9e4dc"
  surface-sunk-hover: "#dfd8cd"
  meter-track: "#eee9e2"
  line: "#e4dfd7"
  line-strong: "#d6cfc4"
  ink: "#22201c"
  ink-2: "#66615a"
  on-ink: "#ffffff"
  on-action: "#ffffff"
  on-bad: "#ffffff"
  placeholder: "#7a746c"
  disabled-ink: "#a39d94"
  ok: "#276b43"
  ok-tint: "#e2f1e8"
  warn: "#946012"
  warn-tint: "#f7ecd9"
  bad: "#b23a2e"
  bad-tint: "#f6e1dd"
  idle: "#66615a"
  idle-tint: "#ece9e4"
typography:
  display:
    fontFamily: "Nunito Sans Variable, system-ui, sans-serif"
    fontSize: "2rem"
    fontWeight: 800
    lineHeight: 1.2
    letterSpacing: "-0.015em"
  numeral:
    fontFamily: "Nunito Sans Variable, system-ui, sans-serif"
    fontSize: "2.5rem"
    fontWeight: 800
    lineHeight: 1
    letterSpacing: "-0.02em"
    fontFeature: "\"tnum\""
  title:
    fontFamily: "Nunito Sans Variable, system-ui, sans-serif"
    fontSize: "1.3125rem"
    fontWeight: 800
    lineHeight: 1.2
  subtitle:
    fontFamily: "Nunito Sans Variable, system-ui, sans-serif"
    fontSize: "1.0625rem"
    fontWeight: 800
    lineHeight: 1.2
  status:
    fontFamily: "Nunito Sans Variable, system-ui, sans-serif"
    fontSize: "0.9375rem"
    fontWeight: 700
    lineHeight: 1.5
  body:
    fontFamily: "Nunito Sans Variable, system-ui, sans-serif"
    fontSize: "0.9375rem"
    fontWeight: 400
    lineHeight: 1.5
    fontFeature: "\"tnum\""
  meta:
    fontFamily: "Nunito Sans Variable, system-ui, sans-serif"
    fontSize: "0.875rem"
    fontWeight: 400
    lineHeight: 1.5
  label:
    fontFamily: "Nunito Sans Variable, system-ui, sans-serif"
    fontSize: "0.8125rem"
    fontWeight: 700
    lineHeight: 1.5
  mono:
    fontFamily: "ui-monospace, SFMono-Regular, Menlo, monospace"
    fontSize: "0.875rem"
    fontWeight: 500
    lineHeight: 1.7
rounded:
  card: "22px"
  control: "14px"
  pill: "999px"
spacing:
  s-1: "4px"
  s-2: "8px"
  s-3: "12px"
  s-4: "16px"
  s-5: "20px"
  s-6: "24px"
  s-8: "32px"
  s-10: "40px"
  s-12: "48px"
components:
  button-primary:
    backgroundColor: "{colors.action}"
    textColor: "{colors.surface}"
    typography: "{typography.status}"
    rounded: "{rounded.control}"
    padding: "0 20px"
    height: "44px"
  button-primary-hover:
    backgroundColor: "{colors.action-hover}"
  button-primary-active:
    backgroundColor: "{colors.action-press}"
  button-secondary:
    backgroundColor: "{colors.surface-sunk}"
    textColor: "{colors.ink}"
    typography: "{typography.status}"
    rounded: "{rounded.control}"
    padding: "0 20px"
    height: "44px"
  card:
    backgroundColor: "{colors.surface}"
    textColor: "{colors.ink}"
    rounded: "{rounded.card}"
    padding: "24px"
  alert-card:
    backgroundColor: "{colors.surface}"
    rounded: "{rounded.card}"
    padding: "20px 24px"
  alert-icon:
    backgroundColor: "{colors.bad-tint}"
    textColor: "{colors.bad}"
    rounded: "{rounded.control}"
    size: "48px"
  state-pill-online:
    backgroundColor: "{colors.ok-tint}"
    textColor: "{colors.ok}"
    typography: "{typography.label}"
    rounded: "{rounded.pill}"
    padding: "4px 11px 4px 9px"
  state-pill-transition:
    backgroundColor: "{colors.warn-tint}"
    textColor: "{colors.warn}"
    typography: "{typography.label}"
    rounded: "{rounded.pill}"
    padding: "4px 11px 4px 9px"
  state-pill-crashed:
    backgroundColor: "{colors.bad-tint}"
    textColor: "{colors.bad}"
    typography: "{typography.label}"
    rounded: "{rounded.pill}"
    padding: "4px 11px 4px 9px"
  state-pill-stopped:
    backgroundColor: "{colors.idle-tint}"
    textColor: "{colors.idle}"
    typography: "{typography.label}"
    rounded: "{rounded.pill}"
    padding: "4px 11px 4px 9px"
  pill-nav:
    backgroundColor: "{colors.surface}"
    rounded: "{rounded.pill}"
    padding: "5px"
  pill-nav-item:
    textColor: "{colors.ink-2}"
    typography: "{typography.status}"
    rounded: "{rounded.pill}"
    padding: "8px 16px"
  pill-nav-item-active:
    backgroundColor: "{colors.ink}"
    textColor: "{colors.surface}"
  input-console:
    backgroundColor: "{colors.surface}"
    textColor: "{colors.ink}"
    typography: "{typography.mono}"
    rounded: "{rounded.control}"
    padding: "0 16px"
    height: "44px"
---

# Design System: Warden

## Overview

**Creative North Star: "The Panel That Talks"**

Warden is a server panel that speaks like a person. It turns away from the category default of a dark sidebar, KPI tiles and gauges, and instead puts warm white cards on a warm grey ground, a rounded humanist sans, and sentences. The first thing on every surface is a plain-language statement of health ("9 players online. One server needs you."), and the action that answers it sits right beside it.

The world is calm by construction. Neutrals are warm and low-chroma; the state colours (green, amber, brick) appear only inside pills, meters, the crash icon tile and short sentences; and one saturated orange is reserved for things you can press. Depth is almost absent: a 1px ground line under each card, nothing more. Density is generous (24px card padding, 20px gaps) because the admin needs to read state in two seconds, not scan a wall of numbers.

Phone use is first-class: the same cards collapse to one column, the pill nav takes its own row under the top bar and scrolls away with the page (a phone browser already has its own bottom bar, so Warden adds none), and a server's actions pin to a thumb rail at the bottom of the screen.

**Key Characteristics:**
- Warm grey ground, white 22px-radius cards, near-black warm ink.
- One saturated colour (action orange), only on pressable things.
- Health as a generated sentence, never as a gauge.
- One large numeral per card (players or startup percent); everything else is text.
- Flat: a 1px ground line is the only shadow.
- Pill geometry for nav, tabs, locale switch and state.
- Lucide line icons, never emoji or glyph characters.

## Colors

A warm, near-neutral palette with one loud orange and three quiet state voices.

### Primary
- **Ember Orange** (action): the primary button, the caret, the text-selection tint and the focus ring (at 35% alpha). Darkened from the original sketch so white button text clears 4.5:1 (about 4.8:1). Hover deepens to Banked Ember (action-hover), press to Charred Ember (action-press).

### Secondary (state voices)
- **Fern Green** (ok, on ok-tint): online.
- **Ochre** (warn, on warn-tint): starting and stopping, plus the startup progress meter.
- **Brick** (bad, on bad-tint): crashed, high memory (90%+) on the memory meter, error lines in the console, and the crash icon tile.
- **Ash** (idle, on idle-tint): stopped. Shares its value with ink-2 on purpose: a stopped server reads as quiet text, not as a colour.

### Neutral
- **Warm Linen** (ground): the page background, the console log well, nav-item hover fill, disabled input fill.
- **Paper White** (surface): every card, the pill nav, the save bar.
- **Oat** (surface-sunk): secondary buttons, disabled buttons, the demo banner.
- **Seam** (line): the 1px ground line under cards, the console input border.
- **Strong Seam** (line-strong): the 1px hover ring on cards.
- **Charcoal Ink** (ink): text, the active pill in nav/tabs/locale, and the memory meter fill.
- **Driftwood** (ink-2): secondary text (subtitles, meta, inactive nav, the greeting's summary line).

### Named Rules
**The Press-Only Orange Rule.** Ember Orange appears only on something you can press, or on interaction affordances (focus ring, caret, selection). Never on a heading, an icon, a border, a chart or a decorative accent. If the orange element does nothing on click, it is wrong.

**The Quiet State Rule.** State colours live only in state pills, meter fills, the crash icon tile, console error lines and the sentences they colour. They are never used as card backgrounds, borders or large fills.

**The Ink-Is-Active Rule.** The selected item in any pill group (nav, section tabs, locale, theme) is an ink pill with `on-ink` text, never orange. Selection is not an action.

### Dark theme
The same warm world at night. Components never pick colours per theme. They read tokens. `:root[data-theme='dark']` in `web/src/styles/tokens.css` overrides the values, and anything not overridden is inherited.

- **Choice:** Auto (the default, follows `prefers-color-scheme` live), Light or Dark, set from the theme switch in the top bar. The choice is stored in `localStorage['warden.theme']`.
- **First paint:** an inline script in `index.html` applies the stored or system theme before the app loads, so the page never flashes light.
- **Grounds:** Umber Night ground `#1a1816`, surface `#24211e`, surface-sunk `#2f2b27`, line `#34302b`. Cards separate from the ground by tone. The 1px ground line stays, quieter.
- **Ink inverts:** ink `#f1eee9`, ink-2 `#b3aca2`. Active pills become a light ink pill with dark `on-ink` text (`#1a1816`).
- **Orange unchanged:** Ember Orange keeps `#c8461f` with white text. Hover brightens to `#d9532a` instead of darkening, and the focus ring is a lighter orange at 50%.
- **State voices brighten** on deep tints: ok `#7fd1a0` / `#1e3528`, warn `#e8b562` / `#3a2d16`, bad `#f2917f` / `#44231d`, idle `#b3aca2` / `#312d29`.
- **Contrast:** every text/background pair is AA (4.5:1), enforced for both themes by `web/src/styles/tokens.spec.ts`.

## Typography

**Display Font:** Nunito Sans Variable (with system-ui, sans-serif)
**Body Font:** Nunito Sans Variable
**Label/Mono Font:** ui-monospace, SFMono-Regular, Menlo, monospace (console only)

**Character:** One rounded humanist family doing everything, from heavy 800 headings to 400 body, so the panel reads as friendly speech rather than instrumentation. Tabular numerals are on globally, so player counts and ports never jitter.

### Hierarchy
- **Display** (800, 32px, 1.2, -0.015em; 26px under 720px): the dashboard greeting and the server name on the server page. One per page.
- **Numeral** (800, 40px, line-height 1, -0.02em): the single big number on a server card or the vitals card: players online, or startup percent. Followed inline by its unit sentence in 15px/600 Driftwood ("of 20 players").
- **Title** (800, 21px): server card names, section headings such as Console.
- **Subtitle** (800, 17px): the alert card title ("'Modded — Create' crashed 1 hour ago").
- **Status** (700, 15px; 17px in the server header): the spoken status line, and button and nav labels.
- **Body** (400, 15px, 1.5): running text, the crash cause on the alert card.
- **Meta** (400, 14px, Driftwood): type, version and port subtitles, memory and CPU readouts.
- **Label** (700, 13px): state pill text, locale switch.
- **Mono** (500, 14px, 1.7): console lines and the command input only.

### Named Rules
**The One Number Rule.** A card carries at most one Numeral. Every other value (memory, CPU, TPS, port) is written into a sentence or a Meta line.

**The Sentence Weight Rule.** The spoken status line is set in bold (700) ink; the stopped state drops it to 600 Driftwood so idle servers recede.

## Layout

Content sits in a centred column capped at 1320px with 48px side padding (20px under 720px). Vertical rhythm on the dashboard and server page is a single 20px gap between stacked blocks: greeting, alert cards, grid. The spacing scale is 4/8/12/16/20/24/32/40/48px.

The server grid is `auto-fill` with a 260px minimum column, which yields four columns at desktop width and one column under 720px. Cards in a row stretch to equal height; a card's own button anchors to its bottom.

Two breakpoints carry the responsive behaviour: under 900px the alert card and crashed header wrap (actions go full width, buttons split the row equally) and the vitals card stacks; under 720px the top bar's nav and create button hide, the pill nav moves to its own row under the top bar (not sticky), the dashboard greeting gets a compact « + Créer » button, and the server page's actions move to a fixed thumb rail at the bottom (plus safe area). Pages with a fixed rail or save bar reserve bottom padding for it; no other page has anything fixed at the bottom. Under 360px the pills show icons only, labels kept for screen readers.

## Elevation & Depth

The system is flat. Cards are separated from the ground by tone (white on warm linen) and a single 1px ground line beneath them. Hover is a 1px ring, not a lift. The only translucency is the mobile thumb rail: Warm Linen at 94% with an 8px backdrop blur, so the actions stay legible over scrolling content.

### Shadow Vocabulary
- **Ground line** (`box-shadow: 0 1px 0 var(--line)`): every card, the pill nav, the section tabs, the locale switch.
- **Hover ring** (`box-shadow: 0 1px 0 var(--line), 0 0 0 1px var(--line-strong)`): interactive cards on hover.

### Named Rules
**The Ground Line Rule.** No blur shadows, no offsets beyond 1px, no gradients. If a surface needs more separation, change its tone, not its elevation.

## Shapes

Three radii and nothing else: 22px for cards (soft, generous), 14px for controls (buttons, inputs, the console log well, icon tiles) and full pills for nav, tabs, locale switch, state pills and meters. The create button on the phone is a 52px circle. Borders are rare: only the console input carries a 1px Seam stroke; everything else separates by tone.

## Components

### Buttons
Soft, chunky and decisive.
- **Shape:** 14px radius, 44px minimum height, 20px horizontal padding, 700 15px label, optional 18px Lucide icon with an 8px gap.
- **Primary:** Ember Orange with white text. One per decision; it sits rightmost in an action group.
- **Secondary:** Oat with ink text; hover darkens the fill slightly.
- **Danger:** Brick with `on-bad` text (white in light, umber in dark), only for an irreversible action, and only after the user has retyped the target's name. It is never orange: destruction is not the page's main action.
- **Hover / Active:** background shifts over 150ms on the shared ease-out curve; press scales to 0.97.
- **Disabled:** loses colour entirely: Oat fill, muted text, not-allowed cursor. An orange button is never shown disabled.
- **Loading:** a spinning Lucide loader precedes the label, the button disables and sets aria-busy.

### State Pill
- **Style:** full pill, tint background, state-colour text, 13px/700 label preceded by a 7px dot in the text colour.
- **State:** online (green), starting/stopping (ochre, dot pulses at 1.2s), crashed (brick), stopped (ash).

### Cards / Containers
- **Corner Style:** 22px.
- **Background:** Paper White on Warm Linen.
- **Shadow Strategy:** Ground line at rest, Hover ring on hover (see Elevation & Depth).
- **Border:** none.
- **Internal Padding:** 24px (20px x 24px on the alert card; 24px x 32px on the server header and vitals card).
- **Server card:** pill, name (Title), Meta subtitle, the one Numeral, memory or startup meter (8px pill track), the spoken status line, and for stopped servers a secondary Start button pinned to the bottom. The whole card is a stretched link; the focus ring follows the card's radius.

### Inputs / Fields
- **Form field (`TextField`):** 700 14px label above, a 44px input with a 14px radius and a 1px Strong Seam border, then one line under it: a Driftwood hint, or a brick 700 error that replaces the hint and sets `aria-invalid`. Errors come from API codes translated through `errors.*` and land under the field the API names.
- **Select and checkbox:** same height and radius as text inputs; checkboxes use the orange accent colour (an affordance, so the Press-Only rule holds).
- **Console prompt:** monospace text, Seam border.
- **Focus:** border turns Ember Orange plus the 3px orange focus ring.
- **Disabled:** Warm Linen fill, not-allowed cursor.
- **Switch:** a 52×30px pill for booleans (`role="switch"`, `aria-checked`): Warm Linen track when off, ink track when on, a white thumb that slides 22px. On is ink, not orange: a switch shows a state (Ink-Is-Active), it is not a button.

### Navigation
- **Pill nav (desktop):** a white pill track (5px inset, ground line) holding 700 15px labels in Driftwood; hover fills Warm Linen, the current page is an ink pill with white text. The server page's section tabs reuse the same treatment and scroll horizontally on narrow screens.
- **Locale switch:** a smaller pill track with FR / EN, same ink-pill selection.
- **Phone pill nav (under 720px):** the desktop pill nav on its own full-width row under the top bar, scrolling with the page; four equal pills, 14px/700 labels; under 360px Lucide icons (18px) replace the labels, which stay for screen readers.
- **Sub-tabs:** inside a section (Configuration: Server · Paper · Files), a smaller pill track (36px items, 14px/700 labels) with the same ink-pill selection. Paper only appears for Paper servers.
- **Back link:** an arrow icon and the parent's name in 700 Driftwood, ink on hover.

### Spoken Status Line (signature)
Health is always a sentence generated from a domain Phrase key plus live parameters, translated through the locale ("Running smoothly (19.9 TPS)", "About a minute left", "Crashed. We already retried 2 of 3 times."). It appears on every server card, in the server header, and as the dashboard greeting's summary line. It is never replaced by a gauge, colour chip or bare number; the next action sits beside it.

### Crash Alert
The one loud component, used in two places with the same anatomy: a 48px (56px in the server header) 14px-radius icon tile in brick on brick tint carrying a Lucide triangle-alert, a heavy title naming the server and when it crashed, the cause in plain words in ink, the spoken status line in Driftwood, then a secondary "See what happened" and a primary "Restart". On the dashboard it sits full width above the grid, one per crashed server, and crashed servers leave the grid. On the server page it becomes the header itself.

### Access Card (setup, login)
A 420px white card centred on Warm Linen, with no navigation: the wordmark, a Display heading that says what this step is ("Welcome to Warden", "Sign in"), one Driftwood sentence on why, the fields, a full-width orange submit and, for a whole-form error, a brick line above the button. The theme and locale switches float top right, because a stranger may land here first. When single sign-on is offered, the card opens with a full-width orange pill "Sign in with <name>" (Pocket ID by default), then a Driftwood "or with the password" between two Seam rules, and the password submit turns secondary: one orange action per card. A refused provider account comes back as the whole-form brick line.

### Create Form
A single 680px white card. It opens with the starting point as a segmented control: "Empty server" (default) or "From a modpack". An empty server then shows the type as a second segmented control (Vanilla, Paper, Fabric, NeoForge; the selected one an ink pill, two by two under 480px), without descriptions: the names are known and a line per type said less than it claimed. Changing type reloads that type's versions and pre-fills memory (Vanilla and Paper 2 GB, Fabric 3, NeoForge 4), with a hint written for that type. Then name, version select (latest stable preselected, "show snapshots" checkbox beside it, Vanilla only), memory in GB and port side by side (stacked on phones), the EULA checkbox with a link to Mojang's text, then the orange "Create and start". The submit stays disabled until the EULA is ticked and a name is typed. A Driftwood line under the button sets expectations ("the first start downloads Minecraft"). A Fabric, NeoForge or Paper server starts with the loader alone: mods are added afterwards in the Mods tab.

### Danger Zone
The last block of the server overview: no fill, a 1px Seam border, a heading, and one sentence on exactly what will happen (the server stops, its folder is archived to `backups/<id>/`, then deleted). It opens in place, never in a modal: a field asking to retype the server's name, Cancel, and the Danger button, disabled until the name matches exactly.

### Console
A white card with a fixed-height Warm Linen well (360px; half the viewport on phones) in monospace, keeping the last 500 lines and auto-scrolling unless the reader has scrolled up. Typed commands echo in bold with a "> " prefix, replies in ok-green, errors in brick in the UI font, connection notices in Driftwood. RCON connection chatter is filtered server-side. The prompt is disabled with an explanatory placeholder while the server is not online; ↑/↓ recall history.

### Vitals Card
Replaces KPI tiles on the server page, live over a WebSocket (reconnects 1 s → 10 s). One white card: the players Numeral (with names when a few are online), then four labelled columns, each a Meta label over one 700 value: Main thread ("0.1 ms of 50", a meter that turns warn above 40 ms, "P95: 0.2 ms" in Driftwood under it), TPS, Processor ("0.1 core of 4"; an idle server says "Less than 0.1 core of 4", never "0 cores") and Memory ("2 of 3.8 GB", over its meter; the label is not repeated in the value). A missing value reads "n/a". It stacks to one column under 900px.

### Settings Form (Configuration)
Generated from the API's field list, never hand-written per key. White cards per category (Game, Players, World…) with an 800 heading; each field is a 700 label, the technical key in small Driftwood monospace on the right, the control (select for enums with translated values, number input with min/max, switch, text), then one Driftwood help line. Fields that only affect new worlds add a bold "Only applies to new worlds." while the world does not exist yet; once it is generated they are disabled like managed keys, with the lock icon and "Set when the world was created: changing it needs a new world." (the folder name, level-name, stays editable: a new name loads or creates another world). Managed keys (port, RCON) are disabled with a lock icon and "Managed by Warden"; secrets show as empty password fields ("Unchanged"). Advanced settings are folded behind a checkbox; the search matches label or key and also reaches advanced ones. Keys Warden does not know appear under "Other keys in the file" as text. A changed field gets a Warm Linen tint. The MOTD shows a live preview on a dark slab with Minecraft's § colours, the server list's own look whatever the theme.

### Save Bar
Edits are never saved on change. While anything differs, a bar sticks to the bottom of the section: "N changes" in 700 ink on the left, a secondary Cancel and the orange Save on the right. Under 720px it is fixed to the bottom of the screen, full width, and the server's thumb rail (Stop/Restart) hides until the changes are saved or cancelled. A 422 lands as a brick line under the field it names; "Saved." in ok-green confirms and clears when the user switches tab.

### Restart Banner
When the configuration changed after the running server started, a warn-tint band at the top of Configuration: a Lucide rotate icon in warn, "Changes apply the next time the server starts." in 700 ink with, under it in small Driftwood, what is waiting ("Waiting: Difficulty, Max players", four labels then "and N more"), and the orange "Restart now". It disappears once the server has restarted. Not alarming: warn, never brick.

### Player Lists
Four white cards in an auto-fill grid (min 320px): whitelist, operators, banned players, banned IPs. Each has an 800 title, one Driftwood line on what the list does, rows of name (plus the ban reason in Driftwood) with a 36px round remove button that turns brick on hover, an empty sentence ("Nobody yet."), and an add form (name, a reason for bans, secondary Add). A sentence above the grid says whether changes apply now (online, by command) or at the next start (files). Unknown Minecraft names fail under the form in plain words.

### Online Players
A white card above the Player Lists: "Online · 3" in 800, then one row per connected player under a Seam rule. A Player Initial (the first letter on a colour derived from the name), the name in 700, and one Driftwood line of facts in tabular figures: game mode, dimension and position, "health 20"; parts the server does not give are left out, and with none the line says "No details available". Under it, one row of controls: secondary "Message", the game-mode select, and a secondary "More" with a chevron. "More" opens a menu card (1px line-strong ring, no shadow) with "Teleport to…", "Op"/"Deop", "Whitelist" when not on the list, a Seam rule, then "Kick…" and "Ban…" in brick text. Message, teleport, kick and ban open in the row: a field and Send, a select of the other connected players, or a reason field with an Inline Confirm. Escape or a click outside closes the menu. Under 720px the three controls share one row (the select takes the rest of the width). A pseudo clicked in the Vitals card lands here with that row on a sunk fill. Nobody online is one sentence.

### File Editor
The fallback for mod and plugin configs, in Configuration › Files: a filterable list of editable files on the left (monospace, current file as an ink pill), CodeMirror on the right with Warden's tokens (white surface, Warm Linen gutter, orange caret and focus ring), loaded on demand. It shares the Save Bar. A syntax error refuses the save, tints the line brick and names it ("Syntax error on line 3: nothing was saved."). A Driftwood line reminds that a .bak copy is kept. Under 900px the list stacks above the editor.

### Crash Notice (relaunched server)
When Warden relaunched a server by itself, the overview opens with a full-width warn-tint band, not the brick Crash Alert: a Lucide triangle-alert in warn, one 700 sentence "Crashed at 14:44 (force-killed) · restarted by itself", then secondary "Seen" and "See the logs", and, only when the cause is out of memory, the primary "Increase memory" rightmost (it opens Configuration › Warden). The cause is a short phrase: out of memory, force-killed (exit 137), "code N", stopped responding. "Seen" dismisses it for good. On phones the buttons drop under the sentence. An image failure never produces it: Warden does not relaunch those, so "restarted by itself" would be false.

### Server Card Badges
A card may carry two extra pills after the State Pill, on the same row (wrapping): "Crashed" in brick tint after an automatic relaunch the admin has not seen, and "Errors in the logs" in warn tint after an error once the server has started, "3 updates" in idle tint when requested mods have a newer version, and for a modpack "New pack version: X" in idle tint, underlined, which opens the version change in Configuration › Warden. Opening the Logs tab clears the second; "Seen" on the Crash Notice clears the first. The unresponsive state is a warn State Pill and a spoken line ("Not responding for 3 minutes"); it keeps Stop and Restart.

### Log Viewer (Logs tab)
A toolbar of the file select (latest.log is "current session", older files by date), three level chips (Info, Warning, Error; all ink when on, Ink-Is-Active), a search field (debounced 300 ms) and a secondary "Next error (n)" rightmost, disabled as "No errors". Below, a Warm Linen well of rows: time in Driftwood tabular figures, then the message in the UI font; warnings in warn, errors and their stack lines in brick. The error the reader jumped to gets a 2px ink outline, not a side bar. "Older lines" at the top loads the previous page. RCON connection chatter is hidden, as in the Console.

### Backups (Backups tab)
Three white cards. "Back up now": a note field and the orange "Back up" rightmost (stacked on phones). "Automatic backups": the Schedule Editor and its own Save. "Backups": a head with the disk readout on the right (a hard-drive icon, "23.1 GB free of 71.7 GB", brick when under 10% free), then one row per archive: date and time in 700, a neutral kind tag (Auto, Manual, Safety, Archive; Warm Linen sunk, never a state colour), size and note in Driftwood, and Download, Restore, Delete as text buttons with icons (Delete in brick). Under 720px the three actions become 44px icon buttons on one line, their labels kept for screen readers. Restore and Delete confirm inside the row (Inline Confirm: the question, Cancel, then the action, brick for Delete), never in a dialog. A restore says beforehand that a safety backup is taken first.

### Schedule Editor
A segmented preset control (Off, Every 6 h, Nightly, Weekly, Advanced; the selected one an ink pill) that scrolls sideways on phones instead of wrapping. Under it, on one wrapping row: the hour select (and the day for Weekly) or, for Advanced, a cron field; then "Kept" (1–100). A Driftwood line lists the next three runs in local time. On a sunk background (the create form) the preset track is lifted to white.

### Backups Page
One white card listing every server: its name as an ink link, "3 backups · 167 MB" (or "No backup yet") in Driftwood, and on the right "Last: 4 minutes ago" over "Next: Dec 4, 04:00". The disk readout sits beside the page title. A second card, "Deleted servers", lists the archives deleted servers left behind (never erased on their own), each with Download and Delete.

### Journal
Page title, then a two-option segmented control (Server events, Your actions) and a server select. One white card of rows: date in Driftwood tabular figures on the left, a full sentence on the right ("Auto backup of Survie done (55.9 MB).", "Survie crashed (force-killed)."). Only problems take a colour: failures and crashes in brick, lag, slow starts, pattern alerts, failed notifications and failed scheduled tasks in warn; everything else is ink. A pattern alert quotes the log message without its "[time] [thread/LEVEL]:" header. "Show more" appends the next page.

### Warden Settings (Configuration › Warden)
A fourth Configuration sub-tab for what Warden itself owns, full width like Mods and Backups: name (40 characters) and memory in GB ("Applies at the next start") side by side (stacked under 720px), and a "Start with the machine" checkbox with one Driftwood line. It shares the Save Bar and the Restart Banner names memory as "RAM". Then the Scheduled Tasks card; below, separated by a Seam rule, the Version Change Panel, then the Compose Viewer.

### Scheduled Tasks
A white card in Configuration › Warden: "Scheduled tasks" in 800 with a secondary "Add a task" on the right, one Driftwood line on what tasks do, then one row per task: a checkbox (enabled; unticked reads "paused"), "Restart" or "Command save-all" in 700, and a Driftwood line with the schedule in words ("every night at 4", "every hour", "custom schedule (…)" only for crons it cannot name) and "next: 8 Dec 2026, 04:00"; pencil and cross as 36px round buttons. Adding or editing opens in place: Restart or Command as a segmented control, the command field, the Schedule Editor (every 6 h, nightly, weekly, cron), the in-game warnings as toggle pills of delays (5 min, 1 min, 10 s by default) plus a number and unit to add another, the in-game message with `{delay}`, then Cancel and the orange Save. There is no Tasks tab: tasks belong to the server's Warden settings.

### Log Alerts
Under the log well in the Logs tab, a white card "Alerts" with a secondary "Add an alert": one Driftwood sentence (a matching line notifies at most every 5 minutes, sent to destinations that ticked "Pattern detected", with an underlined link to Settings), then one row per pattern: its name in 700 and the regular expression in mono. The form takes a name and the pattern, and tries it on the lines on screen as you type ("3 lines on screen match."; syntax only the server understands says "This pattern will be checked when saved."); a refused pattern comes back as a brick line under the form.

### Settings Page
The Settings entry of the top navigation: the page title, then up to two banners (a warn-tint "Restart Warden to apply…" and a brick-tint "warden.yaml was not reloaded (line 12): …") and three white cards, each saving on its own with a rightmost orange Save that stays disabled until something changed.
- **Sign-in:** an "Enable SSO" checkbox; issuer, display name, client ID and client secret as a 4-column auto-fit grid of Settings Form fields; the callback address in a sunk mono chip with a secondary "Copy" (or a Driftwood line asking for the public address first); then "Your account": "Linked to your Pocket ID account." with "Identifier" and the subject in a small sunk mono chip, and a secondary "Unlink"; unlinked, a secondary "Link my Pocket ID account", disabled while the card has unsaved changes.
- **Notifications:** the message language select, then destination rows (name in 700, "Discord · problems only" or "ntfy · 4 events" in Driftwood, pencil and cross). A destination opens in place: the type as a segmented control (Discord, ntfy, Gotify, Webhook), name, address, topic or token or signing secret by type, the events as two checkbox groups (Problems, Activity), then a secondary "Send a test" on the left with its result as a sentence ("Message sent: check that it arrived." or a brick failure), Cancel and the orange Save on the right.
- **General:** public address (full width, with a Driftwood hint), first and last port and journal days, the default memory per type, then "CurseForge": the API key as a secret field ("Key saved — leave empty to keep it"), a secondary "Test the key" and an underlined link to the CurseForge console; the result is one 700 line ("The key works." in green, "CurseForge refuses this key." or "does not answer" in brick).

A value forced by a `WARDEN_*` variable is a disabled field with "Forced by WARDEN_PORTS_MIN: change it in Warden's environment." A stored secret is never sent back: its field is empty with the placeholder "Saved secret", a Driftwood note, and a "Clear" button beside it.

### Create Form: Backups Block
At the end of the Create Form, above the submit, a sunk block with the schedule as a 700 sentence ("Backups: nightly at 4 am, 7 kept") and an underlined "Change" text button that opens the Schedule Editor in place ("Close" folds it).

### Create Form: World Block
Under the Backups Block, the same sunk block for the world's options: "World: Normal, random seed" (then "hardcore", "no structures", "seed 12345" as chosen) and an underlined "World options" text button. Open, it says once that these options are set when the world is created, then shows Hardcore, Seed, World type and Structures as Settings Form fields, lined up with the block's text. Only values that differ from Minecraft's defaults are sent; a refused value opens the block and lands under its field.

### Server Subtitle
Under the server name, on cards and in the server header, one Driftwood line joined by middle dots: the type (or "Modpack <name>") and the Minecraft version, the count of mods ("6 mods", "no mods"; "plugins" for Paper), then the port. A vanilla server has no count. There is no separate mods summary block.

### Mods Tab
A server tab between Configuration and Backups, full width, for Fabric, NeoForge, Paper and modpack servers (a Vanilla server gets one sentence on which types take mods). Three white cards. "Add mods" (or "plugins"): "Search on" with two pills, Modrinth and CurseForge (the chosen one an ink pill; the last choice is remembered), a magnifier field (results: icon, title, one Driftwood line, downloads, then "Added" or a secondary "Add"), and a field for a pasted Modrinth or CurseForge link, with a Driftwood line saying Warden adds the dependencies itself. Without a CurseForge key, CurseForge replaces the field with one 700 sentence and a link to the Settings. A CurseForge result its author keeps off other tools has no Add button: a Driftwood line says so, with a "See the page" link. "Requested mods": the 800 title with, on its right, the orange "Update all (n)" when updates exist; under the lead, "Checked 2 hours ago" in Driftwood and an underlined "Check now". One Entry Row per asked mod (dependencies are not listed here). "What runs": what the server actually loaded at its last start ("List from the last start, on <date>"), grouped by origin (Added by you, Dependencies, Modpack, Added by hand) with an 800 subheading and count, as Mod Rows; only hand-copied files get a switch and a delete button. Removing an entry names the dependencies that leave with it ("Balm leaves too."); disabling one others depend on, deleting a file and any update confirm inside the row or under the title (Inline Confirm: "Update Sodium 0.9.1 → 0.9.4? Adds: Balm."). After an update on a running server, a warn-tint strip "The new versions arrive at the next start" with the orange "Restart now" takes the place of the Restart Banner. A moddable server with no mod yet says so on its overview, under the tabs: "No mods yet. Add mods" (a link to this tab).

### Entry Row
A requested mod: its name (linked to its page), the pinned version in Driftwood exactly as the site labels it (plus "beta" for a beta), neutral tags (source, "Locked", "next start"), an ink switch and a 36px round remove button on the right. A newer version shows on a second line as an orange arrow-up badge "Update: 0.9.4 (3 days ago)" and a secondary "Update". A locked mod never gets the button: "Newer version: X" in Driftwood only. A mod a version change switched off says "Disabled: no version for Minecraft 26.4" in Driftwood 700, and once a compatible version exists, "A compatible version exists." with a secondary "Turn back on".

### Mod Row
A 40px icon (control radius; a Warm Linen tile with the initial when the jar has none), the title in 700 with its version in Driftwood and an "off" tag when disabled, then Driftwood lines for the authors, "installed: X" when the file is not the pinned version yet, "needed by …" for a dependency, and a folded "Description". A hand-copied jar says what Warden knows of it: "Recognised on Modrinth" (": <title>" when the project's name differs from the jar's), "Linked to <title>" with an underlined "Unlink", plus the orange update badge and a secondary "Update" (Warden disables the jar, never deletes it, and pins the project in its place); one it does not know says "Cannot be checked" with an underlined "Link to a mod…", which opens the search on the jar's name with a sunk "Pick the mod that matches <file>" strip and "Link" on each result. Actions sit on the right. A disabled row is dimmed.

### Version Change Panel
In Configuration › Warden: "Version: 26.3" (or "Modpack: <name> <version>") in 700, then a secondary "Change version" and, after a change, "Back to 26.2". Changing runs in steps on a sunk block: choose (a select of versions; for a modpack, of its other versions with their Minecraft version; a CurseForge pack without a key asks its file id and Minecraft version, as at creation), "See what changes" (disabled while the choice is empty), then a summary (from → to, "a backup is taken first"), "The mods" in 800 with one bulleted line per mod ("Lithium: moves to 0.27.0"; "AppleSkin: no compatible version, will be disabled" in brick 700; "spark: stays on 1.10.187 (locked)", "cannot be checked" and "site unreachable, keeps its version" in Driftwood; a hand-copied jar says "(copied by hand)" and that it is yours to change), a Driftwood line naming a site that did not answer, and the orange "Switch to 26.4", which becomes "Switch to 26.4 and disable 1 mod" when some will be switched off. Going to an older version adds a brick-tint block with no border saying worlds do not go back cleanly, and offers "Back to 26.2" instead when the backup from before the change exists. "Back to" confirms inline: "Everything played since <date> will be lost."

### Image Failure Notice
When the Docker image could not prepare the server (the container stopped before Minecraft opened its log), the overview opens with a brick-tint card (no border, no side bar): a triangle-alert in brick, "The Docker image could not prepare the server", one sentence by failure code naming the mod and the version ("Phosphor has no version for Minecraft 26.3."), then the action that unblocks it: primary "Back to 26.2" after a version change (confirmed inline, as in Configuration), or "Remove Phosphor" (starts the server after) / "Search Fabric API" (opens the Mods tab with that search: the log gives the mod id, not always its Modrinth name), then "Open mods" and "See the logs". With no known message, the sentence sends to the logs. CurseForge files their authors forbid to download automatically are listed under the sentence, one line each: the mod in 700, the file name in Driftwood code, and an underlined "Download page" link opening a new tab; for a modpack the sentence names the `servers/<id>/downloads` folder. The health line says Warden does not relaunch, with no attempt count.

### Compose Viewer
Last block of Configuration › Warden: "compose.yaml file" in 800 with one Driftwood line (the server's container, for reading or running it without Warden) and a secondary "Show". Open, a read-only CodeMirror (YAML, up to 70% of the viewport) with passwords masked as dots, a Driftwood line saying the download contains them, then a secondary "Copy" (copies the masked text) and an underlined "Download" link.

### Create Form: Modpack
"From a modpack" replaces the type and version with a segmented source (Modrinth, CurseForge) and one search field, "Name or link of the modpack". Results sit under it as hairline rows: a 48px icon (a Warm Linen tile with the initial when there is none), title in 700 with its author, two lines of description, downloads, and a secondary "Choose"; four rows, then "Show more results". While a new search runs, the old rows are dimmed. A pasted link gives its modpack as the only row and switches the source by itself; "No modpack at this address." in brick when there is none; a site that does not answer gets "Try again".

The chosen modpack replaces the search: a sunk block with the same identity, a surface-coloured "Change", and the pack version in a select ("1.8.4 · Minecraft 1.21.1", "· beta" when it is one) set on the latest release. Warnings are a triangle-alert and a 700 sentence, amber in the results and ink on the sunk block: "made for the game, not for a server" stays choosable; a pack whose author forbids automatic downloads asks for its zip in two numbered steps, with the file button in the block.

"I already have the modpack file" unfolds the file button (under the Modrinth search, or in the chosen CurseForge pack, which must be known first). CurseForge without a key says so with a link to Settings and keeps typed fields: link, optional file id, Minecraft version. The line under the disabled "Create and start" says what is missing. Memory defaults to 6 GB.

## Do's and Don'ts

### Do:
- **Do** state health as a sentence built from a Phrase key and live data, with the next action beside it.
- **Do** reserve Ember Orange for pressable things, and keep one primary button per action group, placed rightmost.
- **Do** separate surfaces by tone plus the 1px ground line; use the 1px line-strong ring for hover.
- **Do** use Lucide icons at 18px in buttons and the phone pill nav, 24-26px in the crash tile, always aria-hidden next to a text label.
- **Do** keep to the three radii (22px card, 14px control, full pill).
- **Do** give every touch target at least 44px and move a page's actions to the thumb rail under 720px.

### Don't:
- **Don't** use orange for selection, headings, icons, borders or decoration; selection is an ink pill.
- **Don't** add blur shadows, lifts on hover, or gradients.
- **Don't** build KPI tiles, gauges, sparklines or a dark sidebar; use the vitals card and sentences.
- **Don't** put more than one Numeral on a card.
- **Don't** use emoji or Unicode glyphs as icons.
- **Don't** use state colours as card fills or borders; they stay inside pills, meters, the crash tile and text.
