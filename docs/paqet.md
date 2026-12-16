# Paqet

<div dir="rtl">

**خلاصهٔ فارسی**

برای Paqet از هستهٔ مستقل و امضاشدهٔ لینوکس amd64 استفاده می‌شود. نصب این هسته به نصب پنل جداگانهٔ Paqet نیازی ندارد.

</div>

The external Paqet optimized v2.5.0 core is provided unmodified from
`Alfred-1313/Paqet-Tunnel-Manager`, forked from the core repository selected by
`behzadea12/Paqet-Panel`. Its Linux amd64 release is signed separately under
`paqet/v2.5.0`. This integration does not install the separate Paqet web panel.

Choose **Direct → KCP · Paqet**. Iran runs the original `client`; Kharej runs
the original `server`. Create the Setup command on Iran and run it on Kharej.
The authenticated Setup connection supplies the Kharej address. Each server
detects its own route, Ethernet interface, local IPv4 and gateway MAC.

The wizard exposes the original shared key, tunnel port, KCP mode, cipher,
connection count, MTU and TCP/UDP forwarding. Manual mode exposes the original
KCP fields; blank values preserve core defaults. Optional PCAP/TCP/UDP buffers
use bytes. Balance/Turbo/Aggressive select 1/3/6 parallel KCP connections.
No extra data-plane protocol or framing is added by BackPack.

The process requires Linux amd64, libpcap, root raw socket access, iptables and
an Ethernet route to the peer. Its temporary firewall rules match only that
peer and raw tunnel port; stopping removes those rules and its private runtime
config. Host firewall policy is retained.

`backpack paqet install`, `installed`, and `update v2.5.0` manage the core.
Health Check shows its installed version, repository and Check update action.
New services use the selected release on their next start. Connection Test
starts the same executable/config builder on both sides, probes through its
forwarded TCP port and cleans up both temporary processes and rules.

The public v2.5.0 release supplies KCP over raw TCP. The newer private 3.x
transport options advertised by Paqet-Panel are not offered without their core.
GOST 2/3 already have independent integrations and are not duplicated.
