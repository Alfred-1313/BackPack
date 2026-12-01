/* The Logs dialog's reading of a journal line.
 *
 * Run with: node --test internal/webui/paneltest/
 */

import { test } from 'node:test';
import assert from 'node:assert/strict';
import { parseLine } from '../panel/js/lib/logline.js';

test('a short-iso journal line gives its clock and the engine message', () => {
  const r = parseLine('2026-09-29T17:59:21+03:30 ir-1 backpack[812]: 29-Sep 17:59:21 [WARNING] pool below target');
  assert.equal(r.when, '17:59:21');
  assert.equal(r.msg, 'pool below target');
  assert.equal(r.lv, 'warn');
});

test('the engine tag decides the level, not the words', () => {
  // "failed" would read as an error; the engine said INFO.
  const r = parseLine('2026-09-29T17:59:21+03:30 ir-1 backpack[812]: 29-Sep 17:59:21 [INFO] retried the failed dial, now up');
  assert.equal(r.lv, 'info');
});

test('a line the engine did not write keeps its text and a guessed level', () => {
  const r = parseLine('2026-09-29T17:59:21+03:30 ir-1 systemd[1]: backpack-a.service: Failed with result exit-code.');
  assert.equal(r.when, '17:59:21');
  assert.match(r.msg, /^backpack-a\.service: Failed/);
  assert.equal(r.lv, 'error');
});

test('the classic journal form still reads', () => {
  const r = parseLine('Sep 29 17:59:21 ir-1 backpack[812]: 29-Sep 17:59:21 [ERROR] bind: address already in use');
  assert.equal(r.when, '17:59:21');
  assert.equal(r.lv, 'error');
  assert.equal(r.msg, 'bind: address already in use');
});

test('journal notes pass through untouched', () => {
  const r = parseLine('-- No entries --');
  assert.equal(r.when, '');
  assert.equal(r.msg, '-- No entries --');
});

test('debug and trace remain available to the Debug filter', () => {
  for (const line of [
    '01-Dec 12:00:01 [DEBUG] heartbeat received',
    '01-Dec 12:00:01 [TRACE] stream closed',
    '\x1b[34m2026/12/01 12:00:01.123456 [Debug] outbound connected\x1b[0m',
    '2026-12-01T12:00:01Z DEBUG peer connected',
    'time="2026-12-01T12:00:01Z" level=debug msg="peer connected"',
    '{"level":"debug","time":"2026-12-01T12:00:01Z","msg":"peer connected"}',
  ]) assert.equal(parseLine(line).lv, 'debug', line);
});

test('the level emitted by each helper wins over words in the message', () => {
  for (const [line, level] of [
    ['2026/12/01 12:00:01 [Info] failed request was retried', 'info'],
    ['2026-12-01 12:00:01.123 INFO recovered from error', 'info'],
    ['+0330 2026-12-01 12:00:01 WARN connection reset', 'warn'],
    ['level=error msg="dial timeout"', 'error'],
    ['{"level":"info","msg":"previous error cleared"}', 'info'],
  ]) assert.equal(parseLine(line).lv, level, line);
});

test('a helper ISO timestamp is not confused with journald metadata', () => {
  const row = parseLine('2026-12-01T12:00:01.123Z INFO tunnel: recovered from an earlier error');
  assert.equal(row.lv, 'info');
  assert.equal(row.when, '12:00:01');
  assert.equal(row.msg, 'tunnel: recovered from an earlier error');
});
