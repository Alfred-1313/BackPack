const directions = { rx: 'RX', both: 'RX + TX', tx: 'TX' };

export function volume(bytes) {
  if (bytes >= 1e9) return +(bytes / 1e9).toFixed(3) + ' GB';
  if (bytes >= 1e6) return +(bytes / 1e6).toFixed(2) + ' MB';
  return +(bytes / 1e3).toFixed(2) + ' KB';
}

export function estimate(count, mb) {
  if (!Number.isInteger(count) || count < 1 || !Number.isInteger(mb) || mb < 1 || mb > 1000) return '';
  return volume(count * mb * 1e6);
}

export function measuredLabel(result) {
  if (!result || !Object.hasOwn(directions, result.billing) || !Number.isFinite(result.factor) ||
      result.factor <= 0 || !Array.isArray(result.samples) || result.samples.length !== 3 ||
      !result.samples.every(s => [s?.useful, s?.rx, s?.tx].every(n => Number.isSafeInteger(n) && n > 0))) return null;
  let useful = 0, counted = 0, rx = 0, tx = 0;
  for (const s of result.samples) {
    useful += s.useful;
    rx += s.rx;
    tx += s.tx;
  }
  counted = (result.billing === 'tx' ? 0 : rx) + (result.billing === 'rx' ? 0 : tx);
  const label = (result.variable ? '≈' : '') + (result.factor < 0.005 ? '<0.01' : result.factor.toFixed(2)) + '×';
  const detail = [
    directions[result.billing] + ' per useful download byte', result.host + ' → ' + result.peer,
    result.preset, result.core, result.coreVersion || result.version, volume(useful), '3 trials',
    result.udp ? 'UDP echo' : '', new Date(result.measured * 1000).toLocaleDateString(),
    result.variable ? 'Variable' : '',
  ].filter(Boolean).join(' · ');
  return { label, detail, useful, counted, rx, tx };
}

export function testRows(v) {
  const t = v.traffic;
  if (!t) return [];
  const found = new Map([...(t.previous || []), ...(v.rows || [])].map(r => [r.kind + '/' + r.tr, r]));
  return ['reverse', 'direct'].flatMap(kind => (t[kind] || []).map(tr =>
    found.get(kind + '/' + tr) || { kind, tr, status: 'queued' }));
}
