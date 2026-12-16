import { samples } from '../lib/traffic-samples.js';
import { trafficKey, trafficReading } from '../lib/traffic.js';
import { downloadReference } from '../lib/traffic-plan.js';
import { planEditor, savedPlan } from './traffic-plan.js';

const editors = new WeakMap();

export function bindDownloadCounter(grid, transport, read) {
  const saved = grid.querySelector('button.on [data-traffic]');
  if (saved?.dataset.traffic === transport) editors.get(grid)?.bindCounter(saved.dataset.trafficKey, read);
}

export function paintTraffic(grid, direction, profiles) {
  let summary = grid.parentElement.querySelector('.traffic-summary');
  if (!summary) {
    summary = document.createElement('div');
    summary.className = 'traffic-summary';
    const caption = document.createElement('span');
    caption.textContent = 'RX = test download   /   Plan = billed usage';
    caption.title = 'RX counts incoming IP bytes at the Iran end in the Türkiye–Finland Turbo test. Only Plan uses provider readings.';
    const current = document.createElement('span');
    current.setAttribute('aria-live', 'polite');
    summary.append(caption, current);
    grid.before(summary);
    editors.set(grid, planEditor(grid, () => paintTraffic(grid, direction, editor.profiles)));
  }
  const editor = editors.get(grid);
  editor.profiles = profiles;
  const current = summary.lastElementChild;
  function updateBadge(badge) {
    const id = badge.dataset.traffic;
    const key = trafficKey(direction, id, profiles[id]);
    badge.dataset.trafficKey = key;
    const reading = trafficReading(samples[key]);
    let detail = reading ? 'RX + TX · ' + reading.detail : 'No verified IP measurement';
    if (!reading && (id === 'dagger-dc6' || id === 'eztunnel-tcp6')) detail = 'IPv6 path unavailable in this test';
    if (!reading && id === 'pengu-dns') detail = 'No verified reply during this test';
    if (!reading && id === 'eztunnel-mirage') detail = 'Requires an additional authorized address';
    if (reading && key.endsWith('+fec')) detail = 'FEC · ' + detail;
    if (reading && key.endsWith('+stripe')) detail = 'Stripe · ' + detail;
    if (reading && key === 'reverse/backhaul-tun-tcp') detail += ' · Paced';
    if (reading && ['easytier', 'easytier-reverse', 'dagger-tun', 'backhaul-tun-ipx'].includes(id)) {
      const profile = profiles[id] || (id === 'backhaul-tun-ipx' ? 'icmp' : 'tcp');
      detail = profile.toUpperCase() + ' · ' + detail;
    }
    const plan = savedPlan(key);
    const rx = reading && downloadReference(key, samples[key]);
    if (rx) {
      const factor = (rx.variable ? '≈' : '') + rx.ratio.toFixed(2) + '×';
      badge.textContent = 'RX ' + factor;
      detail = 'RX ' + factor + ' · Türkiye–Finland · Turbo · ' + detail;
    } else {
      badge.textContent = '—';
    }
    if (plan) {
      badge.textContent = 'Plan ' + plan.label;
      detail = plan.detail + ' · ' + detail;
    }
    badge.title = detail;
    badge.setAttribute('role', 'img');
    badge.classList.toggle('unmeasured', !plan && !rx);
    badge.setAttribute('aria-label', 'Traffic multiplier ' + badge.textContent + ' · ' + detail);
  }
  for (const badge of grid.querySelectorAll('[data-traffic]')) {
    updateBadge(badge);
  }
  function show(button) {
    current.textContent = button?.querySelector('[data-traffic]')?.title || '';
  }
  const button = grid.querySelector('button.on');
  show(button);
  const key = button?.querySelector('[data-traffic]')?.dataset.trafficKey;
  const title = key && [direction === 'direct' ? 'Direct' : 'Reverse',
    button.querySelector('b')?.textContent, button.querySelector('.transport-key')?.textContent,
  ].filter(Boolean).join(' · ');
  editor.select(key, title);
  if (!grid.dataset.trafficBound) {
    grid.dataset.trafficBound = '1';
    grid.addEventListener('focusin', e => show(e.target.closest('button')));
    grid.addEventListener('focusout', () => show(grid.querySelector('button.on')));
  }
}
