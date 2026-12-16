import { payloadBytes } from './traffic-samples.js';
import { received } from './traffic-received.js';

// A download-only plan and an IP benchmark answer different questions.
// Only incoming bytes at the Iran end belong in the download reference.
export function downloadReference(key, sample) {
  const values = received[key];
  const series = sample?.echo || sample?.down;
  if (!Array.isArray(values) || !Array.isArray(series) || values.length < 3 ||
      values.length !== series.length ||
      !values.every((n, i) => Number.isSafeInteger(n) && n > 0 && n <= series[i])) return null;
  const bytes = sample.echo ? payloadBytes / 2 : payloadBytes;
  const sorted = [...values].sort((a,b) => a-b);
  const mid = Math.floor(sorted.length / 2);
  const ratio = (sorted[mid] + sorted[sorted.length - 1 - mid]) / (2 * bytes);
  return {
    ratio, runs: values.length,
    variable: sorted.at(-1) > sorted[0] * 1.15,
  };
}

// A provider may simply label the units on an invoice "GB". Never infer
// whether that means 10^9 or 2^30. The default compares plan units as sold
// with one GiB on BackPack's download counter. Convert only on explicit input.
function counter(value) {
  if (typeof value !== 'string' && typeof value !== 'number') return NaN;
  const s = String(value).trim().replace(/[۰-۹٠-٩]/g, c => String(c.charCodeAt(0) & 15))
    .replace('٫', '.');
  if (!/^\d+(?:\.\d+)?$/.test(s)) return NaN;
  const n = Number(s);
  return n <= Number.MAX_SAFE_INTEGER ? n : NaN;
}

export function planReading({ startUsed, endUsed, startDown, endDown, unit, snapshot }) {
  if (typeof unit !== 'string') return null;
  const start = snapshot ? 0 : counter(startUsed);
  const down = snapshot ? 0 : counter(startDown);
  const usedDelta = counter(endUsed) - start;
  const downDelta = counter(endDown) - down;
  const scale = { billed: 1, GiB: 1, GB: 1e9 / 2**30, bytes: 1 / 2**30 }[unit];
  if (!(usedDelta > 0 && downDelta > 0 && typeof scale === 'number')) return null;
  const ratio = usedDelta * scale / downDelta;
  if (!Number.isFinite(ratio) || ratio <= 0) return null;
  return { ratio, unit, snapshot: !!snapshot };
}

export function planLabel({ ratio, unit, snapshot }) {
  const amount = ratio < 0.01 ? '<0.01' : ratio.toFixed(2);
  const basis = unit === 'billed' ? 'plan GB per downloaded GiB' : 'GiB charged per downloaded GiB';
  return {
    label: (snapshot ? '≈' : '') + amount + '×',
    detail: (snapshot ? 'Cumulative comparison' : 'Measured interval') + ' · ' + amount + ' ' + basis,
  };
}
