import { base } from '../api.js';
import { confirmBox } from './confirm.js';
import { oops, toast } from './toast.js';

export function showBackupRestore(result) {
  const warnings = result.warnings || [];
  const details = [`${result.files} files restored · ${result.started} tunnels started · ${result.failed} failed to start`];
  if (result.missingCores?.length) details.push('Install missing cores in Overview > Health check before starting those tunnels.');
  return confirmBox({
    title: 'Backup restored',
    body: details.join('. '),
    lines: warnings.map(text => ({ icon: 'warn', text })),
    go: 'Done', icon: result.failed || warnings.length ? 'warn' : 'check', notice: true,
  });
}

export function backupError(error) {
  if (error?.status !== 401) return oops(error);
  toast('Your panel session expired. Sign in again, then retry.', true, {
    label: 'Sign in', run: () => { location.href = base() + '/login'; },
  });
}
