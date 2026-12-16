import { planReading, planLabel } from '../lib/traffic-plan.js';

// Scope local comparisons to this panel without saving its URL or raw counters.
function storageKey(key) {
  let scope = 0;
  for (const c of location.pathname) scope = (Math.imul(scope, 31) + c.charCodeAt(0)) >>> 0;
  return 'bp.plan.v1.' + scope + '.' + key;
}

export function savedPlan(key) {
  try {
    const p = JSON.parse(localStorage.getItem(storageKey(key)));
    if (Number.isFinite(p?.ratio) && p.ratio > 0 && typeof p.snapshot === 'boolean' &&
        ['billed','GiB','GB','bytes'].includes(p.unit)) return planLabel(p);
  } catch { /* The benchmark still works when storage is disabled. */ }
  return null;
}

export function planEditor(grid, onChange) {
  const box = document.createElement('details');
  box.className = 'plan-compare';
  box.innerHTML = `
    <summary>Compare plan usage</summary>
    <div class="plan-body">
      <b class="plan-target"></b>
      <p>Read both counters at the start and end of the same interval. Use a download-only plan and isolate the tunnel. Provider updates may lag.</p>
      <div class="plan-fields">
        <label>Comparison<select data-plan="mode">
          <option value="interval">Start and end</option>
          <option value="snapshot">Totals only (approx.)</option>
        </select></label>
        <label>Provider unit<select data-plan="unit">
          <option value="billed">GB as billed</option>
          <option value="GB">GB (decimal)</option>
          <option value="GiB">GiB (binary)</option>
          <option value="bytes">Bytes</option>
        </select></label>
        <label>Plan used · start<input type="text" inputmode="decimal" autocomplete="off" data-plan="startUsed"></label>
        <div class="plan-down">
          <label>Download ↓ · start (GiB)<input type="text" inputmode="decimal" autocomplete="off" data-plan="startDown"></label>
          <button type="button" class="use-down" aria-label="Use live download for start" data-fill="startDown" hidden>Use live</button>
        </div>
        <label>Plan used · end<input type="text" inputmode="decimal" autocomplete="off" data-plan="endUsed"></label>
        <div class="plan-down">
          <label>Download ↓ · end (GiB)<input type="text" inputmode="decimal" autocomplete="off" data-plan="endDown"></label>
          <button type="button" class="use-down" aria-label="Use live download for end" data-fill="endDown" hidden>Use live</button>
        </div>
      </div>
      <p>BackPack shows GiB as GB. Multiply TB by 1024. “GB as billed” compares displayed amounts. Choose a known unit to compare bytes. Saved in this browser only.</p>
      <output aria-live="polite"></output>
      <div class="plan-actions">
        <button type="button" class="mini3 plan-save">Save ratio</button>
        <button type="button" class="mini3 plan-load">Load readings</button>
        <input type="file" accept=".json,application/json" hidden>
        <button type="button" class="mini3 plan-reset">Clear ratio</button>
      </div>
    </div>`;
  grid.before(box);
  const fields = Object.fromEntries([...box.querySelectorAll('[data-plan]')].map(e => [e.dataset.plan, e]));
  const output = box.querySelector('output');
  const save = box.querySelector('.plan-save');
  const clear = box.querySelector('.plan-reset');
  const file = box.querySelector('[type=file]');
  let key, boundKey, readCounter;
  const live = box.querySelectorAll('.use-down');
  function updateCounterButtons() {
    for (const button of live) button.hidden = !readCounter || key !== boundKey;
  }
  for (const button of live) button.onclick = () => {
    if (!readCounter || key !== boundKey) return;
    const bytes = readCounter();
    if (!Number.isSafeInteger(bytes) || bytes < 0) {
      output.textContent = 'Current Iran download counter unavailable. Enter the value from the tunnel card.';
      return;
    }
    fields[button.dataset.fill].value = (bytes / 2**30).toFixed(9);
    preview();
  };
  const reading = () => planReading({
    snapshot: fields.mode.value === 'snapshot', unit: fields.unit.value,
    startUsed: fields.startUsed.value, endUsed: fields.endUsed.value,
    startDown: fields.startDown.value, endDown: fields.endDown.value,
  });
  function preview() {
    const total = fields.mode.value === 'snapshot';
    fields.startUsed.parentElement.hidden = fields.startDown.closest('.plan-down').hidden = total;
    const value = reading();
    save.disabled = !value || !key;
    clear.hidden = !key || !savedPlan(key);
    output.textContent = value ? planLabel(value).detail :
      total ? 'Use totals only if both counters started together.' : 'Both counters must increase. Start again if either reset.';
  }
  box.addEventListener('input', e => { if (e.target.dataset.plan) preview(); });
  function store(value) {
    if (!key) return;
    try {
      if (value) localStorage.setItem(storageKey(key), JSON.stringify(value));
      else localStorage.removeItem(storageKey(key));
    } catch {
      output.textContent = 'Browser storage is unavailable. The ratio was not changed.';
      return;
    }
    onChange();
    reset();
    output.textContent = value ? 'Saved · ' + planLabel(value).detail : 'Local ratio cleared.';
  }
  save.onclick = () => { const p = reading(); if (p) store(p); };
  clear.onclick = () => store(null);
  box.querySelector('.plan-load').onclick = () => file.click();
  file.onchange = async () => {
    const selected = file.files[0];
    file.value = '';
    if (!selected) return;
    const target = key;
    try {
      if (selected.size > 4096) throw new Error();
      const p = JSON.parse(await selected.text());
      if (target !== key) return;
      if (p.key !== key) {
        reset();
        output.textContent = 'Choose the transport and profile that match the file.';
        return;
      }
      if (typeof p.snapshot !== 'boolean' || !planReading(p)) throw new Error();
      fields.mode.value = p.snapshot ? 'snapshot' : 'interval';
      for (const k of ['unit','startUsed','endUsed','startDown','endDown']) fields[k].value = p[k] ?? '';
      preview();
    } catch {
      if (target !== key) return;
      reset();
      output.textContent = 'Choose a valid readings JSON file up to 4 KB.';
    }
  };
  function reset() {
    for (const field of Object.values(fields)) {
      if (field.tagName === 'SELECT') field.selectedIndex = 0;
      else field.value = '';
    }
    preview();
  }
  function select(id, name) {
    if (id !== key) {
      key = id;
      reset();
    }
    updateCounterButtons();
    box.hidden = !key;
    box.querySelector('.plan-target').textContent = name || '';
  }
  return {
    select,
    bindCounter(id, read) {
      boundKey = id;
      readCounter = read;
      updateCounterButtons();
    },
  };
}
