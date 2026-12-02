import { base } from '../api.js';
import { confirmBox } from './confirm.js';

export async function showBackupCoreWarnings(result) {
  if (!result.missingCores?.length) return false;
  await confirmBox({
    title: 'Backup restored with missing cores',
    body: 'The tunnel settings were restored. Install the listed cores in Overview > Health check, then start these tunnels.',
    lines: result.missingCores.map(({ tunnel, core }) => ({ icon: 'warn', text: `${tunnel} — ${core}` })),
    go: 'Sign in', icon: 'warn', notice: true,
  });
  location.href = base() + '/login';
  return true;
}
