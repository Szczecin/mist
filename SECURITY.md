# Security notes

Mist is a local Windows proxy client intended for **authorized egress-detection
testing** on networks you own or are contracted to test.

## Reporting

Open a private security advisory in the repository (or contact the maintainer
directly) for vulnerabilities. Do not attach real subscription URLs, node
credentials, `%APPDATA%\Mist` files or logs containing browsing data.

## Design summary

- **Local UI / API**: binds `127.0.0.1` only; every `/api/*` request requires a
  per-process 128-bit token delivered to the UI through a URL fragment and the
  AC-based `ui.token` file (never embedded in the HTML response). Requests with
  non-loopback `Host` or cross-site `Origin` are rejected, request bodies are
  capped at 32 MiB, and responses carry CSP / nosniff / frame-deny / COOP /
  CORP / Permissions-Policy headers.
- **Secrets at rest**: `config.json` and `profiles/*.json` are sealed with
  Windows DPAPI (machine scope) so both the tray app and the LocalSystem service
  can read the same data directory; legacy plaintext files are removed after
  migration. WebDAV backups can be encrypted with a passphrase
  (scrypt + AES-256-GCM) and require HTTPS for non-loopback URLs.
- **Subscription fetch**: HTTPS required for non-loopback URLs; direct and
  proxied (HTTP CONNECT / HTTPS proxy / SOCKS5 / SOCKS5h) fetches use the
  chrome159 uTLS ClientHello, Chrome 159 HTTP/2 frame sequence and header
  order, with connection reuse (persistent HPACK and stream IDs for HTTP/2,
  keep-alive for HTTP/1.1).
- **Service mode**: runs a copy of `mist.exe` (plus `wintun.dll`) staged into
  `C:\ProgramData\<serviceName>\` with a protected SYSTEM + Administrators
  DACL; settings and profile data are read from `--home` (default user
  `%APPDATA%\Mist`). JS overrides are disabled in service mode.
  Known limitation: there is no owner-token/SID-authenticated IPC between a
  privileged core and an unprivileged GUI (unlike clash-verge-service-ipc);
  treat service mode as single-user only and keep `--home` on a per-user
  protected directory.
- **Script overrides**: goja sandbox (no network/file APIs exposed, 3 s limit),
  validated when saving settings; disabled in service mode.
- **System proxy**: original WinINet values are backed up before enabling and
  restored on exit; a stale local proxy setting without backup is cleared at
  startup.
- **Rule mode**: TUN captures IPv4 and (by default) IPv6 with DNS hijack;
  DNS-over-HTTPS through the selected node is used for TUN hijacked queries.
  Private / link-local / CGNAT destinations are excluded from TUN routes by
  default.
- **No telemetry**: Mist performs no update checks, analytics or background
  network requests unless you explicitly enable auto-update, latency tests,
  geo downloads or service features.
