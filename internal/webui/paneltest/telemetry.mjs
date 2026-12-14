// Run with node internal/webui/paneltest/telemetry.mjs. No network or DOM needed.
import assert from 'node:assert/strict';
import { readFileSync } from 'node:fs';
import { runInNewContext } from 'node:vm';
import * as state from '../panel/js/lib/tstate.js';
import * as trend from '../panel/js/lib/trend.js';
import { tunnelCardBadges } from '../panel/js/lib/transports.js';

function view(file, names) {
  const src = readFileSync(new URL('../panel/js/views/' + file + '.js', import.meta.url), 'utf8');
  return runInNewContext(src.replace(/^import .*$/gm, '').replace(/^export /gm, '')
    + '\n;({' + names + '})', {
    onFix: {}, esc: String, bytes: n => n + ' B', speed: String, svg: () => '',
    ...state, ...trend, tunnelCardBadges, flag: () => '', ago: String,
  });
}
const dashboard = view('dashboard', 'trafficBreakdown,latencyReading,seriesOf,card,cardSig');
const metrics = view('metrics', 'values,spark');
const row = {name: 'TEST', transport: 'backhaul/tcp', role: 'server', state: 'running', ping: -1};
assert.match(dashboard.trafficBreakdown(row), /No counters/);
assert.equal(metrics.values(row)['Traffic in'], 'Unavailable');
assert.equal(metrics.values(row)['Control channel'], 'Unverified');
row.publicPing = 43;
assert.equal(dashboard.latencyReading(row).join(' '), ' No reading');
Object.assign(row, {trafficSource:'Service IP', ping:24, latencySource:'TCP', inBytes:0, outBytes:23});
assert.equal(dashboard.latencyReading(row).join(' '), '24 ms');
for (const transport of ['tcp','udp','quic','kcp','l3/gre','backhaul/tcp','pengu/xhttp','omni-gre','gost-direct-v3']) {
  for (const latencySource of ['TCP','tunnel',undefined]) {
    assert.equal(dashboard.latencyReading({...row, transport, latencySource}).join(' '), '24 ms');
  }
  assert.equal(dashboard.latencyReading({...row, transport, ping:0}).join(' '), '0 ms');
  assert.equal(dashboard.latencyReading({...row, transport, state:'offline'})[0], '');
  assert.equal(dashboard.latencyReading({...row, transport, latencySource:'ICMP'})[0], '');
}
for (const trafficSource of ['Service IP', 'Open TCP', 'Server IP']) {
  const footer = dashboard.trafficBreakdown({...row, trafficSource});
  assert.equal(footer.replace(/<[^>]+>/g, '').replace(/\s+/g, ' '), '↓ 0 B ↑ 23 B');
  assert.doesNotMatch(footer, /Service IP|Open TCP|Server IP/);
}
assert.equal(metrics.values(row)['Traffic out'], '23 B (Service IP)');
const box = { querySelector: () => null, outerHTML: '' };
const root = { querySelector: () => box };
metrics.spark(root, row);
assert.equal(box.outerHTML, '');
row.rates = [{t:1,in:1,out:3},{t:2,in:5,out:2}];
metrics.spark(root, row);
assert.match(box.outerHTML, /<svg/);
assert.equal(dashboard.seriesOf(row)[1].v, 7);
// Every configured transport starts with the full card. Only the plotted
// data and readings change when the first counters and rates arrive.
const variants = [
  'tcp', 'l3/gre', 'l3/l2tpv3', 'backhaul/tcp', 'waterwall-packet', 'dagger/ws',
  'pengu/xhttp', 'pahlavi-tcp', 'paqet-kcp', 'udp-padder', 'omni-gre',
  'gost-direct', 'gost-direct-v2', 'xhttp', 'anytls', 'naive', 'matrix',
  'easytier-reverse', 'ctunnel-tcp', 'wattunnel-tcp', 'udp2raw-faketcp', 'eztunnel-tcp',
];
for (const transport of variants) {
  for (const direction of ['direct', 'reverse']) {
    const cold = {name:'TEST', state:'running', transport, direction, ports:'2053', ping:-1,
      peerIP:'192.0.2.7', tunnelPort:4262, preset:'Turbo'};
    const base = dashboard.cardSig(cold);
    const measured = dashboard.card({...cold,ping:47,latencySource:'TCP',publicPing:99}, 1);
    assert.match(measured, /class="ping-value">47<\/span><em>ms<\/em>/);
    assert.doesNotMatch(measured, /ms (TCP|ICMP)/);
    for (const count of [0, 1, 2]) {
      const t = {...cold, rates:row.rates.slice(0, count), hasInterfaceTraffic:count > 0};
      const html = dashboard.card(t, 1);
      assert.equal(dashboard.cardSig(t), base, transport);
      assert.doesNotMatch(html, /card-details|c7 compact|data-act="quota"/);
      for (const part of ['mgrid', 'mchart', 'data-view="curve"', 'data-view="bars"', 'Live',
        'Running ports', 'No reading', '192.0.2.7', 'port 4262', 'No limit', 'data-act="edit"',
        'data-act="logs"', 'data-act="detail"', 'data-act="more"']) assert.ok(html.includes(part), part);
      assert.equal(html.includes('fill="url(#L1)"'), count === 2);
      assert.equal(html.includes('class="chart-empty" hidden'), count === 2);
      assert.equal(html.includes('No counters available'), count === 0);
      assert.equal(html.includes('<b>0 B</b>'), count > 0);
    }
  }
}
const routed = {...row, transport:'omni-gre', routedID:'omni-test', interface:'bpo-TEST', quotaSettable:true};
assert.match(dashboard.card(routed, 0), /iface bpo-TEST[\s\S]*data-act="quota"/);
assert.doesNotMatch(dashboard.card(routed, 0), /data-act="edit"/);
assert.match(dashboard.card({...routed, canRoutedEdit:true}, 0), /data-act="edit"/);
assert.match(dashboard.card({...row, state:'waiting-peer'}, 0), /data-act="share"/);
assert.doesNotMatch(dashboard.card({...row, state:'setup-failed'}, 0), /data-act="edit"/);
console.log('Dashboard and Metrics telemetry passed');
