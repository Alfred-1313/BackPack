# WatTunnel carriers

<div dir="rtl">

**خلاصهٔ فارسی**

ترنسمیشن‌های این صفحه با هستهٔ امضاشدهٔ WatTunnel اجرا می‌شوند. هنگام انتخاب گزینه، جهت تونل و نسخهٔ هستهٔ نصب‌شده را با فهرست زیر تطبیق دهید.

</div>

BackPack runs these transports with the signed `Alfred-1313/WatTunnel` core,
version 4.1.1. The audited source revision is
[`830d60c`](https://github.com/Alfred-1313/WatTunnel/commit/830d60c).
This expands the previous gRPC/h2c integration from four directional choices to
35: 26 Direct carriers and nine Reverse carriers. There are 24 newly exposed
carrier names and 31 newly exposed direction/carrier choices.

| Carrier | Direct | Reverse | Outer transport |
| --- | --- | --- | --- |
| gRPC / TLS | Yes | Yes | TCP |
| HTTP/2 (h2c) | Yes | Yes | TCP |
| ICMP | Yes | Yes | Raw IP, no tunnel port |
| UDP | Yes | Yes | UDP |
| TCP | Yes | Yes | TCP |
| TLS | Yes | Yes | TCP |
| WebSocket | Yes | Yes | TCP |
| WebSocket / TLS | Yes | Yes | TCP |
| HTTP/2 / TLS | Yes | Yes | TCP |
| GRE | Yes | No | Raw IP, no tunnel port |
| IP-in-IP | Yes | No | Raw IP, no tunnel port |
| Phantom TCP | Yes | No | Raw TCP |
| Spray UDP | Yes | No | UDP with source-port hopping |
| SIT shape | Yes | No | Raw IP, no tunnel port |
| 6to4 shape | Yes | No | Raw IP, no tunnel port |
| ESP shape | Yes | No | Raw IP, no tunnel port |
| EtherIP shape | Yes | No | Raw IP, no tunnel port |
| L2TPv3 shape | Yes | No | Raw IP, no tunnel port |
| FOU / GRE shape | Yes | No | UDP |
| GUE / IPIP shape | Yes | No | UDP |
| VXLAN shape | Yes | No | UDP |
| Geneve shape | Yes | No | UDP |
| DNSCrypt / UDP shape | Yes | No | UDP |
| NTP shape | Yes | No | UDP |
| OpenVPN DCO shape | Yes | No | UDP |
| SRTP shape | Yes | No | UDP |

“Shape” identifies WatTunnel's native packet masking. These choices are not
interoperable replacements for standard VXLAN, WireGuard, DNSCrypt or OpenVPN
services. Bond and Fortress combine carriers; they are not additional standalone
transports in this catalogue.

## Panel paths and setup

- **Add tunnel → Direct** offers all 26, labelled **WatTunnel**.
- **Add tunnel → Reverse** offers only the nine native Reverse choices.
- **Connection test** uses the same catalogue and direction restrictions.
- **Health check → WatTunnel** retains core download, update and version selection.

The normal wizard detects Iran's address and learns Kharej's address through the
authenticated Setup-token exchange. It never asks for either public IP. A raw
carrier has no tunnel-port field. IPv4 endpoints are required by this integration.
Root privileges are needed for raw-IP carriers, Phantom TCP and Spray.
Phantom TCP is experimental in this core; verify its stability on the intended
path before using it for a live service.

Forward entries accept `2083` or `2083=8443`; a bare number becomes an equal-port
pair. `tcp:2083` and `udp:2083` choose one protocol. “Forward UDP as well as TCP”
enables both for unprefixed rules. Target ports form the native Kharej allow-list.

## Performance and edits

Balance/Turbo/Aggressive use 4/8/16 carrier connections for stream carriers, or
a 4/8/16 MiB receive window for datagram carriers and Phantom TCP. MTU is optional;
blank retains the native carrier default. Validation applies its native ceiling,
including shape-header overhead. Spray accepts one destination port by default,
or a bounded range of at most 128 ports.

Edit retains the selected carrier, MTU, UDP switch and Spray range. Shared changes
produce a Kharej update command and preserve the existing tunnel key. Changing
forward destinations updates the allow-list on Kharej too. Apply the generated
command there before judging a changed tunnel's connectivity.

Peer state, available latency and byte totals come from the core's loopback-only
metrics endpoint. Traffic totals survive service restarts and edits. Temporary
Connection Test configurations do not create durable panel metrics files.

## MTProxy

The tunnel menu offers native MTProxy on Iran for an existing TCP forward. New
destinations must first be added through Edit and its Kharej command, because
WatTunnel enforces an allow-list on the far end. The wizard can reserve that
forward during initial setup. WEB mode needs loopback-only forwarding that this
integration does not expose, so it is unavailable.

Validation results and any network limitations are recorded separately in the
versioned carrier audit report. The catalogue alone does not establish that a
carrier passes through a particular provider's filtering.
