/* Update, restore points and backup — the machine-level chores.
 *
 * CLI: 4 Backup & Restore, and 8 Update.
 */

import { $$, esc, dialogSubtitle, copyText, flashCopied } from '../lib/dom.js';
import * as api from '../api.js';
import * as store from '../store.js';
import { openScreen } from '../ui/screen.js';
import { oops, toast } from '../ui/toast.js';
import { confirmBox } from '../ui/confirm.js';
import { backupError, showBackupRestore } from '../ui/backup-warning.js';
import { svg } from '../lib/icons.js';
import { go } from '../router.js';

const stableTag = /^v\d+(?:\.\d+){2,3}$/;

export async function maintView(ctx) {
  /* Opened straight from a link, this runs before the first poll, so the
     installed version would be blank in the very bar that compares it. */
  if (!store.get().stats) await store.loadStats();

  openScreen('maint', {
    pick: '.dlg[data-d="maint"]',
    bind: (root, close) => {
      const from = ctx.query.get('from');
      root.querySelector('.maint-back').addEventListener('click', () => {
        if (from === 'health' || from === 'settings') go('/' + from);
        else close();
      });
      const s = store.get().stats || {};
      dialogSubtitle(root, s, s.version);
      root.querySelector('.now6').textContent = s.version || '—';

      const next = root.querySelector('.new6');
      const hint = root.querySelector('#mhint');
      const install = root.querySelector('#install');
      const recheck = root.querySelector('#recheck');
      const signIn = root.querySelector('#maintSignIn');
      const log = root.querySelector('#log6');
      const list = root.querySelector('#lgl');
      const lgttl = root.querySelector('#lgttl');
      const versions = root.querySelector('#releaseVersions');
      const choices = root.querySelector('#releaseChoice');
      const more = root.querySelector('#releaseMore');
      const chooseInstall = root.querySelector('#releaseInstall');
      const releaseHint = root.querySelector('#releaseHint');
      const receipt = root.querySelector('#releaseReceipt');
      const receiptTitle = root.querySelector('#releaseReceiptTitle');
      const copyToken = root.querySelector('#releaseCopyToken');
      const copyCommand = root.querySelector('#releaseCopyCommand');
      const tokenInput = root.querySelector('#releaseToken');
      let releasePage = 0;
      let releasesController;
      let installedVersion = s.version;
      let latest = '';
      let releaseAvailable = false;
      let watching = false;
      let closed = false;
      let poll;
      let updateCheckController;
      let reconnectUntil = 0;

      const syncInstall = () => {
        const busy = watching || !signIn.hidden;
        install.disabled = busy || !releaseAvailable;
        choices.disabled = busy || !choices.value;
        chooseInstall.disabled = choices.disabled;
        more.disabled = busy || !!releasesController;
      };

      const loadVersions = async () => {
        if (closed || watching || !signIn.hidden || releasesController) return;
        const controller = new AbortController();
        releasesController = controller;
        const timeout = setTimeout(() => controller.abort(), 18000);
        syncInstall();
        releaseHint.textContent = 'Loading releases…';
        try {
          const result = await api.updateReleases(releasePage + 1, controller.signal);
          if (closed) return;
          releasePage++;
          installedVersion = result.current || installedVersion;
          const selected = choices.value;
          if (releasePage === 1 && result.tags.length) choices.replaceChildren();
          for (const tag of result.tags) {
            if ([...choices.options].some(o => o.value === tag)) continue;
            choices.add(new Option(tag === installedVersion ? tag + ' · Installed' : tag, tag));
          }
          if (selected) choices.value = selected;
          more.hidden = !result.more;
          more.textContent = 'Load older releases';
          releaseHint.textContent = choices.value
            ? 'Stable releases with signed assets for this server.'
            : 'No compatible releases on this page.';
        } catch (e) {
          if (closed || requireSignIn(e)) return;
          releaseHint.textContent = 'Could not load releases. Try again.';
          more.hidden = false;
          more.textContent = 'Retry';
        } finally {
          clearTimeout(timeout);
          releasesController = undefined;
          if (!closed) syncInstall();
        }
      };

      versions.addEventListener('toggle', () => {
        if (versions.open && !releasePage) loadVersions();
      });
      more.addEventListener('click', loadVersions);
      copyToken.addEventListener('click', async () => {
        flashCopied(copyToken, await copyText(tokenInput.value, root));
      });
      copyCommand.addEventListener('click', async () => {
        flashCopied(copyCommand, await copyText(`sudo backpack release apply '${tokenInput.value}'`, root));
      });

      signIn.addEventListener('click', () => {
        const base = api.base();
        try { sessionStorage.setItem(base + '/maintenance-sign-in', location.hash); } catch {}
        location.assign(base + '/login');
      });

      const requireSignIn = error => {
        if (error.status !== 401) return false;
        if (closed || !signIn.hidden) return true;
        clearTimeout(poll);
        recheck.disabled = install.disabled = true;
        log.classList.remove('run');
        lgttl.textContent = 'Sign-in required';
        hint.textContent = 'Your session ended. Sign in again to reconnect to the panel.';
        signIn.hidden = false;
        syncInstall();
        if (!document.querySelector('.cfZ.on')) signIn.focus();
        return true;
      };

      const checkUpdate = async (refresh = false) => {
        if (closed || watching || updateCheckController || !signIn.hidden) return;
        recheck.disabled = true;
        install.hidden = true;
        latest = '';
        releaseAvailable = false;
        next.textContent = '\u2014';
        hint.textContent = 'Checking for updates\u2026';
        const controller = new AbortController();
        updateCheckController = controller;
        const timeout = setTimeout(() => controller.abort(), 25000);
        try {
          const u = await api.updateCheck(refresh, controller.signal);
          if (closed || !signIn.hidden) return;
          if (u.tag) next.textContent = u.tag;
          if (!u.error && u.tag) {
            latest = u.tag;
            releaseAvailable = !!u.available;
            install.disabled = watching || !releaseAvailable;
            install.hidden = false;
            install.textContent = 'Install ' + u.tag;
          }
          if (!watching) hint.textContent = u.summary || 'Release information is unavailable.';
        } catch (e) {
          if (!closed && !requireSignIn(e) && signIn.hidden && !watching) {
            hint.textContent = controller.signal.aborted
              ? 'The panel did not finish checking for updates in time. Try Check again.'
              : 'Could not check for updates. Try Check again.';
          }
        } finally {
          clearTimeout(timeout);
          updateCheckController = undefined;
          if (!closed) recheck.disabled = watching || !signIn.hidden;
        }
      };

      const reconnect = () => {
        log.hidden = false;
        log.classList.remove('run');
        if (!reconnectUntil) reconnectUntil = Date.now() + 60000;
        if (Date.now() < reconnectUntil) {
          lgttl.textContent = 'Reconnecting';
          hint.textContent = 'Waiting for the panel to respond\u2026';
          poll = setTimeout(drain, 1000);
        } else {
          lgttl.textContent = 'Status unavailable';
          hint.textContent = 'The panel has not responded. Check the update status again.';
          recheck.textContent = 'Check status';
          recheck.disabled = false;
        }
      };

      const drain = async () => {
        try {
          const st = await api.updateStatus(AbortSignal.timeout(6000), true);
          if (closed || !signIn.hidden) return;
          log.hidden = false;
          log.classList.toggle('run', st.running);
          lgttl.textContent = st.running ? 'Installing' : 'Finished';
          list.innerHTML = (st.log || []).map(l => {
            const cls = /fail|error|cannot|refus/i.test(l) ? 'bad6'
                      : /verified|passed|complete/i.test(l) ? 'ok6'
                      : /warn|rolling/i.test(l) ? 'wr6' : '';
            return `<li class="${cls}"><span>${esc(l)}</span></li>`;
          }).join('');
          list.scrollTop = list.scrollHeight;
          const token = /^backpack-release:\/\/1\/(v\d+(?:\.\d+){2,3})\/[a-f0-9]{64}$/.exec(st.release_token || '');
          if (token && !st.running && !st.error) {
            const first = receipt.hidden;
            receiptTitle.textContent = token[1] + ' verified · Install on Kharej';
            tokenInput.value = token[0];
            installedVersion = token[1];
            root.querySelector('.now6').textContent = installedVersion;
            dialogSubtitle(root, s, installedVersion);
            for (const option of choices.options) {
              if (option.value) option.textContent = option.value +
                (option.value === installedVersion ? ' · Installed' : '');
            }
            if (latest === installedVersion) releaseAvailable = false;
            receipt.hidden = false;
            if (first) receipt.scrollIntoView({ block: 'nearest' });
          }
          if (st.restarting) return reconnect();
          reconnectUntil = 0;
          if (st.running) {
            hint.textContent = 'Following the installation\u2026';
            poll = setTimeout(drain, 900);
            return;
          }
          watching = false;
          recheck.textContent = 'Check again';
          recheck.disabled = false;
          syncInstall();
          hint.textContent = st.error || 'Maintenance finished.';
        } catch (e) {
          if (!closed && !requireSignIn(e) && signIn.hidden) reconnect();
        }
      };

      recheck.addEventListener('click', () => {
        if (!watching) return checkUpdate(true);
        recheck.disabled = true;
        reconnectUntil = 0;
        drain();
      });

      const startJob = async submit => {
        if (watching || closed || !signIn.hidden) return;
        watching = true;
        receipt.hidden = true;
        tokenInput.value = '';
        recheck.disabled = true;
        syncInstall();
        try { await submit(); }
        catch (e) {
          watching = false;
          if (!closed && !requireSignIn(e) && signIn.hidden) {
            syncInstall();
            recheck.disabled = false;
            oops(e);
          }
          return;
        }
        if (closed || !signIn.hidden) return;
        root.querySelector('.tabs [data-t6="upd"]')?.click();
        drain();
      };

      const installVersion = async version => {
        if (!version) return;
        const parts = v => (v || '').replace(/^v/, '').split('.').map(Number);
        const installedParts = parts(installedVersion);
        const difference = parts(version).map((part, i) => part - (installedParts[i] || 0)).find(Boolean);
        const older = difference < 0;
        if (!await confirmBox({
          title: `Install ${esc(version)}?`,
          body: older
            ? 'This older version may have fewer features. A restore point is saved before the services restart.'
            : 'A restore point is saved first. BackPack rolls back if active tunnels fail to start.',
          go: 'Install ' + version,
          danger: older,
        })) return;
        await startJob(stableTag.test(version) ? () => api.installRelease(version) : api.updateStart);
      };
      install.addEventListener('click', () => installVersion(latest));
      chooseInstall.addEventListener('click', () => installVersion(choices.value));
      checkUpdate(from === 'health');
      api.updateStatus(AbortSignal.timeout(6000)).then(st => {
        if (closed || watching || !signIn.hidden || !(st.running || st.restarting || st.release_token)) return;
        watching = true;
        recheck.disabled = true;
        syncInstall();
        drain();
      }).catch(() => {});

      /* ---- restore points ----
         Each one can be rolled back to now — Update → Restore Points in the
         menu. It said "done from the Telegram bot" because the panel had no
         endpoint; it has one, on the same log an update writes to. */
      const rpBox = root.querySelector('.pane6[data-p="rp"]');
      const drawPoints = async () => {
        if (!rpBox) return;
        let pts;
        try { pts = await api.restorePoints(); }
        catch (e) {
          if (requireSignIn(e)) {
            rpBox.textContent = 'Sign in again to view restore points.';
            return;
          }
          rpBox.innerHTML = '<div class="note6">Could not load restore points.</div>';
          return;
        }
        const count = root.querySelector('.tabs [data-t6="rp"] .n');
        count.textContent = String(pts.length);
        count.hidden = false;
        rpBox.innerHTML = (pts.length ? pts.map(p => {
          const tuns = p.tunnels || [];
          return `<div class="rp6"><div class="keel"><i></i><u></u></div>
            <div class="t6" style="flex:1;min-width:0">
              <div class="stamp6">${esc(p.stamp)}</div>
              <div class="meta6">${esc(p.reason || 'snapshot')} · ${esc(new Date(p.created).toLocaleString())} · ${tuns.length} tunnel${tuns.length === 1 ? '' : 's'} captured</div>
              ${tuns.length ? `<div class="tags6">${tuns.map(n => `<span>${esc(n)}</span>`).join('')}</div>` : ''}
            </div><div class="rpend"><span class="vtag">${esc(p.version)}</span>
            <button class="btn6" data-roll="${esc(p.stamp)}" data-ver="${esc(p.version)}">Roll back</button></div></div>`;
        }).join('') : `<div class="row6"><div class="t6"><b>No restore points yet</b>
            <span>One is taken automatically before every update and every rollback.</span></div></div>`) +
          `<div class="note6">Five are kept on disk; taking a sixth drops the oldest. Each holds the binary
            that was running and the whole config directory. Rolling back restarts every tunnel and this panel.</div>`;
      };
      drawPoints();
      rpBox?.addEventListener('click', async ev => {
        const b = ev.target.closest('[data-roll]');
        if (!b || watching || !signIn.hidden) return;
        if (!await confirmBox({
          title: `Roll back to ${esc(b.dataset.ver)}?`,
          body: `Binary and configs return to ${esc(b.dataset.roll)}. All tunnels and this panel restart.`,
          go: 'Roll back', danger: true,
        })) return;
        await startJob(() => api.rollback(b.dataset.roll));
      });

      /* tabs */
      const tabs = $$('.tabs button', root);
      const panes = $$('.pane6', root);
      tabs.forEach(b => b.addEventListener('click', () => {
        tabs.forEach(x => x.classList.toggle('on', x === b));
        panes.forEach(p => { p.hidden = p.dataset.p !== b.dataset.t6; });
      }));

      ctx.setTeardown(() => {
        closed = true;
        updateCheckController?.abort();
        releasesController?.abort();
        clearTimeout(poll);
        close();
      });
    },
  }).catch(oops);
}

export function backupView(ctx) {
  return openScreen('maint', {
    pick: '.dlg[data-d="backup"]',
    bind: (root, close) => {
      dialogSubtitle(root, store.get().stats || {}, '');
      ctx.setTeardown(close);

      bindBackupPane(root.querySelector('.pane6[data-p="bk"]'));
    },
  }).catch(oops);
}

function bindBackupPane(root) {
  const download = root.querySelector('#dlbtn');
  download.href = api.backupExportURL();

  const drop = root.querySelector('#drop6');
  if (drop) {
    const file = document.createElement('input');
    file.type = 'file'; file.accept = '.zip,.tar.gz,.tgz'; file.hidden = true;
    root.append(file);
    let importing = false;
    const take = async f => {
      if (!f || importing) return;
      if (f.size > 32 * 1024 * 1024) {
        toast('Choose a backup no larger than 32 MiB.', true);
        return;
      }
      importing = true;
      try {
        if (!await confirmBox({
          title: `Restore from <q>${esc(f.name)}</q>?`,
          body: 'Restores tunnel configurations and restarts the tunnels. This panel keeps its current address and sign-in settings.',
          go: 'Restore', danger: true,
        })) return;
        drop.disabled = true;
        drop.setAttribute('aria-busy', 'true');
        drop.querySelector('b').textContent = 'Restoring backup…';
        await showBackupRestore(await api.backupImport(f));
      } catch (e) { backupError(e); }
      finally {
        importing = false;
        drop.disabled = false;
        drop.removeAttribute('aria-busy');
        drop.querySelector('b').textContent = 'Import a backup';
      }
    };
    drop.addEventListener('click', () => file.click());
    file.addEventListener('change', () => {
      const selected = file.files[0];
      file.value = '';
      take(selected);
    });
    ['dragenter', 'dragover'].forEach(k => drop.addEventListener(k, e => {
      e.preventDefault(); drop.classList.add('over');
    }));
    ['dragleave', 'drop'].forEach(k => drop.addEventListener(k, e => {
      e.preventDefault(); drop.classList.remove('over');
    }));
    drop.addEventListener('drop', e => take(e.dataTransfer.files[0]));
  }

  const ab = root.querySelector('#ab6');
  const bkNote = root.querySelector('#bknote');
  const showAutoBackup = on => {
    ab.classList.toggle('on', on);
    ab.setAttribute('aria-pressed', String(on));
    bkNote.textContent = on
      ? 'Weekly backup is on. Results are filed with the alerts.'
      : 'Weekly backup is off.';
  };
  api.autoBackup().then(st => {
    showAutoBackup(!!st.enabled);
    ab.disabled = false;
  }).catch(() => { bkNote.textContent = 'Could not load weekly backup settings.'; });
  ab.addEventListener('click', async () => {
    const on = !ab.classList.contains('on');
    ab.disabled = true;
    try { await api.setAutoBackup(on); showAutoBackup(on); toast(on ? 'Weekly backups on.' : 'Weekly backups off.'); }
    catch (e) { backupError(e); }
    finally { ab.disabled = false; }
  });

  const box = document.createElement('div');
  box.className = 'bs6';
  root.append(box);
  const kb = n => n > 1048576 ? (n / 1048576).toFixed(1) + ' MB' : Math.max(1, Math.round(n / 1024)) + ' KB';
  const drawSaved = async (note) => {
    let v;
    try { v = await api.backups(); } catch (e) { box.textContent = 'Could not load backups kept on this server.'; return; }
    box.innerHTML = `<div class="lfh"><b>Kept on this server</b><span>${esc(v.dir)}</span>
        <button class="btn6 solid" id="bsnew">Back up now</button></div>
      ${v.files.length ? `<div class="bsl">${v.files.map(f => `<div class="bsr" data-n="${esc(f.name)}">
          <div class="t6"><b>${esc(f.name)}</b><span>${esc(new Date(f.modified * 1000).toLocaleString())} · ${kb(f.size)}</span></div>
          <button class="btn6" data-b="test">Test</button>
          <a class="btn6" href="${esc(api.savedBackupURL(f.name))}">Download</a>
          <button class="btn6 warn" data-b="restore">Restore</button>
          <button class="btn6 ghost6" data-b="delete" title="Delete" aria-label="Delete">${svg('trash')}</button>
          <div class="bsout" hidden></div></div>`).join('')}</div>`
        : '<div class="note6">None yet — the weekly backup and "Back up now" put them here.</div>'}
      <div class="lfh"><b>Off-site copy</b><span>A command run on every new backup. <code>{}</code> is the file — e.g. <code>rclone copy {} remote:backpack/</code>.</span></div>
      <div class="osrow"><input id="oscmd" value="${esc(v.offsite || '')}" placeholder="blank — backups stay on this machine" spellcheck="false">
        <button class="btn6" id="ossave">Save</button><button class="btn6" id="ossend"${v.offsite ? '' : ' disabled'}>Send the newest</button></div>
      ${note ? `<div class="note6">${note}</div>` : ''}
      <div style="height:14px"></div>`;
  };
  drawSaved();
  box.addEventListener('click', async ev => {
    const b = ev.target.closest('button');
    if (!b) return;
    const row = b.closest('.bsr');
    const name = row?.dataset.n;
    try {
      if (b.id === 'bsnew') {
        b.disabled = true;
        const r = await api.backupCreate();
        toast(`Backed up: ${r.created}`);
        return drawSaved();
      }
      if (b.id === 'ossave') {
        await api.setOffsite(box.querySelector('#oscmd').value.trim());
        toast('Saved.');
        return drawSaved();
      }
      if (b.id === 'ossend') {
        b.disabled = true;
        const r = await api.sendOffsite();
        return drawSaved(`Sent ${esc(r.sent)} — the weekly backups go there too.`);
      }
      if (!name) return;
      if (b.dataset.b === 'test') {
        const out = row.querySelector('.bsout');
        out.hidden = false;
        out.innerHTML = 'Checking it like a real restore — nothing is changed…';
        const r = await api.backupTest(name);
        const bits = [`${r.files} files`, `${(r.tunnels || []).length} tunnels${(r.tunnels || []).length ? ': ' + r.tunnels.join(', ') : ''}`];
        if (r.certificates) bits.push(`${r.certificates} certificates`);
        if (r.webui) bits.push('the panel settings');
        if (r.telegram) bits.push('the Telegram bot');
        out.innerHTML = `<b class="${(r.warnings || []).length ? 'wr' : 'ok'}">${(r.warnings || []).length ? 'Would restore, with notes' : 'Would restore cleanly'}</b>
          <span>${esc(bits.join(' · '))}</span>${(r.warnings || []).map(w => `<span class="w">! ${esc(w)}</span>`).join('')}
          ${r.fleetSealed ? '<span class="w">! Managed-server passwords are sealed with this machine\'s fleet key, which is not in the archive — on another machine, restore the key from the menu first.</span>' : ''}`;
        return;
      }
      if (b.dataset.b === 'restore') {
        if (!await confirmBox({
          title: `Restore <q>${esc(name)}</q>?`,
          body: 'Restores tunnel configurations and restarts the tunnels. This panel keeps its current address and sign-in settings.',
          go: 'Restore', danger: true,
        })) return;
        b.disabled = true;
        await showBackupRestore(await api.backupRestoreSaved(name));
        return drawSaved();
      }
      if (b.dataset.b === 'delete') {
        if (!await confirmBox({ title: `Delete <q>${esc(name)}</q>?`, body: 'The archive is removed from this server.', go: 'Delete', danger: true })) return;
        await api.backupDelete(name);
        return drawSaved();
      }
    } catch (e) { backupError(e); b.disabled = false; }
  });
}

/* Undo a change — the per-tunnel half of the same idea.
 * CLI: per-tunnel → Undo a change. */
export function undoView(ctx) {
  const name = ctx.params.name;
  openScreen('maint', {
    pick: '.dlg[data-d="undo"]',
    bind: async (root, close) => {
      const sub = root.querySelector('.dh .ttl small');
      if (sub) sub.textContent = name;

      let changes = [];
      try { changes = (await api.confHistory(name)).changes || []; } catch (e) { return oops(e); }

      const tl = root.querySelector('.tl6');
      if (!changes.length) {
        tl.innerHTML = `<div class="ent6 now"><div class="rail"><i></i><u></u></div>
          <div class="bd6"><div class="card6"><div class="t6"><b>Nothing to go back to</b>
          <span>Nothing has been changed on this tunnel yet, so there is no earlier
          configuration kept.</span></div></div></div></div>`;
        ctx.setTeardown(close);
        return;
      }

      tl.innerHTML = `<div class="ent6 now"><div class="rail"><i></i><u></u></div>
        <div class="bd6"><div class="card6"><div class="t6"><b>Now</b>
        <span>the configuration the tunnel is running on</span></div></div></div></div>` +
        changes.map((c, i) => `
        <div class="ent6" data-e="${i}" data-at="${c.at}">
          <div class="rail"><i></i><u></u></div>
          <div class="bd6">
            <div class="card6"><div class="t6">
              <b>Before ${esc(c.when)}</b>
              <span>${esc(c.note || 'the configuration in place before this')}</span>
            </div><button class="btn6" data-arm="${i}">Restore</button></div>
            <div class="prog6"><i></i></div>
            <div class="cf6"><div class="in6">
              <p>Put back the configuration from <b>${esc(c.when)}</b>? The tunnel restarts on it.
                 If it does not come up within ten seconds it is reverted, exactly like any other
                 change.</p>
              <div class="btns6"><button class="btn6 solid" data-go="${i}">Put it back</button>
                <button class="btn6" data-cancel="${i}">Cancel</button></div>
            </div></div>
          </div></div>`).join('');

      tl.addEventListener('click', async ev => {
        const arm = ev.target.closest('[data-arm]');
        const cancel = ev.target.closest('[data-cancel]');
        const run = ev.target.closest('[data-go]');
        if (arm) {
          const row = tl.querySelector(`.ent6[data-e="${arm.dataset.arm}"]`);
          $$('.ent6.arm', tl).forEach(r => { if (r !== row) r.classList.remove('arm'); });
          row.classList.toggle('arm');
        }
        if (cancel) tl.querySelector(`.ent6[data-e="${cancel.dataset.cancel}"]`).classList.remove('arm');
        if (run) {
          const row = tl.querySelector(`.ent6[data-e="${run.dataset.go}"]`);
          row.classList.remove('arm'); row.classList.add('busy6');
          try {
            await api.confRestore(name, row.dataset.at);
            row.classList.add('done6');
            row.querySelector('span').textContent = 'put back — the tunnel came up on it';
            toast('Restored, and the tunnel came up on it.');
            store.refresh();
          } catch (e) {
            row.classList.add('fail6');
            row.querySelector('span').textContent = e.message;
          }
          row.classList.remove('busy6');
        }
      });
      ctx.setTeardown(close);
    },
  }).catch(oops);
}
