import { test } from 'node:test';
import assert from 'node:assert/strict';
import { transportDisplay, transportOption, tunnelCardBadges } from '../panel/js/lib/transports.js';

test('all tunnel cards use direction, transport/core, and performance in that order', () => {
  const rows = [
    [{ direction: 'direct', transport: 'l3/spoof', preset: 'Turbo' }, 'Direct', 'IP Spoofing', 'BackPack', 'Turbo'],
    [{ direction: 'direct', transport: 'l3/sni', preset: 'Turbo' }, 'Direct', 'SNI Spoofing', 'BackPack', 'Turbo'],
    [{ direction: 'direct', transport: 'omni-gre', carrier: 'GRE (IPv4)', preset: 'Aggressive' }, 'Direct', 'GRE (IPv4)', 'OmniTunnel', 'Aggressive'],
    [{ direction: 'reverse', transport: 'tcp', preset: 'Turbo' }, 'Reverse', 'TCP', 'BackPack', 'Turbo'],
    [{ direction: 'reverse', transport: 'xdi', preset: 'Turbo' }, 'Reverse', 'xDiRvs', 'BackPack', 'Turbo'],
    [{ direction: 'reverse', transport: 'sudoku', preset: 'Turbo' }, 'Reverse', 'Sudoku', 'BackPack', 'Turbo'],
    [{ direction: 'reverse', transport: 'ledger', preset: 'Turbo' }, 'Reverse', 'Ledger', 'BackPack', 'Turbo'],
    [{ direction: 'reverse', transport: 'tide', preset: 'Turbo' }, 'Reverse', 'Tide', 'BackPack', 'Turbo'],
    [{ direction: 'reverse', transport: 'chameleon', preset: 'Turbo' }, 'Reverse', 'Chameleon', 'BackPack', 'Turbo'],
    [{ direction: 'direct', transport: 'l3/xdi', preset: 'Turbo' }, 'Direct', 'xDi', 'BackPack', 'Turbo'],
    [{ direction: 'direct', transport: 'gost-direct-v2', preset: 'Balance' }, 'Direct', 'GOST 2', 'GOST', 'Balance'],
    [{ direction: 'direct', transport: 'gost-direct' }, 'Direct', 'GOST 3', 'GOST', 'No preset'],
    [{ direction: 'direct', transport: 'l3/l2tpv3', core: 'BackPack', preset: 'Custom' }, 'Direct', 'L2TPv3 (IP)', 'BackPack', 'Custom'],
    [{ direction: 'direct', transport: 'pengu-tls', preset: 'Turbo', state: 'waiting-peer' }, 'Direct', 'TLS', 'PenguTunnel', 'Turbo'],
    [{ direction: 'direct', transport: 'cptunnel/xhttp', preset: 'Turbo' }, 'Direct', 'Split XHTTP', 'CP-Tunnel', 'Turbo'],
  ];
  for (const [tunnel, ...expected] of rows) {
    const badges = tunnelCardBadges({ ...tunnel, ports: '48103=48104' });
    assert.deepEqual(badges.split(/<[^>]+>/).map(s => s.trim()).filter(Boolean), expected);
  }
});

test('built-in reverse and direct transports display BackPack', () => {
  for (const id of ['tcp', 'tcpmux', 'stealth', 'pck', 'udp', 'quic', 'kcp', 'ws', 'wss', 'wsmux', 'wssmux',
    'sudoku', 'ledger', 'tide', 'chameleon',
    'xdi', 'xdi+fec', 'spoof', 'sni', 'gre', 'ip6gre', 'l3/gre', 'native/tun-tcp']) {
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
    ['Gretap', ['gretap', 'l3/gretap']],
    ['OmniTunnel', ['omni-icmp', 'omni/icmp']], ['UDP Padder', ['udp-padder']],
    ['WatTunnel', ['wattunnel-tcp', 'wattunnel/gre', 'wattunnel-xfrm-ipsec', 'wattunnel-dnscrypt-udp']],
    ['CP-Tunnel', ['cptunnel-xhttp', 'cptunnel/xhttp']],
  ]) {
    for (const id of ids) assert.equal(transportDisplay(id).source, source, id);
  }
});
