import { test } from 'node:test';
import assert from 'node:assert/strict';
import { normalizeForwardPorts } from '../panel/js/lib/forward-ports.js';

test('bare forward ports expand and explicit targets survive repeated edits', () => {
  const raw = '2053 8080=5050,443\n8443=127.0.0.1:9443,1000-1002';
  const want = '2053=2053, 8080=5050, 443=443, 8443=127.0.0.1:9443, 1000-1002';
  assert.equal(normalizeForwardPorts(raw), want);
  assert.equal(normalizeForwardPorts(want), want);
  assert.equal(normalizeForwardPorts('0,65536,udp/2053,443='), '0, 65536, udp/2053, 443=');
});
