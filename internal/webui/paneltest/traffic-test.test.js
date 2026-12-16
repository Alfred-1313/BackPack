import { test } from 'node:test';
import assert from 'node:assert/strict';
import { estimate, measuredLabel, testRows } from '../panel/js/lib/traffic-test.js';

test('traffic budget splits the chosen total, never triples it', () => {
  assert.equal(estimate(1,100), '100 MB');
  assert.equal(estimate(3,500), '1.5 GB');
  assert.equal(estimate(200,1000), '200 GB');
  for (const bad of [0, -1, 1001, 1.2, NaN]) assert.equal(estimate(2,bad), '');
});

test('same carrier name on two directions stays separate after resume', () => {
  const prior = {kind:'direct', tr:'tcp', status:'ok'};
  const now = {kind:'reverse', tr:'tcp',status:'down'};
  const rows = testRows({ traffic: {direct:['tcp'],reverse:['tcp','ws'],previous:[prior]}, rows:[now] });
  assert.deepEqual(rows,[now,{kind:'reverse', tr:'ws',status:'queued'},prior]);
});

test('measured labels use only complete readings and explain direction', () => {
  const record = {billing:'rx',peer:'192.0.2.9',host:'192.0.2.8',measured:1700000000,
    factor:1.3, samples:Array(3).fill({useful:1000,rx:1300,tx:200})};
  const rx = measuredLabel(record);
  assert.equal(rx.counted,3900);
  assert.equal(rx.label,'1.30×');
  assert.match(rx.detail,/192\.0\.2\.9/);
  assert.equal(measuredLabel({...record, billing:'both'}).counted,4500);
  assert.equal(measuredLabel({...record, billing:'tx'}).counted,600);
  assert.equal(measuredLabel({...record, variable:true}).label,'≈1.30×');
  for (const invalid of [{factor:0},{factor:Infinity},{samples:[]},{billing:'bogus'}]) {
    assert.equal(measuredLabel({...record,...invalid}),null);
  }
});
