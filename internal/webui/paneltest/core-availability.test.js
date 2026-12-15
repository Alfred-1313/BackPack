import { test } from 'node:test';
import assert from 'node:assert/strict';
import { coreError, coreInventory } from '../panel/js/lib/core-availability.js';

test('a missing local core blocks its transports in both directions', () => {
  for (const [core, transports] of [
    ['Backhaul', ['backhaul-xtcpmux', 'backhaul-xwsmux', 'backhaul-tun-tcp', 'backhaul-tun-ipx']],
    ['DaggerConnect', ['dagger-http', 'dagger-https', 'dagger-xhttp', 'dagger-quantum', 'dagger-tun']],
    ['PenguTunnel', ['pengu-tls', 'pengu-gre']],
    ['OmniTunnel', ['omni-reverse-mux', 'omni-icmp']],
    ['Matrix (Tinc)', ['matrix-reverse', 'matrix-direct']],
    ['Easy-Mesh v2', ['easytier-reverse', 'easytier']],
    ['WaterWall', ['waterwall-packet']], ['Pahlavi', ['pahlavi-tcp']],
    ['Gretap', ['gretap']],
    ['CP-Tunnel', ['cptunnel-xhttp']],
    ['Paqet', ['paqet-kcp']], ['UDP Padder', ['udp-padder']],
    ['GOST 3', ['gost', 'gost-direct']], ['GOST 2', ['gost-direct-v2']],
    ['Xray', ['xhttp', 'reality']], ['sing-box', ['anytls', 'naive']],
  ]) {
    for (const transport of transports) {
      assert.ok(coreError(transport, {}).includes(core), transport);
      assert.match(coreError(transport, {}), /Download and install it first/);
      assert.equal(coreError(transport, { [core]: true }), '');
      assert.match(coreError(transport), /Could not check core installation/);
    }
  }
});

test('the Naive core is required on its client end and sing-box on Iran', () => {
  assert.equal(coreError('naive', { 'sing-box': true }, 'server'), '');
  assert.match(coreError('naive', { 'sing-box': true }, 'client'), /NaiveProxy/);
  assert.equal(coreError('naive', { NaiveProxy: true }, 'client'), '');
});

test('native transports stay available without optional cores', () => {
  for (const transport of ['tcp', 'tcpmux', 'ws', 'wss', 'gre', 'pck']) {
    assert.equal(coreError(transport, {}), '', transport);
  }
});

test('core totals exclude system checks and count installed cores with warnings', () => {
  assert.deepEqual(coreInventory([
    { group: 'Tunnel engines', name: 'BackPack', level: 'ok' },
    { group: 'Tunnel engines', name: 'Xray', level: 'fail' },
    { group: 'Tunnel engines', name: 'WaterWall', level: 'warn', version: 'v1.6.0' },
    { group: 'Tunnel engines', name: 'Other', level: 'warn' },
    { group: 'System', name: 'systemd', level: 'ok' },
  ]), { total: 4, installed: 2 });
  assert.deepEqual(coreInventory([]), { total: 0, installed: 0 });
});
