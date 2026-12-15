import { samples } from '../lib/traffic-samples.js';
import { trafficKey, trafficReading } from '../lib/traffic.js';

export function paintTraffic(grid, direction, profiles) {
  let summary = grid.parentElement.querySelector('.traffic-summary');
  if (!summary) {
    summary = document.createElement('div');
    summary.className = 'traffic-summary';
    const caption = document.createElement('span');
    caption.textContent = 'Traffic × · Türkiye ↔ Finland · Turbo · IPv4';
    caption.title = 'IP traffic per unit of useful data. Your route, loss and settings can change this ratio.';
    const current = document.createElement('span');
    current.setAttribute('aria-live', 'polite');
    summary.append(caption, current);
    grid.before(summary);
  }
  const current = summary.lastElementChild;
  for (const badge of grid.querySelectorAll('[data-traffic]')) {
    const id = badge.dataset.traffic;
    const key = trafficKey(direction, id, profiles[id]);
    const reading = trafficReading(samples[key]);
    let detail = reading?.detail || 'No verified measurement';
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
    badge.textContent = reading?.label || '—';
    badge.title = detail;
    badge.setAttribute('role', 'img');
    badge.classList.toggle('unmeasured', !reading);
    badge.setAttribute('aria-label', 'Traffic multiplier ' + badge.textContent + ' · ' + detail);
  }
  const show = button => {
    current.textContent = button?.querySelector('[data-traffic]')?.title || '';
  };
  show(grid.querySelector('button.on'));
  if (!grid.dataset.trafficBound) {
    grid.dataset.trafficBound = '1';
    grid.addEventListener('focusin', e => show(e.target.closest('button')));
    grid.addEventListener('focusout', () => show(grid.querySelector('button.on')));
    grid.addEventListener('click', e => {
      const button = e.target.closest('button');
      if (button) show(button);
    });
  }
}
