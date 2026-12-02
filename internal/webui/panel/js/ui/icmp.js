import { copyText, flashCopied } from '../lib/dom.js';
import * as api from '../api.js';

export function icmpControlHTML() {
  return `<section class="ov-network" id="ovICMP" aria-labelledby="icmp-title">
    <div class="ov-network-row">
      <div class="ov-network-text"><h3 id="icmp-title">IPv4 ping replies</h3>
        <p id="icmp-hint">Replies to incoming IPv4 ping requests. Applies until reboot.</p></div>
      <div class="ov-network-toggle"><span id="icmp-state" role="status" aria-live="polite">Checking…</span>
        <button type="button" class="icmp-switch" role="switch" aria-checked="false" aria-labelledby="icmp-title"
          aria-describedby="icmp-hint" disabled><i></i></button></div>
    </div>
    <div class="ov-network-actions">
      <button type="button" class="ov-network-button" id="icmp-refresh">Refresh</button>
      <button type="button" class="ov-network-button" id="icmp-kharej" aria-expanded="false" aria-controls="icmp-peer" disabled>Kharej command</button>
      <span class="ov-network-note">This server</span>
    </div>
    <p class="ov-network-error" role="alert" hidden></p>
    <div class="ov-network-peer" id="icmp-peer" hidden>
      <label for="icmp-peer-state">Ping replies on Kharej</label>
      <select id="icmp-peer-state"><option value="enable">Enabled</option><option value="disable">Disabled</option></select>
      <label for="icmp-peer-command">Run on Kharej as root</label>
      <div class="ov-network-copy"><input id="icmp-peer-command" type="text" readonly spellcheck="false" aria-describedby="icmp-peer-hint">
        <button type="button" class="ov-network-button" id="icmp-copy">Copy</button></div>
      <p id="icmp-peer-hint">The command applies only the selected setting on Kharej. Run it again with the other setting to undo it.</p>
    </div>
  </section>`;
}

export function bindICMPControl(card) {
  const button = card.querySelector('[role="switch"]');
  const stateText = card.querySelector('#icmp-state');
  const refresh = card.querySelector('#icmp-refresh');
  const peerButton = card.querySelector('#icmp-kharej');
  const peer = card.querySelector('#icmp-peer');
  const selected = card.querySelector('#icmp-peer-state');
  const command = card.querySelector('#icmp-peer-command');
  const copy = card.querySelector('#icmp-copy');
  const error = card.querySelector('.ov-network-error');
  let state = null, busy = false, fetching = false, alive = true, generation = 0;
  const connected = () => alive && card.isConnected;
  const paintCommand = () => { command.value = state?.commands?.[selected.value] || ''; copy.disabled = !command.value; };
  const paint = () => {
    button.disabled = busy || !state;
    refresh.disabled = busy || fetching;
    peerButton.disabled = busy || !state;
    button.setAttribute('aria-checked', String(!!state?.enabled));
    button.setAttribute('aria-busy', String(busy));
    stateText.textContent = busy ? 'Saving…' : !state ? 'Unavailable' : state.enabled ? 'Enabled' : 'Disabled';
    paintCommand();
  };
  const showError = message => { error.textContent = message; error.hidden = !message; };
  const reload = async () => {
    if (!connected() || fetching || busy) return;
    const version = generation;
    fetching = true; refresh.disabled = true;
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
  refresh.addEventListener('click', reload);
  peerButton.addEventListener('click', () => {
    peer.hidden = !peer.hidden;
    peerButton.setAttribute('aria-expanded', String(!peer.hidden));
    if (!peer.hidden) { selected.value = state.enabled ? 'enable' : 'disable'; paintCommand(); }
  });
  selected.addEventListener('change', paintCommand);
  copy.addEventListener('click', async () => { flashCopied(copy, await copyText(command.value, card)); });
  const timer = setInterval(() => { if (!document.hidden) reload(); }, 15000);
  reload();
  return () => { alive = false; generation++; clearInterval(timer); clearTimeout(copy._copyT); };
}
