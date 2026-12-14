/* A tunnel's setup link, drawn — the block the menu prints after a wizard and
 * under Manage Tunnels → Setup Link: the link, and the one line that builds
 * the other end with it.
 *
 * Used by the Setup link dialog and by Add tunnel once a tunnel exists only on
 * this server. The markup carries its own classes (css/screens/tools.css), so
 * it looks the same wherever it is put.
 */

import { esc, copyText, flashCopied } from '../lib/dom.js';
import { toast } from './toast.js';

const COPY = '<svg viewBox="0 0 24 24"><rect x="9" y="9" width="11" height="11" rx="2"/><path d="M5 15V5a2 2 0 012-2h10"/></svg>';
const TERM = '<svg viewBox="0 0 24 24"><rect x="3" y="4" width="18" height="16" rx="3"/><path d="M7 9l3 3-3 3"/><path d="M12.5 15H17"/></svg>';
const LINK = '<svg viewBox="0 0 24 24"><path d="M10 13a5 5 0 007.5.5l3-3a5 5 0 00-7-7l-1.7 1.7"/><path d="M14 11a5 5 0 00-7.5-.5l-3 3a5 5 0 007 7L12.2 19"/></svg>';

let n = 0;
const line = (icon, text, label) => {
  const id = 'sl' + (++n);
  return `<div class="ct-cmd sl-line"><span class="pr">${icon}</span><code id="${id}">${esc(text)}</code>
    <button type="button" class="tl-btn" data-sl-copy="${id}" aria-label="Copy ${esc(label)}">${COPY}<span>Copy</span></button></div>`;
};

export function moveKharejHTML(mk) {
  return `
    ${mk.apply ? `<div class="sl-h"><b>On the new Kharej, as root</b><small>BackPack already installed</small></div>
      ${line(TERM, mk.apply, 'the Move On Kharej command')}` : ''}
    ${mk.install ? `<div class="sl-h"><b>New Kharej without BackPack</b><small>Installs BackPack and moves tunnel in one go</small></div>
      ${line(TERM, mk.install, 'the Move On Kharej install command')}` : ''}
    ${mk.link ? `<div class="sl-h"><b>Or paste the one-time token</b><small>Peer terminal</small></div>
      ${line(LINK, mk.link, 'the Move On Kharej token')}` : ''}
    <div class="tl-note">Run on the new Kharej within 15 minutes. Iran disconnects the old Kharej, rotates the credentials/destination, and connects to the new Kharej.</div>
    <div class="sh-host"><button type="button" data-move-kharej-load>Generate new token</button></div>`;
}

export function setupLinkHTML(info) {
  const kharej = info.for === 'kharej';
  const terminal = info.matrix ? 'the new node' : 'Kharej';
  if (info.gretapPeer || info.panelDirectPeer) {
    const peer = info.panelDirectPeer || info.gretapPeer;
    const easyTier = peer.carrier === 'easytier';
    const fields = [
      ...(!easyTier || !kharej ? [[kharej ? 'Iran address' : 'Kharej address', peer.serverAddr]] : []),
      ['This end', peer.localIp],
      ['The other end', peer.peerIp],
    ];
    if (peer.carrier === 'l2tpv3') {
      fields.push(['Local tunnel ID', peer.l2tpTunnelId], ['Peer tunnel ID', peer.l2tpPeerTunnelId],
        ['Local session ID', peer.l2tpSessionId], ['Peer session ID', peer.l2tpPeerSessionId]);
    } else if (easyTier) {
      fields.push(['Tunnel port', peer.tunnelPort], ['Mesh network name', peer.easytierNetwork],
        ['Mesh network secret', peer.token]);
    } else {
      fields.push(['GRE key', String(peer.greKey || 0)]);
    }
    return `<div class="sl">
      <div class="sl-h"><b>On the ${kharej ? 'Kharej' : 'Iran'} panel</b><small>${esc(info.where)}</small></div>
      ${fields.map(([label, value]) => `<div class="sl-h"><b>${esc(label)}</b></div>
        ${value ? line(LINK, String(value), label) : '<div class="tl-note">Enter this server’s reachable address.</div>'}`).join('')}
    </div>`;
  }
  return `<div class="sl">
    <div class="sl-steps">
      <span class="sl-side here"><b>This server</b><small>${info.kind === 'direct' ? 'direct' : 'reverse'} · ${info.pending && !info.setupMayMoveKharej ? 'waiting for peer' : 'built'}</small></span>
      <span class="sl-wire"><i></i></span>
      <span class="sl-side there"><b>${info.matrix ? 'New node' : kharej ? 'Kharej' : 'Iran'}</b><small>${info.update ? 'apply the update below' : 'build it with the ' + (kharej ? 'line' : 'link') + ' below'}</small></span>
    </div>
    ${kharej ? `
      <div class="sl-h"><b>On ${terminal}, as root</b><small>Backpack already installed</small></div>
      ${line(TERM, info.apply, 'the command')}
      ${info.setupMayMoveKharej ? '<div class="tl-note">This Setup replaces the existing Kharej. Iran keeps the new destination while the tunnel reconnects.</div>' : ''}
      ${info.movePeerApply ? `<details class="ct-more" ${info.preparedMove ? 'open' : ''}><summary><svg viewBox="0 0 24 24"><path d="M6 9l6 6 6-6"/></svg>Move On Iran</summary>
        <p>Run on Kharej after restoring this tunnel's backup on a new Iran server. Kharej disconnects from the old Iran server, switches to the new Iran server, and rolls back if it cannot connect.${info.movePeerApply.includes("IRAN_SERVER_IP ") ? " Replace IRAN_SERVER_IP with the new Iran server's IP." : ""}</p>
        ${info.prepareMove ? `<form class="sh-host" data-routed-move>
          <label for="routedMoveHost">New Iran IPv4</label>
          <input id="routedMoveHost" name="host" value="${esc(info.detectedHost || '')}" placeholder="This server's IPv4 address" required>
          <button type="submit">Prepare Move On Iran</button>
        </form><p data-routed-move-error hidden role="alert"></p>` : line(TERM, info.movePeerApply, 'the Move On Iran command')}</details>` : ''}
      ${info.canMoveKharej ? `<details class="ct-more" data-move-kharej ${info.moveKharej ? 'open' : ''}><summary><svg viewBox="0 0 24 24"><path d="M6 9l6 6 6-6"/></svg>Move On Kharej</summary>
        <p>Run on a new Kharej server. Iran disconnects from the old Kharej, rotates the tunnel secret/destination, and connects to the new Kharej.</p>
        <div data-move-kharej-body>${info.moveKharej ? moveKharejHTML(info.moveKharej) : '<div class="sh-host"><button type="button" data-move-kharej-load>Prepare Move On Kharej</button></div>'}</div>
        <p data-move-kharej-error hidden role="alert"></p></details>` : ''}
      ${info.install ? `      <details class="ct-more"><summary><svg viewBox="0 0 24 24"><path d="M6 9l6 6 6-6"/></svg>Install Backpack on ${terminal}</summary>
        <p>Installs Backpack and sets this tunnel up in one go.</p>
        ${line(TERM, info.install, 'the install command')}</details>` : ''}
      ${info.link ? `<div class="sl-h"><b>Or paste the link</b><small>${esc(info.where)}</small></div>
        ${line(LINK, info.link, 'the link')}` : ''}`
    : `<div class="sl-h"><b>On the Iran server</b><small>${esc(info.where)}</small></div>
      ${line(LINK, info.link, 'the link')}`}
    ${info.needsAddress ? (info.gre
      /* A GRE link: the kharej's link names this server, and link apply
         refuses to guess it — the command above carries --host for it. */
      ? `<div class="tl-note wr">This server's own address could not be found, so the link does not name it. Put the address the kharej reaches this server at in place of IRAN_SERVER_IP above.</div>`
      : `<div class="tl-note wr">This server's public address could not be found, so the other side will ask for it.</div>`) : ''}
    ${info.pengu ? '<div class="tl-note">PenguCloud must activate the Iran origin IP. To use a separately issued key, save it on Kharej as <code>/etc/backpack/pengutunnel.license</code> with mode 0600 before running Setup.</div>' : ''}
    ${info.pending ? `<div class="tl-note">Run the command on ${terminal} within 15 minutes.</div>` : ''}
    <div class="tl-note">${info.gre
      ? 'Holds the GRE key and both addresses — send it only to the server it is for.'
      : info.matrix ? 'Contains a one-time Matrix invitation. Keep it private.'
        : 'Holds the tunnel token — send it only to the server it is for.'}</div>
  </div>`;
}

/* One listener for the copy buttons inside root. */
export function bindSetupLink(root) {
  root.addEventListener('click', async ev => {
    const b = ev.target.closest('[data-sl-copy]');
    if (!b || !root.contains(b)) return;
    const ok = await copyText(root.querySelector('#' + b.dataset.slCopy)?.textContent.trim() || '', root);
    flashCopied(b.querySelector('span') || b, ok);
    if (!ok) toast('The browser would not copy it — select the line and copy it by hand.', true);
  });
}
