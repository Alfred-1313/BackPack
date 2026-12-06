# WatTunnel carrier audit — BackPack v2.0.35

Date: 2026-12-07 (Asia/Tehran). PR: [#28](https://github.com/Alfred-1313/BackPack/pull/28).

The signed `Alfred-1313/WatTunnel` 4.1.1 core and its source at `830d60c` expose
26 standalone carriers. BackPack previously exposed gRPC and h2c in both
directions. This change adds 24 carrier names and 31 directional choices,
for **26 Direct + nine Reverse = 35 choices**. All run the WatTunnel core.
See [the full catalogue and setup details](../wattunnel.md).

## Verification

- 49 JavaScript checks pass. Isolated Linux checks exercise native stream/UDP
  loopbacks, all 35 configurations and Setup-link round trips, shared Edit
  changes and identity retention, port collisions, MTU/range bounds, native
  metrics parsing and MTProxy eligibility/forward restrictions.
- Chromium submitted all 35 actual Setup wizards, asserting carrier, direction,
  bare-port normalization, aggressive preset, MTU, UDP switch, Spray range,
  and absence of manually entered public IPs.
- Turkey `45.92.219.97` acted as Iran; Finland `135.181.92.166` acted as Kharej.
  Connection Test ran 60 stability samples per choice, in batches of seven.
- Each live Add test created the tunnel through the panel's API using its
  captured wizard form, ran the generated command on Finland, and verified
  authenticated TCP and UDP echo through the public forwarded port.
- Each test reloaded the panel, checked the card, counters, chart samples and
  MTProxy screen, opened the actual Edit wizard, changed MTU from 1000 to 960
  and performance from Aggressive to Balance, ran the generated peer-update
  command, reread the saved settings and passed TCP traffic again.
- Each deleted Iran through the panel, applied its generated removal token
  on Finland, and verified both inventories were clear. Test files, temporary
  services and abandoned test-only metrics were removed; original services
  remained active.

Reverse WebSocket's first Add attempt could not reach the chosen tunnel port
7547 (native log: TCP dial timeout). It was repeated on a different, high port.
This is recorded separately from the successful nine-mode Reverse Connection
Test. A dial timeout alone does not establish the provider's precise filtering
policy.

## Per-carrier result

“Add + TCP/UDP” means actual payload echo, not merely a running process.
“Edit” includes the real browser save and generated Kharej update.

| Direction | Native carrier | Connection Test | Add + TCP/UDP | Edit | Removal |
| --- | --- | --- | --- | --- | --- |
| Direct | `grpc` | ok (60/60) | Pass | Pass | Pass |
| Direct | `h2c` | ok (60/60) | Pass | Pass | Pass |
| Direct | `icmp` | ok (60/60) | Pass | Pass | Pass |
| Direct | `udp` | ok (60/60) | Pass | Pass | Pass |
| Direct | `tcp` | ok (60/60) | Pass | Pass | Pass |
| Direct | `tls` | ok (60/60) | Pass | Pass | Pass |
| Direct | `ws` | ok (60/60) | Pass | Pass | Pass |
| Direct | `wss` | ok (60/60) | Pass | Pass | Pass |
| Direct | `h2` | ok (60/60) | Pass | Pass | Pass |
| Direct | `gre` | ok (60/60) | Pass | Pass | Pass |
| Direct | `ipip` | ok (60/60) | Pass | Pass | Pass |
| Direct | `ptcp` | unstable (56/60) | Pass | Pass | Pass |
| Direct | `spray` | ok (60/60) | Pass | Pass | Pass |
| Direct | `sit` | ok (60/60) | Pass | Pass | Pass |
| Direct | `6to4` | ok (60/60) | Pass | Pass | Pass |
| Direct | `xfrm-ipsec` | ok (60/60) | Pass | Pass | Pass |
| Direct | `etherip` | ok (60/60) | Pass | Pass | Pass |
| Direct | `l2tpv3` | ok (60/60) | Pass | Pass | Pass |
| Direct | `fou-gre` | ok (60/60) | Pass | Pass | Pass |
| Direct | `gue-ipip` | ok (60/60) | Pass | Pass | Pass |
| Direct | `vxlan` | ok (60/60) | Pass | Pass | Pass |
| Direct | `geneve` | ok (60/60) | Pass | Pass | Pass |
| Direct | `dnscrypt-udp` | ok (60/60) | Pass | Pass | Pass |
| Direct | `ntp-direct` | ok (60/60) | Pass | Pass | Pass |
| Direct | `openvpn-dco` | ok (60/60) | Pass | Pass | Pass |
| Direct | `srtp-direct` | ok (60/60) | Pass | Pass | Pass |
| Reverse | `grpc` | ok (60/60) | Pass | Pass | Pass |
| Reverse | `h2c` | ok (60/60) | Pass | Pass | Pass |
| Reverse | `icmp` | ok (60/60) | Pass | Pass | Pass |
| Reverse | `udp` | ok (60/60) | Pass | Pass | Pass |
| Reverse | `tcp` | ok (60/60) | Pass | Pass | Pass |
| Reverse | `tls` | ok (60/60) | Pass | Pass | Pass |
| Reverse | `ws` | ok (60/60) | Pass | Pass | Pass |
| Reverse | `wss` | ok (60/60) | Pass | Pass | Pass |
| Reverse | `h2` | ok (60/60) | Pass | Pass | Pass |

## Limits and remaining verification

Phantom TCP was unstable in this path's stability measurements: 56/60 samples
in the full Direct run and 59/60 on a separate run. Its TCP and Edit checks
passed. The initial live UDP echo timed out after 12 seconds. Repeating Add
on a high tunnel port passed TCP and UDP (UDP replied after 9.927 seconds and
four attempts), plus Edit and removal. It remains
labelled experimental; it is not reported as stable.
These observations do not distinguish provider filtering from limitations of
the native experimental carrier, and are not a throughput benchmark.

The shape modes are WatTunnel-native masks, not interoperable implementations
of the protocols whose headers they imitate. Bond/Fortress combinations and
arbitrary advanced native tuning were not added as standalone transmissions.

MTProxy visibility and existing-forward planning were checked on all choices.
Live Telegram messaging/MTProxy handshakes were not exercised in this audit.
WEB mode is not exposed. New MTProxy destinations must be configured on both
ends through Edit before reuse. Move On's shared identity path was retained;
a three-server migration was not retested here. IPv6 endpoints and ARM were
not tested; this integration currently requires Linux amd64 and IPv4 endpoints.
