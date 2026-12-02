/* Alerts and health check — screens that were designed together and share
 * one stylesheet.
 *
 * CLI: Manage → Health Check, and the alert history.
 */

import { $$, copyText, esc, flashCopied } from '../lib/dom.js';
import { ago } from '../lib/format.js';
import * as api from '../api.js';
import * as store from '../store.js';
import { openScreen } from '../ui/screen.js';
import { oops, toast } from '../ui/toast.js';
import { svg } from '../lib/icons.js';
import { coreInventory } from '../lib/core-availability.js';

/* ---- alerts -------------------------------------------------------------- */
const clock = d => d.toTimeString().slice(0, 5);

/* Today, Yesterday, or the date — the feed is read by day. */
function dayLabel(d) {
  const start = x => new Date(x.getFullYear(), x.getMonth(), x.getDate()).getTime();
  const days = Math.round((start(new Date()) - start(d)) / 864e5);
  if (days === 0) return 'Today';
  if (days === 1) return 'Yesterday';
  return d.toLocaleDateString(undefined, { weekday: 'short', month: 'short', day: 'numeric' });
}

export function alertsView(ctx) {
  openScreen('monitor', {
    pick: '.dlg.al2',
    bind: async (root, close) => {
      let data;
      try { data = await api.alerts(); } catch (e) { return oops(e); }

      /* The template's own shapes — .ah2/.ai2 for what is firing, .daysep/.ev2
         for the feed — because they carry the insets the dialog was designed
         with. The rows this used to write (.arow/.erow) had two pixels either
         side, so every line sat pressed against the dialog's edge. */
      const active = root.querySelector('.active');
      const list = data.active || [];
      if (active) {
        active.classList.toggle('calm', !list.length);
        active.innerHTML = list.length
          ? `<div class="ah2">Firing now · ${list.length}</div>` +
            list.map(a => `<div class="ai2"><i>${svg('warn')}</i><span>${esc(a)}</span></div>`).join('')
          : `<div class="ai2 ok"><i>${svg('check')}</i><span>Nothing is firing right now</span></div>`;
      }

      /* Newest first. The file keeps them oldest first, and drawing it in that
         order put the last thing that happened at the bottom of a list that
         opens at the top — the current state was the one line you had to
         scroll for. */
      const feed = root.querySelector('.evs');
      if (feed) {
        const evs = (data.events || []).slice().reverse();
        let day = '';
        feed.innerHTML = evs.map(e => {
          const d = new Date(e.time);
          const label = dayLabel(d);
          const sep = label !== day ? `<div class="daysep">${esc(label)}</div>` : '';
          day = label;
          return sep + `<div class="ev2"><span class="tm" title="${esc(d.toLocaleString())}">` +
            /* ago() takes unix seconds and the file holds RFC 3339 — handed
               the string, every line said "NaN d ago". */
            `${esc(clock(d))}<em>${esc(ago(d.getTime() / 1000))}</em></span>` +
            `<span class="ms">${esc(e.message)}</span></div>`;
        }).join('') || `<div class="ev2 none"><span class="ms">No events recorded yet.</span></div>`;
        const body = root.querySelector('.body4');
        if (body) body.scrollTop = 0;
      }
      ctx.setTeardown(close);
    },
  }).catch(oops);
}

// The installed revision belongs to the project's v2.0.0 distribution.
// Keep its immutable release tag for downloads, signatures and update requests.
const pahlaviVersionLabel = version => version === 'r00191506e7c1' ? 'v2.0.0' : version;

/* ---- health check --------------------------------------------------------
   The API orders engine checks first, followed by system and tunnel diagnostics.
   A check with a Fix carries it; one without does not. */
export function healthView(ctx) {
  openScreen('monitor', {
    pick: '.dlg.hc2',
    bind: async (root, close) => {
      /* .body4 is the scrolling area under the header. Falling back to the
         dialog itself would take the header and the close button with it. */
      const body = root.querySelector('.body4');
      if (!body) return;
      /* The whole read-and-render, so "Run again" can do exactly what opening
         the screen does — rather than reopening the screen, which fights the
         dialog's own lifecycle and left it closing itself. */
      const load = async () => {
        body.innerHTML = `<div class="hcrun">Running the checks…</div>`;

        let checks;
        try { checks = await api.health(); } catch (e) { return oops(e); }

        const groups = new Map();
        for (const c of checks) {
          const g = c.Group || c.group || 'System';
          if (!groups.has(g)) groups.set(g, []);
          groups.get(g).push(c);
        }
        /* The server says ok, warn, fail or info (handlers_monitoring.go). This
           read "error" for a failure, which the server never sends: a failed
           check — the engine binary missing, say — was drawn with the green
           dot and the tally said "0 broken". Info is a fact, not a pass. */
        const lvl = c => {
          const l = String(c.Level || c.level || 'ok').toLowerCase();
          return l === 'fail' ? 'error' : l;
        };
        const counts = { ok: 0, warn: 0, error: 0 };
        checks.forEach(c => { counts[lvl(c)] = (counts[lvl(c)] || 0) + 1; });
        const cores = coreInventory(checks);
        const versionLabel = c => {
          const version = c.versionLabel || c.Version || c.version;
          return c.coreUpdateId === 'pahlavi' ? pahlaviVersionLabel(version) : version;
        };
        const repositoryLink = repo => /^[A-Za-z0-9_-]+\/[A-Za-z0-9_.-]+$/.test(repo || '')
          ? ` <a href="https://github.com/${esc(repo)}" target="_blank" rel="noopener noreferrer">${esc(repo)}</a>`
          : '';

        body.innerHTML =
          `<div class="hcsum">
            <span class="hcpill" data-core-total>${cores.total} cores</span>
            <span class="hcpill ok" data-core-installed>${cores.installed} installed</span>
            <span class="hcpill ok">${counts.ok} passed</span>
            <span class="hcpill wr">${counts.warn || 0} to look at</span>
            <span class="hcpill er">${counts.error || 0} broken</span>
          </div>` +
          [...groups].map(([g, list]) => `
            <div class="hcgroup">
              <div class="hcg">${esc(g)}</div>
              ${list.map(c => `
                <div class="hcitem ${lvl(c)}">
                  <span class="hcdot"></span>
                  <div class="hctx">
                    <b>${esc(c.Name || c.name)}</b>
                    ${versionLabel(c) ? `<small class="hcversion">${esc(versionLabel(c))}</small>` : ''}
                    <span>${esc(c.Detail || c.detail || '')}${repositoryLink(c.githubRepository)}</span>
                    ${(c.Fix || c.fix) ? `<i class="hcfix">${esc(c.Fix || c.fix)}</i>` : ''}
                  </div>
                  ${c.coreUpdate ? `<button type="button" class="bt hcupdate" data-core="${esc(c.coreUpdateId || 'xray')}" data-version="${esc(c.version || '')}">Update core</button>` : ''}
                  ${c.coreUpdateId === 'backpack' ? `<div class="hcactions">
                      <a class="bt" href="#/maintenance?from=health">Check update</a>
                      <button type="button" class="bt" data-core="backpack" data-version="${esc(versionLabel(c) || '')}">Update</button>
                    </div>`
                    : c.coreCheckUpdate ? `<button type="button" class="bt hcupdate" data-core="${esc(c.coreUpdateId || 'waterwall')}">Check update</button>` : ''}
                </div>`).join('')}
            </div>`).join('');
        for (const core of ['xray', 'sing-box']) {
          body.querySelector('[data-core="' + core + '"]')?.addEventListener('click', ev => {
            selectableCoreDialog(core, ev.currentTarget.dataset.version, load);
          });
        }
        body.querySelector('[data-core="backpack"]')?.addEventListener('click', ev => {
          backpackUpdateDialog(ev.currentTarget.dataset.version, load);
        });
        for (const core of ['waterwall', 'omni', 'dagger', 'backhaul', 'pengu', 'udp-padder', 'easy-mesh', 'matrix', 'gost-2', 'gost-3', 'pahlavi', 'paqet']) {
          body.querySelector(`[data-core="${core}"]`)?.addEventListener('click', () => releaseCoreDialog(load, core));
        }
        /* The footer counted the preview's own example run. */
        const foot = root.querySelector('.df .note');
        if (foot) {
          const n = checks.length;
          foot.textContent = `${n} check${n === 1 ? '' : 's'} · ` +
            `${counts.warn || 0} warning${counts.warn === 1 ? '' : 's'} · ` +
            `${counts.error || 0} failure${counts.error === 1 ? '' : 's'}`;
        }
      };
      await load();

      /* Diagnose runs on the server; asking again is just asking again. */
      $$('button', root)
        .filter(b2 => /^run again$/i.test((b2.textContent || '').trim()))
        .forEach(b2 => b2.addEventListener('click', () => load()));

      ctx.setTeardown(close);
    },
  }).catch(oops);
}

function backpackUpdateDialog(current, reloadCheck) {
  const dialog = document.createElement('dialog');
  dialog.className = 'dlg core-update';
  dialog.setAttribute('aria-labelledby', 'backpack-update-title');
  dialog.innerHTML = `
    <form>
      <div class="dh">
        <div class="ttl"><strong id="backpack-update-title">Update BackPack</strong></div>
        <button class="x" type="button" aria-label="Close">${svg('close')}</button>
      </div>
      <div class="panes pane">
        <p class="xr-note" data-versions>Installed · ${esc(current || 'Unknown')}</p>
        <p class="xr-status" role="status">Checking for updates…</p>
        <p class="xr-note backpack-update-note" hidden>A restore point is saved before installation. The panel and tunnels restart during the update.</p>
        <pre class="backpack-update-log" aria-label="Update log" tabindex="0" hidden></pre>
        <div class="f backpack-update-command" hidden>
          <label for="backpack-update-kharej">Run on Kharej</label>
          <div class="waterwall-copy">
            <input id="backpack-update-kharej" type="text" readonly value="sudo backpack -update">
            <button class="bt" type="button">Copy</button>
          </div>
          <p class="xr-note">On earlier builds, run <code>sudo backpack</code> and choose <b>Update</b> (8).</p>
        </div>
      </div>
      <div class="df">
        <span class="sp"></span>
        <button type="button" class="bt" data-dismiss>Close</button>
        <button type="button" class="bt" data-check hidden>Check again</button>
        <a class="bt primary" data-signin hidden>Sign in again</a>
        <button type="submit" class="bt primary" hidden>Install update</button>
      </div>
    </form>`;
  const status = dialog.querySelector('[role="status"]');
  const versions = dialog.querySelector('[data-versions]');
  const log = dialog.querySelector('pre');
  const submit = dialog.querySelector('[type="submit"]');
  const recheck = dialog.querySelector('[data-check]');
  const note = dialog.querySelector('.backpack-update-note');
  const command = dialog.querySelector('.backpack-update-command');
  const input = command.querySelector('input');
  const copy = command.querySelector('button');
  copy.addEventListener('click', async () => flashCopied(copy, await copyText(input.value, dialog)));
  const signIn = dialog.querySelector('[data-signin]');
  signIn.href = api.base() + '/login';
  const lifetime = new AbortController();
  const signal = () => AbortSignal.any([lifetime.signal, AbortSignal.timeout(25000)]);
  const showStatus = (message, error = false) => {
    status.textContent = message;
    status.classList.toggle('error', error);
  };
  const showRelease = async () => {
    submit.hidden = recheck.hidden = note.hidden = command.hidden = true;
    showStatus('Checking for updates…');
    try {
      const r = await api.updateCheck(true, signal());
      if (!dialog.open) return;
      versions.textContent = `Installed · ${current || 'Unknown'}${r.tag ? ' · Latest · ' + r.tag : ''}`;
      showStatus(r.summary || 'Release information is unavailable.', !!r.error);
      submit.hidden = note.hidden = !r.available;
      command.hidden = !!r.available || !!r.error || !r.tag;
    } catch (err) {
      if (dialog.open) showStatus(err.message, true);
    } finally {
      recheck.hidden = false;
    }
  };

  const watch = async job => {
    let lastResponse = Date.now();
    while (dialog.open) {
      try {
        job ??= await api.updateStatus(signal());
        lastResponse = Date.now();
        if (job.log?.length) {
          log.textContent = job.log.join('\n');
          log.hidden = false;
          log.scrollTop = log.scrollHeight;
          showStatus(job.log.at(-1));
        }
        if (job.error) throw new Error(job.error);
        if (!job.running) {
          if (!job.log?.length) {
            const r = await api.updateCheck(true, signal());
            if (r.error || r.available) throw new Error(r.summary || 'Could not confirm the installed build.');
            showStatus(r.summary || 'BackPack is up to date.');
          }
          reloadCheck().catch(oops);
          recheck.hidden = false;
          command.hidden = false;
          return;
        }
        job = null;
      } catch (err) {
        if (!dialog.open) return;
        if (err.status === 401) {
          signIn.hidden = false;
          command.hidden = false;
          showStatus('Sign in again to check the installed build.');
          return;
        }
        if (job || (err.status && err.status < 500) || Date.now() - lastResponse > 45000) throw err;
        showStatus(log.hidden ? 'Waiting for update progress…' : 'Waiting for the panel to reconnect…');
      }
      await new Promise(resolve => setTimeout(resolve, 1000));
    }
  };

  const failed = err => {
    if (!dialog.open) return;
    showStatus(err.message, true);
    recheck.hidden = false;
  };
  dialog.querySelector('form').addEventListener('submit', async event => {
    event.preventDefault();
    if (submit.hidden) return;
    submit.hidden = recheck.hidden = note.hidden = true;
    log.hidden = true;
    showStatus('Starting BackPack update…');
    try {
      await api.updateStart();
      if (dialog.open) await watch(null);
    } catch (err) {
      failed(err);
    }
  });
  recheck.addEventListener('click', showRelease);
  for (const button of dialog.querySelectorAll('.dh button, [data-dismiss]')) {
    button.addEventListener('click', () => dialog.close());
  }
  dialog.addEventListener('keydown', event => {
    if (event.key === 'Escape') event.stopPropagation();
  });
  dialog.addEventListener('close', () => {
    lifetime.abort();
    dialog.remove();
  }, { once: true });
  document.body.append(dialog);
  dialog.showModal();
  api.updateStatus(signal()).then(job => {
    if (!dialog.open) return;
    if (job.running) watch(job).catch(failed);
    else showRelease();
  }).catch(() => { if (dialog.open) showRelease(); });
}

function selectableCoreDialog(core, current, reload) {
  const { name, example, releases, coreStatus, update } = {
    xray: {
      name: 'Xray', example: '26.7.28',
      releases: api.xrayReleases, coreStatus: api.xrayCoreStatus, update: api.xrayCoreUpdate,
    },
    'sing-box': {
      name: 'sing-box', example: '1.14.2',
      releases: api.singBoxReleases, coreStatus: api.singBoxCoreStatus, update: api.singBoxCoreUpdate,
    },
  }[core];
  const dialog = document.createElement('dialog');
  dialog.className = 'dlg xray-core core-update';
  dialog.setAttribute('aria-labelledby', 'xray-core-title');
  dialog.innerHTML = `
    <form>
      <div class="dh">
        <div class="ttl">
          <strong id="xray-core-title">Update ${name} core</strong>
          <small>${current ? `Installed on this server · ${esc(current)}` : 'Installed version unavailable'}</small>
        </div>
        <button class="x" type="button" aria-label="Close">${svg('close')}</button>
      </div>
      <div class="panes pane">
        <div class="f">
          <label for="xray-release">Latest releases</label>
          <select id="xray-release" class="sel" disabled aria-describedby="xray-release-note">
            <option value="">Select a version</option>
          </select>
          <div class="hint" id="xray-release-note" aria-live="polite">Loading official releases…</div>
        </div>
        <div class="f">
          <label for="xray-custom">Custom version</label>
          <input id="xray-custom" type="text" placeholder="e.g. ${example}" maxlength="64"
            spellcheck="false" autocomplete="off" aria-describedby="xray-custom-note">
          <div class="hint" id="xray-custom-note">A custom version takes priority over the selected release.</div>
        </div>
        <p class="xr-note">Running tunnels will use the new core the next time they start.</p>
        <p class="xr-status" role="status" aria-live="polite"></p>
        <div class="f waterwall-command" hidden>
          <label for="selectable-core-kharej">Run on Kharej</label>
          <div class="waterwall-copy">
            <input id="selectable-core-kharej" type="text" readonly>
            <button class="bt" type="button">Copy</button>
          </div>
        </div>
      </div>
      <div class="df">
        <span class="sp"></span>
        <button type="button" class="bt xr-dismiss">Cancel</button>
        <button type="submit" class="bt primary" disabled>Update core</button>
      </div>
    </form>`;

  const select = dialog.querySelector('select');
  const custom = dialog.querySelector('#xray-custom');
  const command = dialog.querySelector('.waterwall-command');
  const commandInput = command.querySelector('input');
  const copy = command.querySelector('button');
  const submit = dialog.querySelector('[type="submit"]');
  const dismiss = dialog.querySelector('.xr-dismiss');
  const status = dialog.querySelector('.xr-status');
  const releaseNote = dialog.querySelector('#xray-release-note');
  let running = false;
  let loaded = false;
  const chosen = () => custom.value.trim() || select.value;
  const controls = () => {
    select.disabled = running || !loaded;
    custom.disabled = running;
    submit.disabled = running || !chosen();
    dismiss.textContent = running || !command.hidden ? 'Close' : 'Cancel';
  };
  const showStatus = (message, error = false) => {
    status.textContent = message;
    status.classList.toggle('error', error);
  };
  const watch = async job => {
    while (dialog.open && job.running) {
      showStatus(job.step || `Preparing ${job.target}…`);
      await new Promise(resolve => setTimeout(resolve, 1000));
      if (!dialog.open) return;
      job = await coreStatus(job.id);
    }
    if (!dialog.open) return;
    if (!job.succeeded) throw new Error(job.error || ('The ' + name + ' update was interrupted.'));
    if (job.command) {
      commandInput.value = job.command;
      command.hidden = false;
      showStatus(name + ' ' + job.target + ' installed');
    } else {
      dialog.close();
    }
    toast(name + ' ' + job.target + ' installed');
    await reload();
  };
  const run = async start => {
    running = true;
    controls();
    try {
      const job = await start();
      if (job && dialog.open) await watch(job);
    } catch (e) {
      showStatus(e.message, true);
    } finally {
      running = false;
      controls();
    }
  };
  select.addEventListener('change', controls);
  custom.addEventListener('input', controls);
  dialog.querySelector('form').addEventListener('submit', event => {
    event.preventDefault();
    const version = chosen();
    if (running || !version) return;
    showStatus(`Starting update to ${version}…`);
    command.hidden = true;
    run(() => update(version));
  });
  copy.addEventListener('click', async () => {
    if (await copyText(commandInput.value, dialog)) flashCopied(copy);
  });
  dismiss.addEventListener('click', () => dialog.close());
  dialog.querySelector('.dh button').addEventListener('click', () => dialog.close());
  dialog.addEventListener('keydown', event => {
    if (event.key === 'Escape') event.stopPropagation();
  });
  dialog.addEventListener('close', () => dialog.remove(), { once: true });
  document.body.append(dialog);
  dialog.showModal();
  run(() => coreStatus());
  releases().then(releases => {
    for (const release of releases) {
      select.add(new Option(release.tag + (release.prerelease ? ' (pre-release)' : ''), release.tag));
    }
    loaded = releases.length > 0;
    releaseNote.textContent = loaded ? '' : 'No releases for this server.';
    controls();
  }).catch(e => {
    releaseNote.textContent = 'Could not load releases. You can enter a version manually.';
    releaseNote.title = e.message;
  });
}

function releaseCoreDialog(reload, core) {
  const gostDialog = major => {
    const id = 'gost-' + major;
    return {
      name: 'GOST ' + major, source: 'Alfred-1313/GOST-' + major, platform: 'Linux amd64 / arm64',
      restartNote: 'GOST tunnels use this release the next time they start.',
      releases: () => api.gostUpdateCheck(id),
      coreStatus: job => api.gostCoreStatus(id, job),
      update: version => api.gostCoreUpdate(id, version),
    };
  };
  const { name, source, restartNote, platform = 'Linux amd64', releases, coreStatus, update, versionLabel = version => version } = {
    'gost-2': gostDialog(2),
    'gost-3': gostDialog(3),
    waterwall: {
      name: 'WaterWall', source: 'Alfred-1313/WaterWall',
      restartNote: 'Running WaterWall tunnels use the updated core the next time they start.',
      releases: api.waterWallUpdateCheck, coreStatus: api.waterWallCoreStatus, update: api.waterWallCoreUpdate,
    },
    omni: {
      name: 'OmniTunnel', source: 'Alfred-1313/OmniTunnel',
      restartNote: 'New OmniTunnel tunnels use this release. Existing services keep the release they were created with.',
      releases: api.omniUpdateCheck, coreStatus: api.omniCoreStatus, update: api.omniCoreUpdate,
    },
    backhaul: {
      name: 'Backhaul', source: 'Alfred-1313/Backhaul',
      restartNote: 'Backhaul tunnels use this release the next time they start.',
      releases: api.backhaulUpdateCheck, coreStatus: api.backhaulCoreStatus, update: api.backhaulCoreUpdate,
    },
    matrix: {
      name: 'Matrix (Tinc)', source: 'Alfred-1313/Matrix-Network',
      restartNote: 'Matrix tunnels use this release the next time they start.',
      releases: api.matrixUpdateCheck, coreStatus: api.matrixCoreStatus, update: api.matrixCoreUpdate,
    },
    'easy-mesh': {
      name: 'Easy-Mesh v2', source: 'Alfred-1313/Easy-Mesh', platform: 'Linux amd64 / arm64',
      restartNote: 'Easy-Mesh tunnels use this release the next time they start.',
      releases: api.easyMeshUpdateCheck, coreStatus: api.easyMeshCoreStatus, update: api.easyMeshCoreUpdate,
    },
    'udp-padder': {
      name: 'UDP Padder', source: 'Alfred-1313/UDP-Padder',
      restartNote: 'UDP Padder tunnels use this release the next time they start.',
      releases: api.udpPadderUpdateCheck, coreStatus: api.udpPadderCoreStatus, update: api.udpPadderCoreUpdate,
    },
    paqet: {name: 'Paqet', source: 'Alfred-1313/Paqet-Tunnel-Manager', restartNote: 'Paqet tunnels use this release the next time they start.', releases: api.paqetUpdateCheck, coreStatus: api.paqetCoreStatus, update: api.paqetCoreUpdate},
    pahlavi: {versionLabel: pahlaviVersionLabel, name: 'Pahlavi', source: 'Alfred-1313/Pahlavi-tunnel', restartNote: 'Pahlavi tunnels use this release the next time they start.', releases: api.pahlaviUpdateCheck, coreStatus: api.pahlaviCoreStatus, update: api.pahlaviCoreUpdate},
    pengu: {
      name: 'PenguTunnel', source: 'Alfred-1313/PenguTunnel',
      restartNote: 'PenguTunnel tunnels use this release the next time they start.',
      releases: api.penguUpdateCheck, coreStatus: api.penguCoreStatus, update: api.penguCoreUpdate,
    },
    dagger: {
      name: 'DaggerConnect Free', source: 'Alfred-1313/DaggerConnect',
      restartNote: 'DaggerConnect Free tunnels use this release the next time they start.',
      releases: api.daggerUpdateCheck, coreStatus: api.daggerCoreStatus, update: api.daggerCoreUpdate,
    },
  }[core];
  const dialog = document.createElement('dialog');
  dialog.className = 'dlg waterwall-core core-update';
  dialog.setAttribute('aria-labelledby', 'waterwall-core-title');
  dialog.innerHTML = `
    <form>
      <div class="dh">
        <div class="ttl"><strong id="waterwall-core-title">${name} core update</strong></div>
        <button class="x" type="button" aria-label="Close dialog">${svg('close')}</button>
      </div>
      <div class="panes pane">
        <p class="xr-note waterwall-versions" hidden></p>
        <p class="xr-status" role="status">Checking ${source} releases…</p>
        <p class="xr-note waterwall-restart" hidden>${restartNote}</p>
        <div class="f waterwall-command" hidden>
          <label for="waterwall-kharej-update">Run on Kharej · ${platform}</label>
          <div class="waterwall-copy">
            <input id="waterwall-kharej-update" type="text" readonly>
            <button class="bt" type="button">Copy</button>
          </div>
        </div>
      </div>
      <div class="df">
        <span class="sp"></span>
        <button class="bt waterwall-dismiss" type="button">Close</button>
        <button class="bt primary" type="submit" hidden>Update core</button>
      </div>
    </form>`;

  const versions = dialog.querySelector('.waterwall-versions');
  const status = dialog.querySelector('.xr-status');
  const restart = dialog.querySelector('.waterwall-restart');
  const command = dialog.querySelector('.waterwall-command');
  const input = command.querySelector('input');
  const submit = dialog.querySelector('[type="submit"]');
  const dismiss = dialog.querySelector('.waterwall-dismiss');
  let confirmedVersion = '';

  function showStatus(message, error = false) {
    status.textContent = message;
    status.classList.toggle('error', error);
  }

  function showCommand(value) {
    input.value = value;
    command.hidden = !value;
  }

  async function watch(job) {
    submit.hidden = true;
    dismiss.textContent = 'Close';
    while (dialog.open && job.running) {
      showStatus(job.step || `Preparing ${name} ${versionLabel(job.target)}…`);
      await new Promise(resolve => setTimeout(resolve, 1000));
      if (!dialog.open) return;
      job = await coreStatus(job.id);
    }
    if (!dialog.open) return;
    if (!job.succeeded) throw new Error(job.error || `The ${name} update was interrupted.`);
    versions.textContent = `Installed on Iran · ${versionLabel(job.target)}`;
    versions.hidden = restart.hidden = false;
    showStatus(`${name} ${versionLabel(job.target)} installed on Iran.`);
    showCommand(job.command);
    reload().catch(oops);
  }

  async function check() {
    try {
      const job = await coreStatus();
      if (!dialog.open) return;
      if (job) {
        await watch(job);
        return;
      }
      const result = await releases();
      if (!dialog.open) return;
      versions.textContent = `Installed on Iran · ${versionLabel(result.installed) || 'Missing'} · Latest · ${versionLabel(result.latest)}`;
      versions.hidden = false;
      if (result.installed === result.latest && !result.needsInstall) {
        showStatus(`${name} is up to date.`);
        showCommand(result.command);
        return;
      }
      confirmedVersion = result.latest;
      submit.textContent = result.needsInstall ? 'Install core' : 'Update core';
      showStatus(`Install ${result.asset} for ${versionLabel(result.latest)} on Iran?`);
      restart.hidden = submit.hidden = false;
      dismiss.textContent = 'Cancel';
    } catch (e) {
      showStatus(e.message, true);
    }
  }

  dialog.querySelector('form').addEventListener('submit', async event => {
    event.preventDefault();
    if (!confirmedVersion || submit.disabled || submit.hidden) return;
    submit.disabled = true;
    showStatus(`Starting update to ${versionLabel(confirmedVersion)}…`);
    try {
      await watch(await update(confirmedVersion));
    } catch (e) {
      showStatus(e.message, true);
      submit.hidden = false;
      dismiss.textContent = 'Cancel';
    } finally {
      submit.disabled = false;
    }
  });
  const copy = command.querySelector('button');
  copy.addEventListener('click', async () => {
    const copied = await copyText(input.value, dialog);
    flashCopied(copy, copied);
    if (copied) {
      copy.focus({ preventScroll: true });
    } else {
      input.focus();
      input.select();
    }
  });
  dismiss.addEventListener('click', () => dialog.close());
  dialog.querySelector('.dh button').addEventListener('click', () => dialog.close());
  dialog.addEventListener('keydown', event => {
    if (event.key === 'Escape') event.stopPropagation();
  });
  dialog.addEventListener('close', () => dialog.remove(), { once: true });
  document.body.append(dialog);
  dialog.showModal();
  check();
}
