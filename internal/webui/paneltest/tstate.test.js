/* Tunnel states reported by the server. */

import { test } from 'node:test';
import assert from 'node:assert/strict';
import { isUp, peerConnected, serviceDown, dataPathDown, stateLabel, stateTone, stateDetailVisible } from '../panel/js/lib/tstate.js';

/* The state string itself is not exported — every screen that decided for
 * itself what it was got it wrong, so the only thing a screen may use is this
 * interface. */
test('online and running are up', () => {
  assert.equal(isUp({ state: 'online' }), true);
  assert.equal(isUp({ state: 'offline' }), false);
  assert.equal(isUp({ state: 'stopped' }), false);
  assert.equal(isUp({ state: 'running' }), true);
  assert.equal(isUp({}), false);
  assert.equal(isUp(undefined), false);
});

test('only online confirms a peer is connected', () => {
  assert.equal(peerConnected({ state: 'online' }), true);
  assert.equal(peerConnected({ state: 'running' }), false);
  assert.equal(peerConnected({ state: 'waiting-peer' }), false);
});

test('both native GOST listeners distinguish local readiness from a verified peer', () => {
  for (const transport of ['gost-direct', 'gost-direct-v2']) {
    const t = { transport, role: 'kharej', state: 'listening' };
    assert.equal(stateLabel(t), 'Listening');
    assert.equal(stateTone(t), 'off');
    assert.equal(peerConnected(t), false);
    assert.equal(isUp(t), false, 'local readiness must not color the path as connected');
    assert.equal(stateDetailVisible({ ...t, stateDetail: 'Relay listening' }), false);
    assert.equal(stateLabel({ ...t, state: 'stopped' }), 'Stopped');
    assert.equal(stateLabel({ ...t, state: 'online' }), 'Online');
    assert.equal(stateTone({ ...t, state: 'online' }), 'ok');
    assert.equal(stateLabel({ ...t, role: 'iran', state: 'offline' }), 'Offline');
  }
  assert.equal(stateLabel({ transport: 'omni-gre', role: 'kharej', state: 'running' }), 'Running');
});

/* offline is its own answer, not a synonym for stopped: the service is up and
 * the configuration is live, but nothing is answering on the other side.
 * Labelling it "Stopped" sends somebody to restart a service that is running. */
test('every state the server sends has its own label', () => {
  assert.equal(stateLabel({ state: 'online' }), 'Online');
  assert.equal(stateLabel({ state: 'offline' }), 'Offline');
  assert.equal(stateLabel({ state: 'stopped' }), 'Stopped');
  assert.equal(stateLabel({ state: 'something new' }), 'Unknown');
  assert.equal(stateLabel(undefined), 'Unknown');
});

/* A tunnel that is up and delivering into nothing. The state is still online
 * and that is not a mistake — what is wrong is one hop further on. */
test('a tunnel whose far service is refusing says so instead of saying online', () => {
  const t = { state: 'online', serviceDown: true };
  assert.equal(serviceDown(t), true);
  assert.equal(isUp(t), true, 'the tunnel itself is still up');
  assert.equal(stateLabel(t), 'No service');
  assert.equal(stateTone(t), 'warn');
});

test('the three tones say three different things', () => {
  assert.equal(stateTone({ state: 'online' }), 'ok');
  assert.equal(stateTone({ state: 'offline' }), 'warn');
  assert.equal(stateTone({ state: 'stopped' }), 'off');
  assert.equal(stateTone(undefined), 'off');
});

test('serviceDown is false rather than undefined when the server says nothing', () => {
  assert.equal(serviceDown({ state: 'online' }), false);
  assert.equal(serviceDown(undefined), false);
});

test('a control channel with unavailable data connections is reported as stalled', () => {
  const t = {state:'online',dataPathDown:'Data connections are unavailable'};
  assert.equal(dataPathDown(t),true);
  assert.equal(isUp(t),false);
  assert.equal(peerConnected(t),true);
  assert.equal(stateLabel(t),'Data path stalled');
  assert.equal(stateTone(t),'warn');
  assert.equal(stateTone({state:'online'}),'ok');
});
