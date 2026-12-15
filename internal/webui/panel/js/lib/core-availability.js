// Dependencies are local to the server displaying the form. Only built-in
// BackPack transports stay available without an external core.
function requiredCores(transport, side = 'server') {
  if (transport.startsWith('cptunnel-')) return ['CP-Tunnel'];
  if (transport.startsWith('ctunnel-')) return ['C-Tunnel'];
  if (transport.startsWith('udp2raw-')) return ['udp2raw'];
  if (transport.startsWith('eztunnel-')) return ['EZTunnel'];
  if (transport.startsWith('wattunnel-')) return ['WatTunnel'];
  if (transport.startsWith('backhaul-')) return ['Backhaul'];
  if (transport.startsWith('native-dagger-')) return ['DaggerConnect'];
  if (transport.startsWith('native-')) return ['Backhaul'];
  if (transport.startsWith('dagger-')) return ['DaggerConnect'];
  if (transport.startsWith('pengu-')) return ['PenguTunnel'];
  if (transport.startsWith('omni-')) return ['OmniTunnel'];
  if (transport.startsWith('matrix-') || transport === 'matrix') return ['Matrix (Tinc)'];
  if (transport.startsWith('easytier')) return ['Easy-Mesh v2'];
  switch (transport) {
    case 'l2tpv3': return ['VortexL2'];
    case 'gretap': return ['Gretap'];
    case 'waterwall-packet': return ['WaterWall'];
    case 'pahlavi-tcp': return ['Pahlavi'];
    case 'paqet-kcp': return ['Paqet'];
    case 'udp-padder': return ['UDP Padder'];
    case 'gost': case 'gost-direct': return ['GOST 3'];
    case 'gost-direct-v2': return ['GOST 2'];
    case 'xhttp': case 'reality': return ['Xray'];
    case 'anytls': return ['sing-box'];
    case 'naive': return [side === 'client' ? 'NaiveProxy' : 'sing-box'];
    default: return [];
  }
}

export function coreError(transport, cores, side = 'server') {
  const required = requiredCores(transport || '', side);
  if (!required.length) return '';
  if (!cores) return 'Could not check core installation. Reopen this form and try again.';
  const missing = required.filter(name => cores[name] !== true);
  if (!missing.length) return '';
  return `The ${missing.join(' and ')} core is not installed. Download and install it first in Overview > Health check.`;
}

// Keep the button focusable so clicking or pressing Enter explains the remedy.
export function markCoreAvailability(control, transport, cores, side = 'server') {
  const message = coreError(transport, cores, side);
  control.classList.toggle('core-missing', !!message);
  if (message) {
    control.setAttribute('aria-disabled', 'true');
    control.dataset.coreError = message;
    control.title = message;
  } else {
    control.removeAttribute('aria-disabled');
    delete control.dataset.coreError;
  }
}

export function coreInventory(checks) {
  const cores = checks.filter(check => (check.group || check.Group) === 'Tunnel engines');
  const installed = cores.filter(coreInstalled);
  return { total: cores.length, installed: installed.length };
}

export function coreInstalled(check) {
  if (typeof check.installed === 'boolean') return check.installed;
  const level = String(check.level || check.Level || '').toLowerCase();
  return level === 'ok' || (level === 'warn' && !!(check.version || check.Version));
}
