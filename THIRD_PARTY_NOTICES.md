# Third-party notices

Mist itself is licensed under GPL-3.0-or-later (see `LICENSE` and `NOTICE`).
It depends on and/or vendors the following components:

## Vendored source

- **sing-box v1.14.11** — `third_party/sing-box`, GPL-3.0-or-later.
  Copyright (C) 2022 nekohasekai. License text: `third_party/sing-box/LICENSE`.
  Local modifications are documented in `third_party/README.md`.

## Go module dependencies

Resolved through `go.mod` / `go.sum`; each module carries its own license:

- `github.com/sagernet/sing-box` (replaced by `./third_party/sing-box`) — GPL-3.0-or-later
- `github.com/sagernet/sing` — GPL-3.0-or-later
- `github.com/metacubex/utls` — BSD-3-Clause (uTLS fork)
- `github.com/dop251/goja` — MIT
- `fyne.io/systray` — Apache-2.0
- `github.com/jchv/go-webview2` — MIT (pure-Go WebView2 bindings; embeds the Microsoft WebView2Loader redistributable from the WebView2 SDK, BSD-style license)
- `github.com/jchv/go-winloader` — MIT (embedded DLL loader used by go-webview2)
- `golang.org/x/crypto`, `golang.org/x/net`, `golang.org/x/sys`, `golang.org/x/text` — BSD-3-Clause
- `gopkg.in/yaml.v3` — MIT / Apache-2.0
- `github.com/andybalholm/brotli` — BSD-2-Clause
- `github.com/klauspost/compress` — BSD-3-Clause
- `github.com/sagernet/gvisor`, `github.com/sagernet/quic-go`, `github.com/sagernet/smux`, `github.com/sagernet/tailscale` — respective upstream licenses (BSD/Apache/MIT etc.) via sing-box

Run `go list -m all` for the complete module list.

## Wintun

- `wintun.dll` is **not** included in this repository. The TUN mode requires the
  prebuilt Wintun 0.14.1 amd64 DLL from <https://www.wintun.net/builds/> placed
  next to `mist.exe`. Its license is reproduced in `wintun-LICENSE.txt`.

## Design references

- `design-refs/` holds read-only markdown snapshots of public design guidance.
  Sources and licenses are listed in `design-refs/README.md`.
