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

## 2026-12-29 — Frosted glass + wallpaper-derived palette + light ribbon logo (v4, current)

Replaced the plain DITING-style surfaces with real frosted glass and made the palette follow the Windows desktop wallpaper. Kept the floating sidebar, pill navigation, typography and all interaction/a11y behaviour.

- **Wallpaper palette pipeline**: `wallpaper_windows.go` resolves the current wallpaper via `SystemParametersInfoW(SPI_GETDESKWALLPAPER)`, falling back to `TranscodedWallpaper` and the newest image in `CachedFiles` (override with `MIST_WALLPAPER`). It samples an 88×88 grid, separates a dominant neutral cluster (up to 2) from chromatic hue clusters (up to 4, 15° bins, chroma-weighted, suppressed within 28°) and exposes `{ok, colors, weights, avg, dark}` through authenticated `GET /api/wallpaper`. Results are cached by path+size+mtime (2 s TTL). On this machine it reads the rose/teal/lavender illustration and returns `#F9F8F8` white, `#B75677` rose, `#A9645F`, `#71A4AB` teal and `#8B487F` violet.
- **Palette → theme in the UI**: `applyWallpaperTheme()` derives the accent hue from the highest scoring chromatic cluster (weight × chroma) and four aurora hues from distinct clusters, then computes CSS variables per theme: light theme pastel washes (HSL L ≈ 74–77 %) and dark theme jewel washes (L ≈ 36–41 %), tinted canvas (`--bg`, `--bg-2`), accent tokens (`--accent*`, `--accent-grad`, focus/selection/shadow tokens). Refreshed every 6 s and on focus/visibility; falls back to a built-in pine palette when no wallpaper is readable.
- **Frosted glass layers**: `body::before` renders four defined-radius colour discs + a soft central wash; `body::after` lays a 180 px SVG `feTurbulence` grain over everything (`soft-light`, 0.60 light / 0.55 dark). Surfaces use distinct opacities (light: sidebar .42, ledger .34, toolbar .38, modal .72; dark: .44/.36/.40/.74), `backdrop-filter: blur(20–40px) saturate(180–190%)`, diagonal `--sheen` highlights, 1 px translucent edges, inset top highlights and layered shadows; `@supports not (backdrop-filter)` restores opaque surfaces. Controls are translucent glass pills/buttons/inputs with inset highlights; modal masks blur 7 px, modals blur 40 px.
- **Light logo**: rounded-square tile now runs `#FFFFFF → #EFF7F3 → #C4DFD4` with a hairline `#123F35` outer border and white inner stroke. The three mist strokes are tapered gradient ribbons (`#123F35 → #2E7D6A`), the middle one thickest and flowing into the amber node (`#E09A32`) with a ring and highlight. Same geometry is used by the sidebar SVG, favicon and the runtime 16/32 px tray ICO (`tray_icon.go`, 4× supersampled).
- **Tests**: `wallpaper_test.go` (palette extraction for bright/dark/solid synthetic images, `MIST_WALLPAPER` override, cache, auth 403 and POST 405) and `tray_icon_test.go` (ICO directory + PNG entries + light tile); `go vet` clean, full suite passes.
- **Verified** with Chrome headless 1280×860 against the live Windows wallpaper: light + dark main list, Settings → TUN, Settings → Appearance (wallpaper hint) and Audit modals.

## 2026-12-29 — Calmer palette, wallpaper-tinted top bar, freehand ink logo (v5, current)

- **Lower saturation**: aurora saturation dropped roughly 15–20 % (`clamp(0.29 + chroma × 0.32, 0.30, 0.54)`), alphas start at .80 light / .62 dark, accent saturation clamped to `0.24 + s × 0.20` (max .38); `body::before` uses `saturate(1.02)` and glass `backdrop-filter` uses `saturate(150–160%)`.
- **Top bar follows the wallpaper**: `applyWallpaperTheme()` now computes `--top-glass` as tinted glass (light `hsla(accentHue, .32–.48, 80%, .46)`, dark `hsla(accentHue, .20–.34, 22%, .34)`). The top toolbar shifts with the wallpaper hue in both themes while staying translucent enough to show the aurora behind it.
- **Logo**: replaced the three waves/node with a single freehand **"w" brush stroke** (five pen points smoothed with Catmull-Rom, drawn as 22 round-capped gradient segments with heavier down-strokes and lighter up-strokes) ending in an **ink dot** with a soft halo and specular highlight at the top-right stroke exit.
- **Logo colours match the UI**: new CSS variables `--logo-tile-1/2/3`, `--logo-ink-1/2`, `--logo-dot`, `--logo-border`, `--logo-highlight`, `--logo-halo` are computed by `applyWallpaperTheme()` per theme — light theme gets a pale tinted glass tile with deep ink, dark theme a deep tinted glass tile with light ink. `updateFavicon()` rebuilds the favicon in the same colours; `tray_icon.go` renders the identical brush geometry (union of variable-radius discs) with the same wallpaper-accent rules for the 16/32 px ICO.
- **Dynamic behaviour**: palette extraction is cached by wallpaper signature (path/size/mtime) and re-read on change; the UI polls every 6 s and on focus/visibility. Verified in one running instance by swapping the `MIST_WALLPAPER` test image from the current illustration to a blue/green/orange/purple test image: accent, top bar, aurora washes and logo all switched without changing the real system wallpaper.
- **Verified**: `go vet` clean, full test suite passes; Chrome headless 1280×860 screenshots of light/dark main UI, Appearance modal, dark TUN modal and the post-swap wallpaper theme.

## 2026-12-30 — Reverted UI experiment; logo-only refresh (current)

- Reverted `ec9c839` (sketch-hatch UI, custom title bar, borderless WebView2 window): the interface is back to the previous wallpaper-tinted glass design with the Chrome/Edge `--app` window (`window_windows.go`, `window_test.go`, go-webview2 and related docs removed; wallpaper files restored).
- **Only the logo changed**: the tile is now a white frosted-glass chip using the same `backdrop-filter: blur(12px) saturate(160%)`, translucent white gradient, highlight edge and shadow as the sidebar glass (tuned per theme, no wallpaper accent colour). The mark is a bold hand-drawn diagonal zigzag (five points smoothed with Catmull-Rom, 4.1-unit round-capped black stroke) with a solid ink dot at the top-right (r 2.85). An SVG mask knocks out a circle of r 4.35 around the dot, leaving a clean gap between the dot and the strokes. Favicon and `tray_icon.go` use the same mark on a white glass-look tile.
- Everything else (wallpaper-driven glass palette, tinted top bar, modals, layout, controls) is unchanged. `go vet` clean, full test suite passes, `mist.exe` rebuilt.

## 2026-12-30 — Bolder logo with dot cutting the stroke; synced title bar; tray-exit fix (current)

- **Logo**: same white frosted-glass tile (`backdrop-filter: blur(12px) saturate(160%)`), zigzag stroke thickened to 5.4 units, top-right dot enlarged (r 3.1) and moved onto the stroke's top elbow; the SVG mask knockout (r 5.0) now cuts a crescent out of the stroke, leaving a white gap around the dot. Favicon and `tray_icon.go` match.
- **Standalone window with synced title bar**: in-process borderless WebView2 window (`window_windows.go`, `go-webview2`; falls back to Chrome/Edge `--app`). In WebView2 the page shows a 38 px custom `.titlebar` (favicon + Mist + min/max/close-to-tray) whose background uses the same wallpaper-tinted `--top-glass` glass as the top bar and updates live with the wallpaper and light/dark theme. Window actions use authenticated `POST /api/window/action` (`min`, `max`, `close`, `dragStart`, `dragMove`, `dragEnd`); `POST /api/window/show` re-shows the window on duplicate launch / tray open. In browser fallback the titlebar stays hidden, keeping the previous look.
- **Tray-exit fix**: `quitFunc` and tray `onExit` now call `closeMistWindow()`, which posts `WM_CLOSE` to the WebView2 window and kills a fallback browser process, so tray Exit / UI Quit closes the window and the process together. Verified via `POST /api/quit`: process exits in ~0.3 s, window destroyed, `ui.token` removed, WebView2 children gone.
- `go vet` clean, full suite passes (including restored `window_test.go`); verified with the real WebView2 window in light/dark, drag, maximize/restore, hide-to-tray, duplicate-launch re-show and full quit.

## 2026-12-30 — Bigger dot cutting only the corner (current)

- Ink dot radius 3.1 → **4.2**, knockout radius 5.0 → **6.0**, positioned outside the top-right elbow of the zigzag (elbow centre is 6.65 from the dot, i.e. still outside the 6.0 knockout circle), so only roughly 2 units of the outer corner are shaved off and the stroke stays connected; the mark is no longer cut across a cluster of strokes. Stroke width 5.4 and the white glass tile are unchanged; favicon and `tray_icon.go` updated to match.

## 2026-12-30 · Desktop wallpaper image as the UI canvas with see-through glass (current)

- Added authenticated `GET /api/wallpaper/image` serving the current desktop wallpaper file directly (same `MIST_WALLPAPER` / SPI / TranscodedWallpaper / CachedFiles resolution, `http.DetectContentType` MIME, `no-store`). CSP `img-src` now allows `blob:`; the page fetches the image with the UI token, creates an object URL and sets it as the full-window `.wallpaper` layer (`background-size: cover`), reloading it whenever the palette signature changes.
- The synthetic aurora washes are kept only as fallback: the real wallpaper now sits at `z-index: 0` under a light `--wallpaper-veil`. Glass panels have slightly higher opacity (light .56/.50/.54/.80, dark .60/.54/.58/.82) over the existing 20–40 px `backdrop-filter`, so the wallpaper is sharp in the 12 px gaps/margins and shows through panels as blurred frosted glass. Title bar and top bar share the neutral `--top-glass` so they stay in sync with the wallpaper and theme; the JS `--top-glass` accent override was removed. Accent tokens still come from the wallpaper palette.
- Added `wallpaper_test.go` coverage for `/api/wallpaper/image` (auth 403, bytes + MIME, POST 405). Verified in the real WebView2 window in light and dark; `go vet` clean, full suite passes.
- (Logo candidates with both cut-corner centerlines meeting at the dot centre were only rendered as a preview PNG; the logo in the app was not changed this round.)

## 2026-12-30 · Real see-through desktop via layered-window opacity (current)

- Reverted the direct wallpaper-image background: removed `/api/wallpaper/image`, its tests, CSP `blob:` and the frontend image loader. The page no longer embeds a system wallpaper image.
- The borderless WebView2 window is now a Win32 layered window (`WS_EX_LAYERED` + `SetLayeredWindowAttributes`), so the real desktop shows through the whole window (works even where DWM Acrylic/Mica is unavailable). **Opacity follows the theme**: light theme `198/255` (~78 % opaque, clearer glass), dark theme `214/255` (~84 % opaque, so white text keeps contrast over bright wallpapers). On theme changes the page posts `{"action":"theme","theme":"light"|"dark"}` to `/api/window/action`, and `mistWindowApplyTheme` updates the layered alpha.
- **Stronger glass material**: glass tokens are light .38/.27/.38 (glass 1–3) and .30 (top bar/title bar), dark .50/.36/.50 and .42. Panels get a top-left radial highlight plus diagonal `--sheen`, a bright inner rim, a crisp top highlight and deeper downward cast shadows. Buttons/inputs are more opaque internally (light `--btn-bg` .82→.96, `--input` .74; dark .18→.28, `.55`), buttons lift on hover and carry downward shadows; pills, active node rows, protocol/latency badges and modals (.82/.84) gained contrast.
- The wallpaper palette still drives accents/buttons/selection, and the light-theme canvas wash is deeper (`--bg` lightness .955→.905, `--bg-2` .920→.865) so the white glass panels separate from the backdrop instead of washing out.
- **Crisper text with cast shadows**: ink is `#030B09` (light) / `#FFFFFF` (dark), with `#213631` / `#C8DAD4` secondary text and heavier label/header weights. Inside WebView, `.app` adds `-webkit-text-stroke:.18px currentColor` so text stays solid at 22 % see-through, plus layered downward `text-shadow` (stronger on headings, status and brand) to read as a shadow cast from the glass onto the desktop layer. Inputs/selects/textareas opt out of stroke and shadow for editing clarity.
- Verified with real WebView2 screen captures over the desktop wallpaper in light and dark themes: light = clear glass over the pink-haired wallpaper, dark = smoked glass; text and buttons remain readable. `go vet` clean, full tests pass.
- (Investigated DWM Acrylic/SCA real blur with a transparent WebView2 and a two-window glass-pane approach: windowed WebView2 cannot expose per-pixel transparency and the SCA acrylic tint renders mostly grey here, so the single layered window remains, with the glass material carried by the page CSS. No dependency changes.)
- **Logo (reverted to previous smooth mark, last stroke adjusted)**: first four points `8.2,22.8 → 23.4,10.0 → 12.8,27.2 → 23.07,22.82` are drawn as a Catmull-Rom curve; dot back at (29.8,8.2) r 4.2, knockout r 6.0, stroke 5.4 and the same clipped top corner as the previous version. The last line's corner P3 moved down along the D→P4 ray from (27.6,19.2) to (23.07,22.82), while the bottom P4 stays at (18.2,33.4); the final segment is straight (P3→P4 collinear with D) and shortened from ~17.0 to 11.7. Sidebar SVG, favicon and `tray_icon.go` updated.
- **Logo final (Scheme A body, shortened V tail)**: kept Scheme A's straight polyline body (long arm, dot centre `D=(29.4,8.4)`, left-down limb) and changed only the lower-right V tail: `P3` moved down the `D→P4` ray from `(27.0,19.2)` to `(23.296,22.288)` (`t=0.56`), with `P4=(18.5,33.2)` and `P2=(14.0,27.8)` unchanged; the final stroke `P3→P4` is collinear with `D` and shortens from ~16.4 to 11.9. Full polyline: `8.7,21.2 → 29.4,8.4 → 14.0,27.8 → 23.296,22.288 → 18.5,33.2`; dot r 4.2, knockout r 6.0, stroke 5.4. A preview with a larger dot (r 5.0 / gap 6.8) looked less balanced and was not adopted. Sidebar SVG, favicon and `tray_icon.go` share this geometry.
- **Glass intensity setting + crisper text/buttons + small icon, live dot and empty state**:
  - To remove the soft/blurry look of text and buttons, the default layered opacity is raised to "standard": light `214/255` (~84%), dark `226/255` (~89%). Text shadows are tighter (smaller blur), WebView text stroke drops from `.18px` to `.1px`, grain opacity falls to `.28/.30`, `backdrop-filter` is removed from buttons/icon buttons, and button/input/pill fills are more opaque (light btn .90 / input .86 / pill #FFF; dark .22 / .68 / .30).
  - Appearance now has a "Glass intensity" segmented control: `clear` (light 196 / dark 210), `standard` (default; light 214 / dark 226), `solid` (light 230 / dark 240). Selecting a level previews immediately via `/api/window/action` (`{action:"theme", theme, glass}` → `mistWindowApplyAppearance`), saving persists `glass` in `config.json`, and cancelling restores the saved level. Existing configs are normalized to `standard`.
  - The sidebar logo plays a short intro (path draw + dot pop, `.logo.intro` removed after ~1.25s). The dot becomes a state indicator: amber pulse while starting/stopping (`is-busy`), green `#158E66` with a gentle heartbeat when connected (`is-on`), ink when stopped. All motion is disabled under `prefers-reduced-motion`.
  - The favicon (16px tab / 17px titlebar icon) and 16px tray entry use a small-size variant (gap 7.0, stroke 6.0, dot 4.4) so the ring around the dot stays visible; the 32px tray icon and 36px sidebar logo keep the master geometry.
  - Empty node list now shows a faint logo watermark, a "No nodes yet" title and shortcut keycaps (`/`, `Ctrl K` search; import share links/YAML); filtered-empty stays a simple note. Starting/stopping switches the status dot to an amber pulse.
  - Verified via native-window captures: alpha values light 196/214/230 and dark 210/226/240, standard light/dark readability, plus headless Appearance panel in Chinese. `go vet` and full tests pass (including glass mapping and tray small-variant tests).

## 2026-12-31 — Logo v12 applied, linear glass intensity, seamless title bar (current)

- **Logo v12 applied everywhere**: sidebar 36 px mark, empty-state watermark and favicon now use the approved Scheme A refinement: rounded break cut with two `r 0.975` round caps, isolated small dot `(27.07, 8.4) r 0.95` on the same horizontal line `y = 8.4` as the big dot `(13.35, 8.4) r 4.2`, white core 1.5, arm/tail geometry unchanged from v8. `tray_icon.go` renders the same geometry for 32 px (mask cut, caps, small dot); 16 px keeps the simplified bolder variant.
- **Linear glass intensity**: Appearance now has a continuous `0–100` slider (default 55) persisted as `glass_level` in `config.json` (old three-step values normalize to the default; out-of-range values clamp). Layered-window opacity is linear: light `204..246/255`, dark `214..250/255`. A `--glass-t` custom property drives panel/modal alpha via `calc()` and `--glass-blur` (`16–40 px`), and the slider track fills proportionally. Dragging previews live, Save persists, Cancel restores the saved level.
- **Glass buttons and crisp type**: buttons, icon buttons, sort select, stop button and pill tracks use translucent glass fills with a top `--btn-sheen` highlight and `backdrop-filter: blur(14px) saturate(165%)`; accent/primary actions stay opaque. Text and button fills stay stable across glass levels; the higher window-alpha floor and tighter text shadows keep labels crisp. Panel/modal/top-bar blur radii scale with the glass level.
- **Seamless top edge**: `.titlebar` now has transparent background, no bottom border and no shadow, sharing the page surface; `makeMistWindowBorderless` also sets `DWMWA_BORDER_COLOR = DWMWA_COLOR_NONE` to remove the 1 px DWM outline. The title bar no longer forms a separate band or hairline.
- **Verified**: `go vet` clean and full tagged test suite passes; native WebView2 captures in light/dark, slider preview (dark 55→81: alpha 234→243), Cancel restore (234) and Save persistence of `glass_level` confirmed.

## 2026-12-31 — Real top-edge fix, wider glass range, one-click Start, eye toggle (current)

- **Root cause of the leftover top edge**: the previous pass removed the title bar band and DWM border, but keeping `WS_THICKFRAME` for native resizing still inset the client area by 7 px on every side (`1226×806 @ +7,+7`), leaving a 7 px unpainted desktop strip. The window is now subclassed (`GWLP_WNDPROC`) and returns 0 for `WM_NCCALCSIZE`, so the WebView2 client fills the entire window (`1240×820 @ +0,+0`); DWM still clips rounded corners. Resizing moved to 5 px edge / 11 px corner page handles calling `/api/window/action` actions `resize:<edge>`, `resizeMove`, `resizeEnd`, which drive `SetWindowPos` with a 720×540 minimum. Native test: dragging the right edge 1240→1120; top row is page colour from y=0.
- **Wider glass range and plain labels**: window alpha is now light `160..255` (~63–100%) and dark `176..255` (~69–100%); panel/top-bar alpha and `--glass-blur` (`10–46 px`) widen with it. Slider ends changed from “Clear/Solid” to “更透明 / 更不透明” with hint “0 最透明、100 完全不透明；文字与按钮保持清晰。” Native test: light 0/55/100 → alpha 160/212/255; Cancel restores 212.
- **One-click Start**: after the core starts, `POST /api/start` calls `ensureSystemProxy()` to enable the Windows system proxy; tray Start and desktop AutoConnect do the same (service mode untouched). A system-proxy failure is logged without stopping the running core and the UI reports `state.system_proxy`; the switch stays available to turn it off/retry while running, and Stop still restores the saved proxy. Added `server_start_test.go` with package-level sysproxy hooks covering enable-on-start, restore-on-stop and failure-keeps-core-running.
- **Subscription URL eye**: the button now contains open-eye and closed-eye SVGs; hidden state shows the open eye, revealed state shows the closed eye highlighted, with `aria-pressed` and translated title/aria-label sync. Fixed the old logic that never swapped the icon, could not mask while `subDirty`, and lost drafts: `subDraft` preserves the raw input across blur/mask/reveal and Update reads the raw draft. Native WebView confirmed masked → full URL with closed eye → masked again.
- **Verification**: `go vet` + full tagged test suite pass; plus native WebView2 interaction checks (edge resize, top-row pixels, slider 0/55/100, eye three-state) rather than relying on Go tests alone.

## 2026-12-31 — Glass model correction, single system-proxy switch, eye-hide guard (current)

- **Corrected the opacity claim**: layered-window alpha multiplies the entire window including text and buttons, so the previous slider-to-window-alpha mapping did dim foreground. Window alpha is now fixed per theme (light `228/255` ≈ 89%, dark `234/255` ≈ 92%); the slider only drives in-page glass layers (panel/modal tint alpha and `--glass-blur` 10–46 px). Native test: alpha stays 228 at slider 0/55/100, so text/button composited opacity no longer changes with the slider.
- **Glassmorphism layering**: re-enabled the wallpaper-tinted `body::before` aurora canvas inside WebView2 (previously hidden by `body.webview::before{display:none}`, leaving panel `backdrop-filter` nothing to blur), so panels/top bar/modals now blur a multi-layer gradient at 10–46 px with high saturation, 1 px bright rim, top highlight, inner rim and soft shadow; glass buttons keep sheen + blur. The reference site timed out directly, so implementation follows its published methodology summary. Real live-desktop blur remains limited by windowed WebView2: tested `ICoreWebView2Controller2` transparent background + DWM acrylic, window still rendered opaque white, reverted.
- **Single system-proxy switch**: sidebar Start/Stop button and separate System proxy switch replaced by one master button “Enable/Disable system proxy” (`/api/start` starts core + system proxy; `/api/stop` stops core + restores original proxy; retries `/api/sysproxy` when core is already running). Tray likewise drops Start proxy and keeps one System proxy checkbox; AutoConnect still enables system proxy, service mode untouched.
- **Eye-hide guard**: `syncSubInput()` used to re-run `showSubFull()` when focused and masked, so a refresh/render could re-reveal the URL after hiding. It now leaves focused input alone (focus event is the only auto-reveal); clicking the closed eye blurs the input and writes the masked value, immune to render/interval refresh. Native test: focus input → eye show → focus input → closed eye hide → wait 7 s remains masked.
- **Verified**: `go vet` + full tagged tests pass; native screenshots at slider 0/55/100 show constant window alpha 228; eye show/hide + refresh captured.
