# OmniTunnel audit - v2.0.37

The catalogue was compared with the fork at
[`b6a943738dd5`](https://github.com/Alfred-1313/OmniTunnel/tree/b6a943738dd5d28bb472dae35cc5e543a6ba70b6).
The signed, bundled runtime remains v0.1.0; this patch changes BackPack's
routed health probe, not the carrier's encapsulation or native core.

## Catalogue

All 12 native modes are present in the panel: 11 Direct and one Reverse.
No transport was removed or renamed.

| Mode | Panel direction |
| --- | --- |
| GRE (IPv4) | Direct |
| ICMP | Direct |
| Routed UDP | Direct |
| Routed TCP | Direct |
| Routed TCP Mux | Direct |
| Routed WebSocket | Direct |
| Hysteria2 | Direct |
| FoU | Direct |
| VXLAN | Direct |
| Stripe | Direct |
| Ackless | Direct |
| Reverse Mux | Reverse |

## GRE diagnosis

The reported tunnel had already been deleted. Retained service history showed
its earlier creation and intentional stops, but did not establish the cause
of the reported interruption. Both endpoints also used different BackPack
builds, so historical symptoms cannot be attributed to the core from that
history alone.

On the actual Iran-Germany path, an isolated kernel GRE pair using the native
manager's keyed GRE parameters ran for 130 seconds. Each side received all
260 full-sized 1400-byte inner packets (1372 bytes ICMP payload plus headers),
without fragmentation; an additional 30 MTU probes per side also passed.
The concurrent public-IP control received 260/260 on each side. This establishes
that the route could carry GRE during this bounded test, not that it never
loses packets at other times. Both diagnostic interfaces were removed.

A separate real panel Add Tunnel on Turkey (Iran role) and Finland reproduced
a display bug in v2.0.36. Dropping every third echo reply on only the owned QA
interface produced alternating Online/Offline readings during a 125-second
run. All TCP and UDP payload checks still passed; the interface index and
service activation timestamp were unchanged and NRestarts stayed zero.
No public-IP fallback or unrelated traffic was blocked.

The fix sends a bounded three-echo burst through the configured tunnel.
An isolated lost echo no longer turns an otherwise responding tunnel offline.
If all replies fail, the sample remains unhealthy. Cache identity includes
the kernel interface index; removal or recreation cannot inherit old health.
The inventory request remains asynchronous and other core probes are unchanged.

## Verification

- All 12 actual browser Add forms submit their own OmniTunnel mode, normalized
  forwarded ports and no mandatory public endpoint field.
- 50 panel JavaScript tests passed.
- Local Linux regression checks and candidate paired verification are in
  progress; their final measured results are recorded before release.

This change does not add authentication to plaintext GRE and does not claim
to repair an ISP's packet loss or kernel/underlay failure. The deleted original
connection cannot be reconstructed exactly from an empty current inventory.
