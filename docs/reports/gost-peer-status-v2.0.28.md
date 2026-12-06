# GOST peer status regression — v2.0.28

Date: 2026-12-06. Scope: native Direct GOST 2/3 forwards, the shared panel state
vocabulary, and Setup output. Live tests used Germany and Finland, with distinct
temporary instances rather than modifying the owner's configured tunnels.

## Diagnosis and behavior

The relay-side status reader replaced a missing outgoing endpoint with its own
`127.0.0.1:LISTENER_PORT`, then verified a TLS handshake to that listener. The
panel and Setup output treated this local readiness check as a connected peer.
Deleting the forwarding side could therefore leave the relay reporting Online
with a short loopback latency.

A native GOST TCP forward opens relay connections on demand. Its listening end
cannot establish a permanent forwarding peer's existence by probing itself.
It now reports **Listening**, with a warning-colored badge, no peer latency and
an explanation that peer connectivity is unverified. This is not an assertion
that the remote forwarder is absent or broken. Setup reports the same limitation
instead of printing Connected after a local TLS handshake.

The forwarding side continues to verify the configured remote relay certificate.
An unreachable/deleted relay or a certificate mismatch is Offline. Expired cached
answers become Checking peer while the bounded asynchronous probe renews them;
certificate replacement changes the probe generation. These checks send no
application payload to the user's forwarded service. A successful remote TLS
handshake verifies relay availability, not the application's health.

The protocol's proxy/forwarding and authentication semantics are described in
the [upstream Relay documentation](https://www.gost.run/en/tutorials/protocols/relay/).

## Verification

- 49 JavaScript tests passed, including both GOST versions' Listening labels,
  warning tone, lack of connected-path coloring and visible explanations.
- 110 top-level Linux tests passed in an isolated VM. These include GOST cache
  expiry, removed-peer results, old successful loopback-cache rejection, routed
  inventory/traffic/removal, CLI output, and the existing shared health tests for
  datagram/native/direct/external-core paths. The optional installed-core test
  and the live-engine GRE fixture were skipped in this VM; the former was run
  separately on Finland with the actual installed cores.
- Native installed-core tests passed for GOST v2.12.0 and v3.2.6: a remote TLS
  identity was verified, the wrong identity was rejected, and stopping the
  actual relay process caused the remote probe to fail. A listener-role probe
  was rejected before any TLS connection.
- Live Germany → Finland tests passed for both GOST versions. A random 32-byte
  TCP challenge traversed each native forward and relay. After removing the
  forwarding process/configuration, the remaining listener still correctly
  reported no verified peer and no latency. After recreating the forwarder and
  confirming traffic, removing the relay made the forwarder's probe fail.
- Both live test workspaces and their processes/configurations were removed.
  The pre-existing active BackPack/GOST services remained active. No test
  systemd units, firewall rules or persistent network devices were created.
- The tested v2.0.28 binary was deployed on Germany and Finland. Chromium
  authenticated to both real panels and verified the existing native GOST
  listener cards: Listening with a warning tone, no loopback latency and the
  explanatory detail. Inventory retained traffic totals and rate history.
  The original tunnel services remained active; browser checks caused no
  JavaScript exceptions. The prior binaries were retained locally, rather than
  leaving deployment staging copies on the servers.
- Targeted `go vet -copylocks=false` passed for gostdirect, webui, cli and
  manage/health. The existing unrelated manage copylocks warnings are excluded;
  a clean full-repository vet run is not claimed.

Two source-based regression guards were updated to match current architecture:
the shared-health function is passed into the list cache, and core-download job
states are separate from tunnel states. Tunnel rendering now asks the state
module whether its explanation should be visible.

## Limits

This run did not create/delete every transport over the network. Their shared
health and state tests were exercised; source review found the self-TLS peer
proof in native GOST 2/3, which is the path changed here. Existing tunnels were
not deleted to reproduce the problem. Listening deliberately makes no claim
that an idle remote peer has been deleted. No automatic remote deletion or
unauthenticated peer-discovery service was added.

See TR-07 and TR-12 in [the transmission rules](../transmission-rules.md).
