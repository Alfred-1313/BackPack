import { test } from 'node:test';
import assert from 'node:assert/strict';

test('polling shares reads, keeps tunnel cards and recovers after a stalled response', async t => {
  globalThis.document = { documentElement: { dataset: { base: '/panel' } } };
  const store = await import('../panel/js/store.js');
  const timers = new Map();
  t.mock.method(globalThis, 'setTimeout', fn => { timers.set(fn, fn); return fn; });
  t.mock.method(globalThis, 'clearTimeout', fn => timers.delete(fn));
  let requests = 0;
  let stall = true;
  t.mock.method(globalThis, 'fetch', async (url, { signal }) => {
    requests++;
    return {
      ok: true,
      json: async () => {
        if (url.endsWith('tunnels')) return [{ name: 'live' }];
        if (stall) return new Promise((_, reject) => signal.addEventListener('abort', () => reject(new Error('aborted'))));
        return url.endsWith('stats') ? { hostname: 'ready' } : [];
      }
    };
  });
  const a = store.loadStats(), b = store.loadAlerts();
  assert.equal(a, store.loadStats());
  assert.equal(b, store.loadAlerts());
  await store.loadTunnels();
  let first;
  const off = store.subscribe(s => { first = s.tunnels[0]?.name; });
  assert.equal(first, 'live');
  assert.equal(requests, 3);
  assert.equal(timers.size, 2);
  for (const fire of timers.values()) fire();
  await Promise.all([a, b]);
  assert.ok(store.get().error);
  assert.equal(timers.size, 0);
  stall = false;
  await Promise.all([store.loadStats(), store.loadAlerts()]);
  assert.equal(store.get().stats.hostname, 'ready');
  assert.deepEqual(store.get().alerts, []);
  assert.equal(store.get().error, null);
  assert.equal(store.tunnel('live').name, 'live');
  off();
  delete globalThis.document;
});
