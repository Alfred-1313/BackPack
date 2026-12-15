import { test } from 'node:test';
import assert from 'node:assert/strict';
import { trafficReading, trafficKey } from '../panel/js/lib/traffic.js';
import { samples, payloadBytes } from '../panel/js/lib/traffic-samples.js';

test('traffic is keyed by direction, transport and engine, never the displayed name', () => {
  for (const [direction, id, key] of [
    ['reverse', 'xdi', 'reverse/xdi'], ['direct', 'xdi', 'direct/xdi'],
    ['reverse', 'tcp', 'reverse/tcp'], ['reverse', 'backhaul-tcp', 'reverse/backhaul-tcp'],
    ['direct', 'pengu-wss', 'direct/pengu-direct-wss'],
    ['reverse', 'pengu-wss', 'reverse/pengu-reverse-wss'],
    ['direct', 'omni-gre', 'direct/omni-gre'], ['direct', 'gre', 'direct/gre'],
    ['direct', 'gost-direct-v2', 'direct/gost-direct-v2'],
  ]) assert.equal(trafficKey(direction, id), key);
  assert.notEqual(trafficReading(samples['direct/xdi']).label, trafficReading(samples['reverse/xdi']).label);
  assert.equal(trafficReading(samples[trafficKey('reverse', 'unknown-tcp')]), null);
});

test('profile changes resolve to the right reference or leave the reading unavailable', () => {
  assert.equal(trafficKey('direct','xdi','fec'), 'direct/xdi+fec');
  assert.equal(trafficKey('reverse','xdi','fec'), 'reverse/xdi');
  assert.equal(trafficKey('reverse','tcpmux','stripe'), 'reverse/tcpmux+stripe');
  for (const protocol of ['tcp','udp','ws','wss']) {
    assert.equal(trafficKey('direct','easytier',protocol),
      protocol === 'tcp' ? 'direct/easytier' : 'direct/easytier-direct-' + protocol);
    assert.equal(trafficKey('reverse','easytier-reverse',protocol), 'reverse/easytier-reverse-' + protocol);
  }
  assert.equal(trafficKey('direct','dagger-tun'), 'direct/dagger-tun-tcp');
  assert.equal(trafficKey('direct','dagger-tun','gre'), 'direct/dagger-tun-gre');
  assert.equal(trafficKey('direct','backhaul-tun-ipx','icmp'), 'direct/backhaul-tun-ipx');
  for (const protocol of ['tcp','udp','gre','ipip','bip']) {
    const key = trafficKey('direct','backhaul-tun-ipx',protocol);
    assert.equal(key, 'direct/backhaul-tun-ipx-' + protocol);
    assert.ok(trafficReading(samples[key]));
  }
});

test('uses balanced directional medians and marks outliers without changing their weight', () => {
  const b = payloadBytes;
  const row = {up: [b, 2*b, b], down: [1.25*b, 1.25*b, 1.25*b]};
  const result = trafficReading(row);
  assert.equal(result.label, '≈1.13×');
  assert.match(result.detail, /Upload 1.00× · Download 1.25× · 3 runs · Variable/);
  assert.deepEqual(row.up,[b, 2*b, b]);
  assert.equal(trafficReading({echo:[b, b, b, 1.5*b, 1.5*b, 1.5*b]}).label, '≈1.25×');
  const echo = trafficReading({echo:[b, b, b]});
  assert.equal(echo.label,'1.00×');
  assert.match(echo.detail,/UDP round trip/);
});

test('partial trials and empty samples never show an invented factor', () => {
  for (const row of [null, {}, {up:[1,2,3]}, {up:[1,2,3],down:[1,2]}, {echo:[1,2]}, {echo:[1,0,1]}, {echo:[1,2,Infinity]}]) {
    assert.equal(trafficReading(row),null);
  }
});

test('the reference table contains complete trials for each published number', () => {
  for (const [key, row] of Object.entries(samples)) {
    assert.match(key,/^(direct|reverse)\/[a-z0-9+-]+$/);
    assert.deepEqual(Object.keys(row),row.echo ? ['echo'] : ['up','down']);
    assert.ok(trafficReading(row),key);
    for (const bytes of Object.values(row)) {
      assert.ok(bytes.length >= 3, key);
      assert.ok(bytes.every(n => n >= payloadBytes),key);
    }
  }
});
