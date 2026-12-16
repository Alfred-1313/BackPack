# OmniTunnel audit - v2.0.37

<div dir="rtl">

**خلاصهٔ فارسی**

این گزارش مربوط به بررسی OmniTunnel در نسخهٔ ۲٫۰٫۳۷ است. در این نسخه روش بررسی سلامت تونل در BackPack تغییر کرد و هستهٔ همراه روی نسخهٔ ۰٫۱٫۰ باقی ماند.

</div>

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
A second run held one authenticated TCP connection for 122.2 seconds, echoing
15,269,888 bytes in 466 matched chunks at a bounded 1 Mbit/s application rate.
Both endpoints computed the same SHA-256 digest; no reconnect occurred and the
interface index stayed unchanged. The concurrent public-IP control in the
packet test received 260/260 on each side. This establishes
that the route could carry GRE during this bounded test, not that it never
loses packets at other times. Both diagnostic interfaces were removed.

A separate real panel Add Tunnel on Turkey (Iran role) and Finland reproduced
a display bug in v2.0.36. Dropping every third echo reply on only the owned QA
interface produced alternating Online/Offline readings during a 125-second
run. All TCP and UDP payload checks still passed; the interface index and
service activation timestamp were unchanged and NRestarts stayed zero.
No public-IP fallback or unrelated traffic was blocked.

The fix sends a bounded three-echo burst through the configured tunnel.
It accepts an actual reply even if the ping deadline returns a nonzero exit
status after partial loss, consistent with the
[iputils exit condition](https://github.com/iputils/iputils/blob/master/ping/ping_common.c).
An isolated lost echo no longer turns an otherwise responding tunnel offline.
If all replies fail, the sample remains unhealthy. Cache identity includes
the kernel interface index; removal or recreation cannot inherit old health.
The inventory request remains asynchronous and other core probes are unchanged.

## Verification

- All 12 actual browser Add forms submit their own OmniTunnel mode, normalized
  forwarded ports and no mandatory public endpoint field.
- 50 panel JavaScript tests and 51 top-level isolated Linux tests passed.
  One older manager-specific fixture was skipped; all modes were additionally
  exercised through real paired panel Setup commands.
- Isolated Linux web panel, Omni lifecycle/release signature, GRE edit/rollback,
  transport replacement/rollback, MTProxy and routed removal regression checks
  passed. The old replacement fixture was corrected to provide valid service
  state fields and a valid key for its simulated UDP destination.
- All 12 paired Add cases returned verified TCP payloads; all 11 Direct cases
  also returned verified UDP payloads. Reverse Mux offers TCP only.
- Every Add case produced a removal token; both ends were removed successfully.
- Eleven cases also passed native interface counters and chart checks. The
  Hysteria2 case passed TCP/UDP forwarding and removal but failed those two
  observability checks: it has no managed TUN interface and this integration
  does not yet expose native Hysteria traffic statistics. Do not treat this as
  a fully passing panel test or as a new missing transport.
- An early candidate passed a 121-second real panel soak under the same
  controlled echo loss: zero TCP/UDP failures, Online throughout, unchanged
  activation timestamp/interface index and zero automatic restarts. Final
  candidate confirmed the same result over 123 seconds, with 17 echo replies
  actually dropped by the owned fault-injection rule. TCP/UDP verification
  still passed throughout; no restart or interface recreation occurred.
- Final GRE checks passed real browser Edit, settings/MTU persistence, generated
  peer update, MTProxy Fake TLS, peer stop/offline/recovery, local Start/Stop/
  Restart, charts/counters and generated two-sided deletion. Move On remained
  available; a production peer transfer was not performed.
- Connection Test completed all 11 Direct carriers and Reverse Mux: every row
  returned 60/60 stability echoes (720/720 total).

Owned QA tunnel directories, interfaces, firewall rules, forwarding archives,
private staging files and proxy instances were removed from both test hosts.
Current user services and concurrent user-side configuration changes were
preserved. Neither production Iran nor Germany binary was changed by these
diagnostic tests.

This change does not add authentication to plaintext GRE and does not claim
to repair an ISP's packet loss or kernel/underlay failure. The deleted original
connection cannot be reconstructed exactly from an empty current inventory.
