import { test } from 'node:test';
import assert from 'node:assert/strict';
import { samples, payloadBytes } from '../panel/js/lib/traffic-samples.js';
import { received } from '../panel/js/lib/traffic-received.js';
import { planReading, planLabel, downloadReference } from '../panel/js/lib/traffic-plan.js';
import { trafficReading, trafficKey } from '../panel/js/lib/traffic.js';

test('a provider interval uses changes in billed and downloaded volume only', () => {
  const values = {startUsed: '715.5', endUsed: '845.5', startDown: '250', endDown: '350', unit: 'billed'};
  const r = planReading({...values, endUp: '500'});
  assert.equal(r.ratio, 1.3);
  assert.equal(planLabel(r).label, '1.30×');
  assert.match(planLabel(r).detail, /plan GB per downloaded GiB/);
  const snapshot = planReading({...values, snapshot: true, endUsed: '۱۳۰٫۲', endDown: '١٠٠'});
  assert.equal(planLabel(snapshot).label, '≈1.30×');
  assert.match(planLabel(snapshot).detail, /Cumulative/);
  for (const bad of [{endUsed: ''},{endUsed: '-1'},{startDown:'250.1.0'},
    {startDown: 350},{endDown:'2'},{endUsed:715.5},{endUsed:7},{unit: 'other'},
    {startUsed:null},{endUsed:Infinity},{endDown: '1e500'},{endDown: true}]) {
    assert.equal(planReading({...values,...bad}),null);
  }
});

test('unknown billing units stay explicit and known units normalize to GiB', () => {
  const data = {snapshot:true, endUsed:'1.073741824', endDown:'1'};
  assert.equal(planReading({...data,unit:'GB'}).ratio, 1);
  assert.equal(planReading({...data,unit:'billed'}).ratio, 1.073741824);
  assert.equal(planReading({...data,unit:'GiB'}).ratio, 1.073741824);
  assert.equal(planReading({...data,unit:'bytes',endUsed:2**30}).ratio,1);
});

test('incoming IP counts match the exact mode and trial, including UDP replies', () => {
  assert.deepEqual(Object.keys(received), Object.keys(samples));
  for (const [key, row] of Object.entries(samples)) {
    const rx = downloadReference(key, row);
    assert.ok(rx && rx.runs >= 3, key);
    const sorted = [...received[key]].sort((a,b) => a-b);
    const n = sorted.length;
    const median = (sorted[(n-1)>>1] + sorted[n>>1]) / 2;
    assert.equal(rx.ratio, median / (row.echo ? payloadBytes/2 : payloadBytes), key);
  }
  assert.equal(downloadReference('reverse/unknown',samples['reverse/ws']),null);
  assert.equal(downloadReference('reverse/ws',{down:[1,2,3]}),null);
  const ws = trafficKey('reverse','ws');
  assert.equal(downloadReference(ws,samples[ws]).ratio,816208/786432);
  assert.equal(trafficReading(samples[ws]).label,'1.04×');
  assert.notEqual(ws,trafficKey('reverse','backhaul-ws'));
  assert.notEqual(ws,trafficKey('direct','ws'));
});
