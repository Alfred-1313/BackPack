// Run with node internal/webui/paneltest/telemetry.mjs. No network or DOM needed.
import assert from 'node:assert/strict';
import { readFileSync } from 'node:fs';
import { runInNewContext } from 'node:vm';

function view(file, names) {
  const src = readFileSync(new URL('../panel/js/views/' + file + '.js', import.meta.url), 'utf8');
  return runInNewContext(src.replace(/^import .*$/gm, '').replace(/^export /gm, '')
    + '\n;({' + names + '})', {
    onFix: {}, esc: String, bytes: n => n + ' B', speed: String, svg: () => '',
    peerConnected: t => t.state === 'online', ago: String,
  });
}
const dashboard = view('dashboard', 'trafficBreakdown,latencyReading,seriesOf');
const metrics = view('metrics', 'values,spark');
const row = {name: 'TEST', transport: 'backhaul/tcp', role: 'server', state: 'running', ping: -1};
assert.match(dashboard.trafficBreakdown(row), /No counters/);
assert.equal(metrics.values(row)['Traffic in'], 'Unavailable');
assert.equal(metrics.values(row)['Control channel'], 'Unverified');
row.publicPing = 43;
assert.equal(dashboard.latencyReading(row).join(' '), '43 ms ICMP');
Object.assign(row, {trafficSource:'Service IP', ping:24, latencySource:'TCP', inBytes:0, outBytes:23});
assert.equal(dashboard.latencyReading(row).join(' '), '24 ms TCP');
assert.match(dashboard.trafficBreakdown(row), /0 B.*\s.*23 B.*Service IP/s);
assert.equal(metrics.values(row)['Traffic out'], '23 B (Service IP)');
const box = { querySelector: () => null, outerHTML: '' };
const root = { querySelector: () => box };
metrics.spark(root, row);
assert.equal(box.outerHTML, '');
row.rates = [{t:1,in:1,out:3},{t:2,in:5,out:2}];
metrics.spark(root, row);
assert.match(box.outerHTML, /<svg/);
assert.equal(dashboard.seriesOf(row)[1].v, 7);
console.log('Dashboard and Metrics telemetry passed');
