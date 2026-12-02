# TCP / Pahlavi

BackPack runs the original `Pahlavi.py` as an external Python 3 core. It is
installed from signed releases of [Alfred-1313/Pahlavi-tunnel](https://github.com/Alfred-1313/Pahlavi-tunnel),
which forks [Zehnovik/Pahlavi-tunnel](https://github.com/Zehnovik/Pahlavi-tunnel).
The panel displays **v2.0.0**, the version declared in the project's
`Pahlavi-Tunnel.sh` at the installed revision. The immutable release tag
`r00191506e7c1` remains in update commands and signature verification to
identify the exact Python file.

## Create the tunnel

On Iran, open **Add tunnel**, choose **Reverse**, then **TCP / Pahlavi**.
Choose the tunnel name, bridge TCP port and a different sync TCP port. The
panel detects Iran's public IPv4 address and includes it in the Setup command.
Run that command on Kharej to install the same core and create the other end.

With **AutoSync off** (the default), enter the TCP ports to expose on Iran.
For example, `2083, 8443` forwards to `127.0.0.1:2083` and `127.0.0.1:8443`
on Kharej. This core requires the same port number on both ends. Different
destination ports, remote destination hosts, custom listen addresses, UDP
forwarding and IPv6 are unsupported and rejected when saving.

**AutoSync on** advertises listening TCP ports detected on Kharej and opens
matching ports on Iran. This can expose services beyond those you selected
manually; use it only when that behavior is intended. Allow the bridge port
on Iran, the forwarded ports clients need, and the sync port if AutoSync is on.

## Performance and operation

The performance presets set the original core's `PAHLAVI_POOL`:

| Preset | Parallel connections |
| --- | ---: |
| Balance | 64 |
| Turbo | 128 |
| Aggressive | 256 |

A manual value from 1 to 2000 overrides the preset. The Setup command carries
the pool to Kharej. Edit settings can change it later and supplies a peer
update command for shared changes. Rebuilding retains the sync port, pool
and AutoSync choice. Logs show the original core's stdout/stderr in the
corresponding BackPack systemd service journal.

Health Check shows installation status, the revision and the fork link.
**Check update** checks the fork and offers installation, then provides the
matching Kharej update command. CLI equivalents:

```sh
sudo backpack pahlavi install
sudo backpack pahlavi installed
sudo backpack pahlavi update r00191506e7c1
```

Updated cores take effect when that tunnel next starts. Linux amd64 installs
include Pahlavi; Python 3 is installed if missing. No pip dependencies are used.

## Wire behavior and testing

Kharej opens a pool of TCP connections to Iran. When a user connects to an
exposed port, Iran sends that destination port as a two-byte big-endian value
on a pooled connection; Kharej then dials the same loopback port and relays
bytes. This differs from BackPack's native TCP control protocol. It adds no
TLS, encryption or peer authentication. The panel's pairing identity is used
for management links, not authentication of this data plane.

Connection Test lists Pahlavi once under **Reverse** (and **All**). It starts
the same original core with manual forwarding to the temporary echo target,
using the selected pool preset. Ping only sends the existing 32-byte probe
without a bandwidth test. Finish and Stop remove both temporary processes
and workspaces. A successful test verifies that route; it does not establish
that a different network or filtering policy will allow the transport.
