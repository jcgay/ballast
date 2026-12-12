# Design

<!-- impeccable:design-schema 1 -->

How ballast looks in the terminal. Product truth lives in PRODUCT.md; this
file only decides the look. Behaviour comes from
`docs/superpowers/specs/2026-12-12-ballast-design.md`.

## Direction

The quiet, modern feel of Charm's own tools (gum, glow): Lip Gloss styling,
few borders, generous but tight spacing, text doing the work. ballast is an
Operate surface: the user scans numbers under pressure, so precision and calm
beat decoration.

- No boxes around every pane. One thin rule separates the header from the
  list, another the list from the key hints.
- Hierarchy comes from weight and dimming, not from frames: primary text in
  the terminal's default foreground, secondary text faint.
- Numbers are right-aligned in a fixed column so sizes compare at a glance.

## Colour

Semantic only. The default rendering is neutral and uses the terminal's own
foreground and background, so it reads on any theme. Colour is added only to
carry meaning, and every meaning also has a glyph or a word (NO_COLOR is
honoured, see PRODUCT.md).

| Meaning | Colour (ANSI, adaptive light/dark) | Always also shown as |
|---|---|---|
| Selection | reverse video | leading `▸` |
| Disk nearly full (≥ 85 %) | red | `!` before the percentage |
| Disk filling (≥ 70 %) | yellow | `~` before the percentage |
| Protected | blue | `[protected]` |
| Problem | yellow | `⚠` before the name and the problem text in details |
| In use | none, faint "in use" text | `in use` |
| Error (scan, Docker refusal) | red | the error text |
| Reclaimable estimate | bold, no colour | the number itself |

No colour per category (images, containers, volumes, cache): categories are
named, not coloured.

## Type and spacing

- Bold for the daemon name, group labels and the reclaimable total.
- Faint for secondary facts: scan age, counts, hints, "in use".
- One blank line at most between header blocks; none inside the list.
- Size column: 9 characters, right-aligned (`  48.8 GB`). Count column after
  it. Bars last, filling what remains, built from `█` and `░`, never wider
  than 20 cells.

## Layout at 80x24

```
build-host  tcp://build-host.example:2376 · Docker 20.10 · scanned 2 min ago
disk 412 / 500 GB · 82 % · 88 GB free
reclaimable past 24h  cache 6.0 GB · dangling 4.7 GB · unused 12.3 GB · stopped 0.8 GB
⚠ 3 problems
────────────────────────────────────────────────────────────────────────────
▸ Images        48.8 GB   91  ████████████████████
  Volumes        7.7 GB   30  ███░░░░░░░░░░░░░░░░░
  Containers     6.3 GB   95  ██░░░░░░░░░░░░░░░░░░
  Build cache    6.0 GB   51  ██░░░░░░░░░░░░░░░░░░
────────────────────────────────────────────────────────────────────────────
enter open · esc back · s sort · g group · a age · c clean · d delete · ? help
```

- Below 80 columns, the bar column goes first, then the count column; names
  truncate with `…`; nothing wraps.
- The details pane (tab) replaces the right part of the list on wide
  terminals (≥ 120 columns) and replaces the whole list below that.
- Key hints show only the keys that make sense on the current screen.

## Confirmation and report screens

Plain text, no modal box: a title line in bold, the list of objects, the
estimate (prefixed `about` when approximate), then the equivalent `docker`
commands indented by two spaces so they copy cleanly, then the one key that
proceeds (`y`) and `esc`. A volume deletion shows a text input labelled
`type the volume name to delete it`.

Report: one line per object with an outcome word (`removed`, `already gone`,
`skipped`, `failed`) in a fixed column, the reason after it, the reclaimed
total last.
