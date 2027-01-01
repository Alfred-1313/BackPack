# Automatic endpoint addresses in Setup

<div dir="rtl">

**خلاصهٔ فارسی**

در راه‌اندازی تونل، آدرس ایران را پنل تشخیص می‌دهد و آدرس خارج هنگام اجرای فرمان Setup مشخص می‌شود. برای شرایط هر مسیر، قانون TR-04 و محدودیت‌های ثبت‌شده در این سند را بررسی کنید.

</div>

The current owner requirement is [TR-04 in the transport rules](transmission-rules.md#tr-04--تشخیص-خودکار-آدرس-دو-سرور).
Keep this implementation guidance aligned when that rule changes. The dated
audit below records the inspected baseline, not a promise about later builds.

## Required behavior

The normal Iran panel wizard and its generated Kharej command must work without
manually entering either server's public IP. Iran detects its own reachable
address. Running the Setup command on Kharej establishes an authenticated exchange
from which Iran learns the peer address. Engines requiring both addresses can be
configured after that exchange. The token authorizes this exchange; it does not
know an unconnected Kharej server's address in advance.

Use the existing expiring, authenticated, TLS-pinned pending-Setup mechanism and
validate the selected IP family. Bind finalization to that pending setup. An
address reported by a peer or HTTP proxy must not be trusted without validation.
Keep explicit NAT/multiple-interface overrides optional and separate from the
normal flow. Explain discovery or reachability failures without inventing an
address or reporting the tunnel connected before verification.

Public endpoint addresses, private tunnel addresses, HTTP Host and TLS server
names are separate settings with separate validation. Preserve each transport's
own engine and existing settings when adapting Setup.

## Implementation in v2.0.27

The 21 Direct PenguTunnel modes now use the authenticated pending-Setup exchange
to discover Kharej. The wizard no longer asks for a public Kharej address, and
the native configuration is finalized after the peer joins. The pending command
survives the create request; Direct rebuilds defer replacement until peer apply.

All 21 live wizard and peer-Setup paths passed between Turkey and Finland, and
their peer addresses were shown on the cards. Twenty modes passed real traffic
and 60/60 Connection Test replies. DNS remained a failed data-plane test, as it
was in the previous baseline. See the [complete v2.0.27 report](reports/pengu-automatic-setup-v2.0.27.md)
for test coverage and remaining limitations. The dated v2.0.26 audit below is
retained as the record of the original gap.

## Source audit, 2026-12-06

Baseline: main commit `03e30a20c7fb614bdb47def34c6ad76080506aaa`, v2.0.26.
This is a source/form audit. No live server tests or runtime changes are part of
this audit. Earlier recorded form captures were used as a cross-check; the
current source and server validation determine the findings below.

### Required public peer input in the Iran wizard

All 21 **Direct PenguTunnel** modes show the required `Kharej server address`
field (`pengu-kharejHost`).

| Group | Transport IDs | Count |
| --- | --- | --- |
| Stream | `tcpfwd`, `tls`, `ws`, `wss`, `xhttp`, `xhttps` | 6 |
| TUN | `tcp`, `udp` | 2 |
| TUN Dualway | `tcp-dualway`, `udp-dualway` | 2 |
| Single lane | `dns`, `ssh` | 2 |
| PGprotocol | `num1`, `num2`, `num3` | 3 |
| TUN / IPX | `icmp`, `ipip`, `ospf`, `gre`, `ah`, `esp` | 6 |

Evidence:

- `internal/webui/panel/js/views/add.js`, `addPenguFields`: the peer field is
  required and shown for Direct. `paintPenguFields` only changes its placeholder.
- `internal/manage/pengu.go`, `penguFromForm`: Iran's public address is detected
  automatically, while Kharej's address comes from the submitted form.
- `internal/pengutunnel/config.go`, `Validate`: Direct and IPX configurations
  require a valid Kharej address. IPX requires distinct IPv4 endpoints.
- `CreatePengu` validates and installs immediately, rather than waiting for the
  authenticated peer to supply the missing address.

Removing the browser field alone would therefore fail server validation. The
follow-up implementation must adapt backend finalization as well as the form.
The 13 selectable Reverse PenguTunnel modes do not require a Kharej address in
the Iran wizard. IPX and Dualway are offered only under Direct.

### Other panel paths

- The current normal Direct wizard hides its generic `peerAddr` and `greLocal`
  public-address inputs. Built-in carriers, VortexL2, WaterWall, Easy-Mesh,
  OmniTunnel and GOST have automatic peer-join paths; the external helper create
  paths for the remaining selectable engines also avoid a mandatory public peer
  input in the Iran form.
- Backhaul and native reverse tuning retain optional Iran-address/dial overrides.
  PenguTunnel also has an optional `Iran IP or hostname` override. Empty values
  normally use address discovery.
- Setup links can still fall back to requesting Iran's address when discovery
  fails. `linkweb.go`/`setuplink.js` contain `needsAddress` and `IRAN_SERVER_IP`
  handling. This is a separate failure/legacy-link path to cover in follow-up.
- The routed Move On form has an editable `New Iran IPv4` field prefilled from
  discovery. A missing detected value requires user input there. Transfer after
  backup restore must also be covered when implementing the rule.
- Since v2.0.86 the panel uses paired IPv4 Setup for SNI and IP Spoofing.
  The SNI hostname is independent of the routing endpoint. The web wizard
  only accepts one assigned source or the automatic local address. The peer
  is learned when the other server redeems the Setup command.
- HTTP Host and TLS names required by some modes are protocol identities, not
  endpoint-IP fields. Private tunnel address controls are also separate.

## Acceptance checks for the follow-up implementation

1. Select every affected mode in Add Tunnel without entering a public IP; reach
   the generated Setup command and keep the pending tunnel visible.
2. Apply that command on Kharej, learn and validate the actual endpoint address,
   finalize both engine configurations and verify real traffic in both roles.
3. Check supported IPv4/IPv6 paths, missing-family errors, multiple interfaces
   and NAT overrides. IPX remains IPv4-only as required by its engine.
4. Reject expired, replayed or mismatched setup exchanges and untrusted address
   claims. A failed join must not replace a working unrelated tunnel.
5. Check setup retry, edit/rebuild, backup restore and Move On without stale
   public addresses from the previous host.
6. Preserve Performance, Optional, forwarded ports, MTProxy where supported,
   monitoring, logs, setup/removal commands and complete endpoint cleanup.
7. Test both Add Tunnel and Connection Test with Turkey acting as Iran and
   Finland acting as Kharej. Report each mode's actual result.
