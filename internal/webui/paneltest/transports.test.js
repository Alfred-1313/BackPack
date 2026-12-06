import { test } from 'node:test';
import assert from 'node:assert/strict';
import { transportDisplay, transportOption } from '../panel/js/lib/transports.js';

test('built-in reverse and direct transports display BackPack', () => {
  for (const id of ['tcp', 'tcpmux', 'stealth', 'pck', 'udp', 'quic', 'kcp', 'ws', 'wss', 'wsmux', 'wssmux',
    'xdi', 'xdi+fec', 'spoof', 'sni', 'gre', 'ip6gre', 'gretap', 'l3/gre', 'native/tun-tcp']) {
    assert.equal(transportDisplay(id).source, 'BackPack', id);
  }
  assert.match(transportOption('tcp', 'TCP'), /<b>TCP<\/b>.*transport-key">BackPack/);
});

test('same-name transports identify the actual core in lists and on saved tunnels', () => {
  for (const [source, ids] of [
    ['BackPack', ['native-dagger-http', 'native/dagger-https', 'native-xtcpmux']],
    ['DaggerConnect', ['dagger-tcp', 'dagger-wss', 'dagger-http', 'dagger/https', 'dagger-xhttp']],
    ['Backhaul', ['backhaul-xtcpmux', 'backhaul/xtcpmux']],
    ['Xray', ['xhttp', 'reality']], ['sing-box', ['anytls']], ['sing-box / NaiveProxy', ['naive']],
    ['EasyTier', ['easytier-direct-tcp', 'l3/easytier']],
    ['VortexL2', ['l2tpv3', 'l3/l2tpv3']],
    ['OmniTunnel', ['omni-icmp', 'omni/icmp']], ['UDP Padder', ['udp-padder']],
  ]) {
    for (const id of ids) assert.equal(transportDisplay(id).source, source, id);
  }
});
