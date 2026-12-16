import { $, esc, copyText, flashCopied } from '../lib/dom.js';
import { transportDisplay, transportKey } from '../lib/transports.js';
import { estimate, measuredLabel, testRows, volume } from '../lib/traffic-test.js';
import { trafficTest, trafficAction } from '../api.js';
import { toast, oops } from '../ui/toast.js';
import { svg } from '../lib/icons.js';

const busy = state => ['starting', 'waiting', 'running', 'finishing', 'stopping'].includes(state);
const labels = { starting: 'Preparing', waiting: 'Waiting for Kharej', running: 'Measuring',
  finishing: 'Finishing', stopping: 'Stopping', done: 'Complete', stopped: 'Stopped', failed: 'Failed' };
const billing = { rx: 'Upload is free', both: 'Both count', tx: 'Download is free' };

function segments(key, choices, current) {
  return `<div class="tl-seg" data-choice="${key}">${Object.entries(choices).map(([id, name]) =>
    `<button type="button" value="${id}" aria-pressed="${current === id}" class="${current === id ? 'on' : ''}">${name}</button>`).join('')}</div>`;
}

function heading(step, state) {
  return `<div class="sech2 tl-head"><h2>Traffic test</h2><span class="cnt">${state}</span></div>
    <p class="tl-sub">Measure traffic per downloaded byte over temporary tunnels between Iran and Kharej.</p>
    <ol class="ct-steps">${[['Configure', 'Plan and transports'], ['Connect', 'Run on Kharej'], ['Results', 'Review and apply']].map(([title, note], i) =>
      `<li class="${i < step ? 'done' : i === step ? 'on' : ''}"><span class="n">${i < step ? svg('check') : i + 1}</span>
      <span class="tx"><b>${title}</b><small>${note}</small></span></li>`).join('<li class="bar" aria-hidden="true"></li>')}</ol>`;
}

function catalog(v) {
  return ['direct', 'reverse'].flatMap(kind => (v[kind + 'Options'] || []).map(o => {
    const { name, source } = transportDisplay(o.id, o.name);
    return { kind, id: o.id, name, core: source || v.cores?.[o.id] || 'BackPack' };
  }));
}

function config(v, options) {
  const addresses = v.addresses || [];
  return heading(0, 'New test') + `<form id="tt-form" class="ct-duo">
    <section class="tl-card ct-l"><div class="ct-l-in fade">
      <span class="ct-kick">On Iran</span>
      <label class="tl-f ct-field"><span>This server’s address</span>
        <input required name="host" list="tt-hosts" value="${esc(addresses[0]?.host || '')}" placeholder="IP or hostname" autocomplete="off" spellcheck="false">
        <datalist id="tt-hosts">${addresses.map(a => `<option value="${esc(a.host)}">${esc(a.interface || '')}</option>`).join('')}</datalist></label>
      <div class="tl-f ct-field"><span>Which traffic counts on Iran?</span>
        ${segments('billing', billing, 'rx')}</div>
      <div class="tl-f ct-field"><span>Download per transport</span>
        ${segments('mb', { 100: 'Quick<small>100 MB</small>', 500: 'Normal<small>500 MB</small>', 1000: 'Accurate<small>1 GB</small>', custom: 'Custom' }, '100')}</div>
      <label class="tl-f ct-field" id="tt-custom" hidden><span>Custom size in MB</span>
        <input name="custom" type="number" min="1" max="1000" step="1" value="10" disabled required></label>
      <div class="tl-f ct-field"><span>Performance</span>
        ${segments('preset', { balance: 'Balance', turbo: 'Turbo', aggressive: 'Aggressive' }, 'turbo')}</div>
      <span class="sp"></span><div class="tt-total" aria-live="polite"></div>
      <div class="tl-note">Three trials share each download. Keep other traffic to this peer idle. UDP echo also sends the payload back. Headers and retries use extra traffic.</div>
      ${!v.root || v.connectionTestBusy ? `<div class="tl-note wr">${v.root ? 'Stop Connection test before starting.' : 'Run BackPack as root to measure IP traffic.'}</div>` : ''}
      <button type="submit" class="tl-btn solid ct-go" disabled>Start the test</button>
    </div></section>
    <section class="tl-card ct-r">
      <div class="ct-rh"><div class="tt-line"><b>Transports</b><span id="tt-count"></span></div>
        ${segments('kind', { all: 'All', direct: 'Direct', reverse: 'Reverse' }, 'all')}
        <div class="tl-f"><input type="search" aria-label="Filter transports" placeholder="Search transport or core"></div>
        <div class="tt-actions"><button type="button" class="tl-btn" data-pick="all">Select all</button>
          <button type="button" class="tl-btn" data-pick="none">Clear</button></div></div>
      <div class="ct-list">${options.map(o => `<label class="tt-option">
        <input type="checkbox" name="${o.kind}" value="${esc(o.id)}">
        <span>${esc(o.name)} ${transportKey(o.core)}</span><small>${o.kind}</small></label>`).join('')}</div>
      <div class="ct-rf">Only one test tunnel runs at a time.</div>
    </section>
  </form>`;
}

function setup(form, v, options, start) {
  const choice = name => $(`[data-choice="${name}"] .on`, form).value;
  const rows = [...form.querySelectorAll('.tt-option')];
  const custom = form.elements.custom;
  const submit = $('button[type=submit]', form);
  const refresh = () => {
    const kind = choice('kind'), q = $('input[type=search]', form).value.trim().toLowerCase();
    let count = 0, visible = 0;
    rows.forEach((row, i) => {
      const o = options[i];
      row.hidden = (kind !== 'all' && kind !== o.kind) || ![o.id, o.name, o.core].join(' ').toLowerCase().includes(q);
      if (!row.hidden) visible++;
      if (row.firstElementChild.checked) count++;
    });
    custom.disabled = $('#tt-custom', form).hidden = choice('mb') !== 'custom';
    const amount = estimate(count, Number(custom.disabled ? choice('mb') : custom.value));
    $('#tt-count', form).textContent = count + ' / ' + options.length + ' selected';
    $('[data-pick=all]', form).textContent = visible === options.length ? 'Select all' : 'Select visible (' + visible + ')';
    $('.tt-total', form).textContent = count ? amount ? amount + ' useful download · ' + count + ' selected' : 'Enter 1 to 1000 MB' : 'Select at least one transport';
    submit.disabled = !v.root || v.connectionTestBusy || !amount;
  };
  form.addEventListener('input', refresh);
  form.addEventListener('click', e => {
    const btn = e.target.closest('button');
    if (!btn || btn.type === 'submit') return;
    if (btn.dataset.pick) {
      for (const row of rows) if (!row.hidden || btn.dataset.pick === 'none') row.firstElementChild.checked = btn.dataset.pick === 'all';
    } else if (btn.parentElement.dataset.choice) {
      for (const other of btn.parentElement.children) {
        other.classList.toggle('on', other === btn);
        other.setAttribute('aria-pressed', other === btn);
      }
    }
    refresh();
  });
  form.addEventListener('submit', e => {
    e.preventDefault();
    if (submit.disabled) return;
    const body = new URLSearchParams(new FormData(form));
    body.set('action', 'start');
    body.set('mb', custom.disabled ? choice('mb') : custom.value);
    body.set('billing', choice('billing'));
    body.set('preset', choice('preset'));
    body.delete('custom');
    start(body, submit);
  });
  refresh();
}

function report(v, options) {
  const rows = testRows(v);
  const t = v.traffic, active = busy(v.state);
  const waiting = ['starting', 'waiting'].includes(v.state);
  const focus = rows.find(r => r.phase === 'traffic') || rows.find(r => r.phase && !r.phase.includes('queued'));
  const count = rows.filter(r => r.status === 'ok' && r.traffic).length;
  const finished = rows.filter(r => ['ok','down','unstable','skipped'].includes(r.status)).length;
  const subtitle = active ? focus?.detail || labels[v.state] : count + ' of ' + rows.length + ' measured';
  return heading(waiting ? 1 : 2, labels[v.state] || 'Results') + `<div class="ct-duo">
    <section class="tl-card ct-l"><div class="ct-l-in">
      <span class="ct-kick">${waiting ? 'On Kharej, as root' : esc(v.host) + (v.kharej ? ' → ' + esc(v.kharej) : '')}</span>
      <div class="tt-line"><b>${esc(subtitle)}</b><span>${finished} / ${rows.length}</span></div>
      <progress aria-label="Transports finished" value="${finished}" max="${rows.length || 1}"></progress>
      ${waiting && v.command ? `<p class="tl-note">Run once on Kharej with the same BackPack version. Keep this command private.</p>
          <div class="ct-cmd"><code>${esc(v.command)}</code><button class="tl-btn" data-do="copy">Copy</button></div>` : ''}
      <div class="tt-line"><span>On Iran</span><b>${billing[t.plan.billing]}</b></div>
      <div class="tt-line"><span>Per transport</span><b>${volume(t.plan.mb * 1e6)} · ${esc(v.preset)}</b></div>
      <div class="tl-note">Factor is the median of three trials. Counted IP traffic divided by useful downloads estimates usage on this path. Your provider may bill differently.</div>
      ${v.error ? `<div class="tl-note wr">${esc(v.error)}</div>` : ''}
      <span class="sp"></span>
      ${active ? `<button class="tl-btn ct-go" data-do="stop" ${v.state === 'stopping' ? 'disabled' : ''}>Stop test</button>` :
        `<div class="tt-actions"><button class="tl-btn" data-do="new">New test</button>
          ${count < rows.length ? '<button class="tl-btn" data-do="resume">Retry unfinished</button>' : ''}</div>
          ${count ? '<div class="tl-note">Save verified factors for these transports in Add and Edit on this server. Other results stay unchanged.</div><button class="tl-btn solid ct-go" data-do="apply">Apply results</button>' : ''}`}
    </div></section>
    <section class="tl-card ct-r"><div class="ct-rh"><div class="tt-line"><b>Results</b><span>${count} measured</span></div></div>
      <div class="ct-list"><div class="tt-grid tt-columns"><span>Transport</span><span>Useful</span><span>Counted</span><span>Factor</span></div>
        ${rows.map(r => {
          const o = options.find(o => o.kind === r.kind && o.id === r.tr);
          const title = o?.name || r.name || r.tr;
          const result = r.status === 'ok' && measuredLabel({ ...r.traffic, billing: t.plan.billing, host: v.host, preset: v.preset });
          return `<div class="tt-grid">
            <div><b>${esc(title)}</b><small>${esc(r.kind)} · ${esc(o?.core || r.core || '')}</small></div>
            ${result ? `<span>${volume(result.useful)}</span><span>${volume(result.counted)}</span>
              <b class="tt-factor" title="${esc(result.detail)}">${result.label}</b>
              <small>↓ ${volume(result.rx)} · ↑ ${volume(result.tx)}${r.traffic.udp ? ' · UDP echo' : ''}${r.traffic.variable ? ' · Variable' : ''}</small>` :
              `<span class="tt-status">${esc(r.detail || (active ? 'Queued' : 'Incomplete'))}</span>`}
          </div>`;
        }).join('')}
      </div>
      <div class="ct-rf">≈ marks a spread above 15%. Only complete trials count.</div>
    </section>
  </div>`;
}

export function trafficTestView(ctx) {
  const view = $('#view');
  view.innerHTML = '<div class="tl-page ct tt"><div class="tl-sub">Loading traffic test…</div></div>';
  const page = $('.tt', view);
  let live = true, timer, last, options = [], revision = 0, pending = false, previous = '';
  function paint(v, fresh = false) {
    if (!live) return;
    clearTimeout(timer);
    last = v;
    const dot = document.getElementById('dock-traffic');
    if (dot) dot.textContent = busy(v.state) ? '●' : '';
    if (v.directOptions) options = catalog(v);
    if (!v.traffic || fresh) {
      previous = '';
      page.innerHTML = config(v, options);
      setup($('#tt-form', page), v, options, send);
    } else {
      const list = $('.ct-list', page), scroll = list?.scrollTop || 0;
      const body = report(v, options);
      if (previous !== body) {
        previous = body;
        page.innerHTML = body;
        $('.ct-list', page).scrollTop = scroll;
      }
    }
    if (busy(v.state)) timer = setTimeout(load, 1250);
  }
  async function load() {
    const version = revision;
    try {
      const v = await trafficTest();
      if (live && version === revision) paint(v);
    } catch (e) {
      if (!live || version !== revision) return;
      if (!last) page.innerHTML = `<p class="tl-note wr">${esc(e.message)}</p><button class="tl-btn" data-do="reload">Retry</button>`;
      else timer = setTimeout(load, 3000);
    }
  }
  async function send(body, btn) {
    if (pending) return;
    pending = true;
    revision++;
    clearTimeout(timer);
    const title = btn.textContent;
    btn.disabled = true;
    btn.textContent = 'Working…';
    try {
      const v = await trafficAction(body);
      if (!live) return;
      if (body.get('action') === 'apply') {
        btn.textContent = 'Applied';
        toast('Saved results for ' + v.applied + ' transports.');
      } else paint(v);
    } catch (e) {
      if (!live) return;
      btn.disabled = false;
      btn.textContent = title;
      oops(e);
      if (busy(last?.state) || e.status === 409) load();
    } finally { pending = false; }
  }
  page.addEventListener('click', async e => {
    const btn = e.target.closest('[data-do]');
    if (!btn) return;
    const action = btn.dataset.do;
    if (action === 'reload') return load();
    if (action === 'new') return paint(last, true);
    if (action === 'copy') {
      if (await copyText(last.command)) flashCopied(btn);
      else toast('Select the command and copy it manually.', true);
      return;
    }
    send(new URLSearchParams({ action, id: last.traffic.id }), btn);
  });
  load();
  ctx.setTeardown(() => { live = false; clearTimeout(timer); });
}
