import * as api from '../api.js';
import { copyText, flashCopied } from '../lib/dom.js';
import { svg } from '../lib/icons.js';

const tools = [
  { tool: 'optimizer', id: 'optimizer-open', dialog: 'ovOptimizer', icon: 'gear', label: 'Ubuntu Optimizer', note: 'Tune this Ubuntu server', start: 'Run optimizer' },
  { tool: 'speedtest', id: 'speedtest-open', dialog: 'ovSpeedtest', icon: 'gauge', label: 'Speedtest', note: 'Measure download, upload and latency', start: 'Run speed test' },
  { tool: 'benchmark', id: 'benchmark-open', dialog: 'ovBenchmark', icon: 'chart', label: 'Benchmark', note: 'Check server performance with Bench.sh', start: 'Run benchmark' },
];

export const hostToolActions = [
  tools[0],
  { ...tools[1], label: 'Speedtest & Benchmark', note: 'Test network speed and server performance' },
];

const terms = '<label class="host-tool-check"><input type="checkbox" data-terms> I accept the Ookla <a href="https://www.speedtest.net/about/eula" target="_blank" rel="noopener">license</a> and <a href="https://www.speedtest.net/privacy" target="_blank" rel="noopener">privacy policy</a>.</label>';

const formContent = {
  optimizer: '<p>Upgrades packages and changes DNS, SSH, firewall, swap and kernel settings. A configuration backup is saved before changes are applied.</p>',
  speedtest: '<div class="f"><label for="speedtest-server-list">Test server</label><div class="withbtn"><select class="sel" id="speedtest-server-list"><option value="">Automatic</option></select><button class="bt" type="button" data-action="servers">Load servers</button></div><p class="hint">Automatic chooses a nearby server. Load servers to select one by name.</p></div><div class="f"><label for="speedtest-server-id">Server ID</label><input type="text" inputmode="numeric" pattern="[0-9]+" id="speedtest-server-id" placeholder="Optional · overrides the selection above" maxlength="10" aria-describedby="speedtest-id-help"><p class="hint" id="speedtest-id-help">An ID selects one test server in a city or country. Leave blank for Automatic. <a href="https://linuxspeedtest.com/servers/" target="_blank" rel="noopener">Find server IDs by country and city</a>.</p></div>' + terms,
  benchmark: '<p>Bench.sh reports system information and measures disk write speed.</p><label class="host-tool-check" data-network-label hidden><input type="checkbox" data-network> Include network tests using the Ookla CLI</label><div data-network-terms hidden>' + terms + '</div>',
};

export function hostToolDialogs() {
  const content = def => `<section data-tool="${def.tool}"${def.tool === 'benchmark' ? ' hidden' : ''}>
    <div class="pane host-tool-body">
      <div data-fields>${formContent[def.tool]}</div>
      <div class="host-tool-state"><strong role="status" tabindex="-1" data-status>Checking server…</strong>
        <progress aria-label="Job progress" hidden></progress>
        <p data-error role="alert" hidden></p><p data-message hidden></p>
        <pre tabindex="0" aria-label="Job output" data-output hidden></pre>
        <button type="button" class="bt" data-action="copy-log" hidden>Copy log</button>
      </div>
      <div class="host-tool-confirm" data-confirm hidden><p role="status" data-question></p>
        <button type="button" class="bt" data-action="dismiss">Cancel</button>
        <button type="button" class="bt primary" data-action="confirm">Confirm</button>
      </div>
      ${def.tool === 'optimizer' ? '<div class="f" id="optimizer-peer" hidden><label for="optimizer-remote-command">Run on Kharej</label><div class="withbtn"><input type="text" readonly id="optimizer-remote-command"><button type="button" data-action="copy">Copy</button></div></div>' : ''}
    </div>
    <footer class="df host-tool-actions">
      ${def.tool === 'optimizer' ? '<button type="button" class="bt" data-action="peer" aria-expanded="false" aria-controls="optimizer-peer" disabled>Run on Kharej</button><button type="button" class="bt" data-action="reboot" hidden>Reboot now</button>' : ''}
      <button type="button" class="bt" data-action="stop" hidden>Stop</button>
      ${def.tool === 'speedtest' ? '<button type="button" class="bt" data-action="remove" hidden>Remove CLI</button><button type="button" class="bt" data-action="install" disabled>Install CLI</button>' : ''}
      ${def.tool === 'speedtest' ? '<button type="button" class="bt" data-action="benchmark" hidden>Try Benchmark</button>' : ''}
      <button type="button" class="bt primary" data-action="run" disabled>${def.start}</button>
    </footer>
  </section>`;
  const dialog = (def, body, combined = false) => `<dialog id="${def.dialog}" class="dlg ov-dialog host-tool" aria-labelledby="${def.dialog}-title">
    <header class="dh"><span class="fl ov-dialog-icon">${svg(def.icon)}</span><div class="ttl"><h2 id="${def.dialog}-title">${combined ? 'Speedtest & Benchmark' : def.label}</h2>
      <small>This server</small></div><button type="button" class="x" aria-label="Close" autofocus>${svg('close')}</button></header>
    <div class="panes">${combined ? '<div class="pane host-tool-picker f"><label for="host-test-type">Test</label><select class="sel" id="host-test-type"><option value="speedtest">Speedtest · network speed</option><option value="benchmark">Benchmark · system and disk</option></select></div>' : ''}${body}</div>
  </dialog>`;
  return dialog(tools[0], content(tools[0])) + dialog(tools[1], content(tools[1]) + content(tools[2]), true);
}

export function bindHostTools(root) {
  const stops = [];
  for (const action of hostToolActions) {
    const dialog = root.querySelector('#' + action.dialog), trigger = root.querySelector('#' + action.id);
    const picker = dialog.querySelector('#host-test-type');
    const bindings = new Map();
    const show = () => {
      for (const [tool, binding] of bindings) binding.scope.hidden = !!picker && picker.value !== tool;
      bindings.get(picker?.value || action.tool)?.refresh();
    };
    for (const scope of dialog.querySelectorAll('[data-tool]')) {
      const def = tools.find(item => item.tool === scope.dataset.tool);
      bindings.set(def.tool, { scope, ...bindTool(scope, dialog, def, () => { picker.value = 'benchmark'; show(); picker.focus(); }) });
    }
    picker?.addEventListener('change', show);
    trigger.addEventListener('click', () => { dialog.showModal(); show(); });
    dialog.querySelector('.x').addEventListener('click', () => dialog.close());
    dialog.addEventListener('close', () => { for (const binding of bindings.values()) binding.pause(); trigger.focus(); });
    stops.push(() => { for (const binding of bindings.values()) binding.dispose(); dialog.close(); });
  }
  return () => stops.forEach(stop => stop());
}

function bindTool(scope, dialog, def, benchmark) {
  const find = selector => scope.querySelector(selector);
  const btn = action => find('[data-action="' + action + '"]');
  const progress = find('progress'), output = find('[data-output]'), error = find('[data-error]');
  const termsBox = find('[data-terms]'), networkBox = find('[data-network]');
  const serverID = find('#speedtest-server-id'), serverList = find('#speedtest-server-list');
  const peer = find('#optimizer-peer'), command = find('#optimizer-remote-command');
  const confirm = find('[data-confirm]');
  let state, timer, pending, disposed = false, busy = false, epoch = 0;
  const running = () => state?.phase === 'running' || state?.phase === 'stopping';
  const updateText = (node, value) => { if (node.textContent !== value) node.textContent = value; };
  const showError = message => { error.hidden = !message; updateText(error, message); };

  function paint() {
    const live = running(), disabled = busy || live || state?.phase === 'rebooting';
    const localSpeed = !!(state?.installed && state?.networkAvailable);
    const useNetwork = !!networkBox?.checked && localSpeed;
    const stopping = state?.phase === 'stopping';
    const labels = { running: 'Running…', stopping: 'Stopping…', completed: 'Completed', failed: 'Failed', stopped: 'Stopped', rebooting: 'Reboot scheduled' };
    updateText(find('[data-status]'), labels[state?.phase] || (state ? 'Ready' : 'Checking server…'));
    progress.hidden = !live;
    const log = state?.output || '';
    if (log !== output.textContent) {
      const follow = output.hidden || output.scrollHeight - output.scrollTop - output.clientHeight < 20;
      output.textContent = log;
      if (follow) output.scrollTop = output.scrollHeight;
    }
    output.hidden = !log;
    btn('copy-log').hidden = !log;
    const message = find('[data-message]');
    message.hidden = !stopping && state?.phase !== 'stopped';
    let stopMessage = '';
    if (stopping) stopMessage = 'Waiting for the current step to finish safely.';
    else if (state?.phase === 'stopped') {
      stopMessage = def.tool === 'optimizer' ? 'Completed changes were kept. See the log for details.'
        : 'Stopped before completion. The output contains partial results.';
    }
    updateText(message, stopMessage);
    btn('run').disabled = !state || disabled || def.tool === 'speedtest' && (!localSpeed || !termsBox.checked) || useNetwork && !termsBox.checked;
    confirm.hidden = !pending;
    btn('stop').hidden = !live;
    btn('stop').disabled = busy || stopping || state?.action === 'install';
    if (def.tool === 'speedtest') {
      find('[data-fields]').hidden = !state?.networkAvailable;
      btn('install').hidden = localSpeed;
      btn('install').disabled = !state?.networkAvailable || disabled;
      btn('remove').hidden = !localSpeed;
      btn('remove').disabled = disabled;
      btn('servers').disabled = disabled || !termsBox.checked;
      serverID.disabled = serverList.disabled = disabled || !localSpeed;
      btn('benchmark').hidden = localSpeed && state?.phase !== 'failed' && !error.textContent;
    }
    if (def.tool === 'benchmark') {
      find('[data-network-label]').hidden = !localSpeed;
      find('[data-network-terms]').hidden = !useNetwork;
      networkBox.disabled = disabled;
    }
    if (def.tool === 'optimizer') {
      btn('peer').disabled = !state?.command;
      if (command.value !== (state?.command || '')) command.value = state?.command || '';
      btn('reboot').hidden = !state?.canReboot;
      btn('reboot').disabled = disabled;
    }
  }

  function accept(next) {
    state = next;
    showError(state.error || '');
    if (serverList && state.servers) {
      const selected = serverList.value;
      serverList.replaceChildren(new Option('Automatic', ''), ...state.servers.map(s =>
        new Option([s.name, s.location, s.country].filter(Boolean).join(' · ') + ' (#' + s.id + ')', s.id)));
      if ([...serverList.options].some(o => o.value === selected)) serverList.value = selected;
    }
    paint();
  }

  function schedule() {
    clearTimeout(timer);
    if (!disposed && dialog.open && !scope.hidden && running()) timer = setTimeout(refresh, 1000);
  }

  async function refresh() {
    if (busy || disposed || !dialog.open || scope.hidden) return;
    const version = ++epoch;
    try {
      const next = await api.hostToolStatus(def.tool);
      if (version === epoch && dialog.open) accept(next);
    } catch (err) {
      if (version === epoch && dialog.open) showError(err.message);
    } finally {
      if (version === epoch) schedule();
    }
  }

  async function send(action) {
    if (busy) return;
    const pick = serverID?.value.trim() || serverList?.value || '';
    if (action === 'run' && pick && (!/^\d+$/.test(pick) || Number(pick) < 1 || Number(pick) > 4294967295)) {
      showError('Enter a positive numeric Server ID.');
      serverID.focus();
      return;
    }
    const version = ++epoch;
    busy = true;
    pending = '';
    showError('');
    paint();
    try {
      const next = await api.hostToolAction(def.tool, {
        action, serverId: action === 'run' ? Number(pick) || 0 : 0,
        network: !!(networkBox?.checked && state?.networkAvailable && state?.installed),
        confirm: def.tool === 'optimizer' || !!termsBox?.checked,
      });
      if (!disposed && version === epoch) {
        accept(next);
        if (action === 'stop' && dialog.open) find('[data-status]').focus();
      }
    } catch (err) {
      if (!disposed && version === epoch) showError(err.message);
    } finally {
      busy = false;
      if (!disposed) paint();
      schedule();
    }
  }

  const questions = {
    run: 'Apply package, DNS, SSH, firewall, swap and kernel changes on this server?',
    remove: 'Remove the Ookla CLI installed by BackPack?',
    reboot: 'Reboot this server now? Active connections will pause.',
  };
  scope.addEventListener('click', async ev => {
    const action = ev.target.closest('[data-action]')?.dataset.action;
    if (!action) return;
    if (action === 'benchmark') {
      benchmark();
    } else if (action === 'copy-log') {
      flashCopied(btn('copy-log'), await copyText(output.textContent, dialog));
    } else if (action === 'peer') {
      peer.hidden = !peer.hidden;
      btn('peer').setAttribute('aria-expanded', String(!peer.hidden));
      if (!peer.hidden) command.focus();
    } else if (action === 'copy') {
      flashCopied(btn('copy'), await copyText(command.value, dialog));
    } else if (action === 'dismiss') {
      btn(pending)?.focus();
      pending = '';
      paint();
    } else if (action === 'confirm') {
      if (pending) send(pending);
    } else if (action === 'reboot' || action === 'remove' || action === 'run' && def.tool === 'optimizer') {
      pending = action;
      updateText(find('[data-question]'), questions[action]);
      paint();
      btn('dismiss').focus();
    } else {
      send(action);
    }
  });
  termsBox?.addEventListener('change', paint);
  networkBox?.addEventListener('change', paint);
  serverList?.addEventListener('change', () => { serverID.value = ''; });
  return {
    refresh,
    pause() { epoch++; clearTimeout(timer); pending = ''; paint(); },
    dispose() { disposed = true; epoch++; clearTimeout(timer); clearTimeout(btn('copy')?._copyT); clearTimeout(btn('copy-log')?._copyT); },
  };
}
