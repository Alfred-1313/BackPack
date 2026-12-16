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
