/* Alerts and health check — screens that were designed together and share
 * one stylesheet.
 *
 * CLI: Manage → Health Check, and the alert history.
 */

import { $$, copyText, esc, flashCopied } from '../lib/dom.js';
import { ago, bytes } from '../lib/format.js';
import * as api from '../api.js';
import * as store from '../store.js';
import { openScreen } from '../ui/screen.js';
import { oops, toast } from '../ui/toast.js';
import { svg } from '../lib/icons.js';
import { coreInstalled, coreInventory } from '../lib/core-availability.js';
import { bindCoreDownloads } from '../ui/core-downloads.js';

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
const daggerVersionLabel = version => (version || '').replace(/-free$/, '');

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
      let downloads;
      ctx.setTeardown(() => { downloads?.close(); close(); });
      /* The whole read-and-render, so "Run again" can do exactly what opening
         the screen does — rather than reopening the screen, which fights the
         dialog's own lifecycle and left it closing itself. */
      const load = async (preserveScroll = false) => {
        if (!root.isConnected) return;
        const scroll = preserveScroll ? body.scrollTop : 0;
        if (!preserveScroll) body.innerHTML = `<div class="hcrun">Running the checks…</div>`;

        let checks;
        try { checks = await api.health(); }
        catch (e) {
          if (!root.isConnected) return;
          if (!preserveScroll) body.textContent = 'Checks unavailable. Select Run again to retry.';
          return oops(e);
        }
        if (!root.isConnected) return;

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
          if ((c.Name || c.name) === 'DaggerConnect') return daggerVersionLabel(version);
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
            ${checks.some(c => c.coreUpdateId && c.coreUpdateId !== 'backpack') ? '<button class="bt hcdownload hcdownloadall" type="button" data-core-download-all>Download all</button>' : ''}
          </div><section class="hcbatch core-download-progress" data-core-download-progress aria-live="polite" hidden></section>` +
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
                  ${c.coreUpdateId === 'backpack' ? `<a class="bt hcupdate" href="#/maintenance?from=health">Check update</a>`
                    : (c.coreUpdate || c.coreCheckUpdate) && c.coreUpdateId ? `<button type="button"
                        class="bt hcupdate ${coreInstalled(c) ? '' : 'hcdownload'}"
                        data-core="${esc(c.coreUpdateId)}" data-version="${esc(c.version || '')}"
                        data-installed="${coreInstalled(c)}">${coreInstalled(c) ? 'Check update' : 'Download'}</button>` : ''}
                </div>`).join('')}
            </div>`).join('');
        body.scrollTop = scroll;
        downloads?.render();
        for (const button of body.querySelectorAll('[data-core]')) {
          button.addEventListener('click', () => coreDialog(button.dataset.core, {
            version: button.dataset.version, installed: button.dataset.installed === 'true',
          }, () => load(true)));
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
      if (!root.isConnected) return;
      downloads = bindCoreDownloads(root, () => load(true));

      /* Diagnose runs on the server; asking again is just asking again. */
      $$('button', root)
        .filter(b2 => /^run again$/i.test((b2.textContent || '').trim()))
        .forEach(b2 => b2.addEventListener('click', () => load()));

    },
  }).catch(oops);
}

function coreDialogConfig(core) {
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
  return {
    xray: {
      name: 'Xray', source: 'XTLS/Xray-core', example: '26.7.28',
      releases: api.xrayReleases, coreStatus: api.xrayCoreStatus, update: api.xrayCoreUpdate,
    },
    'sing-box': {
      name: 'sing-box', source: 'SagerNet/sing-box', example: '1.14.2', platform: 'Linux amd64 / arm64',
      releases: api.singBoxReleases, coreStatus: api.singBoxCoreStatus, update: api.singBoxCoreUpdate,
    },
    naive: {
      name: 'NaiveProxy', source: 'klzgrad/naiveproxy', pinned: true,
      restartNote: 'This BackPack build uses a pinned NaiveProxy release.',
      releases: api.naiveUpdateCheck, coreStatus: api.naiveCoreStatus, update: api.naiveCoreUpdate,
    },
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
    udp2raw: {name: "udp2raw", source: "Alfred-1313/udp2raw", restartNote: "udp2raw uses this release the next time the tunnel starts.", releases: api.udp2rawUpdateCheck, coreStatus: api.udp2rawCoreStatus, update: api.udp2rawCoreUpdate},
    vortexl2: {name: 'VortexL2', source: 'iliya-Developer/VortexL2', platform: 'Linux', pinned: true,
      restartNote: 'New L2TPv3 tunnels use the verified VortexL2 release.',
      releases: api.vortexL2UpdateCheck, coreStatus: api.vortexL2CoreStatus, update: api.vortexL2CoreUpdate},
    gretap: {name: 'Gretap', source: 'Alfred-1313/Gretap', platform: 'Linux', pinned: true,
      restartNote: 'New GRETAP tunnels use the verified Gretap release.',
      releases: api.gretapUpdateCheck, coreStatus: api.gretapCoreStatus, update: api.gretapCoreUpdate},
    eztunnel: {name: 'EZTunnel', source: 'Alfred-1313/EZTunnel', restartNote: 'EZTunnel uses this release the next time the tunnel starts.', releases: api.ezTunnelUpdateCheck, coreStatus: api.ezTunnelCoreStatus, update: api.ezTunnelCoreUpdate},
    wattunnel: {name: 'WatTunnel', source: 'Alfred-1313/WatTunnel', restartNote: 'WatTunnel uses this release the next time the tunnel starts.', releases: api.watTunnelUpdateCheck, coreStatus: api.watTunnelCoreStatus, update: api.watTunnelCoreUpdate},
    ctunnel: {name: 'C-Tunnel', source: 'Alfred-1313/C-Tunnel', restartNote: 'C-Tunnel uses this release the next time the tunnel starts.', releases: api.cTunnelUpdateCheck, coreStatus: api.cTunnelCoreStatus, update: api.cTunnelCoreUpdate},
    cptunnel: {name: 'CP-Tunnel', source: 'Alfred-1313/CP-Tunnel', restartNote: 'CP-Tunnel uses this release the next time the tunnel starts.', releases: api.cpTunnelUpdateCheck, coreStatus: api.cpTunnelCoreStatus, update: api.cpTunnelCoreUpdate},
    pahlavi: {versionLabel: pahlaviVersionLabel, name: 'Pahlavi', source: 'Alfred-1313/Pahlavi-tunnel', restartNote: 'Pahlavi tunnels use this release the next time they start.', releases: api.pahlaviUpdateCheck, coreStatus: api.pahlaviCoreStatus, update: api.pahlaviCoreUpdate},
    pengu: {
      name: 'PenguTunnel', source: 'Alfred-1313/PenguTunnel',
      restartNote: 'PenguTunnel tunnels use this release the next time they start.',
      releases: api.penguUpdateCheck, coreStatus: api.penguCoreStatus, update: api.penguCoreUpdate,
    },
    dagger: {
      name: 'DaggerConnect', source: 'Alfred-1313/DaggerConnect', versionLabel: daggerVersionLabel,
      restartNote: 'DaggerConnect tunnels use this release the next time they start.',
      releases: api.daggerUpdateCheck, coreStatus: api.daggerCoreStatus, update: api.daggerCoreUpdate,
    },
  }[core];
}

function coreDialog(core, inventory, reload) {
  const config = coreDialogConfig(core);
  if (!config) return;
  const { name, source, restartNote, platform = 'Linux amd64', releases, coreStatus, update,
    example, pinned, versionLabel = version => version } = config;
  const dialog = document.createElement('dialog');
  dialog.className = 'dlg core-update';
  dialog.setAttribute('aria-labelledby', 'core-update-title');
  dialog.innerHTML = `
    <form>
      <div class="dh">
        <div class="ttl">
          <strong id="core-update-title">${esc(name)}</strong>
          <small>${esc(source)}</small>
        </div>
        <button class="x" type="button" aria-label="Close dialog">${svg('close')}</button>
      </div>
      <div class="panes pane core-update-body">
        <div class="core-release-versions">
          <div><span>Installed on Iran</span><b data-installed-version></b></div>
          <div><span>${pinned ? 'Supported release' : 'Latest release'}</span><b data-latest-version></b></div>
        </div>
        <fieldset class="core-release-picker" disabled hidden>
          <div class="core-release-choice" role="group" aria-label="Release selection">
            <button class="bt" type="button" aria-pressed="true">Latest</button>
            <button class="bt" type="button" aria-pressed="false">Choose version</button>
          </div>
          <div class="f core-release-other" hidden>
            <label for="core-release-select">Available releases</label>
            <select id="core-release-select" class="sel"></select>
            <p class="xr-note core-release-note"></p>
            ${example ? `<label for="core-release-custom">Custom version</label>
              <input id="core-release-custom" type="text" placeholder="${esc(example)}" autocomplete="off">` : ''}
          </div>
        </fieldset>
        <div class="core-download-progress" hidden>
          <div class="core-download-caption"><span></span><b></b></div>
          <progress max="100" aria-label="Core download progress"></progress>
          <small></small>
        </div>
        <p class="xr-status" role="status"></p>
        ${restartNote ? `<p class="xr-note">${esc(restartNote)}</p>` : ''}
        <div class="f core-peer" hidden>
          <label for="core-update-peer">Run on Kharej · ${esc(platform)}</label>
          <div class="core-peer-copy">
            <input id="core-update-peer" type="text" readonly>
            <button class="bt" type="button">Copy</button>
          </div>
        </div>
      </div>
      <div class="df">
        <span class="sp"></span>
        <button class="bt core-dismiss" type="button">Close</button>
        <button class="bt primary" type="submit" hidden></button>
      </div>
    </form>`;

  const installed = dialog.querySelector('[data-installed-version]');
  const latest = dialog.querySelector('[data-latest-version]');
  const picker = dialog.querySelector('.core-release-picker');
  const [latestButton, chooseButton] = picker.querySelectorAll('button');
  const other = dialog.querySelector('.core-release-other');
  const select = other.querySelector('select');
  const custom = other.querySelector('input');
  const note = other.querySelector('.core-release-note');
  const progress = dialog.querySelector('.core-download-progress');
  const bar = progress.querySelector('progress');
  const file = progress.querySelector('span');
  const percent = progress.querySelector('b');
  const amount = progress.querySelector('small');
  const status = dialog.querySelector('.xr-status');
  const peer = dialog.querySelector('.core-peer');
  const input = peer.querySelector('input');
  const copy = peer.querySelector('button');
  const submit = dialog.querySelector('[type="submit"]');
  let state = { installed: inventory.version, latest: '' };
  let hasCore = inventory.installed;
  let ready = false;
  let busy = false;
  let selecting = false;

  function showStatus(message, error = false) {
    status.textContent = message;
    status.classList.toggle('error', error);
  }

  function showCommand(command) {
    input.value = command || '';
    peer.hidden = !command;
  }

  const chosen = () => selecting ? custom?.value.trim() || select.value : state.latest;
  const normalize = version => example && version ? version.replace(/^v?/, 'v') : version;
  const needsInstall = () => chosen() && (!hasCore || state.needsInstall || normalize(chosen()) !== state.installed);

  function render() {
    installed.textContent = versionLabel(state.installed) || (hasCore ? 'Version unavailable' : 'Missing');
    latest.textContent = versionLabel(state.latest) || '—';
    picker.hidden = !ready || !!pinned;
    picker.disabled = busy;
    latestButton.setAttribute('aria-pressed', String(!selecting));
    chooseButton.setAttribute('aria-pressed', String(selecting));
    other.hidden = !selecting;
    submit.hidden = !ready || busy || !needsInstall();
    submit.textContent = !hasCore ? 'Download' : state.needsInstall && chosen() === state.installed ? 'Install core'
      : chosen() === state.latest ? 'Update core' : 'Install version';
  }

  function choose(otherRelease) {
    selecting = otherRelease;
    progress.hidden = true;
    showStatus(!needsInstall() && chosen() ? `${name} is up to date.` : '');
    showCommand(!needsInstall() && chosen() === state.installed ? state.command : '');
    render();
  }

  function showDownload(download, complete = false) {
    progress.hidden = false;
    const received = download?.received || 0;
    const total = download?.total || 0;
    if (complete || total > 0) {
      bar.value = complete ? 100 : Math.min(100, received / total * 100);
      percent.textContent = `${Math.floor(bar.value)}%`;
    } else {
      bar.removeAttribute('value');
      percent.textContent = '';
    }
    file.textContent = complete ? 'Installed' : download?.asset || 'Preparing installation';
    amount.textContent = download ? bytes(received) + (total > 0 ? ' / ' + bytes(total) : '') : '';
  }

  async function watch(job) {
    while (job.running) {
      if (dialog.open) {
        showDownload(job.download);
        showStatus(job.download ? 'Downloading release' : job.step || 'Preparing release…');
      }
      await new Promise(resolve => setTimeout(resolve, 850));
      job = await coreStatus(job.id);
    }
    if (!job.succeeded) throw new Error(job.error || `The ${name} installation was interrupted.`);
    state = { ...state, installed: job.target, needsInstall: false, command: job.command };
    hasCore = true;
    showDownload(null, true);
    showStatus(`${name} ${versionLabel(job.target)} installed on Iran.`);
    showCommand(job.command);
    await reload();
  }

  async function run(task) {
    busy = true;
    render();
    try {
      await task();
    } catch (e) {
      progress.hidden = true;
      if (dialog.open) showStatus(e.message.trim(), true);
    } finally {
      busy = false;
      render();
    }
  }

  async function fetchVersions() {
    showStatus('Checking releases…');
    let result;
    try {
      result = await releases();
    } catch (e) {
      if (!example) throw e;
      result = { latest: '', versions: [], versionsUnavailable: true };
    }
    if (Array.isArray(result)) {
      const stable = result.find(release => !release.prerelease);
      result = { latest: stable?.tag || '', versions: result };
    }
    state = { ...state, ...result };
    hasCore ||= !!state.installed;
    const versions = new Map();
    if (state.latest) versions.set(state.latest, state.latest);
    for (const release of state.versions || []) {
      const tag = typeof release === 'string' ? release : release.tag;
      versions.set(tag, versionLabel(tag) + (release.prerelease ? ' (pre-release)' : ''));
    }
    for (const [tag, label] of versions) select.add(new Option(label, tag));
    select.disabled = !versions.size;
    note.textContent = state.versionsUnavailable
      ? (example ? 'Release list unavailable. Enter a custom version.' : 'Could not load other releases from GitHub.')
      : example ? 'A custom version overrides the selection.' : '';
    ready = !!state.latest || !!versions.size || !!example;
    choose(!state.latest);
    if (!ready) showStatus('No compatible releases found.', true);
  }

  latestButton.addEventListener('click', () => choose(false));
  chooseButton.addEventListener('click', () => choose(true));
  select.addEventListener('change', () => choose(true));
  custom?.addEventListener('input', () => choose(true));
  dialog.querySelector('form').addEventListener('submit', event => {
    event.preventDefault();
    if (busy || !ready || !needsInstall()) return;
    const version = chosen();
    showCommand('');
    showDownload();
    showStatus(`Preparing ${versionLabel(version)}…`);
    run(async () => {
      let job;
      try {
        job = await update(version);
      } catch (e) {
        if (e.status !== 409) throw e;
        job = await coreStatus();
        if (!job) throw e;
      }
      await watch(job);
    });
  });
  copy.addEventListener('click', async () => {
    const copied = await copyText(input.value, dialog);
    flashCopied(copy, copied);
    if (!copied) {
      input.focus();
      input.select();
    }
  });
  dialog.querySelectorAll('.dh button, .core-dismiss').forEach(button =>
    button.addEventListener('click', () => dialog.close()));
  dialog.addEventListener('keydown', event => {
    if (event.key === 'Escape') event.stopPropagation();
  });
  dialog.addEventListener('close', () => dialog.remove(), { once: true });
  document.body.append(dialog);
  dialog.showModal();
  run(async () => {
    showStatus('Checking installation status…');
    const job = await coreStatus();
    if (job) await watch(job);
    else await fetchVersions();
  });
}
