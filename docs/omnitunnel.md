# OmniTunnel transports

BackPack uses [Alfred-1313/OmniTunnel](https://github.com/Alfred-1313/OmniTunnel).
The first BackPack-compatible package is based on commit `acf4e6e`.

| OmniTunnel mode | What it carries |
| --- | --- |
| GRE (IPv4) | IP packets over kernel GRE, managed by OmniTunnel. |
| ICMP | Plain IP packets over ICMP. Use native xDi for BackPack's encrypted ICMP mode. |
| Routed UDP, TCP, Mux and WS | Complete IP packets through an encrypted UDP, TCP or WebSocket carrier. |
| Hysteria2 | TCP and UDP port forwards over QUIC, using certificate verification. |
| FoU | GRE encapsulated in UDP. |
| VXLAN | Ethernet encapsulated in UDP. |
| Reverse Mux | A single authenticated multiplexed connection for multiple TCP forwards over the ICMP link. |
| Stripe | Routed IP using multiple TCP connections. |
| Ackless | Routed IP using authenticated raw TCP packets. |

Under **Direct**, **GRE (IPv4) · OmniTunnel** uses the OmniTunnel manager
and shares the GRE key and private addresses in the setup token. The panel
offers it for new GRE tunnels. Existing BackPack GRE tunnels can still be
edited in the panel. The BackPack CLI also supports native GRE over IPv6.

## Install

On Linux amd64, BackPack verifies and bundles the pinned OmniTunnel Release
from the fork, then materializes it during installation. Linux arm64 builds
include the same pinned source revision built from the fork checkout. Both
packages include the manager, Hysteria and Chisel.

```bash
git pull --ff-only &&
  sudo env BP_BUILD_FROM_SOURCE=1 bash install.sh
```

The arm64 bundle build uses a C compiler and Python 3. Running tunnels uses systemd
and the Linux networking tools. FoU needs the FoU and IPv4 GRE modules and a
kernel built with `CONFIG_NET_FOU_IP_TUNNELS`. VXLAN needs its kernel module
and the routed userspace modes need TUN. Routed port forwards use iptables. Ackless needs nftables. Hysteria2 uses OpenSSL for setup
and Python 3 for TCP forwarding. Reverse Mux uses OpenSSL and ssh-keygen for its host identity.

On Linux amd64, **Health Check → OmniTunnel → Check update** compares the
installed version to the fork's latest stable Release. Confirming an update
verifies the signed checksums, installs the selected package alongside earlier
versions, and shows the command to select the same version on Kharej. New
tunnels use the selected package. Existing systemd units retain the package
path they were created with.

## Configure

1. Choose the carrier under **Setup Iran ? Direct** in the CLI or
   **Add a tunnel ? Direct ? Tunnel** in the panel. Enter the IPv4 addresses
   assigned to the two servers. Carriers with a listener accept a port on Kharej.
   For OmniTunnel GRE, enter a key from 1 to 65535 or let OmniTunnel allocate one.
   Select Reverse for Reverse Mux. Stripe needs a free block of 400 consecutive TCP ports starting there.
2. On Kharej, choose the same transport and apply the setup token. The CLI
   also accepts it through `sudo backpack omni join`. Keep the token private.
   Hysteria2 carries the server certificate and key in its setup token.
3. For ordinary service forwards, choose **Add TCP/UDP Forward** on Iran.
   For **Reverse Mux**, use **Add Reverse Mux Forward** and apply the
   resulting token with **Apply Reverse Mux Token** on Kharej.

**Manage → Routed tunnels** in the web panel lists and manages existing helper tunnels. Their systemd units start with `backpack-omni-` and its configurations live in
`/etc/backpack/omnitunnel`. GRE, ICMP, FoU and VXLAN carry traffic in the clear.
Reverse Mux protects forwarded TCP streams through Chisel. Route any other
sensitive traffic through encryption of its own.

Use **Start Or Restart** to start the tunnel and its configured forwarding
services. You can also paste the same setup token again on Kharej to resume an
existing tunnel with its forwards. The CLI requires `--force` to remove the
last forward.

## Connection Test

The standard Connection Test includes the helper carriers and GOST
Direct when both servers use a current build. The BackPack and OmniTunnel GRE rows
each test a pair created by their own engine.
On IPv4, the tester creates one temporary pair at a time and sends a random
512-byte payload through it before speed testing starts. **Echo received**
means the payload returned intact. **Retry pending** shows the reason the
initial check could not verify delivery. Both proceed to the full test.

The full run creates a fresh temporary pair for each carrier, measures the
usual stability echoes and speed samples, and removes the pair. The initial
echo does not count toward the 60 stability samples. An unavailable helper
or a full-test setup failure shows as skipped with its diagnostic.

Use **Test a configured OmniTunnel or GOST connection** in Connection Test,
or **Connection Test ? Configured tunnel** in the CLI. Start the temporary
listener on an unused target port on Kharej. Paste its private test code on
Iran and probe the forwarded port, or use the Kharej tunnel IP and the same
port on both forms for a routed carrier. A successful result verifies that
the specific Kharej listener returned its one-time payload through the tunnel.
The listener expires after five minutes. Use a different test target when a
production application already owns the port.

<div dir="rtl">

## خلاصهٔ فارسی

روی هر دو سرور نسخهٔ BackPack را که OmniTunnel داخل آن است نصب کن. از **Add a tunnel**
در وب‌پنل سمت ایران را بساز و توکن را در سمت خارج وارد کن. وضعیت و فورواردها
در **Manage → Routed tunnels** هستند.

</div>

*Last verified against Backpack v2.0.0.*
