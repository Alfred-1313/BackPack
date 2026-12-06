# PenguTunnel automatic Setup addresses ? v2.0.27

Date: 2026-12-06. Turkey acted as Iran; Finland acted as Kharej. The live path
was IPv4, using the existing signed `v6.2.1-offline-fix1` PenguTunnel core on both servers.

## Change

- All 21 Direct modes prepare an authenticated, TLS-pinned pending Setup command
  without requiring a Kharej public IP in the Iran wizard. The observed peer
  address completes the native PenguTunnel configurations after Kharej joins.
- The pending listener uses the panel lifetime rather than the HTTP request
  lifetime. Closing the wizard keeps the waiting card and its Setup command.
- A Direct rebuild keeps the existing Iran configuration until Kharej applies
  the replacement. Existing Reverse behavior and explicit API address overrides remain supported.

## Validation

- 48 panel JavaScript tests passed.
- 25 top-level Linux tests passed in an isolated VM, including all 21 observed-address
  handshakes, retries/cancellation, wrong-family rejection and shared-setting round trips.
  IPv4/IPv6 configurations were checked for supported modes; IPX rejected IPv6 as required.
- Browser fixtures exercised 34 create forms (21 Direct, 13 Reverse) and 21 Direct
  Edit forms. No Kharej address input remained; bare forward ports normalized correctly.
- The actual live wizard created all 21 Direct modes, kept every pending card after
  Close, applied every peer command and displayed the detected peer IP on all 21 cards.
- Live deferred rebuilds of `tcpfwd` and IPX `gre` kept the old configuration until
  peer apply, preserved the changed worker setting and passed subsequent traffic probes.
- Add Tunnel used an authenticated 64-byte TCP echo, rather than public-host ping.
  Connection Test used Ping only in three sequential groups of seven. Twenty modes
  returned 60/60 replies each; DNS returned 0/60.
- All 21 generated remote-removal commands were exercised. Follow-up checks on both
  servers found no owned test configurations, unit files, processes or TUN devices.
  Original active services, including GOST units, remained active.

Follow-up staging cleanup on 2026-12-06 removed 14 verified, unused BackPack QA
directories from Finland, reclaiming 504,540 KiB (about 493 MiB). This included
the v2.0.27 deployment copies, probe scripts/secrets and older integration-test
workspaces. Checks confirmed that none were mounted or in use before deletion;
the currently active BackPack services and installed runtime hash were unchanged.
The installed cores and normal backups/restore points were retained.

| Direct mode | Wizard + peer Setup | TCP echo | Connection Test | Both ends removed |
| --- | --- | --- | --- | --- |
| `tcpfwd` | Pass | Pass | 60/60 (ok) | Pass |
| `tls` | Pass | Pass | 60/60 (ok) | Pass |
| `ws` | Pass | Pass | 60/60 (ok) | Pass |
| `wss` | Pass | Pass | 60/60 (ok) | Pass |
| `xhttp` | Pass | Pass | 60/60 (ok) | Pass |
| `xhttps` | Pass | Pass | 60/60 (ok) | Pass |
| `tcp` | Pass | Pass | 60/60 (ok) | Pass |
| `udp` | Pass | Pass | 60/60 (ok) | Pass |
| `tcp-dualway` | Pass | Pass | 60/60 (ok) | Pass |
| `udp-dualway` | Pass | Pass | 60/60 (ok) | Pass |
| `dns` | Pass | **Fail** | 0/60 (down) | Pass |
| `ssh` | Pass | Pass | 60/60 (ok) | Pass |
| `num1` | Pass | Pass | 60/60 (ok) | Pass |
| `num2` | Pass | Pass | 60/60 (ok) | Pass |
| `num3` | Pass | Pass | 60/60 (ok) | Pass |
| `icmp` | Pass | Pass | 60/60 (ok) | Pass |
| `ipip` | Pass | Pass | 60/60 (ok) | Pass |
| `ospf` | Pass | Pass | 60/60 (ok) | Pass |
| `gre` | Pass | Pass | 60/60 (ok) | Pass |
| `ah` | Pass | Pass | 60/60 (ok) | Pass |
| `esp` | Pass | Pass | 60/60 (ok) | Pass |

## Remaining limitations

**DNS is not a successful data-plane test.** Both Setup endpoints learned the
correct public addresses and the core reported a peer, but forwarded traffic
and Connection Test echo did not pass. The earlier Direct test report had the
same failure before this change. The installed DNS transport needs separate
investigation; it has not been removed or relabelled as another core.

No live IPv6, fresh-core-download, MTProxy or backup/Move On result is claimed
for this run. This report validates the Setup-address change and its exercised
create/edit/removal paths, not full compliance of every pre-existing capability.

`go vet` still reports two existing `copylocks` warnings in
`internal/manage/conntestbatch.go:284` and `conntestbatch_test.go:230`, which this
change does not edit. Vet with `-copylocks=false` passed for manage, webui and
pengutunnel. These warnings are recorded rather than presented as a clean full vet run.

See [TR-04 and the transport review checklist](../transmission-rules.md).
