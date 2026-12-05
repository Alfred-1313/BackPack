// Expand only bare ports. Addresses, ranges and explicit mappings retain the
// syntax supported by the selected core's own parser.
export function normalizeForwardPorts(raw) {
  return String(raw).split(/[,\s]+/).filter(Boolean).map(rule => {
    return /^\d+$/.test(rule) && Number(rule) >= 1 && Number(rule) <= 65535
      ? `${rule}=${rule}` : rule;
  }).join(', ');
}
