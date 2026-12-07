# EZTunnel carrier audit - BackPack v2.0.36

Core: [Alfred-1313/EZTunnel](https://github.com/Alfred-1313/EZTunnel), v0.13.0.
Audited source: [41bc52d9b6cf](https://github.com/Alfred-1313/EZTunnel/commit/41bc52d9b6cf929a1e30f89c37b8a0fe32acbb65).
The signed installer remains attached to that fork. Every carrier below executes
its native EZTunnel binary, with BackPack providing Setup and lifecycle management.

The original integration exposed Parallax Stream and Packet only. Their IDs
remain unchanged. The catalogue now contains **17 Direct choices and 13 Reverse
choices** (30 direction/carrier combinations). The 15 added choices are not
removed merely because another core has a transport with the same name.

| Carrier | Direct | Reverse | Setup-specific controls |
| --- | --- | --- | --- |
| TCP | yes | yes | Connection pool |
| TCP (IPv6) | yes | yes | IPv6 endpoint discovery; native legacy tcp6 alias |
| HTTP | yes | yes | HTTP path |
| HTTPS | yes | yes | HTTP path; key-derived automatic TLS pinning |
| WebSocket | yes | yes | HTTP path |
| WebSocket TLS | yes | yes | HTTP path; automatic TLS pinning |
| XHTTP | yes | yes | HTTP path, Host, Auto/Stream Up/Packet Up |
| XHTTPS | yes | yes | XHTTP controls and automatic TLS pinning |
| KCP | yes | yes | Packet MTU, send/receive window |
| FEC UDP | yes | yes | Packet MTU, send/receive window |
| GAME | yes | yes | FEC UDP plus native gaming control/UDP port and 1-4 copies |
| Parallax Stream | yes | yes | Existing key and connection pool |
| Parallax Packet | yes | yes | TCP lanes, packet MTU/window |
| FEC Raw | yes | peer pair | Nine packet profiles, MTU/window, socket buffer |
| FEC Raw Gaming | yes | peer pair | Native gaming FEC profile and raw settings |
| Raw TUN | yes | peer pair | Raw profile, private addresses, inner MTU (default 1280) |
| Mirage | yes | peer pair | Explicit experimental acknowledgement and authorized alternative source IPs |

Raw profiles: `tcp`, `udp`, `icmp`, `icmpv6`, `bip`, `gre`, `ipip`, `raw`, `dns`.
These are settings of the raw carrier, not nine interchangeable carrier engines.
`icmpv6` and `bip` here shape IPv4 protocol 58; they do not supply an outer IPv6 path.
Raw carriers have one symmetric peer session; presenting a second Reverse-dial
mode would not match the native engine. TCP6 is a retained native IPv6 alias,
not a new TCP wire format. GAME is FEC UDP with the native gaming channel enabled.

## Shared panel behavior

- Iran's public address is discovered locally. Kharej's address is learned through
  authenticated Setup for both Direct and Reverse; no mandatory public-IP fields.
- The existing Add/Edit wizard retains profile, UDP forwarding and carrier-specific
  settings. Shared edits generate a Kharej update, including destination allow-lists.
- Bare forward ports are normalized to `port=port`. TCP and UDP listener conflicts
  use the selected carrier network; GAME reserves its additional control/UDP port.
- Authenticated core sessions, RTT samples and byte counters drive the existing
  cards, graphs and totals. Public host ping is not tunnel health evidence.
- Setup link stays inside the existing operations menu. Delete issues the far-end
  removal command; no extra standalone Setup button is introduced. EZTunnel peer
  transfer is not enabled by the existing Move On safety policy.
- MTProxy uses an already shared TCP forward. A new destination must first be added
  on both endpoints. WEB requires a pre-existing loopback-only mapping.
- Native raw TCP protection is scoped to the peer, local raw port and tunnel owner.
  Normal termination removes those rules. Native Raw TUN interfaces are nonpersistent.

## Verification

The paired tests use Turkey `45.92.219.97` as Iran and Finland `135.181.92.166`
as Kharej. Existing user services are recorded before testing.

| Check | Measured result |
| --- | --- |
| JavaScript unit checks | 50 passed |
| Native `--check` configurations | 60 endpoint/direction configurations accepted by the verified v0.13.0 binary |
| Native local payload tests | 24 carrier/direction cases passed TCP and UDP, including TCP6 IPv6 loopback |
| Browser Add forms | 28 captured and validated; TCP6 Direct/Reverse unavailable on the public pair |
| Live Add/Edit | 27 passed: TCP and UDP payloads, native counters/chart samples, visible cards, restored/saved settings and far update command |
| Live two-ended removal | 27 passed with the generated Kharej removal command |
| Direct Connection Test | 15/15 stable, 60/60 echoes each (900/900) |
| Reverse Connection Test | 12/12 stable, 60/60 echoes each (720/720) |

The browser enters the actual Add forms; those captured requests are used for
live API creation. Edit is saved through the actual browser wizard. Kharej runs
the generated command over SSH. A per-run secret authenticates TCP/UDP echo
payloads through the forwarded ports. These results do not claim that every
live Add request was submitted by a browser click.

MTProxy Fake TLS succeeded on seven representative combinations: Direct and
Reverse TCP, Direct and Reverse GAME, FEC Raw, FEC Raw Gaming and Raw TUN. Each
also detected a stopped peer, recovered after peer restart and passed traffic
following local Stop/Start/Restart. TCP and Raw TUN were rechecked with bounded
polling of the stopped card state; both complete lifecycle suites passed.

The MTProto WEB Optional form was captured separately and produced the required
loopback-only mapping (`127.0.0.1:PORT=DESTINATION`). Public WEB HTTPS/domain
provisioning was not tested.

Final cleanup: zero owned QA paths, raw firewall rules, control sockets or Raw
TUN interfaces remained. The original three Turkey services and eight Finland
services were preserved. Temporary upload/build/proof files were removed from
both servers. The native installed cores and original user tunnels remain.

The auxiliary harness initially expected Move On on every carrier and checked
Stop before the next status refresh. These assumptions were corrected to match
the supported transfer policy and bounded state polling; Move On remains an
explicit capability gap, not a claimed successful migration.

## Limits

- Turkey has no public IPv6 endpoint. TCP6 is checked with real TCP/UDP payloads
  on IPv6 loopback in isolated Linux; the Turkey-Finland IPv6 path is not verified.
- No authorized alternative source IPv4 pair was supplied for Mirage. Its form,
  validation and native configuration are checked; no spoofed Internet test is
  performed. Automatic Connection Test reports its required prerequisites.
- Failover is a native multi-carrier policy, not a standalone transport. This update
  does not add a multi-carrier editor. Advanced native manager options outside the
  controls listed above (for example Mirage v2 source pools or raw port hopping)
  are not claimed as implemented.
- Move On is unavailable for this integration. Direct listeners require a rekey
  protocol before a copied Iran key can be revoked; Reverse external-core transfer
  is not implemented in the shared mover. A destructive three-server migration
  is not performed. Native raw profiles are validated in unit
  configuration tests; the live carrier suite uses their default TCP profile.
- A passing paired test covers these hosts and network conditions, not every ISP.
