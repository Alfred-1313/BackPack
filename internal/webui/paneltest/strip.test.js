import { test } from 'node:test';
import assert from 'node:assert/strict';

test('strip updates rate history only on new stats, right-aligns samples, and shows 0 b/s peak when idle', async t => {
  const host = { innerHTML: '' };
  globalThis.document = {
    documentElement: { dataset: { base: '/panel' } },
    querySelector: sel => (sel === '#strip' ? host : null),
  };

  let statsPayload = {
    cpuPercent: 10, cpuCores: 2, load: '0.10',
    memPercent: 20, memUsed: '1.0 GiB', memTotal: '4.0 GiB',
    diskPercent: 30, diskUsed: '10.0 GiB', diskTotal: '30.0 GiB',
    swapPercent: 0, swapTotal: '0 B',
    downBps: 0, upBps: 0,
  };
  t.mock.method(globalThis, 'fetch', async url => ({
    ok: true,
    json: async () => (url.endsWith('tunnels') ? [] : { ...statsPayload }),
  }));

  const store = await import('../panel/js/store.js');
  const { mountStrip } = await import('../panel/js/ui/strip.js');
  mountStrip();

  await store.loadStats();
  const afterIdle = host.innerHTML;
  assert.match(afterIdle, /peak 0 b\/s in the last 22 readings/);
  assert.doesNotMatch(afterIdle, /peak 8 b\/s/);

  // Redundant tunnel polls must NOT duplicate bars or repaint the strip.
  host.innerHTML = 'UNCHANGED';
  await store.loadTunnels();
  await store.loadTunnels();
  assert.equal(host.innerHTML, 'UNCHANGED');

  // Second distinct stats sample updates Download/Upload and right-aligns bars.
  statsPayload = { ...statsPayload, downBps: 1000, upBps: 2000 };
  await store.loadStats();
  assert.match(host.innerHTML, /peak 8 Kb\/s in the last 22 readings/);
  assert.match(host.innerHTML, /peak 16 Kb\/s in the last 22 readings/);
  assert.match(host.innerHTML, /<i class="now" style="--h:100%"><\/i>/);

  // Leading slots remain empty (4% baseline), NOT duplicated with newest reading.
  const dnBlock = host.innerHTML.split('data-m="dn"')[1].split('data-m="up"')[0];
  const barHeights = [...dnBlock.matchAll(/--h:(\d+)%/g)].map(m => Number(m[1]));
  assert.equal(barHeights.length, 22);
  assert.equal(barHeights[0], 4);
  assert.equal(barHeights[20], 4);
  assert.equal(barHeights[21], 100);

  delete globalThis.document;
});
