# Mist vs Clash Verge Rev 2.6.0 — source-verified comparison (2026-12-29)

Sources reviewed read-only (temporary copies, deleted afterwards; no external scripts executed):

- Clash Verge Rev **v2.6.0** source archive (`clash-verge-rev/clash-verge-rev` tag v2.6.0); cross-checked against a local Clash Verge 2.6.0 installation.
- Service component **clash-verge-service-ipc v2.8.2** (`clash-verge-rev/clash-verge-service-ipc` tag v2.8.2; pinned in `src-tauri/Cargo.toml`).
- Core **mihomo v1.19.35** (`github.com/metacubex/mihomo@v1.19.35` via goproxy; local `verge-mihomo.exe -v` = `Mihomo Meta v1.19.35`).

License note: Clash Verge Rev, clash-verge-service-ipc and mihomo are GPL-3.0. Only behaviour/design facts were extracted; no code was copied.

## 1. Service mode

| | Clash Verge 2.6.0 | Mist (after 2026-12-29) |
|---|---|---|
| Service name / account | `clash_verge_service`, display "Clash Verge Service", LocalSystem | random `NetHelper<6 hex>`, display "Network Connectivity Helper", LocalSystem |
| Binary location | `C:\ProgramData\clash-verge-service\bin` (DACL SYSTEM + Administrators, owner SYSTEM) | `C:\ProgramData\<serviceName>\<serviceName>.exe` (+ `wintun.dll`), protected DACL SYSTEM + Administrators (owner Administrators) |
| Trusted core | Core staged into service-private `cores/`, `require_trusted_core_location` rejects paths the caller could write | Service runs its own staged exe copy; no core staging (sing-box is compiled in) |
| IPC | Named pipe `\\.\pipe\clash-verge-service` (SYSTEM/Admins full, Authenticated Users limited); `X-IPC-Magic` + per-request `OwnerCredentials` (SID, app data dir, 32-byte owner token in `.clash-verge-service-owner-token`, constant-time compare, owner/DACL validation on app data root and token file); 64-hex session token (SHA-256 stored); client verifies pipe server PID == registered LocalSystem service | Localhost HTTP UI with per-process token; token file `ui.token` in the data directory; same owner-token/SID model is **not** implemented |
| Trust boundary | Cross-user boundary enforced by SID-owned app data + protected token DACL; service staging dir protected | Cross-user boundary relies on the user-profile ACL of `%APPDATA%\Mist`; if `--home` is a shared/world-readable directory that assumption breaks |
| Script in service | n/a (Clash Verge runs script in GUI, not service) | disabled in service mode (ignored, UI disabled) |

Remaining Mist gap: owner-token/SID-validated IPC (equivalent to clash-verge-service-ipc) was not implemented; Mist service still reads its (DPAPI-sealed) config from the data directory given by `--home`.

## 2. TUN / DNS

Clash Verge 2.6.0 template + mihomo defaults:

- `stack: mips`, `auto-route: true`, `strict-route: false`, `auto-detect-interface: true`, `dns-hijack: ["any:53"]`, device defaults to `Meta` (+index), mihomo MTU default 9000 when 0, `dns-mode` empty defaults to hijack under auto-route.
- IPv6: default 9.18-style ULA `fdfe:dcba:9876::1/126` in TUN, `ipv6: true`; `::/0` routed when IPv6 enabled; `ipv6: false` removes Inet6Address/route.
- DNS: fake-ip (`198.18.0.1/16`, `fdfe:dcba:9876::1/64`), `nameserver` 8.8.8.8 + DoH `doh.pub` + `dns.alidns.com`, `listen :53`.
- GUI exposes `stack`, `device`, `auto-route`, `route-exclude-address`, `auto-detect-interface`, `dns-hijack`, `dns-mode`, `strict-route`, `mtu`.

Mist now:

- `tun_name` random realistic adapter name (unused Windows name), `tun_ipv6` (default true → `fd7a:9c2b:4e11::1/126` + IPv6 DNS address `fd7a:9c2b:4e11::2`), `tun_auto_route` (default true), `tun_strict_route` (default false), `tun_stack` (`system`/`gvisor`/`mixed`, default `system`), `tun_mtu` (default 1500), `tun_route_exclude` (default: RFC1918, link-local, CGNAT, multicast, ULA/link-local/multicast IPv6).
- Real admin test (2026-12-29): sing-tun adapter got IPv4 172.19.0.1/30 + IPv6 fd7a:9c2b:4e11::1/126; Find-NetRoute sent 8.8.8.8 and 2001:4860:4860::8888 to TUN while 192.168.0.1 stayed on the physical interface; IPv6 routes installed as split prefixes (`::/1`, `8000::/2` … `fec0::/10` via `fd7a:9c2b:4e11::2`); DNS hijack worked over IPv4 and IPv6 resolver addresses; logs showed `tun-in` IPv6 connections; `curl -4` through TUN returned 204 and the node exit IP. Without IPv6 egress on the node, IPv6-preferring apps fail until IPv6 is disabled — same trade-off as Clash Verge/mihomo with `ipv6: true`.
- DNS: Mist uses real DNS hijack + local/proxy TCP 1.1.1.1 through the node (no fake-ip).

## 3. Subscription fetch and TLS fingerprints

- Clash Verge: reqwest + rustls (aws-lc-rs), platform verifier with static webpki fallback, ALPN h2/http/1.1, 10 redirects, 4 MB response cap; default UA `clash-verge/v2.6.0` (per-profile override); proxy none / local mixed / system. No uTLS/browser mimicry.
- mihomo: provider/subscription fetch uses Go `net/http` + standard TLS (`component/http`), default UA `clash.meta/v1.19.35` (`global-ua`); `global-client-fingerprint` removed (per-proxy `client-fingerprint` only). Fingerprint map: chrome, firefox, safari, ios, android, edge, 360, qq, random, chrome120, firefox120, safari16, randomized (+ deprecated PSK/PQ).
- Mist: subscription fetch is chrome159 uTLS + Chrome 159 H2 frame sequence + Chrome header order (h1 fallback, gzip/br/zstd/deflate). Node fingerprint default `chrome159` (local capture), ignores subscription-provided `client-fingerprint`; templates now include chrome159, chrome, firefox, safari, edge, ios, android, random, randomized, chrome120, firefox120, safari16, 360, qq.
- Mist proxies for subscription fetch: direct, HTTP CONNECT, HTTPS proxy (uTLS chrome159 with ALPN http/1.1 then CONNECT), SOCKS5/SOCKS5h (no-auth and username/password, remote domain target) — all followed by the chrome159 uTLS handshake to the subscription host. Other schemes fall back to the standard library.
- Mist connection reuse: a process-wide transport pools idle connections (60 s TTL). HTTP/2 connections keep persistent HPACK encoder/decoder state and increment stream IDs across requests; HTTP/1.1 uses Chrome-ordered keep-alive requests. Dead idle connections (server close / GOAWAY) are retried once on a fresh connection.

## 4. Default background traffic

- Clash Verge: no telemetry/analytics (PRIVACY.md + code). Default-on: startup update check (`update.hwdns.net`, `gh-proxy.org`, GitHub releases; `auto_check_update = true`), Home IP info card (~5 min while Home visible; api.ip.sb, ipapi.co, api.ipapi.is, ipwho.is, ip.api.skk.moe, get.geojs.io). Subscription auto-update opt-in per profile, floor 24 h. WebDAV backup is a plaintext ZIP with WebDAV creds stripped from verge.yaml but profile credentials included.
- Mist: no telemetry, no update check, no IP card; auto-update default off; config/profile sealed with DPAPI; WebDAV backup optional passphrase (scrypt + AES-256-GCM) and https required for non-loopback URLs.

## 5. Host / network fingerprints

| Signal | Clash Verge 2.6.0 | Mist |
|---|---|---|
| Processes | `clash-verge.exe`, `verge-mihomo.exe` (`-alpha`), `clash-verge-service.exe`, WebView2 `msedgewebview2.exe` | `mist.exe`; UI is a Chrome `--app=` window (`%LOCALAPPDATA%\Mist\ui-profile`) |
| Service | `clash_verge_service` | random `NetHelper<hex>` |
| Ports | 7897 mixed / 7898 socks / 7899 http / 9097 controller | random 20000–45000 defaults for new installs (existing configs keep old ports) |
| TUN adapter | `Meta` (default) | random realistic Windows adapter name; description `sing-tun Tunnel` (shared with mihomo, which uses sing-tun) |
| Data dir | `%APPDATA%\io.github.clash-verge-rev.clash-verge-rev` (plaintext YAML/JSON) | `%APPDATA%\Mist` (DPAPI-sealed config/profiles) |
| Deep links | `clash://`, `clash-verge://` | `mist://` (only when enabled) |
| Controller auth | 127.0.0.1:9097, template secret `set-your-secret` unless changed, plus controller pipe | Clash API disabled by default; random port + random 32-hex secret when enabled |
