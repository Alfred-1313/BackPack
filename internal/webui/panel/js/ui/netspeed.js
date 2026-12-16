import { copyText, flashCopied } from '../lib/dom.js';
import * as api from '../api.js';
import { svg } from '../lib/icons.js';

const actions = {
  bbr3: ['Install BBRv3', 'Install XanMod alongside your current kernel. BackPack verifies the packages and selects MAIN or LTS for your CPU. Reboot into XanMod to use BBRv3.'],
  '4': ['Enable BBR', 'Activate the BBR implementation in this kernel. Existing connections may keep their current algorithm.', 'bbr'],
  '7': ['Enable BBRplus', 'Requires a kernel that includes BBRplus.', 'bbrplus'],
  '5': ['Install and enable', 'Builds the original tcp_tsunami module for a compatible kernel.', 'tsunami'],
  '6': ['Install and enable', 'Builds the original tcp_nanqinlang module for a compatible kernel.', 'nanqinlang'],
  '8': ['Install and enable', 'Runs the original LotServer installer.'],
  '1': ['Install kernel', 'Installs Linux 4.11.8 and removes other kernels. A reboot is required.'],
  '2': ['Install kernel', 'Replaces the running kernel with legacy Linux 4.14.129 and removes other kernels. A reboot is required.'],
  '3': ['Install kernel', 'Installs a legacy LotServer kernel and removes other kernels. A reboot is required.'],
  '9': ['Restore defaults', 'Restores the TCP algorithm and default queue.'],
  '10': ['Apply tuning', 'Applies the original system settings and replaces limits.conf.'],
};
const groups = [
  ['Acceleration', [['4', 'BBR · current kernel'], ['bbr3', 'BBRv3 · XanMod'], ['7', 'BBRplus'], ['5', 'Modified BBR'], ['6', 'Aggressive BBR'], ['8', 'LotServer']]],
  ['Legacy kernel installation', [['1', 'BBR kernel'], ['2', 'BBRplus kernel'], ['3', 'LotServer kernel']]],
  ['Maintenance', [['10', 'System tuning'], ['9', 'Restore server defaults']]],
];
const actionLabels = new Map(groups.flatMap(([, options]) => options));

export function netSpeedHTML() {
  return `<dialog class="dlg ov-dialog netspeed" id="ovNetSpeed" aria-labelledby="netspeed-dialog-title">
    <header class="dh"><span class="fl ov-dialog-icon">${svg('gauge')}</span><div class="ttl"><h2 id="netspeed-dialog-title">TCP acceleration</h2>
      <small>TCP congestion control · this server</small></div>
      <button type="button" class="x" id="netspeed-close" aria-label="Close TCP acceleration" autofocus>${svg('close')}</button></header>
    <div class="netspeed-host"><span>TCP <b id="netspeed-algorithm">—</b></span>
      <span>Queue <b id="netspeed-qdisc">—</b></span><span>Kernel <b id="netspeed-kernel">—</b></span></div>
    <div class="panes"><div class="pane netspeed-body">
      <div class="f netspeed-picker">
        <label for="netspeed-choice">Action</label>
        <select class="sel" id="netspeed-choice" aria-describedby="netspeed-action-hint">
          ${groups.map(([label, options]) => `<optgroup label="${label}">
            ${options.map(([id, name]) => `<option value="${id}">${name}</option>`).join('')}
          </optgroup>`).join('')}
          <optgroup id="netspeed-other" label="Unsupported here · check Kharej" hidden></optgroup>
        </select>
        <p id="netspeed-action-hint"></p>
      </div>
      <section id="netspeed-result" class="netspeed-result" aria-labelledby="netspeed-status">
        <div class="netspeed-run-head"><strong role="status" aria-live="polite" id="netspeed-status"></strong>
          <span id="netspeed-time"></span></div>
        <progress id="netspeed-progress" max="3" value="0" aria-label="Installation progress"></progress>
        <div class="netspeed-stages" aria-label="Installation stages">
          <span data-stage="download">Download</span><span data-stage="run">Install</span><span data-stage="verify">Verify</span>
        </div>
        <p id="netspeed-activity"></p>
        <p id="netspeed-message" hidden></p>
        <details id="netspeed-error-details" hidden><summary>Installation errors</summary><pre id="netspeed-error-log"></pre></details>
      </section>
      <p id="netspeed-running-other" role="status" hidden></p>
      <div id="netspeed-review" class="netspeed-question" role="alertdialog" aria-labelledby="netspeed-question" hidden>
        <p id="netspeed-question"></p><button type="button" class="bt" id="netspeed-cancel">Cancel</button>
        <button type="button" class="bt primary" id="netspeed-apply">Confirm</button></div>
      <div id="netspeed-answer" class="netspeed-question" hidden><p id="netspeed-prompt">The installer needs your confirmation. Continue?</p>
        <button type="button" class="bt" id="netspeed-no">No</button><button type="button" class="bt primary" id="netspeed-yes">Yes</button></div>
      <div id="netspeed-reboot" class="netspeed-question" hidden><h3>Reboot this server?</h3>
        <p id="netspeed-reboot-message"></p>
        <button type="button" class="bt" id="netspeed-reboot-later">Not now</button>
        <button type="button" class="bt primary" id="netspeed-reboot-now">Reboot now</button></div>
      <div id="netspeed-peer" class="f" hidden>
        <label for="netspeed-peer-command" id="netspeed-peer-label">Run on Kharej</label>
        <div class="withbtn"><input id="netspeed-peer-command" type="text" readonly spellcheck="false"
          aria-describedby="netspeed-peer-hint"><button type="button" id="netspeed-peer-copy">Copy</button></div>
        <p class="hint" id="netspeed-peer-hint">Run the command on Kharej with BackPack installed.</p>
      </div>
      <p id="netspeed-connection" role="status" hidden></p><p id="netspeed-error" role="alert" hidden></p>
    </div></div>
    <footer class="df"><a class="note" id="netspeed-xanmod" href="https://xanmod.org/" target="_blank" rel="noopener noreferrer" hidden>XanMod</a><a class="note" id="netspeed-legacy" href="https://github.com/Chikage0o0/Linux-NetSpeed" target="_blank" rel="noopener noreferrer">Linux-NetSpeed v1.4.0</a>
      <button type="button" class="bt" id="netspeed-peer-open" aria-expanded="false" aria-controls="netspeed-peer" disabled>Run on Kharej</button>
      <button type="button" class="bt" id="netspeed-stop" hidden>Stop</button>
      <button type="button" class="bt primary" id="netspeed-start" disabled>Enable BBR</button></footer>
</dialog>`;
}

export function bindNetSpeed(dialog, open) {
  const find = selector => dialog.querySelector(selector);
  const picker = find('#netspeed-choice');
  const unsupported = find('#netspeed-other');
  const options = Array.from(picker.options, node => ({ node, group: node.parentElement }));
  // Keep the command for a different host even if this kernel lacks the module.
  function groupOptions(next) {
    const selected = picker.value;
    for (const { node, group } of options) {
      const legacy = ['1', '2', '3', '5', '6', '7', '8'].includes(node.value);
      const target = legacy && next.blockedActions?.[node.value] ? unsupported : group;
      if (node.parentElement !== target) target.append(node);
      group.hidden = !group.childElementCount;
    }
    unsupported.hidden = !unsupported.childElementCount;
    picker.value = selected;
  }
  const load = find('#netspeed-start');
  const stop = find('#netspeed-stop');
  const review = find('#netspeed-review');
  const apply = find('#netspeed-apply');
  const yes = find('#netspeed-yes');
  const no = find('#netspeed-no');
  const peer = find('#netspeed-peer');
  const peerOpen = find('#netspeed-peer-open');
  const peerCommand = find('#netspeed-peer-command');
  const peerCopy = find('#netspeed-peer-copy');
  let state, timer, pending;
  let busy = false, alive = true, generation = 0, deferredReboot = 0, startedHere = 0;
  const set = (node, value) => { if (node.textContent !== value) node.textContent = value; };
  const text = (selector, value) => set(find(selector), value);
  const active = () => ['downloading', 'running', 'stopping'].includes(state?.phase);
  const choice = () => picker.value;
  const restoreDescription = () => {
    const restore = state?.restoreDefaults;
    if (!restore) return actions['9'][1];
    const source = { saved: 'Saved before activation', restored: 'Previously restored', kernel: 'Kernel defaults', fallback: 'Fallback defaults' }[restore.source];
    return source + ' ? TCP ' + restore.algorithm + ' ? Queue ' + restore.queue;
  };
  const duration = seconds => {
    const n = Math.max(0, seconds || 0);
    return n < 60 ? n + 's' : Math.floor(n / 60) + 'm ' + n % 60 + 's';
  };
  const show = (selector, message) => {
    text(selector, message);
    find(selector).hidden = !message;
  };
  function selectedResult() {
    const id = choice();
    if (state?.choice === id) return state;
    return state?.results?.[id];
  }
  function paint() {
    const id = choice(), action = actions[id];
    const result = selectedResult();
    const live = active();
    const runningHere = live && state?.choice === id;
    const v3 = state?.bbrVersion === '3';
    const kernelSetup = id === 'bbr3';
    const inUse = !runningHere && (kernelSetup ? v3 && state.congestion === 'bbr'
      : action[2] && state?.congestion === action[2]);
    const blocked = !runningHere && !inUse && result?.phase !== 'reboot-required' && state?.blockedActions?.[id];
    const inactive = action[2] && result?.phase === 'finished' && !inUse;
    const alreadyActive = inUse && !(result?.phase === 'finished' && result.id === startedHere);
    const phase = alreadyActive ? 'active' : blocked ? 'unavailable' : inactive ? '' : result?.phase || '';
    const prompt = runningHere ? state.prompt : '';
    const quiet = runningHere && !prompt && state.serverTime - state.updated >= 30;
    const labels = { downloading: kernelSetup ? 'Downloading kernel packages' : 'Downloading script', running: id === '9' ? 'Restoring defaults' : 'Installing', stopping: 'Stopping',
      finished: 'Completed', failed: 'Installation failed', stopped: 'Stopped',
      'reboot-required': 'Restart required', rebooting: 'Rebooting server' };
    const label = prompt ? 'Waiting for your answer' : quiet ? 'Waiting for output'
      : alreadyActive ? 'Active on this server' : blocked ? 'Unavailable on this server'
      : inactive ? 'Not currently active' : labels[phase] || (state ? 'Ready to run' : 'Checking this server');
    const box = find('#netspeed-result');
    box.dataset.phase = phase;
    box.dataset.waiting = String(quiet || !!prompt);
    text('#netspeed-status', label);
    const name = state?.bbrVersion ? 'BBRv' + state.bbrVersion : 'BBR';
    text('#netspeed-algorithm', state?.congestion === 'bbr' ? name : state?.congestion || '—');
    find('#netspeed-xanmod').hidden = !kernelSetup;
    find('#netspeed-legacy').hidden = kernelSetup || id === '4';
    text('#netspeed-kernel', state?.kernel || '—');
    text('#netspeed-qdisc', state?.qdisc || '—');
    text('#netspeed-action-hint', id === '9' ? restoreDescription()
      : kernelSetup && v3 ? 'The running kernel provides BBRv3. No kernel installation is needed.'
      : kernelSetup ? action[1]
      : id === '4' && inUse ? 'New TCP connections use ' + name + '. No installation is needed.'
      : action[1]);
    const progress = find('#netspeed-progress');
    const showProgress = !alreadyActive && !blocked && !inactive;
    progress.hidden = !showProgress;
    find('.netspeed-stages').hidden = !showProgress;
    // Only verified completion fills the bar. Long operations stay indeterminate.
    if (runningHere) progress.removeAttribute('value');
    else progress.value = phase === 'finished' ? 3 : phase === 'reboot-required' ? 2 : 0;
    progress.setAttribute('aria-valuetext', label);
    const native = ['4', '7', '9'].includes(id);
    find('[data-stage="download"]').hidden = native;
    text('[data-stage="run"]', id === '9' ? 'Restore' : native ? 'Apply' : 'Install');
    const stages = ['download', 'run', 'verify'];
    const currentStage = phase === 'finished' ? 3 : stages.indexOf(result?.stage);
    for (const node of dialog.querySelectorAll('[data-stage]')) {
      const index = stages.indexOf(node.dataset.stage);
      node.dataset.state = index < currentStage ? 'done' : index === currentStage ? 'current' : '';
      if (runningHere && index === currentStage) node.setAttribute('aria-current', 'step');
      else node.removeAttribute('aria-current');
    }
    text('#netspeed-time', showProgress && result?.started ? duration((result.finished || state.serverTime) - result.started) : '');
    show('#netspeed-message', alreadyActive ? (kernelSetup || id === '4' ? name : actionLabels.get(id)) + ' is active in the running kernel.'
      : blocked || (inactive ? 'The running kernel now uses ' + (state.congestion || 'a different algorithm') + '.'
      : result?.message || (quiet ? 'The installer is still running. Waiting for its next update.' : '')));
    const details = find('#netspeed-error-details');
    const log = result?.errorDetails?.join('\n') || (result?.phase === 'failed' && (blocked || alreadyActive) ? result.message : '') || '';
    if (find('#netspeed-error-log').textContent !== log) details.open = false;
    details.hidden = !log;
    text('#netspeed-error-log', log);
    const runningLabel = actionLabels.get(state?.choice) || 'Another action';
    show('#netspeed-running-other', live && !runningHere ? runningLabel + ' is running. Select it to follow its progress.' : '');
    const rebootRequired = result?.phase === 'reboot-required';
    const rebootOffered = result?.phase === 'finished' && result.rebootOffered;
    find('#netspeed-reboot').hidden = !(rebootRequired || rebootOffered) || deferredReboot === result?.id || !!pending;
    text('#netspeed-reboot-message', rebootRequired
      ? 'A reboot is required to finish applying the settings.'
      : 'The installation is complete. Rebooting now will pause active connections.');
    const command = state?.peerCommands?.[id] || '';
    if (peerCommand.value !== command) peerCommand.value = command;
    text('#netspeed-peer-label', 'Run ' + actionLabels.get(id) + ' on Kharej');
    peerOpen.disabled = !command;
    peerCopy.disabled = !command;
    find('#netspeed-reboot-now').disabled = busy || live;
    find('#netspeed-answer').hidden = !runningHere || !['confirm', 'reboot'].includes(prompt) || !!pending;
    yes.disabled = no.disabled = busy;
    review.hidden = !pending;
    apply.disabled = busy;
    const upgrade = id === '4' && !v3 && (inUse || blocked);
    const waiting = kernelSetup && rebootRequired;
    load.hidden = runningHere || !!pending || waiting;
    load.disabled = busy || !state || live || (!upgrade && (!!inUse || !!blocked)) || state?.phase === 'rebooting';
    set(load, upgrade ? 'Set up BBRv3' : inUse ? 'Already active' : blocked ? 'Unavailable'
      : kernelSetup && v3 ? 'Enable BBRv3' : action[0]);
    stop.hidden = !live || (state.choice === 'bbr3' && state.phase === 'running');
    stop.disabled = busy || state?.phase === 'stopping';
    show('#netspeed-activity', runningHere ? 'Last activity ' + duration(state.serverTime - state.updated) + ' ago' : '');
    if (prompt) {
      const question = (result?.output || '').trim().split('\n').pop();
      text('#netspeed-prompt', question || 'The installer needs your confirmation. Continue?');
    }
  }
  function accept(next) {
    if (pending && (next.id !== state?.id || next.phase !== state?.phase || next.prompt !== state?.prompt)) pending = null;
    if (next.id !== state?.id &&
        ['downloading', 'running', 'stopping', 'reboot-required', 'rebooting'].includes(next.phase) &&
        actionLabels.has(next.choice)) picker.value = next.choice;
    groupOptions(next);
    state = next;
    paint();
  }
  function schedule() {
    clearTimeout(timer);
    if (alive && dialog.open) timer = setTimeout(refresh, active() || state?.phase === 'rebooting' ? 1000 : 5000);
  }
  async function refresh() {
    if (!alive || !dialog.open || busy) return;
    const id = ++generation;
    try {
      const next = await api.netSpeedStatus(AbortSignal.timeout(6000));
      if (id === generation && alive && dialog.open) {
        show('#netspeed-connection', '');
        accept(next);
      }
    } catch (e) {
      if (id === generation && alive && dialog.open) {
        show('#netspeed-connection', state?.phase === 'rebooting' ? 'Waiting for the server to return after reboot…' : 'Live updates paused. Reconnecting…');
      }
    } finally { if (id === generation) schedule(); }
  }
  async function mutate(action, answer = '', job = state?.id || 0) {
    if (busy) return;
    const id = ++generation;
    busy = true; pending = null;
    show('#netspeed-error', ''); paint();
    try {
      const next = await api.netSpeedAction(action, job, answer, AbortSignal.timeout(8000));
      if (action === 'start' && next.id !== state?.id && next.choice === answer) startedHere = next.id;
      if (alive) accept(next);
    } catch (e) {
      if (alive) show('#netspeed-error', e.message);
    } finally {
      busy = false;
      if (alive) paint();
      if (id === generation) schedule();
    }
  }
  function ask(action, answer, message, button, job) {
    pending = { action, answer, job };
    text('#netspeed-question', message);
    set(apply, button);
    paint();
    find('#netspeed-cancel').focus();
  }
  picker.addEventListener('change', () => {
    pending = null;
    show('#netspeed-error', '');
    paint();
  });
  open.addEventListener('click', () => { dialog.showModal(); paint(); refresh(); });
  dialog.addEventListener('close', () => {
    clearTimeout(timer); pending = null; startedHere = 0; deferredReboot = null;
    if (alive) open.focus();
  });
  peerOpen.addEventListener('click', () => {
    peer.hidden = !peer.hidden;
    peerOpen.setAttribute('aria-expanded', String(!peer.hidden));
    if (!peer.hidden) peerCommand.focus();
  });
  peerCopy.addEventListener('click', async () => {
    flashCopied(peerCopy, await copyText(peerCommand.value, dialog));
  });
  find('#netspeed-close').addEventListener('click', () => dialog.close());
  load.addEventListener('click', () => {
    const id = choice();
    if (id === '4' && state.bbrVersion !== '3' && (state.congestion === 'bbr' || state.blockedActions?.['4'])) {
      picker.value = 'bbr3';
      paint();
      picker.focus();
      return;
    }
    if (id === 'bbr3') {
      if (state.bbrVersion === '3') return mutate('start', '4');
      return ask('install-bbr3', id, 'Install XanMod and update GRUB? Keep a backup and access to your provider console. The current kernel stays installed. This will not reboot the server.', 'Install kernel', state.id || 0);
    }
    if (id === '9') ask('start', id, restoreDescription() + '. Apply these settings on this server?', actions[id][0]);
    else if (['1', '2', '3', '10'].includes(id)) ask('start', id, actions[id][1] + ' Continue on this server?', actions[id][0]);
    else mutate('start', id);
  });
  stop.addEventListener('click', () => ask('stop', '', 'Stop the current installation? Changes already applied will remain on the server.', 'Stop installation'));
  yes.addEventListener('click', () => mutate('answer', 'y'));
  no.addEventListener('click', () => mutate('answer', 'n'));
  find('#netspeed-reboot-now').addEventListener('click', () => {
    const result = selectedResult();
    ask('reboot', '', 'Reboot this server now? Connections to this server will pause while it restarts.', 'Reboot server', result.id);
  });
  find('#netspeed-reboot-later').addEventListener('click', () => {
    deferredReboot = selectedResult().id;
    paint();
  });
  find('#netspeed-cancel').addEventListener('click', () => { pending = null; paint(); load.focus(); });
  apply.addEventListener('click', () => { if (pending) mutate(pending.action, pending.answer, pending.job); });
  return () => { alive = false; clearTimeout(timer); clearTimeout(peerCopy._copyT); dialog.close(); };
}
