import { esc } from './dom.js';

export const easyMeshName = 'Easy-Mesh v2';

const sources = new Map([
  ['anytls', 'Backhaul'],
  ['native-xtcpmux', 'Backhaul'],
  ['native-xwsmux', 'Backhaul'],
  ['native-tun-tcp', 'Backhaul'],
  ['backhaul-tun-ipx', 'Backhaul'],
  ['gretap', 'Gretap'],
  ['l2tpv3', 'VortexL2'],
  ['waterwall-packet', 'WaterWall'],
]);

const gostNames = new Map([
  ['gost', 'GOST 3'],
  ['gost-direct', 'GOST 3'],
  ['gost-direct-v2', 'GOST 2'],
]);

export function transportDisplay(id, label) {
  if (id.startsWith('udp2raw-') || id.startsWith('udp2raw/')) {
    const mode = id.slice('udp2raw-'.length);
    const names = {'easy-faketcp': 'Easy FakeTCP', faketcp: 'FakeTCP', udp: 'Raw UDP', icmp: 'ICMP'};
    if (names[mode]) return {name: names[mode], source: 'udp2raw'};
  }
  if (id === 'eztunnel-parallax-stream' || id === 'eztunnel/stream') return {name: 'Parallax Stream', source: 'EZTunnel'};
  if (id === 'eztunnel-parallax-packet' || id === 'eztunnel/packet') return {name: 'Parallax Packet', source: 'EZTunnel'};
  if (id === 'wattunnel-grpc' || id === 'wattunnel/grpc') return { name: 'gRPC / TLS', source: 'WatTunnel' };
  if (id === 'wattunnel-h2c' || id === 'wattunnel/h2c') return { name: 'HTTP/2 (h2c)', source: 'WatTunnel' };
  if (id === 'ctunnel-udpmux' || id === 'ctunnel/udpmux') return { name: 'UDP Mux', source: 'C-Tunnel' };
  if (id === 'ctunnel-game-kcp' || id === 'ctunnel/game-kcp') return { name: 'Gaming KCP', source: 'C-Tunnel' };
  if (id === 'paqet-kcp' || id === 'paqet/kcp') return { name: 'KCP', source: 'Paqet' };
  if (id === 'pahlavi-tcp' || id === 'pahlavi/tcp') return { name: 'TCP', source: 'Pahlavi' };
  const pengu = id?.match(/^pengu(?:[-/])(?:(?:direct|reverse)-)?(tcpfwd|tls|xhttp|xhttps|num[123]|icmp|ipip|ospf|gre|ah|esp)$/);
  if (pengu) {
    const mode = pengu[1];
    const name = mode === 'tcpfwd' ? 'tcpfwd' : mode === 'tls' ? 'TLS' :
      mode.startsWith('xhttp') ? mode : mode.startsWith('num') ? 'PGprotocol-' + mode.toUpperCase() : 'TUN / IPX ' + mode.toUpperCase();
    return { name, source: 'PenguTunnel' };
  }
  if (id === 'easytier' || id === 'easytier-reverse') {
    const protocol = label?.match(/\/\s*(TCP|UDP|WS|WSS)$/i);
    return { name: protocol ? easyMeshName + ' / ' + protocol[1].toUpperCase() : easyMeshName, source: 'EasyTier' };
  }
  const easyTier = id?.match(/^easytier-(?:direct|reverse)-(tcp|udp|ws|wss)$/);
  if (easyTier) return { name: easyMeshName + ' / ' + easyTier[1].toUpperCase(), source: 'EasyTier' };
  if (id === 'matrix') return { name: 'Matrix', source: 'Tinc' };
  if (id === 'matrix-direct') return { name: 'Matrix', source: 'Tinc · Direct' };
  if (id === 'matrix-reverse') return { name: 'Matrix', source: 'Tinc · Reverse' };
  const gostName = gostNames.get(id);
  if (gostName) return { name: gostName, source: '' };
  const nativeDagger = id?.match(/^native[-/]dagger-(http|https|xhttp)$/);
  if (nativeDagger) return { name: nativeDagger[1], source: 'BackPack' };
  // Use the original transport name even for results saved by an older panel.
  const dagger = id?.match(/^dagger[-/](tcp|ws|wss|http|https|xhttp|xhttps|quantum-gaming|quantum\+?|nova|dc6|tun(?:-(tcp|udp|icmp|gre|ipip|bip))?)$/);
  if (dagger) {
    const mode = dagger[1];
    const name = dagger[2] ? 'TUN / ' + dagger[2].toUpperCase() :
      ['tcp', 'ws', 'wss', 'tun'].includes(mode) ? mode.toUpperCase() : mode;
    return { name, source: 'DaggerConnect' };
  }
  if (id?.startsWith('native-')) return { name: label, source: sources.get(id) || 'BackPack' };
  if (id?.startsWith('backhaul-')) return { name: label, source: 'Backhaul' };
  if (id?.startsWith('dagger-')) {
    return { name: label.replace(/^((?:Reverse|Direct) )?Dagger /, '$1'), source: 'DaggerConnect' };
  }
  return { name: label, source: id?.startsWith('omni-') ? 'OmniTunnel' : sources.get(id) };
}

export function transportKey(label) {
  return label ? '<span class="key2 transport-key">' + esc(label) + '</span>' : '';
}

export function transportOption(id, label, key = id) {
  if (id === 'waterwall-packet') return '<b>WaterWall</b>' + transportKey('Packet Tunnel');
  const { name, source } = transportDisplay(id, label);
  return '<b>' + esc(name) + '</b>' + transportKey(source ?? key);
}
