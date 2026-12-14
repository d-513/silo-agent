---
name: Silo
description: A calm console for isolated Bots. Paper canvas, ink type, one quiet cobalt for "you are here". Each Bot is its own machine with a picked crest; its desktop is a dark hatch set into the room. Light and dark share one set of names. Motion only ever answers something the operator did.
colors:
  canvas: "#FAF9F7"
  surface: "#FFFFFF"
  well: "#F3F2EF"
  pressed: "#EAE8E4"
  line: "rgba(26, 25, 23, 0.09)"
  line-strong: "rgba(26, 25, 23, 0.16)"
  ink: "#1A1917"
  ink-2: "#55534E"
  ink-3: "#6B6862"
  cobalt: "#2B4FC7"
  cobalt-deep: "#2340A8"
  cobalt-pale: "#E8EDFB"
  emerald: "#0F7A55"
  lamp: "#16A06F"
  vermilion: "#C4372B"
  vermilion-deep: "#A82E24"
  vermilion-pale: "#FBEAE8"
  hatch: "#141413"
  matte: "#0E0E0D"
typography:
  display:
    fontFamily: Geist, sans-serif
    fontSize: 40px
    fontWeight: "500"
    lineHeight: 48px
    letterSpacing: -0.02em
  title:
    fontFamily: Geist, sans-serif
    fontSize: 22px
    fontWeight: "500"
    lineHeight: 28px
    letterSpacing: -0.015em
  card-title:
    fontFamily: Geist, sans-serif
    fontSize: 15px
    fontWeight: "600"
    lineHeight: 20px
    letterSpacing: -0.01em
  body:
    fontFamily: Geist, sans-serif
    fontSize: 14px
    fontWeight: "400"
    lineHeight: 22px
  body-lg:
    fontFamily: Geist, sans-serif
    fontSize: 15px
    fontWeight: "400"
    lineHeight: 24px
  reply:
    fontFamily: Source Serif 4, Georgia, serif
    fontSize: 16.5px
    fontWeight: "400"
    lineHeight: 28px
    letterSpacing: -0.003em
  meta:
    fontFamily: Geist, sans-serif
    fontSize: 12.5px
    fontWeight: "400"
    lineHeight: 18px
  label:
    fontFamily: Geist, sans-serif
    fontSize: 12px
    fontWeight: "500"
    lineHeight: 16px
  section:
    fontFamily: Geist, sans-serif
    fontSize: 12px
    fontWeight: "500"
    lineHeight: 16px
  mono:
    fontFamily: Geist Mono, monospace
    fontSize: 12.5px
    fontWeight: "400"
    lineHeight: 20px
rounded:
  xs: 6px
  sm: 8px
  control: 10px
  card: 14px
  panel: 16px
  bubble: 18px
  full: 9999px
spacing:
  unit: 4px
  xs: 4px
  sm: 8px
  run: 12px
  md: 16px
  gutter: 20px
  lg: 24px
  page: 28px
  xl: 32px
motion:
  ease-quiet: cubic-bezier(0.32, 0.72, 0, 1)
  ease-settle: cubic-bezier(0.22, 1, 0.36, 1)
  press: 70ms
  hover: 160ms
  state: 200ms-280ms
  fold: 320ms
  arrival: 420ms
  breathe: 2.4s
---

# Design System: Silo

Desktop-first web app, light and dark (§2, Dark). A calm, precise console looking into sealed machines. It should feel like a well-made instrument: steady, quiet, and exact. It shouldn't look like an ops dashboard or a marketing site.

**What makes it feel stable:** most of the screen doesn't move and doesn't call for attention. There's one ink color, a paper ground, and accents that show up only when they mean something. **What makes it feel good to use:** every action gets a small, immediate, physical answer, and every decision leaves a trace.

## 1. Principles

1. **One ink.** Text, primary buttons and icons share `ink`. The UI is mostly black and white on paper.
2. **Color is a signal, not a decoration.** `cobalt` means "you are here / you can type here". `emerald` means something is happening now: a Bot at work, a live connection. A Bot that is only switched on is not news, so it stays unlit. `vermilion` means it needs you. If none of those apply, don't use color.
3. **Separate by tone before lines.** Areas sit on `canvas`, `well` or `surface`. Hairlines are translucent ink and used sparingly.
4. **Motion answers an action.** Nothing moves by itself except a Working lamp, which breathes rather than blinks, and a Bot's crest, which acts out its state in small loops (see Crests).
5. **Morph, don't swap.** Send becomes Stop in the same place, and copy becomes a check. Nothing jumps or reflows.
6. **Every decision leaves a receipt** in the thread. No toasts, no `confirm()`.
7. **The Bot's words look different from the interface.** Replies are set in a serif, and everything else is Geist.

## 2. Color

### Neutrals

| Token         | Hex                  | Role                                                                                            |
| ------------- | -------------------- | ----------------------------------------------------------------------------------------------- |
| `canvas`      | `#FAF9F7`            | App background, thread background, header.                                                      |
| `surface`     | `#FFFFFF`            | Cards, the approval slip, the composer, menus, inputs, selected chat row.                       |
| `well`        | `#F3F2EF`            | Rail, chats list, user speech bubble, inset field groups, code blocks, hover on quiet controls. |
| `pressed`     | `#EAE8E4`            | Hover on rail items and chat rows, disabled Send, spinner track.                                |
| `line`        | `rgba(26,25,23,.09)` | Default hairline: card rings, header bottom edge, row dividers.                                 |
| `line-strong` | `rgba(26,25,23,.16)` | Secondary button ring, input ring on focus-within, dividers inside wells.                       |

Borders are drawn as `box-shadow: 0 0 0 1px var(--line)` (or `inset`) instead of `border`, so they never change layout.

### Text

| Token   | Hex       | On canvas             | Use                                                              |
| ------- | --------- | --------------------- | ---------------------------------------------------------------- |
| `ink`   | `#1A1917` | 16.7:1                | Titles, body, Bot names, primary button fill, icons when active. |
| `ink-2` | `#55534E` | 7.3:1                 | Secondary sentences, descriptions, inactive icons, tool labels.  |
| `ink-3` | `#6B6862` | 5.3:1 (5.0 on `well`) | Timestamps, hints, placeholders, field labels, section labels.   |

Never use opacity to make grey text. Pick a level.

### Accents

| Token            | Hex       | Use                                                                                                                                            |
| ---------------- | --------- | ---------------------------------------------------------------------------------------------------------------------------------------------- |
| `cobalt`         | `#2B4FC7` | Focus ring (2px, 2px offset), links, text caret, active-tab underline, active rail bar, selected crest in the picker. **Never a button fill.** |
| `cobalt-deep`    | `#2340A8` | Link hover.                                                                                                                                    |
| `cobalt-pale`    | `#E8EDFB` | Text selection, selected picker cell.                                                                                                          |
| `emerald`        | `#0F7A55` | Working and On a call status words, allow receipts. Passes as small text (5.1:1).                                     |
| `lamp`           | `#16A06F` | Fill of the Working and live-connection lamp dots. Fill only, never text.                                                                      |
| `vermilion`      | `#C4372B` | Needs you (lamp, status word, 2px folio ribbon), Deny text, Stop-reply button fill, destructive armed state, errors. White on it is 5.4:1.     |
| `vermilion-deep` | `#A82E24` | Hover on vermilion fills.                                                                                                                      |
| `vermilion-pale` | `#FBEAE8` | Hover behind Deny, PDF file badge, error field background.                                                                                     |

The accents never appear as gradients, glows or large fields, with one exception: the faint `cobalt-pale` corner of a featured card (a connector in the library, a channel adapter), a radial fade from the top right. Orange, amber, gold, purple and cyan never appear in the UI. The crest hues below are the only exception.

### The hatch

The live desktop and console are a dark window in a light room: `hatch` (`#141413`) frame, `matte` (`#0E0E0D`) inset 8px, status text `on-hatch` at 80% in Geist Mono. Text, hairlines and hover tones set on it are `on-hatch` (`#FAF9F7`) at some opacity, never `ink`, `canvas` or `white`, because the hatch is dark in both themes. The Desktop hatch's bar carries one more control before the pane's own: **Pause Bot**, a mono pill outlined in `on-hatch` at 18% with a hand glyph. On, it fills `vermilion` ("You're in control · Resume", a play glyph) and the matte takes a 2px `vermilion` edge, so a glance says the screen is the owner's; a Tip says what the Bot can and cannot do meanwhile.

### Dark

Dark is the same system re-inked, not a second design: every component names the same tokens, and `[data-theme="dark"]` in `index.css` gives them other values. Nothing in a component may say `white`, `black` or a hex; a color that only works on paper is a bug in the dark.

| Token                             | Light                 | Dark                    | Note                                                              |
| --------------------------------- | --------------------- | ----------------------- | ----------------------------------------------------------------- |
| `canvas`                          | `#FAF9F7`             | `#171615`               | A warm near-black, not blue-black.                                |
| `well`                            | `#F3F2EF`             | `#1E1D1B`               |                                                                   |
| `surface`                         | `#FFFFFF`             | `#252422`               |                                                                   |
| `pressed`                         | `#EAE8E4`             | `#31302D`               |                                                                   |
| `line` / `line-strong`            | ink at 9% / 16%       | paper at 10% / 18%      |                                                                   |
| `ink` / `ink-2` / `ink-3`         | `#1A1917` … `#6B6862` | `#EDEBE6` `#B5B2AB` `#9B9891` | 15:1, 8.5:1 and 6:1 on the dark canvas.                     |
| `ink-deep` / `on-ink`             | `#000` / `#FFF`       | `#FFF` / `#171615`      | Hover of an ink fill, and the label on it.                        |
| `cobalt` / `-deep` / `-pale`      | `#2B4FC7` …           | `#8AA4FF` `#ADC0FF` `#283258` | Lifted until it reads as a word; hover goes lighter.        |
| `emerald` / `lamp`                | `#0F7A55` / `#16A06F` | `#4FC38D` / `#2FB880`   |                                                                   |
| `vermilion` / `-deep` / `-pale`   | `#C4372B` …           | `#F27565` `#F79284` `#3D2320` |                                                             |
| `on-accent`                       | `#FFF`                | `#171615`               | The label on a cobalt, emerald or vermilion fill.                 |
| `hatch` / `matte`                 | `#141413` / `#0E0E0D` | `#0E0E0D` / `#080808`   | Still the darkest thing in the room.                              |

- **Raised is lighter.** On paper the order is `surface` over `canvas` over `well` over `pressed`. In the dark it is `canvas`, `well`, `surface`, `pressed` from deepest to lightest, so a card still lifts, a hover still answers, and a code block inside a card still sits in.
- **Fills flip their label.** The lifted accents are too light for white text, so a primary button is a paper fill with a dark label, and Stop, an armed delete and the Feed count carry `on-accent`.
- **Shade is black and heavier** (`--shade-*`), but the ring does the work: a dark card is seated by its `line`, not its shadow.
- **Crests do not change.** A crest carries its own ground, so its colors are the same in both themes. The gray tile takes a faint edge in the dark (`--crest-edge`), where it would sink into the page.
- **Brand logos keep a paper tile** (`mark`, with a 2px halo in the dark): they are drawn for a light page, and a black mark must not sink into the ground.
- A QR code stays black on white.
- **Choosing:** the rail's sun/moon item, just above the account avatar. Until the reader picks, the app follows the system setting and keeps following it; the pick is remembered in the browser. The glyph morphs (the moon turns out as the sun turns in, 320ms `ease-settle`) and shows where a press leads; the palette itself changes in one frame, with no fade.
- `theme_test.ts` holds both palettes to their contrast floors (4.5:1 for every word color on `canvas`, `well` and `surface`; the same for a label on its fill).

### Crest hues

The order is fixed because it's packed into the `crest` int as `hue * 8 + shape`. Never reorder these, only restyle them. They are `brand/tokens.json`; `make brand` writes them into the code. `ground` is the tile and the ink of the eyes and the badge's glyph, `head` the lightest stop, and the layers take `b` (one layer), `b, c` (two) or `a, b, c` (three), top to bottom.

| #   | Name   | ground    | head      | a         | b         | c         |
| --- | ------ | --------- | --------- | --------- | --------- | --------- |
| 0   | green  | `#123B33` | `#D6FBE4` | `#A6F0C6` | `#6FE3A8` | `#1FBF7A` |
| 1   | pink   | `#3D1230` | `#FFD9EC` | `#FFA6D2` | `#FF6FB5` | `#E0408F` |
| 2   | amber  | `#4A2A08` | `#FFF0C2` | `#FFE08A` | `#FFD05A` | `#F59B14` |
| 3   | blue   | `#101B4D` | `#DDE6FF` | `#A9BEFF` | `#6F8FFF` | `#3D63F5` |
| 4   | gray   | `#14161A` | `#F4F5F7` | `#CDD1D8` | `#A3A9B3` | `#5B616B` |
| 5   | violet | `#2A1657` | `#EADFFF` | `#D0BEFF` | `#B79CFF` | `#7C4DFF` |
| 6   | sky    | `#0C3550` | `#D5F2FF` | `#A9E2FF` | `#7CD3FF` | `#1FA3F0` |
| 7   | lime   | `#10331A` | `#E4FBC0` | `#B6EE6B` | `#8FD93B` | `#69B81F` |

Wine is deliberately darker than `vermilion`, so a red Bot never reads as Needs you.

## 3. Typography

- **Geist** is used for all interface text. Weights are 400, 500 and 600, never lighter.
- **Source Serif 4** is used only for assistant replies in the thread (`reply`, 16.5/28, optical sizing on). It separates the machine's voice from the chrome and makes long answers calmer to read. Markdown headings inside a reply stay in the serif at 500.
- **Geist Mono** is for machine facts: run IDs, paths, tool actions (`secrets.read`), secret names, approval args, terminal and code. It's never used for prose.
- Tabular numbers for metrics and timestamps in tables.
- The scale is utilities in `index.css`, and a component never writes a pixel size (`typeScale_test.ts`). `text-title`, `text-card-title` carry their whole style; the rest set the size only, and the place sets its leading and weight.
- Scale:
  - `display`: empty states and sign-in only.
  - `title`: page titles, the slip title.
  - `card-title`: the Bot name in the header and on folios.
  - `body-lg`: user bubbles and the composer.
  - `body`: everything else.
  - `meta`: descriptions and hints.
  - `label`: field labels and status words.
  - `section`: section labels in `ink-3`.
- Sentence case everywhere. **Bot** is always capitalized.

## 4. Shape, space, elevation

- 4px baseline in what DESIGN names in px, but the root is 14px, so a Tailwind step is 3.5px (`h-6` is 21px, `p-4` is 14px). Folios and panels pad `md`/`gutter`, and the run view uses `run` so the hatch gets the pixels.
- **One page frame** (`silo-page` in `index.css`; Admin's `silo-admin` is the same): every page that is not a conversation starts at the edge of what is beside it (the sidebar, the tab strip), never centred in the window, 1120px at most, padded 20px above, 24px beside and 40px below (14/16/40 below 960). A form and a page of one question (`silo-page-sm`: New Bot, an automation, a drive, an invite) is 720px at most in the same place; running prose inside a wide page (a Feed post) keeps 760px. A page's head is its title, one sentence, then 14px to what follows; an empty state is a well padded 28px above and below, never a screen of its own.
- Radii:
  - `xs` (6px): glyph wells inside buttons, kbd hints.
  - `sm` (8px): tabs, mini icon buttons, chips, code blocks.
  - `control` (10px): buttons, inputs, rail items, chat rows.
  - `card` (14px): folios, file cards, tool rows when open.
  - `panel` (16px): the approval slip, large cards.
  - The composer is 18px.
  - User bubble: `bubble` with a 6px bottom-right corner.
  - `full`: switches, lamps, avatars.
  - No pill buttons. `full` is for a **filter chip** (§6) and the hatch's Pause Bot.
- Elevation:
  - `shadow-card`: `0 0 0 1px var(--line)` only. Resting cards are flat.
  - `shadow-float`: `0 0 0 1px var(--line), 0 1px 2px rgba(20,18,14,.04), 0 6px 20px -8px rgba(20,18,14,.08)`. Used for the composer, and for folio hover.
  - `shadow-float-focus`: `0 0 0 1px var(--line-strong), 0 1px 2px rgba(20,18,14,.04), 0 10px 30px -10px rgba(20,18,14,.16)`. Used for the composer with focus inside.
  - `shadow-slip`: `0 0 0 1px var(--line), 0 24px 60px -20px rgba(20,18,14,.22), 0 2px 8px rgba(20,18,14,.05)`. Used for the approval slip and menus.
  - No blur, no glass, no colored shadows.

## 5. Motion

Only two curves:

- `ease-quiet` `cubic-bezier(.32,.72,0,1)` for state changes.
- `ease-settle` `cubic-bezier(.22,1,.36,1)` for things arriving.

No bounce, and no overshoot beyond the settle curve.

| Kind         | Duration  | Examples                                                                                                    |
| ------------ | --------- | ----------------------------------------------------------------------------------------------------------- |
| Press down   | 70ms      | `:active { transform: scale(.97) }` on every button; Send uses `.94`.                                       |
| Hover        | 160ms     | Background, color and ring changes.                                                                         |
| State change | 200–280ms | Icon morphs, status word crossfade, tab underline slide, switch knob.                                       |
| Fold         | 320ms     | Tool rows and "Thought" rows opening (`grid-template-rows: 0fr → 1fr`, contents fade in with a 60ms delay). |
| Arrival      | 420ms     | New thread items rise 8px and fade in. The history a chat opens with simply appears, all at once.          |
| Glide        | 520ms     | A just-sent user message rises about 56px from the composer while scaling from .96 to 1.                    |
| Breathe      | 2.4s loop | Working lamp opacity 1 → .4 → 1. This is the only ambient loop.                                             |

`prefers-reduced-motion: reduce`: remove every transform and loop. Keep crossfades at 120ms or less, and make the lamp static.

## 6. Components

### Buttons

- **Primary**: `ink` fill, `on-ink` label, 36px tall (40px in the slip), `control` radius. Hover deepens to `ink-deep`.
- **Secondary**: `surface` with an inset `line-strong` ring and `ink` label. Hover fills `well`.
- **Ghost**: `ink-2` label, no ring. Hover fills `well` and turns the label `ink`.
- **Deny**: `vermilion` label, no fill. Hover fills `vermilion-pale`. It's only used on the approval slip. A destructive confirm uses the armed pattern (below).
- **Glyph**: Start Bot / Stop Bot put a 22px glyph well (`xs` radius, `well` fill, or white at 20% on ink) on the right of the label, with a power glyph for the machine. Send is its own component.
- Focus is always a 2px `cobalt` outline at a 2px offset, never a glow.

### Filter chips

`FilterChip`, a wrapping row with `gap-1.5` that narrows a list to one kind of thing (the connector library's categories). `h-6` (21px: the root is 14px, see §4), `full` radius, 11/500. Resting: `well` with an `ink-2` label; hover `pressed` and `ink`. The open one is an `ink` fill with an `on-ink` label, at the same weight, so picking one moves nothing. The count is part of the label: "Productivity (4)". A chip never acts; a control that does something is a button.

### Counts

`Count`: how many there are beside a title, a group head or a tab, a plain number in mono 12 `ink-3` with no fill. Only a count that asks to be read wears a fill: the Feed's unread pill.

### Send / Stop (composer)

- It's a 34px square with 11px radius.
  - Empty draft: `pressed` fill, `ink-3` arrow.
  - Draft present: `ink` fill, white arrow.
  - Run in progress: `vermilion` fill, white 10px rounded square.
- The change is a **morph**: the arrow lifts out (translateY −10px, scale .6, fading) while the square rotates in from −90°. It takes 320ms `ease-settle`, and the fill crossfades over 240ms.
- Enter sends, Shift+Enter adds a new line, and Escape stops the reply while it's running. The button's own title says which ("Enter to send" / "Esc stops the reply"); no hint text sits beside it.
- Stop cancels **this chat's run**, not the Bot, and leaves a "Stopped · this run" receipt.

### Composer

- A `surface` card with 18px radius and `shadow-float`, switching to `shadow-float-focus` when focus is inside.
- The textarea auto-grows (`field-sizing: content`, 26–168px) in `body-lg`. The placeholder is "Ask {Bot name}…".
- The bottom row is three groups, never one strip of icons:
  - **What goes in:** the paperclip (disabled until the worker is online, uploads to `/workspace/tmp`) and the dictation mic.
  - **Who answers:** the model chip (the model's own name only, `claude-haiku-4.5`; the menu keeps the provider) and the thinking bulb.
  - On the right, **the conversation:** the context ring (mono % beside it from 400px of composer), Talk, and Send. The ring opens a `shadow-slip` panel anchored to its right edge: the context window (bar, used, limit, cache, the auto-summary sentence), then rows for **Compact now**, **Save memories** (its result on the right, the saved facts under it; while it reads, a breathing `cobalt` dot sits on the ring, and a `+N` badge pops there when it lands) and **Follow live steps** (a small ink switch). Anything the conversation needs that is not about this message goes into that panel, not onto the row.

### Thread

- Empty, a thread is the Bot's crest at 88, its name, one line that could only be said of a Bot here, and the starters. It is the largest a working page draws a crest, and the one place the crest is the picture.
- The column is 720px max, centered on `canvas`, with 16px between items; consecutive thinking / tool / receipt rows stack 2px apart. A centered `meta` date divider ("Today · 09:12") sits at the top.
- **User**: right-aligned `well` bubble in `body-lg`. There's no border. In an automation log the user item is instead the hairline **RunMark** divider from the Automations section.
- **Assistant**: no container, `reply` serif. While streaming, text arrives in chunks of a few words, each fading from opacity 0 with 3px blur to clear over 360ms, and a small breathing `ink` dot sits at the end. When it's done, hovering the turn reveals the action row (copy, retry), which fades up 2px over 180ms.
- **Thinking**: a lightbulb, then the word "Thinking" with a moving highlight shimmer (text gradient `ink-3 → ink → ink-3`, 1.6s linear). The reasoning streams open beneath it; when it's done it folds shut into "Thought for Ns" in `ink-3`.
- **Tool row**: a 32px line flush with the reply text above and below it — the icon sits on the column edge and the hover tone bleeds 8px past it, so nothing is inset. Left to right: a 16px `ink-2` tool icon (the Python mark, a terminal, a file glyph, a globe for web search; a connector call shows that connector's own image, or a plug when it has none), the verb in `ink-3` and the app in `ink-2` (both 500: "Used" "Browser"; the app turns `ink` on hover), then the action in `mono` `ink-3`, then a chevron. There is **no state column**: the verb tense says it is done, so a finished row carries no mark at all. Thinking, Compaction and subagent reports use the same line with their own icon and no blank slot.
  - State is carried by the words: running shimmers the whole title like "Thinking" (no spinner); paused for approval shows a breathing `vermilion` dot and "Waiting for you" after the title; skipped or stopped changes the verb ("Skipped", "Stopped") and drops the app to `ink-3`.
  - A running terminal command or Python cell also says it is alive on its line, never by moving: its newest output line in mono `ink-3` where the command would be, its progress in mono `ink-2` with the label in `ink-3` (`42%`, `3/10 · rows`), and its clock in mono `ink-3` (`12s`, `1:04`), which becomes "No output for 1:12" after 45 s of silence. Known progress is a 2px `emerald` bar on a `pressed` track under the row, the Taskboard's hairline. A finished row whose result the Bot read as a digest shows what streamed and one `meta` line: "The Bot read a digest of this output." with **Show the full log**.
  - The chevron is hidden at rest on a pointer device and fades in on hover or keyboard focus; on touch it is always shown. It turns 90° over 260ms when the row opens.
  - Open, the row is not a card: its body hangs under the icon on a 1px `line` rule, indented to the title, and shows the pretty body in a `well` mono block: Python shows code, patch shows a diff, terminal shows the command. The primary view is never raw JSON.
  - While it runs it is open if the fold toggle is on, and streams live: the body is capped at 220px, pinned to its newest lines, with the top fading out. When it finishes it folds shut (unless the reader toggled it). Replayed history starts collapsed.
  - Connector calls made from Python (`import tools`) sit above that Python row.
  - **Activity groups:** two or more consecutive thinking / tool / artifact-update steps fold into one flush 32px row (a single step stays standalone; receipts, file cards, asks and replies stay visible and break a group). While live, the header shows the active step's icon, shimmering title, newest output, progress and clock, plus a 2px `emerald` progress hairline underneath (determinate when progress is reported, a calm gliding sweep while indeterminate) and a breathing `vermilion` dot if paused for approval; with **Follow live steps** on, only the active step streams beneath it. Once settled, it shows up to three distinct tool icons, the apps used, any `Withheld` / `Stopped` note, and a tabular step count (`N steps`) with an always-visible chevron that unfolds every step on a 1px `line` rail.
- **Receipt**: a one-line record of a decision. It has a shield icon (`emerald` check for allowed, `ink-3` ✕ for denied or stopped), the decision in `ink` 500, then "· action · target" in `ink-3`, a hairline filling the rest of the line, and "by you". Examples: "**Allowed once** · Read a secret · vendor_password". It rises in like any other item.
- **File / artifact card**: a 380px `surface` card with a `line` ring. It has a type badge (PDF: `vermilion-pale` with a `vermilion` label), the name in 500, "PDF · 184 KB · saved to Files" in `meta`, and a download icon button. On hover it lifts 1px and gains `shadow-float`. Skills show a scroll mark, "Skill" and **Save skill** while pending, and a check after saving.
- `present` of a user-facing path shows the file itself in a card. A `bot/…` path and `look` screenshots are collapsed "Looked at …" rows.
- New items auto-scroll the thread smoothly to the bottom.

### Approval slip

- A 400px `surface` panel floating 12px inside the right edge, with `panel` radius and `shadow-slip`. It slides in from 28px right over 420ms `ease-settle`, and leaves by sliding 20px right while fading over 260ms `ease-quiet`. The area behind it gets a `canvas` wash at 55% opacity (never black). Below 960px it becomes a bottom sheet.
- Contents from top to bottom:
  - Crest, Bot name, and "Needs you" with a `vermilion` lamp.
  - A `title` taken from the security catalog ("Read a secret"), never a raw key.
  - One `ink-2` sentence.
  - A `well` group of labelled rows (Secret → `vendor_password` in mono, Used for → host, Last used).
  - Pinned to the bottom: **Allow once** (primary ink), **Always allow this action** (secondary), **Deny** (vermilion text).
  - When the action's rule is Auto and its model would not decide, the slip settles that one call and nothing else: **Allow** (primary ink) and **Deny**, then one centred `ink-3` line, "Auto-approval was not sure about this one." with a `cobalt` **Rules** link to the Rules page. No button here changes the rule.
  - The footer line: breathing `vermilion` dot + "This run is paused until you choose."
- Secret values never render.
- Choosing: the slip leaves, a receipt lands in the thread, the tool row's state changes, and the lamp crossfades back to Working.

### Ask card

The Bot's question (`ask_owner`), the same card in a thread and on the Dashboard. A question is not an alarm: it never wears vermilion, which stays for a paused run (an approval) and for faults. It is the owner's turn to answer, so it takes the "you can type here" colour.

- A flat `surface` folio, `card` radius, `shadow-card`, in two halves. The upper half is the Bot speaking: a meta line (a `cobalt` question glyph and **Question for you** in 12/500 `cobalt`, then the source and "Asked while you were away" in `ink-3`, the time in mono on the right), the title in `card-title` only when it is not just the question's first line, the question in the reply serif at 16/26, then any context blocks (markdown, kv, metrics, diff).
- The lower half is the owner's **reply tray**: `well`, a 1px `line` top edge, holding the controls from the first one down and the actions — primary submit, a quiet **Not now** (`pressed` on hover), and on the board "Don't suggest this again" at the end. ⌘/Ctrl+Enter submits from anywhere in the tray.
- Choices (one or many) are chips that wrap when every label is short and plain, else full-width rows with room for a hint. Resting: `surface` with a `line-strong` ring, `ink-2` label. Picked: `cobalt-pale` with a `cobalt` ring and `ink` label; the 14px box (many) or dot (one) fills `cobalt` and its tick settles in over 200ms. Switches sit on `surface` rows in the tray.
- Answered or put away, the tray goes, the question turns `ink-2`, and the meta line reads **Answered** (an `emerald` check) or **Put away** in `ink-3`. The answer itself is the owner's next turn in the thread.

### Status lamp

- A 7px dot, or 9px when it sits on a crest's top right corner (where the crest's own badge is at larger sizes) with a 2px ring in the ground color. States:
  - Working: `lamp`, breathing.
  - Live connection: `lamp`, solid. A call, a mounted drive, a running container: something connected right now.
  - Needs you: `vermilion`.
  - Starting: a hollow 1.5px `cobalt` ring.
  - Stopped: a hollow 1.5px `ink-3` ring, only where the machine is the subject (Containers, the machine panes) and for a run paused on someone else's answer.
  - **A Bot at rest has no lamp**, box up or not: a message or an automation starts a stopped Bot, so the box is not the owner's concern. It reads "Last active 2 h ago" in `ink-3`, and Start/Stop stays on the machine rail.
- Color changes crossfade over 320ms. When the state becomes **Needs you**, the lamp fires **one** ping: a `vermilion` circle scaling ×4.2 while fading from 55% to 0 over 900ms. It never loops.
- The status word next to the lamp crossfades too: old word out, new word up 4px, 240ms. Use `emerald` for Working, `vermilion` for Needs you, `ink-3` for Stopped.
- A lamp is never the only signal. It always sits next to a word or the ribbon; on a crest corner in the rail the word is the tooltip.
- **What it is doing** is one line everywhere, first match wins: Needs you, Waiting on a person, the task from its Taskboard with `2/5` in mono, Using + the tool row's app ("Using Python", the present tense of the thread's "Used"), else Thinking. **Working** is left for counts ("2 at work", "Working on 3 things"). Every surface takes it from `statusLook.ts` and draws it with `Doing.tsx`: the crest's lamp alone, the line, or the list of live runs.

### Crests

- A crest is a **Stack**: a small head with a face on one to three rounded layers, on its own rounded tile (corner 24% of the tile). A Bot is one of eight shapes (wobble, duo, pyramid, tower, blocks, hourglass, tilt, coins) in one of the eight hues; the shape tells Bots apart, the hue is decoration. The same character, wobble in green at rest, is Silo's mark. It is flat: no gradients, no shading, no outline. The geometry is `web/src/stack.ts` (ported to iOS as `Logic/Stack.swift`), the tokens and the designer's reference drawings live in [brand/](../brand/README.md), and `stack_test.ts` holds the renderer to those drawings byte for byte.
- **It acts out what the Bot is doing** (`crestState` in `statusLook.ts`, most pressing first):
  - **needs you**: the head pops up off the layers, wide eyes, two ticks beside the gap, a white badge with "!".
  - **working**: the pieces get shorter and restack higher over a dashed layer sliding in; dash eyes.
  - **listening** (words in this Bot's composer, or a call hearing you): the head lifts and tilts, bright eyes.
  - **done** (a Feed post nobody has read): everything centres, happy eyes, a badge with a check.
  - **asleep** (the box is off, or the run waits on someone else): the layers flatten, the head sinks, closed eyes, two z's.
  - **idle**: the shape's own face.
- **Sizes:** 76px and up draws everything; under 76 the smile goes and the eyes grow; under 48 the mark fills the tile and the badge is not drawn (the lamp on the crest's top right corner is the badge); under 20 only the resting face, centred, with the largest eyes. 16 is the smallest; rows use 28 to 44.
- **Motion** (`index.css`, "The Stack"): each piece is its own element and slides to its new place in 220ms ease-out, with a small overshoot (`ease-pop`) entering listening (180ms), needs you (300ms) and done (200ms), and a 600ms slump into asleep; new eyes fade in over 100ms. Each state has one loop: at rest the eyes blink every 4 to 7s (each crest on its own clock) and once on hover of a `blink` host; working slides the dashed layer in and out with its outline crawling while the pieces sway 2 units in turn; needs you bobs the head 1.5 units every 2s after the badge pops in; done draws its check; asleep drifts the z's up. A crest under 20px never loops. With reduced motion nothing loops or slides: a change of state is one 150ms fade. iOS slides the pieces between states and runs no loops.
- **Never the only signal.** A crest beside its Bot's name and status line is decoration (`aria-hidden`); alone (the rail) it is an image named "Name, state".
- Picker: a **Shape** row (the eight shapes in the current hue; selected cell `cobalt-pale` with an inset 1px `cobalt` ring) and a **Color** row (each hue's ground as a dot with its `b` stop at the centre; selected `0 0 0 2px surface, 0 0 0 4px cobalt`). A new Bot starts as wobble in a hue no Bot of its Workspace wears yet.

### Rules

- Every action has two rules, and the page shows one side at a time behind a **Calls | Results** pill switch under the title: Calls is what the Bot may do (Allow / Auto / Ask / Deny), Results is what happens to what comes back before the Bot reads it (Pass / Check / Flag / Withhold). The same rows, the same four-way segment, the same order of meaning: through, a model decides, a middle way, never.
- The legend and the policy panel follow the side: the auto-approve policy for Calls, the output policy for Results (empty means the built-in one; **Start from the built-in policy** loads it to edit).
- A row with no result to filter (a secret, a channel send) is not on the Results side.
- In the thread a filtered result adds one quiet word to its tool row's tail: **Flagged**, **Marked untrusted**, **Unchecked** in `ink-3`, **Withheld** in `vermilion` (it is the one the owner should look at). A withheld row's body opens with "Withheld from the Bot": what the Bot was not given. No badge, no card of its own.

### Section tabs (Settings, the Workspace page)

- A Bot's Settings (under its tab bar) and the Workspace's settings open with a 56px head on `canvas` with a `line` bottom edge: the section name in `card-title`, then its tabs.
- Tabs are 32px tall, 13px/500 in `ink-3`, with a 15px icon. Hovering fills `well` and turns the text `ink`. The active tab is `ink`.
- A single 2px `cobalt` underline **slides** to the active tab (transform + width over 280ms `ease-quiet`). It doesn't re-render per tab.

### Right rail and split

- **Rail:** 48px wide on `well` at the right edge of every Bot page (18px icons in 36px hit areas, `control` radius). It holds every page of the Bot that is **not pinned** to the tab bar (see Conversation tabs), in a fixed order: **Dashboard** and **Main chat** once unpinned, **Automations** (timer), **Artifacts** (package), **Memories** (brain), **Knowledge** (library), **Feed** (inbox, an 8px cobalt dot while it has unread posts) and **Channels** (radio); a 24px hairline; the machine, **Files**, **Desktop**, **Console**, **Changes**, then **Mail** while the Bot has an address; a spacer; then **Settings** (gear, the cobalt dot while the audit has unseen lines) and the power glyph for Start Bot / Stop Bot, which is never a tab. A pinned page leaves the rail.
- **Names on hover:** every rail icon has a `Tip` to its left (not a native `title`): the page's name, and under a hairline "Right-click to pin it or open it in the split view." The tips warm, so running the pointer down the rail reads every name.
- A press opens the page **as a tab** (it joins the strip and stays until closed). A right-click opens the tab menu (**Open as a tab**, **Open in split view**, **Pin to the tab bar**). An icon drags onto the bar (to pin or place it) or onto the page (to open it there or in the split); a tab dragged onto the rail is unpinned and closed, and the rail fills `cobalt-pale` while it would take one.
- The page's icon is a `surface` well with a `line` ring and a 3px `cobalt` bar on its left edge; the split's is a `surface/60` well with the bar at 40%.
- **Split:** any tab but the empty New chat can stand beside the page, from its menu, by dragging it onto the page's right part, or from a pane's own head. The split and the page share the row (half by default, kept between a quarter and three quarters, never under 320px); the edge is a `line` hairline that thickens to 3px `line-strong` on hover and takes the drag; a double-click evens it. A split page or chat has a 36px head (its glyph in `ink-3`, its name in 13/500, **Open as the page** and **Close split view**; a right-click is its tab menu); a machine pane has no head of its own and puts the same two controls at the end of the header it already has (the hatch's bar in white at 70%, the Files crumb bar in `ink-2`). A pane that is the page offers **Open in split view** there instead. On a stopped Bot the controls float in the corner of the Start well. A chat in the split is a conversation of its own, with its own composer.
- **Opening the tab in the split swaps the two**: the page goes beside it. Moving a pane between the page, the split and away never reconnects the desktop or loses the place in Files, and two panes can be open at once. Which tab is split, and how wide, is remembered in the browser per Bot.
- **Dragging a tab** over the page lays two drop zones over it, the page (**Open here**) and its right 38% (**Open in split view**): a `line-strong` outline at rest, `cobalt-pale` with a 2px `cobalt` ring and the words under the pointer. They cover the desktop's canvas too, so a drop always lands.

### Sidebar

- 280px wide on `well`, with no right border, on every signed-in page from 960 up. From the top:
  - The Silo mark (28px) and "Silo" in `card-title`, in a 56px head, with **Hide the sidebar** (a panel glyph in a 36px hit area, Ctrl/⌘+B) at its end.
  - **The Workspace**, one 40px row: a press target holding its 24px tile (a `well` square with a `line` ring and the Workspace's one or two letters in `ink`), its full name in 13.5/500 and an up-down chevron in `ink-3`; and beside it a gear in a 36px hit area. The name opens a `shadow-slip` menu under itself, as wide as the press target: a `section` "Workspaces" head, one 40px row per Workspace (a 24px tile, the name in 13.5/500, a `well` role chip unless it is the user's own, the current one with the 3px `cobalt` bar), a hairline, and **New workspace**. Picking a Workspace opens the Bot last opened in it. The gear opens the Workspace's settings and is lit (`surface`, `line` ring) while they are open.
  - A `section` head **Bots** with `+` for New Bot in this Workspace (not for a guest).
  - **The Bots, as a list of conversations**, the one with the newest message first; a Bot nobody has written to comes after, newest made first. **A grip puts them in the reader's own order**: six dots in `ink-3` in the row's left gutter, shown on hover or focus (always in the sheet, which has no hover, in a 28px gutter of its own). Dragged, the row lifts to `surface` with `shadow-float` and follows the pointer within its list while the others slide aside; focused, the arrow keys move it, and Escape puts a dragged row back. From then on the list keeps that order (a Bot made since comes first), remembered in the browser per Workspace, and its head gains **Sort by newest message**, which goes back. Rooms do the same. A row is 50px with `control` radius: a 36px crest with its lamp on the corner, the name in 13.5/500 with the time of its last message in 11px `ink-3` at the end of that line (14:05 today, Thu this week, 3 Nov before that), and under it one 12.5px line: what the Bot is doing now in that state's color while it is doing anything (**Needs you** in `vermilion`, its task or "Thinking" in `emerald`), else its last message in `ink-3` (yours opens with "You:" in `ink-2`), else "No messages yet". A cobalt count pill ends that line while its Dashboard or Feed holds something unread. Hover fills `pressed`; the open Bot's row is `surface` with a `line` ring and the 2px `cobalt` bar, and under it sits what is also at work with no tab of its own (automations, channels, subagents) in a `well` inset.
  - **Rooms**, a `section` head with `+` for New room, then the Workspace's rooms the reader is in, newest first until dragged: rows like a Bot's, the room's first two Bots' crests overlapped (one 36px crest for a room of one Bot), a lamp while a Bot there works or needs you, the name and the time, and under it the last line as "Writer: …", with the cobalt count of what is unread.
  - **Call** is on every row, over its end: a 28px circle with the phone glyph, `surface` with a `line` ring at rest, `ink` on the open row and under the pointer. It rings the Bot in your main chat. While it connects it is a breathing dot; during the call it is a `well` pill with the green lamp and the call's clock, which leads back to the call.
  - Pinned to the foot above a `line` hairline, one row: the account (a 21px `ink` circle with an `on-ink` initial, then the email in 13px `ink-2`; lit while Account is open), then 36px icons for Admin (wrench, admins only), the theme toggle (moon in the light, sun in the dark) and Sign out.
- **Folded**, the sidebar is a 56px rail on `well`: the mark, **Show the sidebar**, the gear and `+`, then the Bots as 32px crests in the same order (the lamp on the corner, a cobalt dot while something is unread, the open one lifted with the cobalt bar; a Tip to the right names the Bot and what it is doing), and the account's initial at the foot. Rooms, Call and the Workspace switcher are in the whole sidebar. The choice is kept in the browser (`silo.sidebar`).
- **The Workspace's settings** (`/w/$spaceId`, the gear) are the section-tab frame (56px head, tabs, sliding underline). The head opens with the Workspace's 24px tile and name, which is not a link: there is no overview of the Bots here, the sidebar is that list. The bare address opens the first tab the reader may see.
    - Each tab below is shown only to the roles it is for:
    - **Connectors**, **Skills**, **Drives** (builders): everything its Bots share, kept once. Each card says which Bots use it and carries **Choose Bots** (a `shadow-slip` list with a switch per Bot you manage); adding asks which Bots in its last step. A resource someone signed in to shows "Signed in by Alice" and a `well` chip **Personal** or **Shared**; its lender alone gets **Share with workspace** (armed: "Click again: Bots act as you") or **Make personal**. Sign-in on a Workspace with other people asks **Only my Bots** | **Anyone in Acme** (armed).
    - **People** (everyone): a `surface` list — a 28px `well` initials circle, the email, "On 3 Bots", the role as a small ChipRadio **Admin | Member | Guest** or an Owner chip, and Remove/Leave; open invite links under it. Invite and Remove are pages of their own: Remove lists each Bot only they manage with a ChipRadio **Make someone manager** | **Take it over** | **Delete it**, then what is deleted with them and what is signed out, and one armed button.
    - **Rules** (admins): the Bot Rules page's own sections, Calls | Results switch and segmented controls, read as "the least strict any Bot here may be" — Allow (and Pass) is no limit, so a fresh Workspace reads all Allow. The policy panel above them is the text every Bot's gate reads before its own.
    - **Activity** (admins): one line per event, the actor and when in `ink-3`.
    - **Settings** (everyone): name and letters, Membership with Leave…, Ownership with Transfer, for admins **Other Bots** (dimmed `surface/70` cards of the Bots they are not on: a 40px crest at 60% with the Tip "Only people on Scout can open it.", the people's 20px initials circles, a grant count, an armed Delete; never a link), then Dangerous.
- **Below 960** the sidebar is a **sheet from the left**, the same column at `min(21rem, 86vw)` over a page dimmed with `ink` at 30%, with `shadow-slip`: the same head, Workspace, Bots and foot, a Bot row 57px tall. The menu glyph that opens it heads every narrow top bar (a 40px hit area; an 8px dot on it while another Bot of the Workspace needs you, `vermilion`, or has something unread, `cobalt`), and a swipe in from the screen's left edge pulls it out under the finger. A press on a row or its Call, a swipe back to the left, a press outside, Escape or any page change puts it away. A page with no top bar of its own (the Workspace's settings, Account, New Bot) gets a 48px one on `well`: the menu glyph, the Silo mark and the page's name.

### Rooms

- A room is a page of its own (`/rooms/$id`): a 56px head (the name in `card-title`, the room's Bots as 24px crests overlapped, **Stop all** while one works), the thread, and a 300px `well` column beside it, shown and hidden by the people glyph in the head (wide, it stays as the reader last left it, open at first; below 960 it takes the page and starts shut): the name, **Who answers** (**Every Bot decides** | **Only who is named**), the Bots and the people as `surface` rows, what may be added as outlined chips (one that may not, struck through, says why), then Leave and an armed Delete.
- The thread is the chat's column. A person's message is the `well` bubble (yours on the right, others' on the left under their email); a mention in it is `cobalt` 500. A Bot's message is its 28px crest, its name and time, then the reply in the serif; a second message in a row drops the head. Silo's own lines (who joined, why the Bots wait) are one centered `meta` line in `ink-3`.
- Over the composer, one line per Bot at work: its lamp, its name, "is thinking…" or "is using …" in `ink-3`, or "waits for your approval" in `vermilion`, and for its managers **See its work** (its seat).
- The composer is the chat's card with a row of `@Name` ghost chips that type a mention, and the Send arrow. There is no Stop on it: a person writes while Bots work.

### Conversation tabs

- A 44px bar on `well` across the top of every page of a Bot, from the sidebar to the right rail, with a `line` hairline under it. **Every page of a Bot can be a tab**: a chat, the Dashboard, the pages of the rail, the machine's panes, Settings and Runs. Tabs are 36px, sit on that hairline, and carry 13/500 labels in `ink-2` (`ink` under the pointer, where a `pressed` pill fills behind them), with a 15px glyph for a page. **The open tab is the page's own `canvas`, joined to the page under it** (top corners in `control` radius, a `line` edge on three sides, no hairline beneath) with a 2px `cobalt` bar on its top edge that grows in as the last one shrinks out. The tab in the split is a `surface/70` pill with a `line` ring and a 12px `cobalt` split glyph after its name.
- **Pinned tabs** stand first and have no ×: by default the **Dashboard** (layout-grid) and the **Main chat** (speech bubble). Any page or chat can be pinned from its menu, or by dragging it among them; unpinned, a page goes back to the rail (the Dashboard and the main chat too). What is pinned and in what order is each Bot's own, remembered in the browser. The Dashboard ends in a `vermilion` count pill while an approval waits, a `cobalt` one with only something new there, a breathing lamp while the Bot works on the board; a chat ends in the lamp while it runs or is on a call; the Feed and Settings end in their counts.
- After a short hairline, **the strip**: the pages opened from the rail and the side chats, new ones at the end, in the viewer's order (a drag reorders it), so a reply never moves a tab. A side chat shows its title (cut at 220px); a page its glyph and name; each ends in a 21px **×** that fades in under the pointer and stays on the open tab. A double-click on a chat's title renames it in place. Someone else's chat, opened by a manager, is a tab while it is open, led by their initials. The strip scrolls sideways under a `well` fade, and the open tab is never out of sight.
- **The tab menu** (a right-click; a long press on a finger) is one `shadow-slip` menu wherever a tab stands: its name as a `section` head, then **Open in split view** / **Close split view**, **Pin to the tab bar** / **Unpin from the tab bar**, a hairline, **Rename** for your chat, **Close tab**. 32px rows, a 14px `ink-3` glyph, the arrows and Enter move through it.
- **Dragging** a tab shows a 3px `cobalt` mark where it would go: among the pinned it is pinned there, in the strip it is unpinned and placed. With nothing pinned the pinned place is a "Pin here" outline while a tab is dragged.
- **× closes a tab; it never deletes.** A chat is put away with everything in it; closing the open tab opens its neighbour, else the last pinned one.
- **+** follows the strip: a new chat, which is a tab named "New chat" with no chat behind it until a message is sent.
- At the end of the bar, the **arrow** (a chevron, led by the count of closed chats in mono `ink-3`) opens a 340px `shadow-slip` menu under itself: **Closed chats**, newest activity first, 36px rows with the title and its last day in 11px `ink-3`; a press makes it a tab again and opens it, and an armed trash at the end of the row deletes it for good ("Click again to delete"). Under a hairline, **Team**: everyone else's chats on a Bot several people use (managers only), which only open. Past eight rows a filter field heads the menu. On such a Bot the people's faces follow the arrow.
- **Below 960** the bar is the **strip** under the Bot's top bar, 40px on the same `well`, so the two read as one head: a pinned page is its glyph alone (its mark beside it), the main chat and chats keep their words, side tabs are 92–176px, and the faces are left out. Only the open tab carries its ×; a long press opens the tab menu (a finger has no right-click), and the arrow's menu is where a chat is deleted. There is no split.
- Titles are generated from the first prompt. Rename with the menu or a double-click.

### Automations

- The list (`/bots/:id/automations`) is a `Panel` for the lone Heartbeat, then a **Scheduled** `Panel`. The Heartbeat row sits on a `well` band (the only one) with its 8px mark lifted to `surface`, and a quiet caption beneath — "Every Bot has one, and it cannot be deleted."; tone, not a pin or the word, sets it apart. A row is an 8px mark well, the name in 13.5/500, a line of `meta` (`describe(schedule) · Next …`, or "Paused" / "Running now" / "No schedule — never runs on its own"), and a switch on the right. A live run shows the lamp, and what it is on takes the place of `Next …`; a failed last run a `vermilion` "Last run failed". The switch pauses without clearing the schedule.
- Marks (`AutomationMark`, lucide's 24px grid and 2px stroke): a scheduled automation is the timer. The **Heartbeat** is a pulse trace, a flat line while it never runs on its own (no schedule, or paused), so the row says whether it beats before the caption does. The **Dashboard** curator is the board itself, a wide widget over two small ones. Both answer a hover on their row, once: the trace draws itself again (640ms `ease-settle`, dash offset), the board's last tile fills (200ms). Nothing loops; reduced motion keeps only the fill. The log page puts the same mark on a `surface` well beside the name.
- New automation (`/new`) and the inline Edit drawer share one form: Name, a Schedule picker (every N minutes / N hours, daily, chosen weekdays, monthly, or raw cron) with a plain-English line as you edit, the Prompt in the same `PromptWell` as SOUL, and an Active switch. Save is primary; Delete is an armed ghost (hidden on the Heartbeat).
- A run's log (`/bots/:id/automations/:id`) reuses the chat `Thread`. The header carries the name, description, Edit, and **Run now** / **Stop**; the tail is the shared thread. Each run opens with a **RunMark** divider — a hairline, a timer glyph, "Ran Today 09:12" in `ink-3` — because the message is the automation's own prompt, not something a human typed (the prompt is its tooltip). No user bubble, no composer.

### Subagents and the Taskboard

- **Taskboard**: a strip at the top of a chat's thread, only when the board has tasks. Folded, it is a 36px `well` bar: chevron, checklist glyph, **Tasks**, `done/total` in mono `ink-3`, one chip per assignee (a name in mono on `pressed`), and a 2px `emerald` progress hairline along the bottom. Open, it lifts to `surface` + `shadow-card` and lists every task: a square check (`emerald` fill when done), `#n` in mono, the assignee chip, the text (struck through in `ink-2` when done), and "done by … · note" in `ink-3`. An armed **Clear board** sits at the end. On a subagent's page the tasks that are not its own are dimmed.
- **Tray**: between the thread and the composer while a chat has subagents. One flat 232px folio per running subagent: `surface` + `shadow-card`, `card` radius, no rule or accent. The first line is the name (`ink` 500) with the elapsed time in mono `ink-3` on the right. The second line is its status line: what it is on in `emerald` with `2/5` in mono `ink-3` (its own tasks), **Needs you** in `vermilion` while it waits on a slip. On hover it lifts 1px to `shadow-float`, and a mini × (vermilion on hover) fades in where the elapsed time was. **Stop all** appears with two or more. A trailing "N finished" control opens a `shadow-slip` menu of the finished ones. The cards scroll sideways; they never wrap. A background job is a card of the same folio: the terminal glyph, its name and clock, then its progress (or its state) and its newest output line in mono, with the 2px `emerald` bar along its foot; a press opens the end of its log over the tray (`shadow-slip`, a `well` body pinned to the newest line, **Stop** while it runs). Ended jobs join the "N finished" menu with their outcome (Done in `emerald`, Exit N in `vermilion`, Stopped or Lost in `ink-3`).
- Subagents get no colors of their own: color stays a signal (lamp, status word), never an identity. A name is always shown as text; on the Taskboard it is a mono chip on `pressed`.
- **Subagent page** (`/bots/:id/run/:chatId/agent/:agentId`): "Back to the lead", the name, its status line (once finished **Done**, **Failed** or **Stopped**), model in mono, a **Brief** fold (Goal, Context), and **Stop** while it works. Then its Taskboard and the shared `Thread`, with no composer — only the lead talks to it. Messages from the lead render as a `well` figure with an `ink-3` rule captioned "From the lead", not as a user bubble.
- **Wake report**: a lead's run that was woken by finished subagents opens with a fold row "Subagents finished · scout ✓ · writer error", each name linking to its page; the report the lead was handed is folded inside.

### Drives

- **List** (`/bots/:id/drives`): one `surface` folio per drive — a 40px provider mark on `well` — the provider's real logo, like a connector's own image (the one place brand colors appear outside crests); protocols without a brand (WebDAV, SFTP, SMB, S3-compatible) get an `ink-2` line glyph, the name in 15/600 with the provider and Read-only as `well` chips, the path in mono with a copy button, then lamp + word: **Mounted** (`lamp`), **Connecting…** (hollow cobalt ring), **Reconnect needed** / **Waiting for an admin** / **Needs details** / **Error** (`vermilion`, plus the 2px vermilion ribbon on the folio). The provider's own error words sit after the word, truncated, full text in a Tip. Actions: **Reconnect** (primary, only when the sign-in expired), **Open in Files** (lands the Files tree in that drive), Edit, armed Remove.
- **Empty state**: a card with ten popular providers as quick tiles (mark over name, five across) and a cobalt “All 15 providers” link.
- **Gallery** (`/new`): autofocused search, then providers grouped by category under `section` headings, two up. A provider an admin has not set up stays visible but quiet (`ink-3`, “Needs admin setup”) with a Tip that says who has to act; for admins, clicking it opens Admin → Drives.
- **Add / edit** (`/new/:template`, `/:driveId`): one page of numbered step cards, not a modal wizard — **Connect** (the provider's questions, then **Sign in with Google** in a popup, turning into “Connected as …” with **Change account**; or **Test connection**, which answers in place with an emerald “Connected. Found N folders.” or the provider's words in a vermilion well), **Choose what to mount** (pickers filled from the provider, and a folder picker that walks one level at a time with a crumb trail and **Mount this folder**), **Name and access** (the name as mono with a live `/workspace/drives/<name>` preview, a Read-only switch, collapsed Advanced settings). Later steps stay visible at reduced opacity until the step before is done; a done step's number becomes a check.
- **Admin → Drives**: one collapsed folio per provider that needs an OAuth client, grouped by category, with **Ready** (emerald word) or a quiet “Needs setup” chip. Open: the setup guide, the exact redirect URI with a copy button, and the fields. Secrets are write-only (`••••••••` with Replace and an armed Clear); a value set in the environment is locked and names its variable.

### Skills and Channels

- Both list pages wear the Connectors frame: a `silo-page`, a title with its `Count` and one calm sentence, then the toolbar — `TabPills` (a `well` tray, the open tab lifted at the same weight, each with its `Count`) and the `ToolbarSearch` field with its ⌘K hint — over a two-up grid of `surface` cards (`shadow-card`, `shadow-float` on hover). Empty and no-match states are dashed or `surface` wells with one next step, never a bare sentence.
- **Skill Hub** (`/skills`): **Personal | Library**. A skill card is a 48px scroll mark on `well`, the name in 15/600 with a `Catalog` chip for the embedded ones, two lines of description, and a hairline footer with the source in mono (a GitHub URL shrinks to `owner/repo`), **Inspect**, and an armed **Remove** where it applies. The whole card opens the hatch. Personal opens with the install band: a `well` panel (not a card) holding the URL field, **Install** and **Upload zip**; a zip can be dropped on it, and the band takes a 1.5px `cobalt` ring while one is over it. Library groups into **Catalog** and **Added by admins**. The Bot's Skills tab is the same card with a switch top-right and a footer word, **In the prompt** (`emerald`) or **Off**.
- **Add a channel** (`/bots/:id/channels/new`): one card per adapter in the Connectors "featured" style — the real logo in a lifted tile on a faint `cobalt-pale` corner, the name in 19/600, `well` chips for how it signs in (**Bot token** / **QR login**, **One chat**), the description, three emerald-check points, and a full-width **Add Telegram** (**Add another** with an emerald "In use" when the Bot already has one). A footer callout points at Connectors for email and calendar. The list's empty state offers the adapters as quick tiles.
- **Add / edit a channel** and **Setup** are two columns, not a narrow strip on the left: the form in numbered `Step` cards (**Connect**: name and credentials, short fields side by side and tokens full width; **Behavior**: reply mode, the Enabled and Deliver toggles as `well` rows, the prompt) beside the adapter's guide in a sticky `well` panel that scrolls on its own. Below 1024 the guide is a shut fold above the form. Setup stacks a status strip, the QR (**Link your device**), the **Target chat** panel (bound state, the adapter's actions, the picker, set-directly) and, on adapters with no target, an **Actions** panel. A channel that needs you wears the 2px `vermilion` ribbon.

### Inputs

- 36px, `surface`, with an inset 1px `line-strong` ring and `control` radius. Label above in `label` `ink-3`, always visible.
- Focus: a 1px `cobalt` ring plus a 2px `cobalt` outline at a 2px offset. Error: a `vermilion` ring plus a 12px `vermilion` sentence below.
- Placeholders use `ink-3` at full strength.
- Secrets render as `••••••••` in mono, with no eye and no copy button, only Rotate or Delete.

### Switch

- The track is 44×26: `pressed` with an inset `line` ring when off, `ink` when on. The knob is 20px white with a hairline ring and a small shadow.
- **While pressed, the knob stretches to 26px** toward where it's going. It slides over 260ms `ease-quiet`.
- There are no On/Off labels. Clicking the switch doesn't trigger the row's own click.

### Feedback patterns

- **Copy:** the icon morphs into an `emerald` check (rotate ±30°, scale .5 → 1) for 1.5s, then morphs back.
- **Save:** the button reads Saving… with an inline spinner, then Saved with a check that pops in (scale .6 → 1 with `ease-settle`), then after about 1.7s quietly reads Save again. The button itself is the feedback.
- **Destructive (Delete Bot, Reset, remove connector):**
  - The first click **arms** the button: it gets a `vermilion` fill and the label "Click again to delete", with a 3px white bar along the bottom that drains over 3s. When the bar runs out, the button disarms.
  - The second click performs the action and briefly shows "Deleted · Undo" where undo is possible.
- **Loading lists:** skeleton rows in `well` with a slow shimmer, not spinners. Reserve space so nothing shifts when content arrives.

## 7. Layout

- **Shell:** the sidebar (280px) plus main. Break at **960** (`wide:` / `max-wide:`). Below 960 the sidebar is a sheet from the left, and the right rail of a Bot a sheet from the right: each column keeps the side it stands on.
- **Bot view:** the conversation tabs across the top, the page on `canvas` under them, and the right rail (48, `well`). The main chat is the page a Bot opens on. What used to be a second sidebar is gone: its conversations are the tabs, its pages are the rail's icons, and Call is on the Bot's row in the sidebar.
  - Every page is a tab; the rail holds the ones not pinned, and any tab can stand in the split beside the page (Files, Desktop, Console, Changes and Mail included). Mail needs no machine and shows only while the Bot has an address.
- **Sections:** **Settings** is `General`, `People`, `Rules`, `Secrets`, `Tunnels`, `Containers`, `Audit`; the Workspace page is `Connectors`, `Skills`, `Drives`, `People`, `Rules`, `Activity`, `Settings`. Each is a head with tabs over the open page. Add, edit and setup flows are their own routes, so the browser Back button works.
- **Pages beside the conversations:** **Automations**, **Artifacts**, **Memories**, **Knowledge**, **Feed** and **Channels** are the top of the right rail until pinned, each opening as a tab. Below 960 they are rows in the rail's sheet. **Mail** is with the machine.
- **Dashboard:** the Bot's board, no title and no explaining sentence. One `meta` line in `ink-3`: "Curated Today 09:12", a dotted-underlined "next Tue 10:00" (or "no schedule") that opens the Dashboard automation, a quiet Look again glyph; while the Bot works on the board the line is the breathing lamp and a shimmering "TestBot1 is working on the board" with **Watch**. **Arrange** (ghost, right) turns the corners into a width chip (¼ ½ 1/1, a press moves to the next), a height chip (×1 ×2) and an armed remove; widgets drag to reorder; **Done** saves, and the owner's place then wins over the Bot's. Then what waits on the owner, two up: approvals as slips on the 2px `vermilion` ribbon, then the Bot's asks (see **Ask card**). Then **Since you last looked**, the Feed's unread posts for this visit (cobalt dots; a row opens in place to the serif body with **Quote in a new chat**; **All in Feed** in cobalt). Then the widgets on a 4-column grid (2 below 760px of page, 1 below 480), packed dense. A widget is a flat `surface` card: title in 13/500, the source and data age in mono `ink-3` at the end; Refresh and **Ask about this** fade in over that corner on hover. A changed widget has the 6px cobalt dot for the visit. Kinds: **note** is the Bot's own words in the reply serif; **stat** a 34px Geist number with a mono unit, a caption and an ink hairline sparkline with its last point marked; **chart** the same hairline or bars (`ink-3` with the last in `ink`); **list** and **table** rows with hairlines, numbers right-aligned in mono, row actions fading in like a chat row's rename; **timeline** times in mono on a rail with the `cobalt` now-rule (the board's one "you are here"); **status** lamp + mono name + word (`emerald` up, `vermilion` down, `ink-2` degraded, hollow off); **checklist** the Taskboard's square checks; **progress** a number and a 3px ink bar; **kv** a structured hairline fact sheet (flat or titled sections, optional links, copy buttons, and muted/status tones); **breakdown** a headline total, one 8px segmented bar, and hairline share rows with right-aligned mono values and percentages; **compare** a side-by-side criteria matrix for 2–6 options with a subtle `cobalt` top rule on a highlighted option and check/minus marks for booleans; **app** a live artifact app in the hatch; **map** the basemap re-inked in the page's own palette, light and dark (land `canvas`, water a pale cobalt tint, roads and borders hairlines mixed from `ink`, names in `ink-2`/`ink-3`, never a third-party map's colours), with the Bot's layers as the only saturated thing on it: places as round **pins** ringed in `canvas` (a badge of 22, 28 or 36px wearing a line icon from a closed set or a mono mark of up to three characters; with neither, a 10, 14 or 20px dot; every pin takes a press on at least 28px; hover grows it a tenth, the picked one keeps that and gains a 2px `ink` outline; its name is in a Tip and, on the basemap, beside it), routes as lines over a `canvas` casing, areas a 12% fill with a thin outline, connections thin great-circle arcs, each in its layer's tone (`ink` by default; `cobalt`, `vermilion`, `emerald`, `muted`), and certainty by line alone (solid confirmed, dashed probable, dotted possible; a pin is filled when confirmed, else a `surface` badge with a dashed or dotted ring and its icon in the tone). A press opens a small `surface` card in the map's lower left (name in 13/500, detail, mono coordinates with copy, **Open in** and the map apps as cobalt words); under the map a compact wrapping strip of legend keys (swatch or shared icon, truncated name, mono meta; folded past 6 behind `+N` and bounded in height so it never crowds the map; pressing a key focuses its layer — a route with its card — and pressing it again resets to all layers). Zoom buttons top right, Expand top left, attribution folded into the corner; the page scrolls past a map freely until the map is pressed (then the plain wheel zooms until the pointer leaves, never asking for Ctrl; two fingers on touch-only screens); expanded or opened in the artifact overlay, the map fills the screen and the plain wheel and one finger are its own. No rotation, no tilt, no teardrop pins, no pictures or emoji on a pin, no drop shadows on markers. No colour on deltas. Under a widget: its buttons (first run action secondary, hand actions ghost with a speech glyph, `confirm` ones armed), "Couldn't refresh" in `ink-3` with the error in a Tip, and the receipt line (emerald check, the result in `ink` 500, a hairline, "by you · 09:31"). The ask bar is pinned to the foot over a canvas fade: the composer's 18px card and Send, a picked widget as a `cobalt-pale` chip. Empty, the board is the `display` line "Nothing on the board yet", one sentence, the ask bar and four suggestion chips.
- **Feed:** a journal, not a conversation and not an inbox: posts are read where they stand. A `silo-page`: the title with its count, one sentence, a search field, then filter chips by source (All, Automations, Chats, Channels, shown once there are two sources). Under each day's `section` label (Today, Yesterday, then the weekday and date, the day's count in mono at the right) one `surface` sheet holds that day's posts, newest first, a hairline between them. A post is a 12 `ink-3` line (a 6px cobalt dot while new for the visit, the clock in mono, then the source, which links to its automation or chat), its title in `card-title`, and the body whole in the reply serif (`Md`). Only a long post (past 900 characters or 12 lines) is cut to nine lines, with **Read more** in cobalt; what is new is shown whole while that is three posts or fewer. Under the body, quiet 12.5/500 `ink-3` words, never buttons and never a reply box: **Discuss** (the main chat, Ctrl/⌘ for a chat of its own), **Discuss in a new chat**, and for a manager the armed Delete at the right. Nothing opens, closes or has a chevron. Thirty posts are drawn until **Show older posts**. A chat that opens from something the Bot made starts with one `well` card on a 3px cobalt rule, captioned in 12px `ink-3` with what it is (Inbox "From the Feed", grid "Widget on the Dashboard" or "Asked on the Dashboard"), the source and the time: a post or an ask in the reply's `Md` (an ask's title in 15/500 above), a widget drawn again as the board draws it, read-only, on its own `surface` card. Read-only — no composer. A quoted post opens its chat as a `well` card with a 3px cobalt leading rule and a “Quoted from the Feed · source · time” caption.
- **Changes:** a right-rail pane with the same 40px bar as Mail — the compare glyph, "Changes", `/workspace` in mono 12/`ink-3`, then the pane actions. The body is one `surface` list with hairlines, newest first, one row per stretch between two snapshots: who was at work in 13.5/500 ("Chat “Tidy up”", or "Outside a run"), mono time on the right ("Now" for what is not snapshotted yet), then the file count and git's `+12 −4` in mono `ink-3` — no colour on the counts. A row opens in place into its files (32px rows: the path in mono, cut at its start so the file name stays, a status word only when it is not a plain edit, counts or sizes on the right), and a file opens into its diff: a `well` mono block that scrolls on its own, line numbers in `ink-3`, additions `emerald` and deletions `vermilion` as text only (the thread's diff colours; no tinted line backgrounds). A file with no diff to show says why in one `well` sentence (too large, not text, a repository of its own). **Putting things back:** an open change ends with a secondary **Undo this change** (the undo glyph) and an open file with a ghost button named for what it will do — **Restore this file**, **Remove this file** for one the change added, **Bring this file back** for one it deleted, **Move this file back** for a rename — beside the `ink-3` words "As it was before this change." Both are armed ("Click again to put 4 files back"). A file with no content in the history (too large, a repository) has no button. What a restore did is one `well` sentence above the list, including what it left alone and why, until the reader opens another row; the restore then heads the list as **Restored by you**, and undoing that row is how a restore is taken back. The footnote says what is left out. No badge on the rail icon. Once the Bot has a drive, a `well` pill switch (**Workspace** | **Drives**, no counts) sits above the list. **Drives** is the journal: the same list, a line per file written, deleted or renamed — the path in mono as the Bot sees it under `drives/`, mono time, then one `ink-3` sentence ("Deleted · Chat “Tidy up”"; a delete is `ink-2`). Its rows do not open: no copy of a drive is kept, so there is no diff, and the footnote says where to get a file back. Stopped, Workspace is the shared Start well under the pane's own header; Drives reads either way.
- **Mail:** a right-rail pane headed by a 40px `line-strong` bar — the Mail glyph, "Mail", the address in mono 12/`ink-3` with a Copy beside it, then the pane actions (dock/open as a page, close). The body scrolls the messages: one `surface` list with hairlines, newest first: sender in 13.5/500, subject, an `ink-3` preview, mono time on the right; a 6px cobalt dot is "the Bot has not read this yet", a small `ink-3` shield is an unverified sender, a paperclip is attachments. A row opens in place (chevron turns 90°): From/To, the sender check as one line (`emerald` shield, or the whole line in `vermilion` when unverified), the body as plain text in a `well` (never rendered as markdown: a stranger wrote it), attachment chips, then ghost actions (Open the chat it started, Download original, armed Delete). The per-Bot Settings page carries the rest in one panel: the address (mono 13.5/500, Copy, armed ghost **New address**) and the wake switch — its Senders field (mono) and the Save/Discard pair show only when there is something to edit. No badge on the rail icon: the Bot reads the mail, not the owner.
- **Settings:** the page frame, a label column beside each group from 896px of page, in `card`-radius panels. The Dangerous panel comes last, with armed destructive buttons.
- **Admin:** its own sidebar in the Bot sidebar's place (Silo, **Back to Bots**, a row per page, the account at the foot). Every admin page starts at the sidebar's edge, never centred, in the page frame (1120px; 20px above, 24px beside), and reads the same way: a **head** (the page's name in `title`, one sentence in 13.5 `ink-2`, at most one `section` figure or the page's action at the right), then **groups** 21px apart. A group is its title in `card-title` and its note in `meta` `ink-2` *above* one `surface` card (`card` radius, `shadow-card`), with the group's action at the end of the title line; the card holds only rows, a `line` hairline between each. A **setting row** is 20px of side padding: what it is in 13.5/500 with its sentence under it on the left, its control in a 340px column on the right (a switch, a field, a picker), stacked below 588px of page; a long text takes the whole width under its label. Beside a label, only two marks: a `well` chip **restart** and the environment variable in mono `vermilion` when the environment sets it (a Tip says what each means). What a group shows that is no setting uses the same padding: a `well` **band** at its foot (the add row of a list, a key), a `well` **notice** with a 15px glyph (`vermilion` for a warning), read-only **facts** under their `label` in `ink-3`. No panel with a header band, no card inside a card.
- **Admin → Settings** splits in two: a 236px column that stays in view while the page scrolls (a `section` label **Settings**, a search input with `⌘K` / `/` that opens quick status filters while focused and empty, then the sidebar's category rows: 36px, a 15px icon in `ink-3`, 13.5/500 `ink-2`; the open one a `well` fill with the `cobalt` bar and its icon in `ink`; a hairline sets silo.yaml apart), and the open category beside it (880px). Searching replaces the open category with grouped results edited in place (live field rows, model job pickers, providers, allowlists and panels), highlights matches in `cobalt-pale`, shows per-category counts in the column, offers status filter chips (unsaved, in silo.yaml, from env, machine defaults, restart) and jumps straight to any setting with a brief `cobalt-pale` flash. Each category is its own address and opens with its head. One Save bar floats at the foot of every form category (and search results) and counts unsaved changes across all of them. Below 960 the search input sits over one sideways-scrolling row of the same categories.
- **Models:** three pages under one head, as tabs on a `line` hairline (36px, 13/500 `ink-3`, a 14px glyph, the open one `ink` on a 2px `cobalt` underline): **Jobs**, **Providers**, **Allowed models**. **Jobs** is the **model map** in one card: every job down the left under its group's `section` label (label 13/500, the model in mono `ink-3` or what happens without one, an up-down chevron that says it is a picker, a 6px `ink-3` dot where its line leaves, a hollow one when nobody does it), the providers in use down the right as `canvas` tiles with a `line` ring (the provider's mark on a `well` tile, the name, how many jobs, the lamp and Ready / Not set up), and between them hairline curves in `line-strong` (dashed for a job that follows another setting); a `well` band under it is the key. Hovering a job or a provider draws its lines in `ink` and fades the rest to `line`; a job whose provider has no key says "needs a key" in `vermilion`. **A job is picked where it stands**: pressing it opens the **model picker**, a dialog headed by the job's name and its sentence: a search field that also takes a typed `provider/model`, provider filter chips, then one list (the empty choice with the model it falls back to; **Allowed already**; **From your providers**; an id nobody lists), each row the provider's mark, the id in mono, the provider's name for it in `ink-3`, Live, and the context window in mono. The row under the pointer or the arrow keys is `well`; the current choice is `cobalt-pale` with a `cobalt` check. A press picks and closes; the Save bar saves it. A provider opens on Providers. With no provider set up, a notice heads the map with **Set up a provider**.
- **Providers:** one card lists every provider as a row (chevron, its mark, name, the description in `ink-3`), then six columns of icons (text, decision, speech-to-text, speech, embeddings, images) whose cells are a hairline (not offered), an open 7px square (available), a filled `ink` square with the allowed count in mono, or the waveform glyph (live), and the status at the end. A `well` band under the rows is the key. A row opens in place (the fold) into its setting rows and **List models**; the open row carries the 2px `cobalt` bar. No colour in the grid but the lamp. Every provider has its own mark, drawn in `ink` on a `well` tile (a self-hosted server a server glyph); none is two initials. **Allowed models** shows one kind at a time behind `TabPills` with counts: the kind's group with **Add models** (primary, the dialog of what the providers list) at the end of its title line, a row per model (mark, id in mono, "Used for Chat, Titles" in `ink-3`, a quiet trash), and a `well` band to add one by its id.
- **Provider models:** an open provider carries **List models** beside its description. It opens a dialog headed by the provider's mark and name: a segmented kind switch when the provider lists several kinds, a filter field, then a `surface` list (scrolling inside) of the model id in mono, the provider's name for it in `ink-3`, the context window in mono, and **Add**. An allowed model reads **Allowed** in `emerald` with a quiet × in the same slot, so the row never shifts.
- There is no Bots home: `/` opens the Bot last opened in the Workspace (else the one at the top of the sidebar), and the sidebar is the list. No KPI rows, no footers, no centered screens except sign-in.
- **Below 960:**
    - A Bot page has one 48px top bar on `well` over the tab strip: the menu glyph (the sidebar's sheet), then one press target with the 32px crest and its lamp and the Bot's name in 15/600 over one line: on a conversation what the Bot is doing in the status words and tones ("Thinking", **Needs you**, "Last active 5 min ago"), the way a messenger says someone is typing; on any other page that page's name in `ink-3`. Then Call (a 32px `ink` circle; during a call the `surface` pill with the green lamp and the clock) and the rail glyph (an 8px `cobalt` dot while the Feed or the audit has something unseen). The name and the rail glyph, or a swipe in from the right edge, slide in the **rail's sheet** from the right (the left sheet's width and shade): the Bot's 44px crest, name and state (where it needs you), what else is at work, the pages as 40px rows with their words (the Feed with its count), **Machine** (Files, Desktop, Console, Changes, Mail and Start/Stop as 60px tiles, the glyph over the word, three to a row), and Settings at the foot (with the audit's count). Both sheets follow the finger and settle open or shut past a third of their width.
    - On a touch screen, controls that fade in on hover (message actions, row actions) are always shown, and fields are 16px so iOS does not zoom into them.
    - There is no split: Files, Desktop, Console, Changes and Mail open as their own pages, and the rail's sheet lists only what is not pinned.
  - Files shows either the tree or the preview, not both.
  - The approval slip becomes a bottom sheet.
  - Hit areas are 40px.
- **iOS:** the same tokens and faces (Geist, Geist Mono, Source Serif 4 ship in the app), no glass on content and no blue fills. The layout is the web's below 960, on a phone and an iPad alike, with the sidebar a column on an iPad. The app opens on a chat (the last one with the last Bot, else its main chat). Over every page of a Bot: the top bar on `well` (the menu glyph with its dot, the crest and name over what the Bot is doing or the page's name, which opens the rail, Call, the rail glyph with its dot), then the chat tabs as the strip (the Dashboard's glyph with what waits there, the main chat, the side chats in the order they were made, the draft "New chat", +, and the closed-chats arrow listing the closed ones and the Team's; × closes the open side tab, a long press renames, closes or deletes one). The sidebar is the web's, sliding in from the left edge: Silo, the Workspace row (a menu of the Workspaces with their role, then New workspace) and its gear, Bots with +, the Bots as conversations (the open one lifted, its other work under it, Call on each), and the account at the foot. The rail slides in from the right edge: the Bot's crest, name and state, its other work, the pages (Automations, Artifacts, Memories, Knowledge, Feed with its count, Channels), Machine as tiles (Files, Changes, Mail, Start/Stop; Desktop and Console stay on the web), and Settings at the foot with the audit's count. A page the rail opens takes the chat's place with no title of its own (the top bar names it) and a head only for its actions; what it opens is pushed with Back. The Workspace's page (the sidebar's gear, or the root while the Workspace has no Bot of the user's) takes the Bot's place: the tile, name and counts, New Bot and Invite people, then its tabs as rows. A run paused on an approval puts the slip in place of the composer in its chat (Allow once in ink, Deny quiet in `vermilion`, the rule one tap further); every approval also waits on the Dashboard. Nothing pops over a page by itself. No control is the system's: menus, pickers, confirmations and sheets are the kit's, and what would be an alert is a slip or an armed button.
- **A call on the phone** is the web's call screen: the crest with its rings, captions in the reply serif, and a dock of route, hold to talk, mute and End, where the route button is the one thing the web does not have. It folds into the bar over the composer. Outside the app the same crest and lamp colours carry it: the Dynamic Island and Lock Screen show the crest, the state in the status lines' words and the time, with mute, speaker and End one press away. Widgets, controls and quick actions name a Bot by its crest and say what it is doing in the same words as the sidebar.

## 8. Voice

- Address the operator as _you_ and the machine as _the Bot_ or its name. Keep sentences short and declarative: "This run is paused until you choose." "Handed to the Bot only after you allow it."
- States are plain words: **Needs you**, **Working**, **Online**, **Stopped**.
- Titles come from the security catalog ("Read a secret").
- No emoji, exclamation marks or marketing lines.
- Vocabulary: _folio_, _crest_, _hatch_, _slip_, _rail_, _receipt_.

## 9. Do not

- Use blue button fills, gradients (a featured card's corner aside, §2), glows, glass or blur.
- Use orange, amber, purple or cyan anywhere except crest hues.
- Put a border on every box. Use tone first.
- Use spinners where a skeleton or an in-place morph works.
- Add toasts, `confirm()` or modal dim-to-black.
- Loop any animation other than the Working lamp's breathing.
- Use IBM Plex, Inter or decorative display faces. Geist, Geist Mono and Source Serif 4 (replies only) are the only fonts.
- Show a secret value.
- Add illustrations, other mascots or 3D robots. The Stack is the one character: a Bot's crest in the app and Silo's mark outside it ([brand/](../brand/README.md)).
