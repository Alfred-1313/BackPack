# GOST peer health in v2.0.30

The GOST 2 and 3 cards show Online and a measured TLS handshake time on both
ends after verification. The normal background check runs every ten seconds.
A reading stays valid for 35 seconds, so isolated missed checks leave the card
stable. A previously verified peer becomes Offline when the reading expires.
Before the first verification, the relay shows a neutral Listening badge.
Status details are available on the badge; the graph keeps its full space.

Both hosts need the updated BackPack panel process. The forwarder verifies the
configured relay over TCP, then sends a small authenticated exchange to UDP on
the same relay port number. The key is scoped to the existing certificate and
relay credential. The listener answers only authenticated messages and confirms
health only after a fresh challenge comes back. Health messages carry no
application data. A blocked or occupied UDP port leaves the relay without new
peer evidence. The TCP forward and its existing configuration remain usable.

Temporary GOST 2 and 3 pairs were tested between Germany and Finland. Each
passed an application TCP echo and three authenticated peer exchanges
(48–50 ms). Test workspaces and processes were removed on both machines.
The Linux regression suite covered rejection of invalid and replayed messages,
retention through missed checks, expiration and stopped-service behavior.
The installed-core tests and 49 panel JavaScript tests also passed.
