import { test } from 'node:test';
import assert from 'node:assert/strict';
import { samples, payloadBytes } from '../panel/js/lib/traffic-samples.js';
import { received } from '../panel/js/lib/traffic-received.js';
import { downloadReference } from '../panel/js/lib/traffic-plan.js';
import { trafficReading, trafficKey } from '../panel/js/lib/traffic.js';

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
