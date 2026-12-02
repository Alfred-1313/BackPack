import { copyText, flashCopied } from '../lib/dom.js';
import * as api from '../api.js';
import { svg } from '../lib/icons.js';

export function icmpControlHTML() {
  return `<dialog class="dlg ov-dialog icmp-dialog" id="ovICMP" aria-labelledby="icmp-title">
    <header class="dh">
      <span class="fl ov-dialog-icon">${svg('nodes')}</span>
      <div class="ttl"><h2 id="icmp-title">ICMP ping replies</h2><small>This server &#183; IPv4</small></div>
      <button type="button" class="x" id="icmp-close" aria-label="Close ICMP settings" autofocus>${svg('close')}</button>
    </header>
    <div class="panes"><div class="pane">
      <div class="tg icmp-setting">
        <div class="tx"><b id="icmp-toggle-label">Reply to IPv4 pings</b>
          <span id="icmp-hint">Applies until reboot.</span></div>
        <span id="icmp-state" role="status" aria-live="polite">Checking&hellip;</span>
        <button type="button" class="sww" role="switch" aria-checked="false" aria-labelledby="icmp-toggle-label"
          aria-describedby="icmp-hint" disabled><i></i></button>
      </div>
      <p id="icmp-error" class="icmp-error" role="alert" hidden></p>
      <div id="icmp-peer" class="icmp-peer" hidden>
        <div class="f">
          <label for="icmp-peer-state">Ping replies on Kharej</label>
          <select class="sel" id="icmp-peer-state"><option value="enable">Enabled</option><option value="disable">Disabled</option></select>
        </div>
        <div class="f">
          <label for="icmp-peer-command">Run on Kharej as root</label>
          <div class="withbtn"><input id="icmp-peer-command" type="text" readonly spellcheck="false">
            <button type="button" id="icmp-copy">Copy</button></div>
        </div>
      </div>
    </div></div>
    <footer class="df icmp-actions">
      <button type="button" class="bt" id="icmp-refresh">Refresh</button>
      <button type="button" class="bt" id="icmp-kharej" aria-expanded="false" aria-controls="icmp-peer" disabled>Kharej command</button>
    </footer>
  </dialog>`;
}

export function bindICMPControl(dialog, open) {
  const button = dialog.querySelector('[role="switch"]');
  const stateText = dialog.querySelector('#icmp-state');
  const refresh = dialog.querySelector('#icmp-refresh');
  const peerButton = dialog.querySelector('#icmp-kharej');
  const peer = dialog.querySelector('#icmp-peer');
  const selected = dialog.querySelector('#icmp-peer-state');
  const command = dialog.querySelector('#icmp-peer-command');
  const copy = dialog.querySelector('#icmp-copy');
  const error = dialog.querySelector('#icmp-error');
  let state = null, busy = false, fetching = false, alive = true, generation = 0;
  const connected = () => alive && dialog.isConnected;
  const paintCommand = () => { command.value = state?.commands?.[selected.value] || ''; copy.disabled = !command.value; };
  const paint = () => {
    button.disabled = busy || !state;
    refresh.disabled = busy || fetching;
    peerButton.disabled = busy || !state;
    button.classList.toggle('on', !!state?.enabled);
    button.setAttribute('aria-checked', String(!!state?.enabled));
    button.setAttribute('aria-busy', String(busy));
    stateText.textContent = busy ? 'Saving…' : !state ? 'Unavailable' : state.enabled ? 'Enabled' : 'Disabled';
    paintCommand();
  };
  const showError = message => { error.textContent = message; error.hidden = !message; };
  const reload = async () => {
    if (!connected() || fetching || busy) return;
    const version = generation;
    fetching = true; paint();
    try {
      const result = await api.icmpStatus();
      if (!connected() || version !== generation) return;
      state = result; showError('');
    } catch (err) {
      if (connected() && version === generation) { state = null; showError(err.message); }
    } finally {
      fetching = false;
      if (connected()) paint();
    }
  };
  button.addEventListener('click', async () => {
    if (!state || busy) return;
    const enabled = !state.enabled;
    generation++; busy = true; showError(''); paint();
    try {
      const result = await api.icmpSet(enabled);
      if (connected()) { state = result; selected.value = enabled ? 'enable' : 'disable'; }
    } catch (err) { if (connected()) { state = null; showError(err.message); } }
    finally { busy = false; if (connected()) paint(); }
  });
  open.addEventListener('click', () => { dialog.showModal(); reload(); });
  dialog.querySelector('#icmp-close').addEventListener('click', () => dialog.close());
  dialog.addEventListener('close', () => { if (alive) open.focus(); });
  refresh.addEventListener('click', reload);
  peerButton.addEventListener('click', () => {
    peer.hidden = !peer.hidden;
    peerButton.setAttribute('aria-expanded', String(!peer.hidden));
    if (!peer.hidden) { selected.value = state.enabled ? 'enable' : 'disable'; paintCommand(); }
  });
  selected.addEventListener('change', paintCommand);
  copy.addEventListener('click', async () => { flashCopied(copy, await copyText(command.value, dialog)); });
  const timer = setInterval(() => { if (dialog.open && !document.hidden) reload(); }, 15000);
  return () => { alive = false; clearInterval(timer); clearTimeout(copy._copyT); dialog.close(); };
}
