import * as api from '../api.js';
import { esc } from '../lib/dom.js';
import { bytes } from '../lib/format.js';

// Jobs stay on the server when this screen closes. Reopening resumes polling.
export function bindCoreDownloads(root, reload) {
  let job = null;
  let timer;
  let stopped = false;
  let submitting = false;
  let cancelling = false;
  let revision = 0;
  let error = '';
  const terminal = new Set(['installed', 'present', 'failed']);
  const labels = { queued: 'Queued', installing: 'Installing', installed: 'Installed', present: 'Already installed', failed: 'Failed', stopped: 'Stopped' };

  function render() {
    const button = root.querySelector('[data-core-download-all]');
    const panel = root.querySelector('[data-core-download-progress]');
    if (!button || !panel) return;
    const running = job?.state === 'running';
    const missing = root.querySelectorAll('[data-core][data-installed="false"]').length;
    button.disabled = submitting || running || !missing;
    button.textContent = submitting || running ? 'Downloading…' : 'Download all';
    button.title = missing ? `Download ${missing} missing core${missing === 1 ? '' : 's'}` : 'All supported cores are installed';
    for (const individual of root.querySelectorAll('[data-core]')) individual.disabled = running || submitting;
    panel.hidden = !job && !error;
    if (panel.hidden) return;
    const items = job?.result?.items || [];
    const finished = items.filter(item => terminal.has(item.state)).length;
    const installed = items.filter(item => item.state === 'installed').length;
    const active = items.find(item => item.state === 'installing');
    const failed = job?.state === 'failed';
    const done = job && !running;
    const title = cancelling && running ? 'Stopping…' : running ? 'Downloading cores'
      : failed ? 'Finished with errors' : job?.state === 'cancelled' ? 'Stopped'
        : job ? items.length ? 'Completed' : 'All cores are installed' : 'Could not start download';
    const complete = job?.state === 'succeeded';
    const download = job?.download?.asset ? job.download : null;
    const percent = download?.total > 0 ? Math.min(100, Math.floor(download.received / download.total * 100)) : null;
    const stopFocused = document.activeElement?.matches('[data-core-download-stop]') && panel.contains(document.activeElement);
    const listScroll = panel.querySelector('.hcdownload-items')?.scrollTop || 0;
    panel.classList.toggle('error', failed || !!error);
    panel.innerHTML = `
      <div class="core-download-caption"><b>${esc(title)}</b>
        ${running ? `<button class="bt" type="button" data-core-download-stop ${cancelling ? 'disabled' : ''}>Stop</button>` : ''}
      </div>
      <div class="hcdownload-tally">${items.length ? `${finished} / ${items.length} cores processed · ${installed} installed` : complete ? 'No downloads needed' : running ? 'Checking installed cores…' : ''}</div>
      <progress aria-label="Overall core installation progress" max="${items.length || 1}"
        ${items.length || complete ? `value="${complete ? items.length || 1 : finished}"` : ''}></progress>
      ${running && active ? `<div class="core-download-caption"><span>${esc(active.name)}</span><span>${percent === null ? '' : percent + '%'}</span></div>
        <progress aria-label="Current core download progress" max="100" ${percent === null ? '' : `value="${percent}"`}></progress>
        <small>${download ? `${esc(download.asset)} · ${esc(bytes(download.received))}${download.total > 0 ? ' / ' + esc(bytes(download.total)) : ''}` : esc(job.step || 'Preparing installation…')}</small>` : ''}
      ${error || failed && !items.some(item => item.error) ? `<p class="hcdownload-error" role="alert">${esc(error || job.err || 'Core installation failed.')}</p>` : ''}
      ${items.length ? `<ul class="hcdownload-items">${items.map(item => `<li data-state="${esc(item.state)}">
        <span>${esc(item.name)}</span><b>${esc(done && item.state === 'queued' ? 'Not started' : labels[item.state] || item.state)}</b>
        ${item.error ? `<small>${esc(item.error)}</small>` : ''}</li>`).join('')}</ul>` : ''}`;
    const list = panel.querySelector('.hcdownload-items');
    if (list) list.scrollTop = listScroll;
    if (stopFocused) panel.querySelector('[data-core-download-stop]')?.focus({preventScroll: true});
  }

  function schedule() {
    clearTimeout(timer);
    if (!stopped && root.isConnected && job?.state === 'running') timer = setTimeout(poll, 900);
  }

  async function poll() {
    const wasRunning = job?.state === 'running';
    const requestedRevision = revision;
    try {
      const current = await api.coreDownloads(job?.id);
      if (stopped || requestedRevision !== revision) return;
      job = current;
      error = '';
      if (wasRunning && job?.state !== 'running' && !stopped) {
        cancelling = false;
        await reload();
      }
    } catch (failure) {
      if (stopped || requestedRevision !== revision) return;
      error = failure.message;
    }
    if (stopped) return;
    render();
    schedule();
  }

  async function click(event) {
    const start = event.target.closest('[data-core-download-all]');
    const stop = event.target.closest('[data-core-download-stop]');
    if ((!start && !stop) || submitting || cancelling) return;
    if (stop) {
      cancelling = true;
      render();
      try { await api.stopCoreDownloads(job.id); }
      catch (failure) { error = failure.message; cancelling = false; render(); }
      return;
    }
    if (start.disabled) return;
    revision++;
    clearTimeout(timer);
    submitting = true;
    error = '';
    render();
    try {
      job = await api.startCoreDownloads();
    } catch (failure) {
      error = failure.message;
      if (failure.status === 409) {
        const current = await api.coreDownloads().catch(() => null);
        if (current?.state === 'running') { job = current; error = ''; }
      }
    } finally {
      submitting = false;
      if (!stopped) { render(); schedule(); }
    }
  }

  root.addEventListener('click', click);
  render();
  if (root.querySelector('[data-core-download-all]')) poll();
  return { render, close() { stopped = true; clearTimeout(timer); root.removeEventListener('click', click); } };
}
