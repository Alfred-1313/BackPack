/* One journal line, taken apart.
 *
 * The server reads the journal as short-iso — "2026-09-29T17:59:21+03:30 host
 * backpack[12]: …" — and the pattern the Logs dialog used was written for the
 * classic "Sep 29 17:59:21" form, so it matched nothing: every row carried the
 * date, the host name and the process in front of the message, and no clock.
 * Inside that is the engine's own line, "29-Sep 17:59:21 [INFO] …", whose tag
 * is the level it was logged at — a better answer than guessing from words.
 *
 * Pure, so paneltest/logline.test.js can hold it to that.
 */

/* journald hands the panel free text, so without a tag the level is read from
   the line. The list is the failures a tunnel actually produces, not a generic
   word list: a bind clash and a refused dial are errors however phrased. */
function levelOf(line) {
  const s = line.toLowerCase();
  if (/error|fatal|panic|refused|failed|address already in use|no route to host|permission denied|cannot|could not/.test(s))
    return 'error';
  if (/warn|retry|flap|dropped|overflow|timeout|reverted/.test(s)) return 'warn';
  return 'info';
}

const TAGS = { trace: 'debug', debug: 'debug', info: 'info', warn: 'warn', warning: 'warn',
               error: 'error', fatal: 'error', panic: 'error' };

export function parseLine(text) {
  let when = '', msg = String(text).replace(/\x1b\[[0-9;?]*[ -/]*[@-~]/g, '');
  let m = msg.match(/^\d{4}-\d\d-\d\dT(\d\d:\d\d:\d\d)\S*\s+(\S+)\s+[^\s:]+:\s?(.*)$/);
  if (m && !TAGS[m[2].toLowerCase()]) { when = m[1]; msg = m[3]; }
  else if ((m = msg.match(/^[A-Z][a-z]{2}\s+\d+\s+(\d\d:\d\d:\d\d)\s+\S+\s+[^\s:]+:\s?(.*)$/))) {
    when = m[1]; msg = m[2];
  }
  // Structured logs from BackPack, GOST and the other helper cores.
  if (msg.trimStart().startsWith('{')) {
    try {
      const entry = JSON.parse(msg);
      const lv = TAGS[String(entry.level || entry.severity || entry.log_level || '').toLowerCase()];
      if (lv) {
        const at = String(entry.time || entry.timestamp || '').match(/(\d\d:\d\d:\d\d)/);
        const message = entry.msg ?? entry.message;
        if (message !== undefined) {
          const extra = Object.fromEntries(Object.entries(entry).filter(([key]) =>
            !['level', 'severity', 'log_level', 'time', 'timestamp', 'msg', 'message'].includes(key)));
          msg = String(message) + (Object.keys(extra).length ? ' ' + JSON.stringify(extra) : '');
        }
        return { when: when || at?.[1] || '', msg, lv };
      }
    } catch { /* A non-JSON message keeps its original text. */ }
  }
  const timestamp = msg.match(/^(?:[+-]\d{4}\s+)?(?:\d\d-[A-Za-z]{3}|\d{4}[-/]\d\d[-/]\d\d)[T ](\d\d:\d\d:\d\d)(?:\.\d+)?(?:Z|[+-]\d\d:?\d\d)?\s+(.*)$/);
  if (timestamp) { when = when || timestamp[1]; msg = timestamp[2]; }
  const tag = msg.match(/^\[?(trace|debug|info|warn(?:ing)?|error|fatal|panic)\]?(?:\s+|:\s*)(.*)$/i);
  if (tag) return { when, msg: tag[2], lv: TAGS[tag[1].toLowerCase()] };
  const level = msg.match(/(?:^|\s)(?:level|severity|lvl)=["']?(trace|debug|info|warn(?:ing)?|error|fatal|panic)(?:["']?(?:\s|$))/i);
  if (level) {
    const at = msg.match(/(?:time|timestamp)=["']?[^\s"']*?(\d\d:\d\d:\d\d)/);
    return { when: when || at?.[1] || '', msg, lv: TAGS[level[1].toLowerCase()] };
  }
  return { when, msg, lv: levelOf(msg) };
}
