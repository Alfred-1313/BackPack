import { esc } from './dom.js';

export const easyMeshName = 'Easy-Mesh v2';

const sources = new Map([
  ['anytls', 'sing-box'],
  ['naive', 'sing-box / NaiveProxy'],
  ['xhttp', 'Xray'],
  ['reality', 'Xray'],
  ['udp-padder', 'UDP Padder'],
  ['waterwall-packet', 'WaterWall'],
]);

const builtIn = new Set([
  'tcp', 'tcpmux', 'tcpmux+stripe', 'stealth', 'pck', 'udp', 'kcp', 'quic', 'ws', 'wss', 'wsmux', 'wssmux',
  'sudoku', 'ledger', 'tide', 'chameleon',
  'xdi', 'xdi+fec', 'spoof', 'sni', 'gre', 'ip6gre',
]);

const gostNames = new Map([
  ['gost', 'GOST 3'],
  ['gost-direct', 'GOST 3'],
  ['gost-direct-v2', 'GOST 2'],
]);

const cardNames = new Map([
  ['naive', 'Naive / HTTP2'],
  ['anytls', 'AnyTLS'],
  ['xhttp', 'XHTTP / TLS'],
  ['reality', 'REALITY / Vision'],
  ['udp-padder', 'UDP Padder'],
  ['xdi', 'xDiRvs'],
  ['l3/xdi', 'xDi'],
  ['sudoku', 'Sudoku'],
  ['ledger', 'Ledger'],
  ['tide', 'Tide'],
  ['chameleon', 'Chameleon'],
  ['tcpmux', 'TCP Mux'],
  ['wsmux', 'WS Mux'],
  ['wssmux', 'WSS Mux'],
]);

export function transportDisplay(id = '', label = id) {
  id = (id || '').replace(/^(?:l3|direct)\//, '').replace(/^native\//, 'native-');
  if (id === 'sni' || id === 'spoof') return { name: id === 'sni' ? 'SNI Spoofing' : 'IP Spoofing', source: 'BackPack' };
  if (id === 'l2tpv3') return { name: 'L2TPv3 (IP)', source: 'VortexL2' };
  if (id === 'gretap') return { name: 'GRETAP', source: 'Gretap' };
  if (id.startsWith('udp2raw-') || id.startsWith('udp2raw/')) {
    const mode = id.slice('udp2raw-'.length);
    const names = {'easy-faketcp': 'Easy FakeTCP', faketcp: 'FakeTCP', udp: 'Raw UDP', icmp: 'ICMP'};
    if (names[mode]) return {name: names[mode], source: 'udp2raw'};
  }
  if (id.startsWith('eztunnel-') || id.startsWith('eztunnel/')) {
    const method = id.replace(/^eztunnel(?:-parallax-|-|\/)/, '');
    const labels = {tcp:'TCP',tcp6:'TCP (IPv6)',http:'HTTP',https:'HTTPS',ws:'WebSocket',wss:'WebSocket TLS',xhttp:'XHTTP',xhttps:'XHTTPS',kcp:'KCP',
      'fec-udp':'FEC UDP',game:'GAME',stream:'Parallax Stream',packet:'Parallax Packet','fec-raw':'FEC Raw','fec-raw-gaming':'FEC Raw Gaming',tun:'Raw TUN',mirage:'Mirage'};
    return {name: labels[method] || method, source:'EZTunnel'};
  }
  if (id === 'wattunnel-grpc' || id === 'wattunnel/grpc') return { name: 'gRPC / TLS', source: 'WatTunnel' };
  if (id === 'wattunnel-h2c' || id === 'wattunnel/h2c') return { name: 'HTTP/2 (h2c)', source: 'WatTunnel' };
  if (/^wattunnel[-/]/.test(id)) return { name: label.replace(/^wattunnel[-/]/, ''), source: 'WatTunnel' };
  if (id === 'cptunnel-xhttp' || id === 'cptunnel/xhttp') return { name: 'Split XHTTP', source: 'CP-Tunnel' };
  const cTunnel = id.match(/^ctunnel[-/](tcp|tcpmux|pck|ws|wsmux|wss|wssmux|udp|udpmux|game-kcp)$/);
  if (cTunnel) {
    const names = {tcpmux: 'TCP Mux', wsmux: 'WS Mux', wssmux: 'WSS Mux', udpmux: 'UDP Mux', 'game-kcp': 'Gaming KCP'};
    return { name: names[cTunnel[1]] || cTunnel[1].toUpperCase(), source: 'C-Tunnel' };
  }
  if (id === 'paqet-kcp' || id === 'paqet/kcp') return { name: 'KCP', source: 'Paqet' };
  if (id === 'pahlavi-tcp' || id === 'pahlavi/tcp') return { name: 'TCP', source: 'Pahlavi' };
  const pengu = id?.match(/^pengu(?:[-/])(?:(?:direct|reverse)-)?(tcpfwd|tls|ws|wss|xhttp|xhttps|tcp|udp|tcp-dualway|udp-dualway|dns|ssh|num[123]|icmp|ipip|ospf|gre|ah|esp)$/);
  if (pengu) {
    const mode = pengu[1];
    const name = mode === 'tcpfwd' ? 'tcpfwd' :
      ['tls', 'ws', 'wss', 'dns', 'ssh'].includes(mode) ? mode.toUpperCase() :
      ['tcp', 'udp'].includes(mode) ? 'TUN / ' + mode.toUpperCase() :
      mode.endsWith('-dualway') ? 'TUN / ' + mode.split('-')[0].toUpperCase() + ' · Dualway' :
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
  if (gostName) return { name: gostName, source: 'GOST' };
  const nativeDagger = id.match(/^native-dagger-(http|https|xhttp)$/);
  if (nativeDagger) return { name: nativeDagger[1], source: 'BackPack' };
  // Use the original transport name even for results saved by an older panel.
  const dagger = id?.match(/^dagger[-/](tcp|ws|wss|http|https|xhttp|xhttps|quantum-gaming|quantum\+?|nova|dc6|tun(?:-(tcp|udp|icmp|gre|ipip|bip))?)$/);
  if (dagger) {
    const mode = dagger[1];
    const name = dagger[2] ? 'TUN / ' + dagger[2].toUpperCase() :
      ['tcp', 'ws', 'wss', 'tun'].includes(mode) ? mode.toUpperCase() : mode;
    return { name, source: 'DaggerConnect' };
  }
  if (id.startsWith('native-') || builtIn.has(id)) return { name: label, source: 'BackPack' };
  if (/^backhaul[-/]/.test(id)) return { name: label, source: 'Backhaul' };
  if (id?.startsWith('dagger-')) {
    return { name: label.replace(/^((?:Reverse|Direct) )?Dagger /, '$1'), source: 'DaggerConnect' };
  }
  return { name: label, source: /^omni(?:[-/]|$)/.test(id) ? 'OmniTunnel' : sources.get(id) };
}

export function transportKey(label) {
  return label ? '<span class="key2 transport-key">' + esc(label) + '</span>' : '';
}

export function tunnelCardBadges(t) {
  const direction = t.direction === 'direct' ? 'Direct' : t.direction === 'reverse' ? 'Reverse' : 'Unspecified';
  const id = t.carrier || t.transport || '';
  const transport = t.transport || id;
  const label = t.routedID || /^omni[-/]/.test(transport) ? id : cardNames.get(transport) || id.toUpperCase();
  const { name, source } = transportDisplay(transport, label);
  return `<span class="direction">${direction}</span>
    <span class="carrier">${esc(name || 'Setup')}${transportKey(t.core || source || 'Unknown core')}</span>
    <span class="pr${t.preset ? '' : ' unset'}" title="Performance preset">${esc(t.preset || 'No preset')}</span>`;
}

export function transportOption(id, label) {
  const { name, source } = transportDisplay(id, label);
  return '<b>' + esc(name) + '</b>' + transportKey(source);
}
