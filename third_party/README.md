# third_party

## sing-box v1.14.11 (GPL-3.0-or-later)

`sing-box/` is a copy of <https://github.com/SagerNet/sing-box> at tag
`v1.14.11` (the `go.mod` replace directive points here). Upstream license and
copyright are in `sing-box/LICENSE`.

Local modifications (see `COMPARISON.md` and `README.md` for rationale):

- `sing-box/common/tls/mist_chrome159.go` (new): Chrome 159 ClientHello
  template built from a locally captured real Chrome 159 handshake (cipher
  suites, ML-KEM hybrid key share, ML-DSA signature schemes, ECH grease,
  ALPS and the extra `0xca34` extension); exports `MistChrome159Spec()`.
- `sing-box/common/tls/utls_client.go`: `chrome159` maps to the custom spec;
  additional fingerprint names `chrome120`, `firefox120`, `safari16` mapped to
  their uTLS templates.
- `sing-box/common/tls/reality_client.go`: accepts the `chrome159` custom
  ClientHello for REALITY handshakes.

No other files in this directory were modified. Mist does not copy code from
Clash Verge Rev / mihomo / clash-verge-service-ipc.
