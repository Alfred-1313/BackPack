import { el } from './dom.js';
import { forwardPortCheck } from '../api.js';

let nextID = 0;

// Each read supplies the current request and the inputs its response belongs to.
// Rebuilding the form or typing again cancels stale checks.
export function tunnelFieldCheck(root, read) {
  const notes = new Map();
  let timer, request;

  function show(field, text) {
    let note = notes.get(field);
    if (!note && !text) return;
    if (!note) {
      const id = 'tunnel-field-error-' + ++nextID;
      note = el('div', { id, class: 'tunnel-field-error', 'aria-live': 'polite' });
      (field.closest('.f3, .f') || field.parentElement).append(note);
      notes.set(field, note);
      field.setAttribute('aria-describedby', [field.getAttribute('aria-describedby'), id].filter(Boolean).join(' '));
    }
    note.textContent = text || '';
    note.hidden = !text;
    if (text) field.setAttribute('aria-invalid', 'true');
    else field.removeAttribute('aria-invalid');
  }

  function stop() {
    clearTimeout(timer);
    request?.abort();
  }

  async function check() {
    stop();
    if (!root.isConnected) return;
    const { fields, body } = read();
    if (!body.name && !body.ports && !body.proxy && !body.tunnelPort && !body.auxiliary?.length) return;
    const controller = new AbortController();
    request = controller;
    const timeout = setTimeout(() => controller.abort(), 4000);
    try {
      const errors = await forwardPortCheck(body, controller.signal);
      if (controller.signal.aborted || !root.isConnected) return;
      let first;
      for (const [key, field] of Object.entries(fields)) {
        if (!field) continue;
        const message = errors[key] || errors.auxiliary?.[key];
        show(field, message);
        if (message) first ||= field;
      }
      return first;
    } catch {
      // This is a preflight. The save endpoint still validates its own inputs.
    } finally {
      clearTimeout(timeout);
    }
  }

  function schedule() {
    stop();
    for (const field of notes.keys()) show(field, '');
    timer = setTimeout(check, 250);
  }

  return { check, schedule, stop };
}
