import test from 'node:test';
import assert from 'node:assert/strict';
import { groupTransportOptions, chooseTransportGroup } from '../panel/js/lib/transport-menu.js';

const menu = [
  {id: 'tcp', label: 'TCP', members: ['tcp', 'backhaul-tcp']},
  {id: 'websocket', label: 'WebSocket', members: ['ws', 'wsmux', 'wss', 'wssmux', 'backhaul-ws']},
  {id: 'https', label: 'HTTPS', members: ['naive']},
  {id: 'other', label: 'Other protocols', members: []},
];
const entries = (...ids) => ids.map(value => ({ value, label: value, port: true }));

test('menu orders complete original families and preserves the engine-specific entries', () => {
  const choices = entries('backhaul-ws', 'wssmux', 'wsmux', 'ws', 'backhaul-tcp', 'tcp', 'wss', 'new-engine');
  const groups = groupTransportOptions(menu, choices);
  assert.deepEqual(groups.map(g => g.id), ['tcp', 'websocket', 'other']);
  assert.deepEqual(groups[1].entries.map(e => e.value), ['ws', 'wsmux', 'wss', 'wssmux', 'backhaul-ws']);
  assert.equal(groups[1].entries[4], choices[0]);
  assert.deepEqual(groups[2].entries.map(e => e.value), ['new-engine']);
  assert.equal(groups.flatMap(g => g.entries).length, choices.length);
});

test('edit opens the family of the existing transport and explicit family navigation wins', () => {
  const groups = groupTransportOptions(menu, entries('tcp', 'backhaul-ws', 'ws'));
  assert.equal(chooseTransportGroup(groups, 'backhaul-ws').id, 'websocket');
  assert.equal(chooseTransportGroup(groups, 'backhaul-ws', 'tcp').id, 'tcp');
  assert.equal(chooseTransportGroup(groups, 'backhaul-ws', 'https').id, 'websocket');
  assert.equal(chooseTransportGroup(groups, 'removed').id, 'tcp');
  assert.equal(chooseTransportGroup([], 'removed'), undefined);
});
