# Kharej replacement ? v2.0.41

Running the normal Setup command on a different Kharej replaces that tunnel's
Iran-side destination. The staged, one-time TLS-pinned exchange starts the far
service before committing the authenticated source address. It refuses stale
Iran configurations, mismatching endpoint families and unrelated same-name
far tunnels. The new destination remains selected when its data path is down;
the CLI returns an unhealthy result and the panel stays offline until that path
answers. Move On Iran remains the explicit backup-migration operation.

Each engine retains its own runtime and settings. Reverse secrets rotate;
licensed Dagger keeps the issued PSK and restricts ingress to the selected peer.
Pahlavi receives a peer-specific guard. GOST rotates its relay identity. Matrix
changes only its selected node's address/key. Omni rotates native keys and
Reverse Mux authentication; VXLAN additionally needs a source filter because
its MAC learning can otherwise restore a path from the previous peer. The
filter is per instance, survives boot/restart and is removed with that instance.
Hysteria receives a fresh TLS key/certificate for the new Kharej address, fixing
the certificate-name failure found by the real-pair test.

## Verification

- CGO-enabled Linux amd64 compilation and `go vet ./...` passed.
- All 50 JavaScript panel regressions passed.
- 140 external transport/direction configuration and Setup-link cases passed.
- A disposable Linux VM verified the real GRE path before/after replacement,
  rejection of the old peer, retention of a blocked new destination, and later
  reconnection to that destination. It also reproduced VXLAN MAC-learning
  takeover and verified that the new filter rejects it.
- Turkey (Iran role) and Finland (Kharej role) passed authenticated Setup,
  actual HTTP forwarding and the panel backend's peer state for reverse TCP,
  native XTcpMux, Backhaul TCP, C-Tunnel TCP, WatTunnel TCP, EZTunnel TCP,
  Pengu XHTTP, Dagger Free TCP, Pahlavi TCP, Paqet KCP, Matrix Direct/Reverse,
  GOST 2/3 and Omni GRE, VXLAN, Reverse Mux and Hysteria. These are 18
  real-pair scenarios. Repeated Setup was verified for reverse TCP, Matrix,
  GOST and all four tested Omni modes. Tests used private config/service mounts and
  temporary instances, with cleanup verified on both hosts.

The isolated regression covers XDI reporting, preservation of reverse direction,
private probe authentication, native Dagger stream/raw lane reservations and
licensed settings, same-host identity matching, and unchanged optional settings.
The final binary is static; publication verifies version-bound Ed25519 signatures
and downloaded public asset bytes.

## Limits

The default Dagger v5 package available in the fork creates a pair PSK. It does
not include an issued commercial license. Licensed configuration and firewall
behavior were tested, but a licensed launch was not tested live. IPv6 and every
individual encrypted/raw mode have configuration/protocol coverage rather than
an exhaustive public-network run. These results do not mean every transport was
traffic-tested on this pair.

The repository-wide suite has older documentation-version and installer-picker
expectations, and some privileged fixtures require a different environment.
Those checks are not represented as a clean full-suite result. No production
panel service or existing owner tunnel was updated by these isolated tests.

## ?????? ?????

Setup ??? ???? ????? ???? ???? ???? ?? ?? ????? ????? ??????. ??? ???? ????
??? ???? ???? ???? ??????????? ????? ??? ??????? ?? ????? ???? ?????? ???.
??? ????? ???? ???? ?? ??? ??????? ??? ??? ??? ??? ? ??????????? ???? ????????.

See [TR-09](../transmission-rules.md) for the owner's durable requirements.
