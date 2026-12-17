import { copyText, flashCopied } from '../lib/dom.js';
import * as api from '../api.js';
import { svg } from '../lib/icons.js';

const actions = {
  bbr3: ['Install BBRv3', 'Install XanMod alongside your current kernel. BackPack verifies the packages and selects MAIN or LTS for your CPU. Reboot into XanMod to use BBRv3.'],
  'prepare-bbr': ['Prepare BBR', 'Load the matching kernel modules and check which BBR algorithms can run here.'],
  '9': ['Restore defaults', 'Restores the TCP algorithm and default queue.'],
  '10': ['Apply tuning', 'Applies the original system settings and replaces limits.conf.'],
};
const variants = {
  '4': ['BBR', 'bbr'], '7': ['BBRplus', 'bbrplus'],
  '5': ['Modified BBR', 'tsunami'], '6': ['Aggressive BBR', 'nanqinlang'],
  'bbr2-native': ['BBR2', 'bbr2'], 'bbr3-native': ['BBR3', 'bbr3'],
};
for (const [id, [label, name]] of Object.entries(variants)) {
  actions[id] = ['Enable ' + label, 'Apply this algorithm to new TCP connections and save it for future boots.', name];
}
const groups = [
  ['Acceleration', [['current', 'BBR · current kernel'], ['bbr3', 'BBRv3 · XanMod']]],
  ['Maintenance', [['10', 'System tuning'], ['9', 'Restore server defaults']]],
];

export function netSpeedHTML() {
  return `<dialog class="dlg ov-dialog netspeed" id="ovNetSpeed" aria-labelledby="netspeed-dialog-title">
    <header class="dh"><span class="fl ov-dialog-icon">${svg('gauge')}</span><div class="ttl"><h2 id="netspeed-dialog-title">TCP acceleration</h2>
      <small>TCP congestion control · this server</small></div>
      <button type="button" class="x" id="netspeed-close" aria-label="Close TCP acceleration" autofocus>${svg('close')}</button></header>
    <div class="netspeed-host"><span>TCP <b id="netspeed-algorithm">—</b></span>
      <span>Queue <b id="netspeed-qdisc">—</b></span><span>Kernel <b id="netspeed-kernel">—</b></span></div>
    <div class="panes"><div class="pane netspeed-body">
      <section id="netspeed-control" hidden>
        <div><strong id="netspeed-current"></strong><p id="netspeed-current-hint"></p></div>
        <button type="button" class="bt" id="netspeed-disable">Disable BBR</button>
      </section>
      <div class="f netspeed-picker">
        <label for="netspeed-choice">Action</label>
        <select class="sel" id="netspeed-choice" aria-describedby="netspeed-action-hint">
          ${groups.map(([label, options]) => `<optgroup label="${label}">
            ${options.map(([id, name]) => `<option value="${id}">${name}</option>`).join('')}
          </optgroup>`).join('')}
        </select>
      </div>
      <div class="f netspeed-picker" id="netspeed-variants" hidden>
        <label for="netspeed-variant">BBR algorithm</label>
        <select class="sel" id="netspeed-variant" aria-describedby="netspeed-action-hint"></select>
      </div>
      <div class="f netspeed-picker" id="netspeed-target" hidden>
        <label for="netspeed-release">Installed kernel</label>
        <select class="sel" id="netspeed-release"></select>
      </div>
      <div class="netspeed-help">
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
      <div id="netspeed-extra" hidden>
        <p id="netspeed-extra-hint"></p>
        <button type="button" class="bt" id="netspeed-extra-button"></button>
      </div>
      <p id="netspeed-change" role="status" hidden></p>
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
        <label for="netspeed-peer-command" id="netspeed-peer-label">Install on Kharej</label>
        <div class="withbtn"><textarea id="netspeed-peer-command" rows="2" readonly spellcheck="false"
          aria-describedby="netspeed-peer-hint"></textarea><button type="button" id="netspeed-peer-copy">Copy</button></div>
        <p class="hint" id="netspeed-peer-hint">Use this command on Kharej with the same BackPack version.</p>
      </div>
      <p id="netspeed-connection" role="status" hidden></p><p id="netspeed-error" role="alert" hidden></p>
    </div></div>
    <footer class="df"><a class="note" id="netspeed-xanmod" href="https://xanmod.org/" target="_blank" rel="noopener noreferrer" hidden>XanMod</a><a class="note" id="netspeed-legacy" href="https://github.com/Chikage0o0/Linux-NetSpeed" target="_blank" rel="noopener noreferrer">Linux-NetSpeed v1.4.0</a>
      <button type="button" class="bt" id="netspeed-done">Close</button>
      <button type="button" class="bt" id="netspeed-stop" hidden>Stop</button>
      <button type="button" class="bt primary" id="netspeed-start" disabled>Enable BBR</button></footer>
</dialog>`;
}

export function bindNetSpeed(dialog, open) {
  const find = selector => dialog.querySelector(selector);
  const picker = find('#netspeed-choice');
  const variant = find('#netspeed-variant');
  const release = find('#netspeed-release');
  const disable = find('#netspeed-disable');
  const extra = find('#netspeed-extra-button');
  const switching = () => state?.xanRunning ? picker.value === 'current'
    : picker.value === 'bbr3' && !!release.value
      && !(state?.choice === 'bbr3' && (active() || ['reboot-required', 'rebooting'].includes(state.phase)));
  const changing = () => state?.choice === 'switch-kernel' && (active() || ['reboot-required', 'rebooting'].includes(state.phase));
  const controls = ['disable-bbr', 'remove-xanmod', 'cancel-kernel'];
  function syncVariants(next) {
    const targets = (next.bootKernels || []).filter(k => k.includes('-xanmod') !== !!next.xanRunning);
    if (targets.join(',') !== release.dataset.signature) {
      const current = release.value;
      release.dataset.signature = targets.join(',');
      release.replaceChildren(...targets.map(k => new Option(k, k)));
      if (targets.includes(current)) release.value = current;
    }
    if (next.choice === 'switch-kernel' && targets.includes(next.targetKernel)
        && ['running', 'reboot-required', 'rebooting'].includes(next.phase)) release.value = next.targetKernel;
    picker.options[0].textContent = next.xanRunning ? 'BBR · distribution kernel' : 'BBR · current kernel';
    const ids = (next.bbrChoices || []).filter(id => Object.hasOwn(variants, id));
    const selected = variant.value;
    const signature = ids.join(',') + '/' + next.bbrVersion;
    if (signature !== variant.dataset.signature) {
      variant.dataset.signature = signature;
      variant.replaceChildren(...ids.map(id => new Option(
        id === '4' && next.bbrVersion ? 'BBRv' + next.bbrVersion : variants[id][0], id)));
      const activeId = ids.find(id => variants[id][1] === next.congestion);
      if (ids.length) variant.value = ids.includes(selected) ? selected : activeId || ids[0];
    }
  }
  const load = find('#netspeed-start');
  const stop = find('#netspeed-stop');
  const review = find('#netspeed-review');
  const apply = find('#netspeed-apply');
  const yes = find('#netspeed-yes');
  const no = find('#netspeed-no');
  const peer = find('#netspeed-peer');
  const peerCommand = find('#netspeed-peer-command');
  const peerCopy = find('#netspeed-peer-copy');
  let state, timer, pending;
  let busy = false, alive = true, generation = 0, deferredReboot = 0;
  const set = (node, value) => { if (node.textContent !== value) node.textContent = value; };
  const text = (selector, value) => set(find(selector), value);
  const active = () => ['downloading', 'running', 'stopping'].includes(state?.phase);
  const choice = () => picker.value === 'current'
    ? (state?.choice === 'prepare-bbr' && active() ? 'prepare-bbr' : variant.value || 'prepare-bbr')
    : picker.value;
  const restoreDescription = () => {
    const restore = state?.restoreDefaults;
    if (!restore) return actions['9'][1];
    const source = { saved: 'Saved before activation', restored: 'Previously restored', kernel: 'Kernel defaults', fallback: 'Fallback defaults' }[restore.source];
    return source + ' · TCP ' + restore.algorithm + ' · Queue ' + restore.queue;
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
    if (changing() || (switching() && state?.choice === 'switch-kernel' && state.targetKernel === release.value)) return state;
    if (switching()) return state?.choice === 'bbr3' && state.phase === 'failed' ? state : null;
    if (state?.xanRunning && id === 'bbr3' && state?.choice === '4') return state;
    if (state?.choice === id) return state;
    return state?.results?.[id];
  }
  function paint() {
    const id = choice(), action = actions[id];
    const result = selectedResult();
    const live = active();
    const swap = changing() || switching();
    const runningHere = live && (state?.choice === id || changing() || (state?.choice === '4' && id === 'bbr3' && state?.xanRunning));
    const preparing = !swap && id === 'prepare-bbr';
    const currentOn = state?.bbrActive ?? Object.values(variants).some(([, key]) => key === state?.congestion);
    const kernelPending = state?.phase === 'reboot-required' && ['bbr3', 'switch-kernel'].includes(state.choice);
    const locked = busy || live || !!pending || state?.phase === 'rebooting';
    find('#netspeed-control').hidden = !state;
    text('#netspeed-current', currentOn ? 'BBR enabled' : 'BBR disabled');
    text('#netspeed-current-hint', state?.xanRunning
      ? 'XanMod is running. Switch to the distribution kernel before removing XanMod.'
      : 'Changes apply to new TCP connections. The built-in BBR module stays installed.');
    disable.hidden = !currentOn || kernelPending;
    disable.disabled = locked;
    find('#netspeed-target').hidden = !swap || !release.value;
    release.disabled = locked || kernelPending;
    const canRemove = swap && !state?.xanRunning && release.value && !kernelPending;
    find('#netspeed-extra').hidden = !canRemove && !kernelPending;
    extra.disabled = locked;
    set(extra, kernelPending ? 'Cancel switch' : 'Remove XanMod');
    text('#netspeed-extra-hint', kernelPending ? 'Keep the running kernel and its TCP settings.'
      : 'Remove only the selected inactive XanMod installation.');
    const changingSettings = controls.includes(state?.choice)
      || (state?.choice === 'switch-kernel' && state.phase === 'failed' && result !== state);
    show('#netspeed-change', changingSettings ? live ? 'Applying changes…' : state.message : '');
    find('#netspeed-change').classList.toggle('failed', state?.phase === 'failed');
    find('#netspeed-variants').hidden = picker.value !== 'current' || preparing || swap;
    picker.disabled = variant.disabled = busy || live || state?.phase === 'rebooting' || state?.phase === 'reboot-required';
    const v3 = state?.bbrVersion === '3';
    const kernelSetup = id === 'bbr3';
    const inUse = !swap && !runningHere && (kernelSetup ? v3 && state.congestion === 'bbr'
      : action[2] && state?.congestion === action[2]);
    const blocked = swap ? (!release.value && !kernelPending ? 'No compatible distribution kernel found in GRUB. Install one before switching.' : '')
      : kernelSetup && state?.xanRunning && !v3 ? 'The running XanMod kernel did not report BBRv3. Check its BBR module.'
      : !runningHere && !inUse && result?.phase !== 'reboot-required' && state?.blockedActions?.[id];
    const inactive = !swap && (action[2] || (kernelSetup && v3)) && result?.phase === 'finished' && !inUse;
    const alreadyActive = inUse && result?.phase !== 'failed' && result?.phase !== 'reboot-required';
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
    find('#netspeed-legacy').hidden = id !== '10';
    text('#netspeed-kernel', state?.kernel || '—');
    text('#netspeed-qdisc', state?.qdisc || '—');
    text('#netspeed-action-hint', swap ? 'Switch on the next boot. Only the selected kernel will run and provide BBR.'
      : id === '9' ? restoreDescription()
      : kernelSetup && v3 ? 'The running kernel provides BBRv3. No kernel installation is needed.'
      : kernelSetup && result?.phase === 'reboot-required' ? 'The kernel is installed. Reboot separately to switch to BBRv3.'
      : kernelSetup ? action[1]
      : id === '4' && inUse ? 'New TCP connections use ' + name + '. No installation is needed.'
      : action[1]);
    const progress = find('#netspeed-progress');
    const showProgress = !alreadyActive && !blocked && !inactive && !!result;
    progress.hidden = !showProgress;
    find('.netspeed-stages').hidden = !showProgress;
    // Only verified completion fills the bar. Long operations stay indeterminate.
    if (runningHere) progress.removeAttribute('value');
    else progress.value = phase === 'finished' ? 3 : phase === 'reboot-required' ? 2 : 0;
    progress.setAttribute('aria-valuetext', label);
    const native = swap || picker.value === 'current' || id === '9';
    find('[data-stage="download"]').hidden = native;
    text('[data-stage="run"]', swap ? 'Select' : id === '9' ? 'Restore' : preparing ? 'Prepare' : native ? 'Apply' : 'Install');
    const stages = ['download', 'run', 'verify'];
    const currentStage = phase === 'finished' ? 3 : stages.indexOf(result?.stage);
    for (const node of dialog.querySelectorAll('[data-stage]')) {
      const index = stages.indexOf(node.dataset.stage);
      node.dataset.state = index < currentStage ? 'done' : index === currentStage ? 'current' : '';
      if (runningHere && index === currentStage) node.setAttribute('aria-current', 'step');
      else node.removeAttribute('aria-current');
    }
    text('#netspeed-time', showProgress && result?.started ? duration((result.finished || state.serverTime) - result.started) : '');
    show('#netspeed-message', alreadyActive ? ''
      : blocked || (inactive ? 'The running kernel now uses ' + (state.congestion || 'a different algorithm') + '.'
      : result?.message || (quiet ? 'The installer is still running. Waiting for its next update.' : '')));
    const details = find('#netspeed-error-details');
    const log = result?.errorDetails?.join('\n') || (result?.phase === 'failed' && (blocked || alreadyActive) ? result.message : '') || '';
    if (find('#netspeed-error-log').textContent !== log) details.open = false;
    details.hidden = !log;
    text('#netspeed-error-log', log);
    show('#netspeed-running-other', live && !runningHere && !changingSettings ? 'Another action is running.' : '');
    const rebootRequired = result?.phase === 'reboot-required';
    const rebootOffered = result?.phase === 'finished' && result.rebootOffered && result.id === state?.id;
    find('#netspeed-reboot').hidden = !(rebootRequired || rebootOffered) || deferredReboot === result?.id || !!pending;
    text('#netspeed-reboot-message', rebootRequired
      ? 'A reboot is required to finish applying the settings.'
      : 'The installation is complete. Rebooting now will pause active connections.');
    const off = state?.choice === 'disable-bbr' && !currentOn && !swap && (state.xanRunning ? kernelSetup : picker.value === 'current');
    const commandID = off ? 'disable-bbr' : swap ? 'switch-kernel' : id;
    const command = !pending && !live && !busy && (off || inUse || rebootRequired || result?.phase === 'finished')
      && state?.peerCommands?.[commandID] || '';
    peer.hidden = !command;
    if (peerCommand.value !== command) peerCommand.value = command;
    peerCopy.disabled = !command;
    text('#netspeed-peer-label', off ? 'Disable on Kharej' : ['9', '10'].includes(id) ? 'Apply on Kharej' : 'Install on Kharej');
    const target = rebootRequired ? result.targetKernel : state?.kernel;
    text('#netspeed-peer-hint', off ? 'Disable BBR on Kharej for new connections.' : ['9', '10'].includes(id) ? 'Run this command on Kharej to apply the same action.'
      : 'Linux ' + target + ' · ' + (kernelSetup ? 'BBRv3' : swap ? 'BBR' : variant.selectedOptions[0]?.textContent || 'BBR')
        + '. Run with BackPack v2.0.72 or later. A kernel change requires a reboot.');
    find('#netspeed-reboot-now').disabled = busy || live;
    find('#netspeed-answer').hidden = !runningHere || !['confirm', 'reboot'].includes(prompt) || !!pending;
    yes.disabled = no.disabled = busy;
    review.hidden = !pending;
    apply.disabled = busy;
    const waiting = kernelPending || (kernelSetup && rebootRequired);
    load.hidden = runningHere || !!pending || waiting || !!inUse || !!blocked;
    load.disabled = busy || !state || live || load.hidden || state?.phase === 'rebooting';
    set(load, swap ? 'Switch kernel' : kernelSetup && v3 ? 'Enable BBRv3' : action[0]);
    stop.hidden = !live || ([...controls, 'switch-kernel', 'prepare-bbr', 'bbr3'].includes(state.choice) && state.phase === 'running');
    stop.disabled = busy || state?.phase === 'stopping';
    show('#netspeed-activity', runningHere ? 'Last activity ' + duration(state.serverTime - state.updated) + ' ago' : '');
    if (prompt) {
      const question = (result?.output || '').trim().split('\n').pop();
      text('#netspeed-prompt', question || 'The installer needs your confirmation. Continue?');
    }
  }
  function accept(next) {
    if (pending && (next.id !== state?.id || next.phase !== state?.phase || next.prompt !== state?.prompt)) pending = null;
    syncVariants(next);
    if (!state && next.xanRunning) picker.value = 'bbr3';
    if (['downloading', 'running', 'stopping', 'reboot-required', 'rebooting'].includes(next.phase)
        || (!state && next.choice === 'bbr3' && ['failed', 'finished'].includes(next.phase))) {
      if (next.xanRunning && next.choice === '4') picker.value = 'bbr3';
      else if (next.choice === 'switch-kernel') picker.value = next.xanRunning ? 'current' : 'bbr3';
      else if (controls.includes(next.choice)) picker.value = next.xanRunning ? 'bbr3' : 'current';
      else if (['bbr3', '9', '10'].includes(next.choice)) picker.value = next.choice;
      else {
        picker.value = 'current';
        if (next.bbrChoices?.includes(next.choice)) variant.value = next.choice;
      }
    }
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
    review.scrollIntoView({ block: 'nearest' });
  }
  for (const select of [picker, variant, release]) select.addEventListener('change', () => {
    pending = null;
    show('#netspeed-error', '');
    paint();
  });
  open.addEventListener('click', () => { dialog.showModal(); paint(); refresh(); });
  dialog.addEventListener('close', () => {
    clearTimeout(timer); pending = null; deferredReboot = null;
    peer.hidden = true; peerCommand.value = ''; state = undefined; release.replaceChildren(); delete release.dataset.signature;
    variant.replaceChildren(); delete variant.dataset.signature;
    picker.value = 'current';
    if (alive) open.focus();
  });
  find('#netspeed-done').addEventListener('click', () => dialog.close());
  peerCopy.addEventListener('click', async () => {
    flashCopied(peerCopy, await copyText(peerCommand.value, dialog));
  });
  find('#netspeed-close').addEventListener('click', () => dialog.close());
  load.addEventListener('click', () => {
    const id = choice();
    if (switching()) {
      return ask('switch-kernel', release.value, 'Select Linux ' + release.value + ' in GRUB and enable BBR on the next boot? Keep console access ready. You choose when to reboot.', 'Switch kernel', state.id);
    }
    if (id === 'prepare-bbr') {
      return ask(id, id, 'Load BBR modules for Linux ' + state.kernel + '? On Ubuntu this may install matching module packages. TCP settings stay unchanged until you choose an algorithm.', 'Prepare BBR', state.id || 0);
    }
    if (id === 'bbr3') {
      if (state.bbrVersion === '3') return mutate('start', '4');
      return ask('install-bbr3', id, 'Install XanMod and update GRUB? Keep a backup and access to your provider console. The current kernel stays installed. This will not reboot the server.', 'Install kernel', state.id || 0);
    }
    if (id === '9') ask('start', id, restoreDescription() + '. Apply these settings on this server?', actions[id][0]);
    else if (id === '10') ask('start', id, actions[id][1] + ' Continue on this server?', actions[id][0]);
    else mutate('start', id);
  });
  disable.addEventListener('click', () => ask('disable-bbr', state.congestion,
    'Turn off BBR for new TCP connections? BackPack will keep the kernel installed and use a working alternative.', 'Disable BBR', state.id));
  extra.addEventListener('click', () => {
    if (state.phase === 'reboot-required') return ask('cancel-kernel', state.targetKernel,
      'Keep Linux ' + state.kernel + ' for the next boot? Installed packages will remain available.', 'Keep current kernel', state.id);
    ask('remove-xanmod', release.value, 'Remove Linux ' + release.value + ' and its matching XanMod packages? Linux ' + state.kernel + ' will stay installed and running.', 'Remove XanMod', state.id);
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
