/* Connection Test — which transports survive the path to a kharej server.
 *
 * The panel runs on the Iran server, which is the side a test starts from and
 * the side that judges it, so this is that side. Two panes of one size:
 *
 *   left   what to do now — the form, then the countdown and the one line to
 *          run on the kharej, then the test's own countdown, then the verdict
 *   right  the transports, waiting until the kharej joins, filling as each is
 *          tried, and at the end only the ones worth building on
 *
 * CLI: main menu → 0 Connection Test → Iran.
 */

import { $, esc, copyText, flashCopied } from '../lib/dom.js';
import { transportDisplay, transportKey } from '../lib/transports.js';
import * as api from '../api.js';
import { toast, oops } from '../ui/toast.js';
import { confirmBox } from '../ui/confirm.js';
import { svg } from '../lib/icons.js';
import { mountPeerCheck } from './peercheck.js';
import { groupRow, historySummary } from '../lib/testhistory.js';

const PRESETS = [
  { v: 'balance', label: 'Balance', note: 'least memory' },
  { v: 'turbo', label: 'Turbo', note: 'the default' },
  { v: 'aggressive', label: 'Aggressive', note: 'fast links' },
];

const STOPPABLE = ['starting', 'waiting', 'running'];
const ACTIVE = [...STOPPABLE, 'finishing', 'stopping'];
const KINDS = [
  { k: 'reverse', label: 'Reverse', note: 'kharej dials in' },
  { k: 'direct', label: 'Direct', note: 'Iran dials out · layer 3' },
  { k: 'spoof', label: 'IP spoofing', note: 'forged source, both ways' },
];

const ICON = {
  copy: '<svg viewBox="0 0 24 24"><rect x="9" y="9" width="11" height="11" rx="2"/><path d="M5 15V5a2 2 0 012-2h10"/></svg>',
  play: '<svg viewBox="0 0 24 24"><path d="M7 5l12 7-12 7z"/></svg>',
  stop: '<svg viewBox="0 0 24 24"><rect x="6" y="6" width="12" height="12" rx="2"/></svg>',
  again: '<svg viewBox="0 0 24 24"><path d="M3 12a9 9 0 0115.5-6.3L21 8"/><path d="M21 3v5h-5"/><path d="M21 12a9 9 0 01-15.5 6.3L3 16"/><path d="M3 21v-5h5"/></svg>',
  term: '<svg viewBox="0 0 24 24"><rect x="3" y="4" width="18" height="16" rx="3"/><path d="M7 9l3 3-3 3"/><path d="M12.5 15H17"/></svg>',
  down: '<svg viewBox="0 0 24 24"><path d="M6 9l6 6 6-6"/></svg>',
  radar: '<svg viewBox="0 0 24 24"><circle cx="12" cy="12" r="9"/><circle cx="12" cy="12" r="5"/><path d="M12 12l6-6"/></svg>',
  medal: '<svg viewBox="0 0 24 24"><circle cx="12" cy="14" r="6"/><path d="M8.5 9.2L6 3h4l2 4 2-4h4l-2.5 6.2"/><path d="M12 11.5l.9 1.8 2 .3-1.45 1.4.35 2-1.8-.95-1.8.95.35-2L9.1 13.6l2-.3z"/></svg>',
};

/* The test's phase — not a tunnel's state, which lib/tstate.js owns. */
const phase = v => v.state || 'idle';
const now = () => Math.floor(Date.now() / 1000);
const JOIN = 15 * 60;

const stepOf = st => (st === 'done' || st === 'finishing' ? 3 : st === 'running' || st === 'stopping' ? 2 : st === 'waiting' || st === 'starting' ? 1 : 0);

let preset = 'turbo';
let pathMode = '';
let scope = 'all';
let measurement = 'bandwidth';
let batchSize = '';
const selectedProtocols = { reverse: null, direct: null };
const protocolKinds = Object.keys(selectedProtocols);
const protocolLabel = kind => KINDS.find(item => item.k === kind).label;
const includesProtocols = (kind, root) => (scope === 'all' || scope === kind) && (kind === 'reverse' || root);

function pairedFields(options, v) {
  const has = id => options.some(o => o.id === id);
  const selected = id => selectedProtocols.direct === null || selectedProtocols.direct.has(id);
  return `${has('sni') ? `<label class="tl-f ct-field" data-paired="sni" ${selected('sni') ? '' : 'hidden'}>
    <span>SNI hostname</span><input id="ctSNIDomain" maxlength="219" placeholder="BackPack default" autocomplete="off" spellcheck="false">
  </label>` : ''}
  ${has('spoof') ? `<div class="ct-paired-fields" data-paired="spoof" ${selected('spoof') ? '' : 'hidden'}>
    <label class="tl-f ct-field"><span>Packet profile</span><select id="ctDirectProfile">${(v.spoofProfiles || []).map(p => `<option value="${esc(p.value)}">${esc(p.label)}</option>`).join('')}</select></label>
    <label class="tl-f ct-field"><span>Local IPv4</span><select id="ctDirectSource"><option value="">Automatic</option>${(v.sourceIPv4s || []).map(ip => `<option>${esc(ip)}</option>`).join('')}</select></label>
    <small class="tl-meta">Tests an IPv4 tunnel using this server’s own source address.</small>
  </div>` : ''}`;
}

function protocolChoices(kind, options, v) {
  if (!options.length) return '';
  const selection = selectedProtocols[kind];
  const selected = selection === null ? options.length : options.filter(o => selection.has(o.id)).length;
  const grouped = new Map();
  for (const option of options) {
    const family = option.family || 'Other protocols';
    if (!grouped.has(family)) grouped.set(family, []);
    grouped.get(family).push(option);
  }
  return `<details class="ct-protocol-choice" data-kind="${kind}">
    <summary>${protocolLabel(kind)} protocols <small>${selected} / ${options.length} selected</small></summary>
    <div class="ct-protocol-actions">
      <button type="button" class="tl-btn" data-protocol-choice="all">Select all</button>
      <button type="button" class="tl-btn" data-protocol-choice="none">Clear</button>
    </div>
    <div class="ct-protocols">${[...grouped].map(([family, entries]) => `<div class="ct-protocol-family">${esc(family)}</div>${entries.map(o => {
      const { name, source } = transportDisplay(o.id, o.name);
      return `<label><input type="checkbox" name="${kind}" value="${esc(o.id)}" ${selection === null || selection.has(o.id) ? 'checked' : ''}>
        <span>${esc(name)} ${transportKey(source)}</span></label>`;
    }).join('')}`).join('')}</div>
    ${kind === 'direct' ? pairedFields(options, v) : ''}
  </details>`;
}

function stepper(st) {
  const at = stepOf(st);
  const steps = [
    ['Start here', 'Test tunnels on this server'],
    ['Run on the kharej', 'One line, as root'],
    ['Read the verdict', 'Which transports held'],
  ];
  return `<ol class="ct-steps">${steps.map(([b, s], i) => {
    const cls = i < at ? 'done' : i === at ? 'on' : '';
    return `<li class="${cls}"><span class="n">${i < at ? svg('check') : i + 1}</span>
      <span class="tx"><b>${b}</b><small>${s}</small></span></li>`;
  }).join('<li class="bar" aria-hidden="true"></li>')}</ol>`;
}

/* ---- the clock ------------------------------------------------------------
   One dial for both countdowns: sixty ticks that go out as the time does, an
   arc over them, and the minutes in the middle. The ticks are the same
   drawing Manage's Auto Refresh uses, so the two read as one instrument. */
function clockSVG() {
  const ticks = Array.from({ length: 60 }, (_, i) => {
    const a = (i / 60) * Math.PI * 2 - Math.PI / 2;
    const r1 = i % 5 ? 86 : 82, r2 = 93;
    const p = n => (100 + Math.cos(a) * n).toFixed(1) + ' ' + (100 + Math.sin(a) * n).toFixed(1);
    const [x1, y1] = p(r1).split(' '), [x2, y2] = p(r2).split(' ');
    return `<line data-i="${i}" x1="${x1}" y1="${y1}" x2="${x2}" y2="${y2}"/>`;
  }).join('');
  return `<svg class="ck-svg" viewBox="0 0 200 200" aria-hidden="true">
    <g class="ck-ticks">${ticks}</g>
    <circle class="ck-trk" cx="100" cy="100" r="72"/>
    <circle class="ck-arc" cx="100" cy="100" r="72" pathLength="1000"/>
  </svg>`;
}

function clock(label) {
  return `<div class="ct-clock" id="ctClock" style="--p:1">
    <div class="ck-glow"></div>${clockSVG()}
    <div class="ck-read"><b id="ctLeft">--:--</b><small>${label}</small></div>
  </div>`;
}

const mmss = left => `${Math.floor(left / 60)}:${String(left % 60).padStart(2, '0')}`;

/* ---- left: what to do now ------------------------------------------------ */
function startPane(v) {
  const host = v.defaultHost || '';
  const addresses = v.addresses || [];
  const v4 = addresses.filter(a => a.family === 'IPv4');
  const v6 = addresses.filter(a => a.family === 'IPv6');
  if (!pathMode) pathMode = v4.length ? 'ipv4' : v6.length ? 'ipv6' : 'manual';
  const addressField = (family, items) => `<label class="tl-f ct-field"><span>${family} address</span>
    <input id="ct${family}" type="text" list="ct${family}Options" value="${esc(items[0]?.host || '')}" placeholder="${family} IP or hostname" autocomplete="off" spellcheck="false">
    <datalist id="ct${family}Options">${items.map(a => `<option value="${esc(a.host)}">${esc(a.interface || '')}</option>`).join('')}</datalist></label>`;
  if (!v.root && (scope === 'direct' || scope === 'spoof')) scope = 'reverse';
  return `<div class="ct-l-in fade">
    <span class="ct-kick">New test</span>
    <div class="tl-f ct-field"><span id="ctScopeLabel">Tests to run</span>
      <div class="tl-seg ct-scope" role="group" aria-labelledby="ctScopeLabel">${[['all','All'],['reverse','Reverse'],['direct','Direct'],['spoof','Spoof']].map(([id, name]) =>
        `<button type="button" data-scope="${id}" class="${id === scope ? 'on' : ''}" aria-pressed="${id === scope}" ${!v.root && ['direct','spoof'].includes(id) ? 'disabled' : ''}>${name}</button>`).join('')}</div>
    </div>
    <label class="tl-f ct-field" id="ctBatchField" ${scope === 'spoof' ? 'hidden' : ''}>
      <span>Transports per batch</span>
      <input id="ctBatchSize" type="number" min="1" max="128" step="1" inputmode="numeric" placeholder="All at once" value="${esc(batchSize)}" aria-describedby="ctBatchHelp">
      <small id="ctBatchHelp">Leave blank to test all selected transports together. Enter 2 to finish and clean up two transports before starting the next two.</small>
    </label>
    <div id="ctProtocolGroups" class="ct-protocol-groups" data-scope="${scope}" ${scope === 'spoof' ? 'hidden' : ''}>
      ${protocolKinds.map(kind => `<div id="ct-${kind}-choice" class="ct-protocol-group" ${includesProtocols(kind, v.root) ? '' : 'hidden'}>${protocolChoices(kind, v[kind + 'Options'] || [], v)}</div>`).join('')}
    </div>
    <div class="tl-f ct-field" id="ctMeasurementField" ${scope === 'spoof' ? 'hidden' : ''}>
      <span id="ctMeasurementLabel">Measurement</span>
      <div class="tl-seg" role="group" aria-labelledby="ctMeasurementLabel">${[['latency','Ping only'],['gaming','Gaming'],['bandwidth','Ping + bandwidth']].map(([id, name]) =>
        `<button type="button" data-measurement="${id}" class="${id === measurement ? 'on' : ''}" aria-pressed="${id === measurement}">${name}</button>`).join('')}</div>
      <small>Ping only sends one 32-byte probe per second. Gaming sends ten per second for 30 seconds and measures jitter and worst RTT. Neither runs a speed test.</small>
    </div>
    <p class="tl-meta" id="ctSpoofNote" ${scope === 'spoof' ? '' : 'hidden'}>This legacy check measures probe delivery only. For a tunnel, choose Direct and select an IP or SNI carrier.</p>
    <div class="tl-f ct-field"><span>IP paths to test</span>
      <div class="tl-seg" id="ctPathMode">${[['both','Both, sequentially'],['ipv4','IPv4'],['ipv6','IPv6'],['manual','One address']].map(([value,label]) =>
        `<button type="button" data-path="${value}" class="${pathMode === value ? 'on' : ''}" aria-pressed="${pathMode === value}">${label}</button>`).join('')}</div></div>
    <div id="ctV4Field" ${['ipv4','both'].includes(pathMode) ? '' : 'hidden'}>${addressField('IPv4',v4)}</div>
    <div id="ctV6Field" ${['ipv6','both'].includes(pathMode) ? '' : 'hidden'}>${addressField('IPv6',v6)}</div>
    <label class="tl-f ct-field" id="ctManualField" ${pathMode === 'manual' ? '' : 'hidden'}><span>This server's address</span>
      <input id="ctHost" type="text" value="${esc(host)}" placeholder="IP or hostname · NAT/private addresses allowed" autocomplete="off" spellcheck="false"></label>
    <div class="tl-note">Detected public interface addresses are candidates. Kharej checks each selected path's reachability. You can choose another detected address or enter one manually.</div>
    <div class="tl-f ct-field"><span>Preset</span>
      <div class="tl-seg" id="ctPreset">${PRESETS.map(p =>
        `<button type="button" data-p="${p.v}" class="${p.v === preset ? 'on' : ''}">
           ${p.label}<small>${p.note}</small></button>`).join('')}</div></div>
    ${v.root ? '' : `<div class="tl-note wr">Run as root to include Direct, Spoof, and PCK.</div>`}
    <span class="sp"></span>
    <button class="tl-btn solid ct-go" id="ctStart">${ICON.play}Start the test</button>
  </div>`;
}

function waitPane(v) {
  const starting = phase(v) === 'starting';
  return `<div class="ct-l-in fade">
    <span class="ct-kick">Step 2 · on the kharej</span>
    ${clock('to join')}
    <div class="ct-wtitle"><b>${starting ? 'Starting the test tunnels' : 'Waiting for the kharej'}</b><i class="ct-dots"><i></i><i></i><i></i></i></div>
    ${v.command ? `<div class="ct-cmd">
        <span class="pr">${ICON.term}</span>
        <code id="ctCmd">${esc(v.command)}</code>
        <button class="tl-btn" data-copy="#ctCmd">${ICON.copy}<span>Copy</span></button>
      </div>
      <details class="ct-more">
        <summary>${ICON.down}The kharej has no Backpack yet</summary>
        <p>This installs it and runs the test in one go. Nothing stays installed as a tunnel.</p>
        <div class="ct-cmd sm"><code id="ctInst">${esc(v.install || '')}</code>
          <button class="tl-btn" data-copy="#ctInst">${ICON.copy}<span>Copy</span></button></div>
      </details>` : '<div class="ct-cmd ghost"><code>building the test tunnels…</code></div>'}
    <span class="sp"></span>
    <div class="ct-foot"><span class="tl-meta">From <b>${esc(v.host || '')}</b> · ${esc(title(v.preset))}</span>
      <button class="tl-btn ghost" id="ctStop">${ICON.stop}Stop</button></div>
  </div>`;
}

function runPane(v) {
  const preparing = (v.rows || []).some(r => setupPhase.has(r.phase));
  return `<div class="ct-l-in fade">
    <span class="ct-kick">Step 3 · ${preparing ? 'setup' : 'testing'}${v.batches ? ` · Batch ${v.batch} / ${v.batches}` : ''}</span>
    ${clock('left')}
    <div class="ct-wtitle"><b>${preparing ? 'Preparing test tunnels' : `Testing against ${esc(v.kharej || 'the kharej')}`}</b><i class="ct-dots"><i></i><i></i><i></i></i></div>
    <p class="ct-wsub" id="ctSettled">${esc(settled(v))}</p>
    <span class="sp"></span>
    <div class="ct-foot"><span class="tl-meta">From <b>${esc(v.host || '')}</b> · ${esc(title(v.preset))}</span>
      <button class="tl-btn ghost" id="ctStop">${ICON.stop}Stop</button></div>
  </div>`;
}

function settled(v) {
  const live = (v.rows || []).filter(r => r.status !== 'skipped');
  const waiting = live.filter(r => r.phase === 'transport-queued').length;
  const preparing = live.filter(r => r.phase === 'transport-setup').length;
  const ready = live.filter(r => r.phase === 'stability-ready').length;
  if (waiting || preparing || ready) return [
    ready && `${ready} ready`,
    preparing && `${preparing} setting up`,
    waiting && `${waiting} awaiting setup`,
  ].filter(Boolean).join(' · ') + '. Ready transports start together after setup.';
  const speed = live.find(r => r.phase === 'speed');
  if (speed) return speed.tr?.startsWith('cptunnel-')
    ? `Measuring upload on ${speed.name}.`
    : `Measuring download and upload on ${speed.name}.`;
  const checking = live.filter(r => r.phase === 'transport-echo' || (r.status === 'testing' && !r.phase && r.tried > 0)).length;
  const connecting = live.filter(r => r.phase === 'transport-connect').length;
  if (checking || connecting) return [
    checking && `${checking} checking stability`,
    connecting && `${connecting} connecting`,
  ].filter(Boolean).join(' · ');
  const active = live.find(r => ['transport-initial', 'transport-cleanup'].includes(r.phase));
  if (active) return `${rowPhase[active.phase]} ${active.name}.`;
  if (!live.length) return 'See the setup log for transports that could not be tested.';
  const done = live.filter(r => r.status !== 'testing' && !r.phase).length;
  return `${done} of ${live.length} transports judged.`;
}

const title = s => (s ? s[0].toUpperCase() + s.slice(1) : 'Turbo');

function bestPane(v) {
  const b = v.best;
  const finished = v.finished ? new Date(v.finished * 1000).toLocaleTimeString([], { hour: '2-digit', minute: '2-digit' }) : '';
  const foot = `<span class="sp"></span>
    <div class="ct-foot"><span class="tl-meta">Tested with <b>${esc(title(v.preset))}</b>${finished ? ` · ${finished}` : ''}</span>
      ${v.suiteActive ? `<span class="tl-meta">${esc(v.suiteActive)}</span>` : `<button class="tl-btn solid" id="ctNew">${ICON.again}Test again</button>`}</div>`;
  if (!b || !b.tr) {
    if (v.scope === 'spoof') {
      const passed = (v.rows || []).filter(row => row.kind === 'spoof' && row.status === 'ok').length;
      return `<div class="ct-l-in ct-best none">
        <span class="ct-kick">Verdict</span>
        <div class="tl-lede"><b>Spoof checks complete</b><span>${passed} of 2 directions received every probe. See the path results for each direction.</span></div>
        ${foot}</div>`;
    }
    return `<div class="ct-l-in ct-best none">
      <span class="ct-kick er">Verdict</span>
      <div class="tl-lede"><b>Nothing held on this path.</b>
        <span>Every transport either never connected or dropped its echoes. The rows that failed are
          in the kharej's table; a different kharej, or its provider's firewall, is the usual answer.</span></div>
      ${foot}</div>`;
  }
  const { name, source } = transportDisplay(b.tr, b.name || b.tr);
  const cell = (k, val, unit = '') => (val || val === 0) && val !== ''
    ? `<div class="ct-bc"><span>${k}</span><b>${esc(String(val))}${unit ? `<em>${unit}</em>` : ''}</b></div>` : '';
  return `<div class="ct-l-in ct-best">
    <div class="ct-best-head">
      <span class="ct-medal">${ICON.medal}</span>
      <div><span class="badge">Best for this path</span><b class="tr">${esc(name)} ${transportKey(source)}</b></div>
    </div>
    <div class="ct-bgrid">
      ${cell('IP path', b.family || '')}
      ${cell('Server address', b.host || '')}
      ${cell('Download', b.mb ? b.mb.toFixed(b.mb < 10 ? 1 : 0) : '', 'Mb/s')}
      ${cell('Upload', b.upload_mb ? b.upload_mb.toFixed(b.upload_mb < 10 ? 1 : 0) : '', 'Mb/s')}
      ${cell('Max download', b.peak_mb ? mbps(b.peak_mb) : '', 'Mb/s')}
      ${cell('Max upload', b.upload_peak_mb ? mbps(b.upload_peak_mb) : '', 'Mb/s')}
      ${cell('Round trip', b.rt, 'ms')}
      ${cell('Jitter', b.ji, 'ms')}
      ${cell('Worst', b.wo, 'ms')}
      ${cell('Loss', b.lo ? b.lo.toFixed(1) : '0', '%')}
      ${cell('Suggested preset', title(b.pr))}
      ${cell('Path MTU', b.pm)}
      ${cell('MSS', b.ms)}
      ${cell('Keepalive', b.ka, 's')}
      ${cell('Heartbeat', b.hb, 's')}
      ${b.fd ? cell('FEC', `${b.fd}+${b.fp}`) : ''}
    </div>
    <div class="tl-note">${v.measurement === 'gaming' ? 'Recommended by RTT, jitter and loss.' : v.measurement === 'latency' ? 'Recommended by stability and round trip.' : 'Recommended by stability and measured speed.'}
      Build it from <b>Tunnels → Add tunnel</b>.</div>
    ${foot}</div>`;
}

function stoppingPane() {
  return `<div class="ct-l-in fade" role="status">
    <div class="ct-wtitle"><b>Stopping the test</b><i class="ct-dots"><i></i><i></i><i></i></i></div>
    <p class="ct-wsub">Removing temporary test tunnels.</p>
  </div>`;
}

function endPane(v) {
  const failed = phase(v) === 'failed';
  return `<div class="ct-l-in fade">
    <span class="ct-kick ${failed ? 'er' : ''}">${failed ? 'Did not finish' : 'Stopped'}</span>
    <div class="tl-lede"><b>${failed ? 'The test did not finish' : 'The test was stopped'}</b>
      ${v.error ? `<span>${esc(v.error)}</span>` : ''}</div>
    <span class="sp"></span>
    <button class="tl-btn solid ct-go" id="ctNew">${ICON.again}Start a new test</button>
  </div>`;
}

/* ---- right: the transports ----------------------------------------------- */
const tone = st => ({ ok: 'ok', unstable: 'wr', down: 'er', skipped: 'sk', stopped: 'sk' }[st] || 'run');
const rowPhase = {
  'batch-queued': 'Awaiting batch',
  'stage-queued': 'Awaiting stage',
  speed: 'Speed test', 'speed-queued': 'Awaiting speed',
  'transport-queued': 'Awaiting setup', 'transport-initial': 'First echo',
  'stability-ready': 'Ready', 'transport-verified': 'First echo OK', 'transport-retry': 'Retry pending', 'transport-setup': 'Setting up',
  'transport-connect': 'Connecting', 'transport-echo': 'Checking echoes', 'transport-cleanup': 'Cleaning up',
};

const statusWord = st => ({ ok: 'Held', unstable: 'Unstable', down: 'Down', skipped: 'Skipped', stopped: 'Stopped', testing: 'Testing' }[st] || st);
const failureWord = { timeout: 'Timeout', setup: 'Setup failed', 'missing-core': 'Missing core' };
const keyOf = r => `${r.kind}:${r.tr}`;
const setupPhase = new Set(['transport-queued', 'transport-setup', 'stability-ready']);

function setupLogRows(rows) {
  return rows.filter(r => r.failure === 'setup' || r.failure === 'missing-core' || (r.status === 'skipped' && r.detail)).map(r => {
    const { name, source } = transportDisplay(r.tr, r.name);
    const kind = KINDS.find(group => group.k === r.kind)?.label || r.kind;
    const isErr = r.failure === 'setup' || r.failure === 'missing-core';
    const pill = r.failure === 'missing-core' ? 'Core not installed' : r.failure === 'setup' ? 'Setup failed' : 'Skipped';
    return `<li>
      <div class="ct-setup-log-meta"><b>${esc(name)}</b> ${transportKey(source)} <small>${esc(kind)}</small>
        <span class="tl-pill ${isErr ? 'er' : ''}">${pill}</span></div>
      <p>${esc(r.detail || 'The server did not provide a setup reason.')}</p>
    </li>`;
  }).join('');
}

function rowHTML() {
  return `<span class="dot"></span>
    <span class="nm"><span class="ct-title"><b></b><span class="key2 transport-key" hidden></span></span><small></small></span>
    <span class="bar"><i></i></span>
    <span class="ec"><span class="ec-count"></span><small class="ec-percent"></small></span>
    <span class="fg"></span>
    <span class="st"></span>`;
}

/* A rate as the rows print it: one decimal under ten, whole above. */
const mbps = v => v.toFixed(v < 10 ? 1 : 0);
/* The best second leads; the sustained rate sits beside it, quieter. */
const rate = (avg, peak) => `<b>${mbps(Math.max(avg, peak || 0))}</b> Mb/s${peak > avg ? ` <span class="mx">avg ${mbps(avg)}</span>` : ''}`;

/* A row is patched, never redrawn, so its bar slides from where it was and the
   list does not flicker every two seconds. */
function fillRow(n, r) {
  const total = r.total || 60;
  const received = r.ok || 0;
  const attempts = r.tried || 0;
  const done = r.status === 'testing' ? attempts : received;
  const waiting = ['stage-queued', 'transport-queued', 'stability-ready', 'transport-initial', 'transport-verified',
    'transport-retry', 'transport-setup', 'transport-connect'].includes(r.phase);
  const share = Math.max(0, Math.min(1, done / total));
  const failed = !r.phase && failureWord[r.failure];
  const missingCore = !r.phase && r.failure === 'missing-core';
  n.className = `ct-row ${waiting ? 'queued' : failed ? 'er' : tone(r.status)}${missingCore ? ' core-er' : ''}${r.uploadMbps ? ' has-speed' : ''}`;
  const nb = n.querySelector('.nm b');
  const { name, source } = transportDisplay(r.tr, r.name);
  nb.textContent = name;
  nb.title = r.name;
  const badge = n.querySelector('.ct-title .transport-key');
  badge.hidden = !source;
  badge.textContent = source || '';
  const sm = n.querySelector('.nm small');
  sm.textContent = r.detail || (r.gaming && r.ok ? 'Jitter ' + (r.jitter || 0) + ' ms · worst ' + (r.worst || 0) + ' ms' : r.uploadMbps ? 'max: fastest one-second interval' : '');
  sm.title = r.detail || '';
  n.querySelector('.bar i').style.setProperty('--w', (share * 100).toFixed(1) + '%');
  const showCount = r.status !== 'skipped' && (!waiting || attempts > 0);
  n.querySelector('.ec-count').textContent = showCount ? `${received}/${total}` : '—';
  n.querySelector('.ec-percent').textContent = showCount ? `${Math.round(share * 100)}%` : '';
  n.querySelector('.ec').title = showCount ? `${received} verified replies · ${attempts}/${total} attempted` : '';
  n.querySelector('.fg').innerHTML = [
    r.rtt ? `<span><b>${r.rtt}</b> ms</span>` : '',
    r.mbps ? `<span>↓ ${rate(r.mbps, r.peakMbps)}</span>` : '',
    r.uploadMbps ? `<span>↑ ${rate(r.uploadMbps, r.uploadPeakMbps)}</span>` : '',
  ].join('');
  n.querySelector('.st').textContent = rowPhase[r.phase] || failed || statusWord(r.status);
}

function emptyRight(st) {
  const waiting = st === 'waiting' || st === 'starting';
  return `<div class="ct-empty ${waiting ? 'live' : ''}">
    <div class="ct-radar"><i></i><i></i><i></i><span>${ICON.radar}</span></div>
    <b>${waiting ? 'Waiting for the kharej to join' : 'Results land here'}</b>
    <small>${waiting ? 'Each transport gets a row once it checks in.'
      : 'Each transport gets a row once the kharej runs its line.'}</small>
    <div class="ct-ghosts">${'<span><i></i><i></i><i></i></span>'.repeat(4)}</div>
  </div>`;
}

export function connTestView(ctx) {
  const view = $('#view');
  view.innerHTML = `<div class="tl-page ct">
    <div class="sech2 tl-head"><h2>Connection test</h2><span class="cnt" id="ctState">—</span><span class="sp"></span></div>
    <div class="tl-seg ct-modes" role="group" aria-label="Connection test mode">
      <button type="button" class="on" aria-pressed="true" data-test-mode="carriers">Transports</button>
      <button type="button" aria-pressed="false" data-test-mode="peer">Peer check</button>
    </div>
    <div id="ctPeers" hidden></div>
    <div id="ctCarriers">
    <p class="tl-sub">Which transports actually survive the route between this Iran server and a kharej — measured, not guessed.</p>
    <div id="ctSteps"></div>
    <div id="ctPaths" class="ct-paths" aria-label="IP path comparison"></div>
    <div class="ct-duo">
      <section class="tl-card ct-l" id="ctLeft"></section>
      <section class="tl-card ct-r" id="ctRight">
        <div class="ct-rh" id="ctRHead"></div>
        <div class="ct-list" id="ctList"></div>
        <div class="ct-rf" id="ctRFoot" hidden></div>
      </section>
    </div>
    <section class="tl-card ct-setup-log" id="ctSetupLog" aria-labelledby="ctSetupLogTitle" hidden>
      <h3 id="ctSetupLogTitle">Setup log</h3>
      <ul id="ctSetupLogRows"></ul>
    </section>
    <section class="tl-card ct-hist" aria-label="Earlier tests">
      <div class="ct-rt"><b>Earlier tests</b><small id="ctHistSum">Loading…</small></div>
      <div class="ct-hbody" id="ctHistBody"></div>
    </section>
    </div>
  </div>`;
  const closePeers = mountPeerCheck(view, ICON);
  const steps = $('#ctSteps', view), stateEl = $('#ctState', view);
  const left = $('#ctLeft', view), rHead = $('#ctRHead', view), list = $('#ctList', view), rFoot = $('#ctRFoot', view);
  const setupLog = $('#ctSetupLog', view), setupLogList = $('#ctSetupLogRows', view);
  let last = null, fresh = false, timer = null, tick = null, alive = true;
  let leftSig = '', rightMode = '', headSig = '';
  let selectedPath = -1, pathsSig = '';
  let pollGeneration = 0;
  let setupLogHTML = '';
  const rows = new Map();

  const dockDot = st => {
    const n = document.getElementById('dock-c');
    if (n) n.textContent = ACTIVE.includes(st) ? '●' : '';
  };

  /* The dial: which deadline it counts to depends on the phase. */
  const paintClock = () => {
    const c = $('#ctClock', left);
    if (!c || !last) return;
    const running = phase(last) === 'running';
    const end = running ? last.ends : last.deadline;
    if (!end) return;
    const span = running ? Math.max(60, end - (last.ran || end - 180)) : JOIN;
    const leftS = Math.max(0, end - now());
    const p = Math.min(1, leftS / span);
    const lbl = $('#ctLeft', c);
    if (lbl) lbl.textContent = running && leftS === 0 ? 'soon' : mmss(leftS);
    c.style.setProperty('--p', p.toFixed(4));
    const lit = Math.round(p * 60);
    c.querySelectorAll('.ck-ticks line').forEach((l, i) => l.classList.toggle('on', i < lit));
    c.classList.toggle('late', !running && leftS < 120);
  };

  const paintLeft = (v, st) => {
    const preparing = st === 'running' && (v.rows || []).some(r => setupPhase.has(r.phase));
    const sig = JSON.stringify([fresh, st, preparing, v.command, v.error, v.kharej, v.best, v.host, v.suiteActive, v.batch, v.batches, st === 'idle' || fresh ? [v.root, v.reverseOptions, v.directOptions] : 0]);
    if (sig === leftSig) {
      if (st === 'running') { const s = $('#ctSettled', left); if (s) s.textContent = settled(v); }
      return;
    }
    leftSig = sig;
    const keep = ['ctHost','ctIPv4','ctIPv6'].map(id => [id, $('#' + id, left)?.value]);
    let html;
    if (fresh || st === 'idle') html = startPane(v);
    else if (st === 'starting' || st === 'waiting') html = waitPane(v);
    else if (st === 'running') html = runPane(v);
    else if (st === 'stopping') html = stoppingPane();
    else if (st === 'done') html = bestPane(v);
    else html = endPane(v);
    left.innerHTML = html;
    left.dataset.ph = fresh ? 'idle' : st;
    for (const [id,value] of keep) if (value !== undefined && $('#' + id,left)) $('#' + id,left).value = value;
    paintClock();
  };

  const paintRight = (v, st) => {
    const showRows = !fresh && (st === 'running' || st === 'done' || (['failed', 'stopping', 'stopped'].includes(st) && v.rows?.length));
    const mode = (showRows ? 'rows' : (fresh ? 'idle' : st)) + ':' + (v.host || '');
    const all = v.rows || [];
    /* Keep failed and unsupported rows visible for the selected family. */
    const final = st === 'done';
    const shown = showRows ? all : [];

    if (mode !== rightMode) {
      rightMode = mode;
      rows.clear();
      list.innerHTML = showRows ? '' : v.error ? `<div class="ct-empty"><b>${esc(v.family || 'Path')} unavailable</b><small>${esc(v.error)}</small></div>` : emptyRight(st);
      list.classList.toggle('rows', showRows);
    }

    // head
    const count = s => all.filter(r => r.status === s).length;
    const liveRows = all.filter(r => r.status !== 'skipped');
    const tried = liveRows.reduce((a, r) => a + (r.status === 'testing' ? r.tried : (r.total || 60)), 0);
    const whole = liveRows.reduce((a, r) => a + (r.total || 60), 0) || 1;
    const pct = Math.round((tried / whole) * 100);
    const head = !showRows
      ? `<div class="ct-rt"><b>Transports</b><small>${st === 'waiting' || st === 'starting' ? 'standing by' : 'none yet'}</small></div>`
      : st === 'running'
        ? `<div class="ct-rt"><b>Transports</b><small>${esc(v.kharej || '')}</small><span class="sp"></span><span class="pc">${pct}%</span></div>
           <div class="ct-track"><i style="--w:${pct}%"></i></div>`
        : `<div class="ct-rt"><b>${final ? 'Path results' : 'Transports'}</b><span class="sp"></span>
            <span class="tl-pill ok"><i></i>${count('ok')} held</span>
            <span class="tl-pill wr"><i></i>${count('unstable')} unstable</span></div>`;
    if (head !== headSig) {
      const bar = rHead.querySelector('.ct-track i');
      if (bar && head.includes('ct-track')) {
        bar.style.setProperty('--w', pct + '%');
        const pc = rHead.querySelector('.pc'); if (pc) pc.textContent = pct + '%';
      } else rHead.innerHTML = head;
      headSig = head;
    }

    const failures = final ? [
      [all.filter(r => r.failure === 'missing-core').length, 'missing core', 'er'],
      [all.filter(r => r.failure === 'timeout').length, 'timeout', 'er'],
      [all.filter(r => r.failure === 'setup').length, 'setup failed', 'er'],
      [all.filter(r => r.status === 'down' && !r.failure).length, 'down', 'er'],
      [all.filter(r => r.status === 'skipped' && !r.failure).length, 'skipped', ''],
    ].filter(([total]) => total > 0) : [];
    rFoot.hidden = failures.length === 0;
    rFoot.innerHTML = failures.map(([total, label, style]) =>
      `<span class="tl-pill ${style}"><i></i>${total} ${label}</span>`).join('');

    if (!showRows) return;
    if (final && !shown.length) {
      if (!list.querySelector('.ct-empty')) {
        list.innerHTML = `<div class="ct-empty"><b>No transport held</b><small>Every one of them was down or skipped on this path.</small></div>`;
        rows.clear();
      }
      return;
    }
    list.querySelector('.ct-empty')?.remove();

    /* Grouped by kind; best first once finished, in the order they were
       started while running so a row does not jump around under the eye. */
    const order = { ok: 0, unstable: 1, testing: 1, down: 2, skipped: 3, stopped: 3 };
    const want = new Set(shown.map(keyOf));
    for (const [k, n] of rows) if (!want.has(k)) { n.remove(); rows.delete(k); }
    KINDS.forEach(g => {
      let items = shown.filter(r => r.kind === g.k);
      let grp = list.querySelector(`.ct-group[data-k="${g.k}"]`);
      if (!items.length) { grp?.remove(); return; }
      if (st !== 'running' && st !== 'stopping') {
        items = items.slice().sort((a, b) => (order[a.status] - order[b.status]) || (v.measurement === 'latency'
          ? (a.rtt ?? 0) - (b.rtt ?? 0) : (b.mbps || 0) - (a.mbps || 0)));
      }
      if (!grp) {
        grp = document.createElement('div');
        grp.className = 'ct-group';
        grp.dataset.k = g.k;
        grp.innerHTML = `<div class="ct-gh"><b>${g.label}</b><small>${g.note}</small><span class="ln"></span></div>`;
        const later = KINDS.slice(KINDS.indexOf(g) + 1).map(x => list.querySelector(`.ct-group[data-k="${x.k}"]`)).find(Boolean);
        list.insertBefore(grp, later || null);
      }
      items.forEach((r, i) => {
        let n = rows.get(keyOf(r));
        if (!n) {
          n = document.createElement('div');
          n.innerHTML = rowHTML();
          n.style.setProperty('--d', `${Math.min(i, 12) * 45}ms`);
          rows.set(keyOf(r), n);
        }
        fillRow(n, r);
        const at = grp.children[i + 1];
        if (at !== n) grp.insertBefore(n, at || null);
      });
    });
  };

  const paint = v => {
    last = v;
    const st = phase(v);
    stateEl.textContent = { idle: 'Ready', starting: 'Starting', waiting: 'Waiting', running: 'Testing', finishing: 'Finalizing results',
      stopping: 'Stopping', done: 'Finished', failed: 'Failed', stopped: 'Stopped' }[st] || st;
    stateEl.className = 'cnt ' + (ACTIVE.includes(st) ? 'live' : st === 'done' ? 'ok' : st === 'failed' ? 'er' : '');
    dockDot(st);
    const stp = stepper(fresh ? 'idle' : st);
    if (steps.innerHTML !== stp) steps.innerHTML = stp;
    const paths = v.paths || [];
    const active = paths.findIndex(p => phase(p) === 'running');
    const recommended = paths.findIndex(p => p.host === v.best?.host);
    const at = selectedPath >= 0 && selectedPath < paths.length ? selectedPath : active >= 0 ? active : recommended >= 0 ? recommended : 0;
    const ps = JSON.stringify([fresh, st, paths.map(p => [p.host,p.state,p.error,p.best,p.batch,p.batches]),at,v.best]);
    if (ps !== pathsSig) {
      pathsSig = ps;
      $('#ctPaths',view).innerHTML = fresh || !paths.length ? '' : `<div class="tl-seg">${paths.map((p,i) =>
        `<button type="button" data-route="${i}" class="${i === at ? 'on' : ''}" aria-pressed="${i === at}"><b>${esc(p.family)} · ${esc(p.host)}</b><small>${esc(p.state)}${p.batches ? ` · Batch ${p.batch || 0}/${p.batches}` : ''}${p.best?.tr ? ` · ${esc(p.best.name || p.best.tr)} · ${p.best.rt || 0} ms${p.best.mb ? ` · ${p.best.mb.toFixed(2)} ↓ / ${(p.best.upload_mb || 0).toFixed(2)} ↑ Mb/s` : ''}` : ''}</small></button>`).join('')}</div>
        ${STOPPABLE.includes(st) ? '<button type="button" class="tl-btn" id="ctStopPaths">Stop all IP paths</button>' : ''}
        ${v.best?.tr ? `<p class="tl-meta">Recommended: ${esc(v.best.family)} · ${esc(v.best.host)} · ${esc(v.best.name || v.best.tr)}</p>` : ''}`;
    }
    const p = !fresh && !['idle','starting'].includes(st) ? paths[at] : null;
    const detail = p ? { ...v, ...p, state: phase(p) === 'unavailable' ? 'failed' : p.state, ran: p.started, best: p.best?.tr ? p.best : null } : v;
    if (st === 'stopping') detail.state = st;
    if (p && phase(p) === 'done') {
      if (st === 'finishing') detail.suiteActive = 'Finalizing results…';
      else if (STOPPABLE.includes(st)) detail.suiteActive = 'Other IP path in progress';
    }
    paintLeft(detail, phase(detail));
    paintRight(detail, phase(detail));
    const log = fresh ? '' : setupLogRows(detail.rows || []);
    if (log !== setupLogHTML) {
      setupLogHTML = log;
      setupLogList.innerHTML = log;
      setupLog.hidden = !log;
    }
  };

  let historyKey = '';
  const loadHistory = async () => {
    try {
      const h = await api.connTestHistory();
      if (!alive) return;
      $('#ctHistSum', view).textContent = historySummary(h);
      const rows = (h.compare || []).map(groupRow);
      const recent = h.runs || [];
      $('#ctHistBody', view).innerHTML = (h.warning ? '<p class="tl-meta">' + esc(h.warning) + '</p>' : '') +
        (rows.length ? '<table class="ct-htab"><thead><tr><th>Transport</th><th>Path</th><th>Steady</th><th>Loss</th><th>RTT</th><th>Speed</th></tr></thead><tbody>' +
          rows.map(r => '<tr><td><b>' + esc(r.name) + '</b> <small>' + esc(r.core) + ' · ' + esc(r.kind) + '</small></td><td>' + esc(r.where || '—') + ' <small>' + esc(r.preset) + '</small></td><td>' + esc(r.steady) + '</td><td>' + esc(r.loss || '—') + '</td><td>' + esc(r.rtt || '—') + '</td><td>' + esc(r.speed || '—') + '</td></tr>').join('') +
          '</tbody></table>' : '') +
        (recent.length ? '<details><summary>Recent runs</summary><ul>' + recent.map(r => '<li>' + esc(new Date(r.at).toLocaleString()) + ' · ' + esc(r.preset) + ' · ' + esc(String(r.rows)) + ' transports · ' + (r.complete ? 'Finished' : 'Partial') + '</li>').join('') + '</ul></details>' : '');
    } catch (e) {
      if (alive) $('#ctHistSum', view).textContent = 'Could not load history';
    }
  };

  const load = async () => {
    const generation = pollGeneration;
    try {
      const v = await api.connTest();
      if (alive && generation === pollGeneration) {
        paint(v);
        const key = ['done', 'failed', 'stopped'].includes(phase(v)) ? String(v.finished || v.started || '') : '';
        if (key !== historyKey) { historyKey = key; loadHistory(); }
        if (v.historyWarning) $('#ctHistSum', view).textContent = v.historyWarning;
      }
    } catch (e) { if (alive && !last) oops(e); }
  };

  const schedule = () => {
    clearTimeout(timer);
    if (!alive) return;
    timer = setTimeout(async () => { if (!document.hidden) await load(); schedule(); },
      ACTIVE.includes(last?.state) ? 1000 : 8000);
  };

  const protocolGroup = kind => $(`#ct-${kind}-choice`, view);
  const protocolInputs = group => [...group.querySelectorAll('.ct-protocols input')];
  const saveProtocolSelection = group => {
    const inputs = protocolInputs(group);
    const checked = inputs.filter(input => input.checked);
    selectedProtocols[group.dataset.kind] = checked.length === inputs.length ? null : new Set(checked.map(input => input.value));
    group.querySelectorAll('[data-paired]').forEach(field => {
      field.hidden = !checked.some(input => input.value === field.dataset.paired);
    });
    group.querySelector('summary small').textContent = `${checked.length} / ${inputs.length} selected`;
  };
  view.addEventListener('input', event => {
    if (event.target.id === 'ctBatchSize') batchSize = event.target.value;
  });
  view.addEventListener('change', event => {
    if (event.target.matches('.ct-protocols input')) saveProtocolSelection(event.target.closest('.ct-protocol-choice'));
  });

  view.addEventListener('click', async ev => {
    const b = ev.target.closest('button');
    if (!b || !view.contains(b) || b.closest('#ctPeers,.ct-modes')) return;
    if (b.dataset.route !== undefined) { selectedPath = Number(b.dataset.route); paint(last); return; }
    if (b.dataset.scope || b.dataset.measurement) {
      b.parentElement.querySelectorAll('button').forEach(x => {
        x.classList.toggle('on', x === b);
        x.setAttribute('aria-pressed', String(x === b));
      });
      if (b.dataset.measurement) {
        measurement = b.dataset.measurement;
      } else {
        scope = b.dataset.scope;
        const groups = $('#ctProtocolGroups', view);
        groups.dataset.scope = scope;
        groups.hidden = scope === 'spoof';
        for (const kind of protocolKinds) {
          const group = protocolGroup(kind);
          group.hidden = !includesProtocols(kind, last?.root);
          const choices = group.querySelector('details');
          if (choices) choices.open = false;
        }
        $('#ctBatchField', view).hidden = scope === 'spoof';
        $('#ctMeasurementField', view).hidden = scope === 'spoof';
        $('#ctSpoofNote', view).hidden = scope !== 'spoof';
      }
      return;
    }
    if (b.dataset.protocolChoice) {
      const group = b.closest('.ct-protocol-choice');
      protocolInputs(group).forEach(input => { input.checked = b.dataset.protocolChoice === 'all'; });
      saveProtocolSelection(group);
      return;
    }
    if (b.dataset.path) {
      pathMode = b.dataset.path;
      b.parentElement.querySelectorAll('button').forEach(x => { x.classList.toggle('on', x === b); x.setAttribute('aria-pressed', String(x === b)); });
      $('#ctV4Field',view).hidden = !['ipv4','both'].includes(pathMode);
      $('#ctV6Field',view).hidden = !['ipv6','both'].includes(pathMode);
      $('#ctManualField',view).hidden = pathMode !== 'manual';
      return;
    }
    if (b.dataset.p) {
      preset = b.dataset.p;
      b.parentElement.querySelectorAll('button').forEach(x => x.classList.toggle('on', x === b));
      return;
    }
    if (b.dataset.copy) {
      const src = $(b.dataset.copy, view);
      const ok = await copyText(src?.textContent.trim() || '');
      flashCopied(b.querySelector('span') || b, ok);
      if (!ok) toast('The browser would not copy it — select the line and copy it by hand.', true);
      return;
    }
    if (b.id === 'ctNew') { fresh = true; leftSig = ''; paint(last || { state: 'idle' }); return; }
    if (b.id === 'ctStart') {
      const host = $('#ctHost', view)?.value.trim();
      const ipv4 = $('#ctIPv4',view)?.value.trim() || '';
      const ipv6 = $('#ctIPv6',view)?.value.trim() || '';
      const batchInput = $('#ctBatchSize', view);
      if (scope !== 'spoof' && !batchInput.reportValidity()) return;
      const runBatchSize = scope === 'spoof' ? 0 : Number(batchInput.value || 0);
      const protocols = {};
      if (includesProtocols('direct', last?.root)) {
        const picked = id => selectedProtocols.direct === null || selectedProtocols.direct.has(id);
        if (picked('sni')) protocols.sniDomain = $('#ctSNIDomain', view)?.value.trim();
        if (picked('spoof')) {
          protocols.directProfile = $('#ctDirectProfile', view)?.value;
          protocols.directSource = $('#ctDirectSource', view)?.value;
        }
      }
      for (const kind of protocolKinds) {
        const group = protocolGroup(kind).querySelector('details');
        const selection = selectedProtocols[kind];
        if (!group || !includesProtocols(kind, last?.root) || selection === null) continue;
        if (selection.size === 0) {
          group.open = true;
          protocolInputs(group)[0]?.focus();
          toast(`Select at least one ${kind} protocol.`, true);
          return;
        }
        protocols[kind] = [...selection];
      }
      if ((pathMode === 'manual' && !host) || (['ipv4','both'].includes(pathMode) && !ipv4) || (['ipv6','both'].includes(pathMode) && !ipv6)) {
        toast('Enter an address for each selected IP path.',true); return;
      }
      b.disabled = true;
      b.innerHTML = `${ICON.play}Starting…`;
      pollGeneration++;
      try {
        const v = await api.connTestStart({ host, preset, path: pathMode, ipv4, ipv6,
          scope, batchSize: runBatchSize, measurement: scope === 'spoof' ? 'latency' : measurement, ...protocols });
        pollGeneration++;
        if (alive) {
          fresh = false; selectedPath = -1;
          paint(v);
        }
        schedule();
      } catch (e) { oops(e); b.disabled = false; b.innerHTML = `${ICON.play}Start the test`; }
      return;
    }
    if (b.id === 'ctStop' || b.id === 'ctStopPaths') {
      if (!await confirmBox({ title: 'Stop the test?', body: 'Stop measurements and remove the temporary test tunnels.', go: 'Stop' })) return;
      b.disabled = true;
      try {
        const v = await api.connTestStop();
        pollGeneration++;
        if (alive) paint(v);
        schedule();
      } catch (e) { b.disabled = false; oops(e); }
    }
  });

  /* The dial moves every second between polls. */
  tick = setInterval(paintClock, 1000);

  loadHistory();
  load().then(schedule);
  ctx.setTeardown(() => { closePeers(); alive = false; clearTimeout(timer); clearInterval(tick); });
}
