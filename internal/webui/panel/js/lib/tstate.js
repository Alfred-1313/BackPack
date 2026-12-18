/* What the server means by a tunnel's state.
 *
 * "online" confirms the peer. A routed tunnel with an active local service
 * can report "running" while its peer status is unavailable.
 *
 * "offline" is its own answer and not a synonym for stopped: the service is up
 * and the configuration is live, but nothing is answering on the other side.
 * Saying "Stopped" there sends somebody to restart a service that is running.
 */
/* Not exported: the state string is this module's business, and every screen
 * that decided for itself got it wrong. Ask isUp. */
const UP = 'online';

export const peerConnected = t => t?.state === UP;
export const isUp = t => !t?.dataPathDown && (peerConnected(t) || t?.state === 'running');

/* Stopped on purpose — the service is not running — as against offline. */
export const isStopped = t => !!t && t.state === 'stopped';

/* A tunnel that is online and delivering into nothing.
 *
 * The state is still "online" and that is not a mistake: the tunnel is up, and
 * calling it offline would send somebody to restart a service that is running
 * and working. What is wrong is one hop further on — the service it forwards
 * to, on the other machine, is refusing every connection. The server sends the
 * sentence; this is the one place that decides what to do with it. */
export const serviceDown = t => !!(t && t.serviceDown);
export const dataPathDown = t => !!t?.dataPathDown;

/* A tunnel that has carried its traffic limit is offline on purpose: the
 * engine stopped it and holds it until the limit is raised. Said as that, not
 * as "Offline", which sends somebody looking for a fault. */
const limitReached = t => !!(t && t.quotaHit);
const isGost = t => ['gost-direct', 'gost-direct-v2'].includes(t?.transport);

export const stateDetailVisible = t => !!t?.stateDetail && !isGost(t) && !dataPathDown(t) && (!isUp(t)
  || (t?.transport?.startsWith('pengu/') && t.state === 'running'));

export const stateLabel = t => (limitReached(t) ? 'Limit reached' : dataPathDown(t) ? 'Data path stalled' : serviceDown(t) ? 'No service' : ({
  online: 'Online',
  running: 'Running',
  listening: 'Listening',
  starting: 'Starting',
  checking: 'Checking status',
  'checking-peer': 'Checking peer',
  'waiting-peer': 'Waiting for Kharej',
  'setup-failed': 'Setup failed',
  unregistered: 'Needs setup',
  offline: 'Offline',
  stopped: 'Stopped',
}[t && t.state] || (/^(dagger|backhaul)\//.test(t?.transport) && t.state === 'unknown' ? 'Service active' : 'Unknown')));

/* Three shades, because there are three things to say: it works, it is up but
 * unanswered, it is not up at all. A tunnel whose far service is missing takes
 * the middle one — it is up, and it is not carrying anything. */
export const stateTone = t =>
  (limitReached(t) || serviceDown(t) || dataPathDown(t) ? 'warn' : (isUp(t) ? 'ok' : (t && ['offline', 'starting', 'checking', 'checking-peer', 'waiting-peer', 'setup-failed'].includes(t.state) ? 'warn' : 'off')));
