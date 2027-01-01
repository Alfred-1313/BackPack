import { $, copyText, flashCopied } from '../lib/dom.js';
import { peerCheck } from '../api.js';

// One real-source baseline for comparing the route with a Direct tunnel.
// Keep the invite in this view only, never in the route or browser storage.
export function mountPeerCheck(view, icons) {
  const panel = $('#ctPeers', view);
  const el = selector => $(selector, panel);
  panel.innerHTML = `
    <p class="tl-sub">Measure TCP or UDP delivery with the servers’ real addresses. This check does not verify forged sources.</p>
    <div class="tl-seg ct-roles" role="group" aria-label="Peer role">
      <button class="on" type="button" aria-pressed="true" data-role="receiver">${icons.radar}Receiver</button>
      <button type="button" aria-pressed="false" data-role="sender">${icons.play}Sender</button>
    </div>
    <div class="ct-duo">
      <form class="tl-card ct-peer-form">
        <h3 id="peerTitle">Receiver config</h3>
        <fieldset id="peerReceive">
          <label class="tl-f ct-field"><span>Protocol</span><select name="protocol"><option value="tcp">TCP</option><option value="udp">UDP</option></select></label>
          <label class="tl-f ct-field"><span>Receiver IPv4</span><select required name="host"></select></label>
          <label class="tl-f ct-field"><span>Listen port</span><input type="number" name="port" required value="0" min="0" max="65535">
            <small>0 picks an available port. Use 1024–65535 for a fixed port.</small></label>
          <div class="ct-paired-fields">
            <label class="tl-f ct-field"><span>Timeout (seconds)</span><input type="number" name="timeout" required min="10" max="120" value="30"></label>
            <label class="tl-f ct-field"><span>Probes</span><input type="number" name="count" required min="1" max="30" value="10"></label>
          </div>
          <label class="tl-f ct-field"><span>Max packet loss <b id="peerLimit">20%</b></span>
            <input type="range" min="0" max="100" step="1" name="lossLimit" value="20"></label>
        </fieldset>
        <fieldset id="peerSend" hidden disabled>
          <label class="tl-f ct-field"><span>Receiver code</span>
            <textarea name="code" rows="4" autocomplete="off" spellcheck="false" maxlength="512" required placeholder="Paste the temporary code here"></textarea></label>
          <div id="peerTarget" class="tl-note">Start Receiver on the other server. Its code sets the protocol, destination and probe count.</div>
        </fieldset>
        <button type="submit" class="tl-btn solid ct-go" id="peerStart">Start receiver</button>
      </form>
      <section class="tl-card ct-peer-result" aria-label="Status and results">
        <h3>Status &amp; results</h3>
        <div class="ct-peer-status" role="status"><i></i><b id="peerState">Ready</b></div>
        <div id="peerSummary" class="tl-meta"></div>
        <div class="tl-note" id="peerGuide">Start Receiver, then run its command on the other server. The result appears here when the test ends.</div>
        <div class="ct-peer-code" hidden>
          <div class="tl-note">Run this command on the other server before the timer expires. Keep it private. The code also works in Sender on another panel.</div>
          <div class="ct-cmd"><code></code><button type="button" class="tl-btn" id="peerCopy">${icons.copy}<span>Copy</span></button></div>
        </div>
        <div id="peerReadings" hidden>
          <progress max="1" value="0" aria-label="Verified probes"></progress>
          <dl><div><dt>Verified</dt><dd id="peerVerified"></dd></div><div><dt>Loss</dt><dd id="peerLoss"></dd></div><div><dt>Average RTT</dt><dd id="peerRTT"></dd></div></dl>
        </div>
        <div role="alert" class="tl-note wr" id="peerError" hidden></div>
        <button class="tl-btn ghost" id="peerStop" type="button" hidden>Stop test</button>
      </section>
    </div>`;
  const form = el('form');
  const controls = form.elements;
  const field = name => controls.namedItem(name);
  let role = 'receiver', timer, pending = false, running = false, alive = true;
  function select(button) {
    for (const other of button.parentElement.querySelectorAll('button')) {
      other.classList.toggle('on', other === button);
      other.setAttribute('aria-pressed', String(other === button));
    }
  }
  function toggle() {
    el('#peerStart').disabled = pending || running || (role === 'receiver' && !field('host').value);
    el('#peerStop').disabled = pending;
    for (const b of panel.querySelectorAll('[data-role]')) b.disabled = running || pending;
    el('#peerReceive').disabled = running || pending || role !== 'receiver';
    el('#peerSend').disabled = running || pending || role !== 'sender';
  }
  function paint({result: r, addresses = [], code = ''}) {
    const host = field('host'), previous = host.value;
    const ips = addresses.filter(ip => !/^(?:10\.|192\.168\.|172\.(?:1[6-9]|2\d|3[01])\.)/.test(ip));
    if (JSON.stringify([...host.options].map(o => o.value)) !== JSON.stringify(ips)) {
      host.replaceChildren(...ips.map(ip => new Option(ip, ip)));
      if (ips.includes(previous)) host.value = previous;
    }
    running = ['waiting','running','stopping'].includes(r.status);
    const seconds = Math.max(0, r.expires - Math.floor(Date.now()/1000));
    el('#peerState').textContent = r.status ? `${r.status.toUpperCase()} (${r.role.toUpperCase()})` : 'Ready';
    el('.ct-peer-status').dataset.state = running ? 'live' : r.status === 'passed' ? 'ok' : !r.status || r.status === 'stopped' ? '' : 'fail';
    el('#peerSummary').textContent = r.address ? `${r.protocol.toUpperCase()} · ${r.address}${running ? ` · ${seconds}s left` : ''}` :
      (ips.length ? 'Choose a role to begin.' : 'Receiving requires a public IPv4 assigned to this server.');
    el('#peerGuide').hidden = !!r.status;
    if (code) el('code').textContent = `sudo backpack peer-check send '${code}'`;
    if (!running || r.role !== 'receiver') el('code').textContent = '';
    el('.ct-peer-code').hidden = !el('code').textContent;
    el('#peerReadings').hidden = !r.count;
    if (r.count) {
      el('progress').max = r.count;
      el('progress').value = r.received;
      el('#peerVerified').textContent = `${r.received} / ${r.count}`;
      el('#peerLoss').textContent = running || r.status === 'stopped' || !r.received ? '—' : `${+(100 * (1-r.received/r.count)).toFixed(1)}%`;
      el('#peerRTT').textContent = r.averageMs ? `${r.averageMs.toFixed(1)} ms` : '—';
    }
    el('#peerStop').hidden = !running;
  }
  async function request(body) {
    if (pending || !alive) return;
    clearTimeout(timer);
    pending = true;
    toggle();
    el('#peerError').hidden = true;
    try {
      const response = await peerCheck(body);
      if (body?.action === 'sender') {
        field('code').value = '';
        el('#peerTarget').textContent = 'Paste a new receiver code for the next test.';
      }
      if (alive) paint(response);
    } catch (e) {
      el('#peerError').hidden = false;
      el('#peerError').textContent = e.message;
    } finally {
      pending = false;
      toggle();
      if (alive && running && !panel.hidden) timer = setTimeout(() => request(), 800);
    }
  }
  view.querySelectorAll('[data-test-mode]').forEach(button => button.onclick = () => {
    select(button);
    panel.hidden = button.dataset.testMode !== 'peer';
    $('#ctCarriers', view).hidden = $('#ctState', view).hidden = !panel.hidden;
    clearTimeout(timer);
    if (!panel.hidden) request();
  });
  panel.querySelectorAll('[data-role]').forEach(button => button.onclick = () => {
    role = button.dataset.role;
    select(button);
    el('#peerTitle').textContent = role === 'receiver' ? 'Receiver config' : 'Sender config';
    el('#peerStart').textContent = 'Start ' + role;
    el('#peerReceive').hidden = role !== 'receiver';
    el('#peerSend').hidden = role !== 'sender';
    el('#peerError').hidden = true;
    toggle();
  });
  field('lossLimit').oninput = e => { el('#peerLimit').textContent = e.target.value + '%'; };
  field('code').oninput = e => {
    const target = el('#peerTarget');
    try {
      const value = e.target.value.trim();
      if (!value.startsWith('bp-peer.')) throw Error();
      const offer = JSON.parse(atob(value.slice(8).replaceAll('-', '+').replaceAll('_', '/')));
      target.textContent = `${offer.protocol.toUpperCase()} · ${offer.endpoint} · ${offer.count} probes · ${offer.lossLimit}% max loss`;
    } catch { target.textContent = 'Paste a valid code from Receiver.'; }
  };
  form.onsubmit = event => {
    event.preventDefault();
    if (running || pending) return;
    const body = Object.fromEntries(new FormData(form));
    if (role === 'receiver') {
      for (const name of ['count','timeout','port','lossLimit']) body[name] = Number(body[name]);
    }
    request({ action: role, ...body });
  };
  el('#peerStop').onclick = () => request({action:'stop'});
  el('#peerCopy').onclick = async () => flashCopied(el('#peerCopy span'), await copyText(el('code').textContent));
  return () => { alive = false; clearTimeout(timer); el('code').textContent = field('code').value = ''; };
}
