import { payloadBytes } from './traffic-samples.js';

// The wizard groups several profiles under one button. Keep direction and
// engine in the key even when two transports have identical display names.
export function trafficKey(direction, id, profile) {
  if (direction === 'direct' && id === 'xdi' && profile === 'fec') {
    id = 'xdi+fec';
  } else if (direction === 'reverse' && id === 'tcpmux' && profile === 'stripe') {
    id = 'tcpmux+stripe';
  } else if (id.startsWith('pengu-') && !/^pengu-(direct|reverse)-/.test(id)) {
    id = 'pengu-' + direction + '-' + id.slice(6);
  } else if (id === 'dagger-tun') {
    id += '-' + (profile || 'tcp');
  } else if (id === 'easytier' || id === 'easytier-reverse') {
    const protocol = profile || 'tcp';
    if (direction === 'reverse') id += '-' + protocol;
    else if (protocol !== 'tcp') id += '-direct-' + protocol;
  } else if (id === 'backhaul-tun-ipx' && profile && profile !== 'icmp') {
    id += '-' + profile;
  }
  return direction + '/' + id;
}

function median(values) {
  const sorted = [...values].sort((a, b) => a - b);
  const mid = Math.floor(sorted.length / 2);
  return (sorted[mid] + sorted[sorted.length - 1 - mid]) / (2 * payloadBytes);
}

const times = n => n.toFixed(2) + '×';

export function trafficReading(row) {
  if (!row || (row.echo && (row.up || row.down))) return null;
  const series = row.echo ? [row.echo] : [row.up, row.down];
  if (!series.every(a => Array.isArray(a) && a.length >= 3 && a.length === series[0].length &&
    a.every(n => Number.isSafeInteger(n) && n > 0))) return null;

  const values = series.map(median);
  const factor = values.reduce((a, b) => a + b) / values.length;
  const variable = series.some(a => Math.max(...a) > Math.min(...a) * 1.15);
  const detail = row.echo ? 'UDP round trip ' + times(factor)
    : 'Upload ' + times(values[0]) + ' · Download ' + times(values[1]);
  return {
    label: (variable ? '≈' : '') + times(factor),
    detail: detail + ' · ' + series[0].length + ' runs' + (variable ? ' · Variable' : ''),
  };
}
