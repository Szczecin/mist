# Mist design notes — Direction A: Operate ledger

Mist is a desktop proxy console for repeated lab work: pick a node or policy, start the tunnel, measure latency, read status/errors/logs. It is an **Operate** surface (Impeccable): ambition shows as precision and restraint, not as a themed landing page.

## Direction

- Layout: 264 px sidebar (surface panel, 1 px border-right) + main work area on a neutral canvas. No ink rail, no cream paper, no vermilion accent, no hard-offset shadows.
- Per frontend-design's current AI clusters we explicitly avoid: warm cream + terracotta, near-black + single bright vermilion, broadsheet hairlines + zero radius, SaaS-card kit, ALL-CAPS mono eyebrows, numbered section markers (`01 · Core`), middle-dot meta strings.
- Node list is a **ledger table**: fixed columns Protocol / Node / Endpoint / Latency / action; aligned mono numbers; one row per node, 50 px tall; hover is background only; selected row uses a background tint + 3 px left bar (no translate or hard shadow).
- Copy: sentence case, plain verbs (`Update subscription`, `Edit group policies`, `Save changes`), no decorative subtitle, no `A · B` separators. Errors state what happened and where to fix it.

## Tokens

| token | light | dark |
|---|---|---|
| canvas | `#F2F4F2` | `#0F1513` |
| surface | `#FFFFFF` | `#16201C` |
| surface-2 | `#F6F8F6` | `#1B2722` |
| line | `#DCE3E0` | `#2A3832` |
| text | `#14201C` | `#E6EEE9` |
| muted | `#4F5F59` | `#A3B5AD` |
| dim | `#5F6F69` | `#8FA29A` |
| accent | `#1D6A5A` | `#4FB39E` |
| accent ink | `#FFFFFF` | `#06140F` |
| good / warn / bad | `#1B7A4B` / `#B45309` / `#B3261E` | `#5ED39A` / `#F0B24A` / `#FF8078` |

Type: Segoe UI Variable Text for interface and labels (12–20 px, sentence case); Cascadia Mono only for numeric values, addresses, latency, traffic and logs. Radius 8–12 px. Shadow at rest is `0 2px 8px rgba(0,0,0,.08)`.

Contrast (WCAG 2.x, computed):

| pair | ratio |
|---|---|
| light text / white | 16.76 |
| light muted / white | 6.74 |
| light dim / white | 5.30 |
| light dim / canvas | 4.79 |
| light accent / white | 6.44 |
| white on accent | 6.44 |
| light good / bad / warn on white | 5.34 / 6.54 / 5.02 |
| dark text / surface | 14.13 |
| dark muted / surface | 7.77 |
| dark dim / surface | 6.20 |
| dark accent / surface | 6.58 |
| accent-ink on dark accent | 7.42 |
| dark good / warn / bad on surface | 8.95 / 8.88 / 6.85 |

## Motion (emil)

- Tokens: `--dur-1: 120ms` (hover/press), `--dur-2: 180ms` (modal, toast, switch), `--dur-3: 220ms` (theme cross-fade); `--ease: cubic-bezier(.4,0,.2,1)`; `--ease-out: cubic-bezier(.23,1,.32,1)`.
- Only colour, background, border, opacity, shadow and the switch thumb animates. No `transition: all`, no hover translate. Buttons press with `scale(.97)` (feedback), reduced-motion turns it off.
- High-frequency/keyboard actions (tabs, filters, theme, node selection) change instantly. Modals open with opacity + 4 px translate, 180 ms ease-out. Toasts enter from 6 px, 180 ms ease-out.
- `@media (prefers-reduced-motion: reduce)` collapses all animation/transition duration to 0.01 ms and removes press scale; `@media (hover: none)` disables row hover tint.

## Interaction and accessibility rules

- All interactive elements have visible `:focus-visible` rings (2 px accent, offset 2 px); modals trap Tab, focus the first control on open, restore focus on close, close on Esc/backdrop.
- Node list uses listbox/option semantics with roving `tabindex`; ArrowUp/Down/Home/End move focus; Enter and Space select; each row also has a labelled Test button (not reachable as row click).
- Node selection only applies in Global mode. In Rule/Direct the sidebar shows `Policy` instead of the selected node, node rows are not marked active, and clicking a row explains why it does nothing; Rule mode shows the rules count/skipped tally and the group policy editor link.
- Subscription URL is masked by default (`https://host/••••••••/clash`), reveals only while the field is focused or pinned with the eye button; Clash API secret has a copy button and is never shown outside Settings.
- Every input has a visible `<label for>`; settings errors appear inline in the modal footer (plus toast for async actions); Save and Start/Stop show progress text and disable during work.
- Minimum text size 12 px for labels; 13–14 px body; no all-caps eyebrow labels.

## Verification checklist

- [x] Screenshots at 1280×860 (light + dark), 1024×720, 760×900.
- [x] Contrast table above computed from the shipped tokens.
- [x] Focus-visible, roving node focus, Space/Enter, focus trap implemented.
- [x] Reduced-motion block present; hover gated on hover-capable devices.
- [x] Real subscription loaded (147 nodes, 11 groups, 1030 rules), rule mode start and request tested earlier; UI state matrix checked against live `/api/state`.

## 2026-12-29 — DITING-inspired clean workbench (final)

After two iterations (bright glass → desaturated frosted glass) the final direction follows the DITING workbench look: calm neutral canvas, white rounded cards, floating sidebar, pill navigation and a restrained pine accent. No radial orbs, gradients or grain overlays remain.

- **Canvas & tokens**: light `#F7F8FA` canvas / `#FFFFFF` surfaces / `#E5E8EC` hairline borders / `#1A222D` ink / `#2F6B5C` primary; dark `#121417` / `#1A1D21` / `#2A2F36` / `#E7EBF0` / primary `#A9D6C8` with dark ink (`#0F2A22`), matching how DITING flips to a light primary in dark mode.
- **Floating sidebar**: `.app` uses 10 px padding and 10 px gap; `.sidebar` is its own 20 px-radius card with 1 px border and a faint shadow. Brand lockup is two-line (`Mist` + small letter-spaced `EGRESS WORKBENCH`), echoing DITING's wordmark.
- **Pills**: top filter tabs, sidebar mode segmented control and settings modal tabs sit on a light pill track (`--pill-track`) with a white (dark: `--pill-active`) raised selected pill; search input is fully rounded, the theme toggle is circular.
- **Buttons**: primary buttons use a subtle pine gradient and soft shadow (dark theme: light sage with dark ink); secondary buttons are white 1 px-bordered cards with 1 px shadow; quiet buttons are borderless. Node rows have 12 px radius, light-gray hover and a pale green active row with a slim left bar.
- **Modal**: white 20 px-radius card with soft shadow over a dimmed mask with 4 px backdrop blur; pill-style section tabs in a light-gray strip.
- **Logo**: three-wave mist motif — the top and bottom waves fade, the middle wave ends in an amber node with a thin halo (fog reaching a network node). Pine gradient tile `#3C7D6D → #245A4D`; same glyph in favicon and runtime tray ICO (`tray_icon.go`).
- **Accessibility unchanged**: focus-visible rings, reduced-motion block, hover gating, Esc/focus trap, labels and contrast.
- Verified with Chrome headless screenshots at 1280×860 (light + dark main list, Settings → TUN modal, Audit modal); all IDs and interactions unchanged.
