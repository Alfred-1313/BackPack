import { easyMeshName, transportOption } from '../lib/transports.js';
import { groupTransportOptions, chooseTransportGroup } from '../lib/transport-menu.js';
import { coreError, markCoreAvailability } from '../lib/core-availability.js';
import { normalizeForwardPorts } from '../lib/forward-ports.js';
/* Add a tunnel: pick the side, then the transport family, then the transport,
 * then the settings that side actually has.
 *
 * The families and the presets are served rather than written into the page, so
 * a transport added to the CLI menu appears here on its own and the two can
 * never describe different things.
 *
 * CLI: 1 Setup Iran, 2 Setup Kharej.
 */

import { $$, el, esc, dialogSubtitle, copyText, flashCopied } from '../lib/dom.js';
import { peerConnected, dataPathDown } from '../lib/tstate.js';
import { NUMERIC } from '../lib/numeric.js';
import { tunnelFieldCheck } from '../lib/tunnel-fields.js';
import * as api from '../api.js';
import { setupLinkHTML, bindSetupLink } from '../ui/setuplink.js';
import * as store from '../store.js';
import { openScreen } from '../ui/screen.js';
import { oops, toast } from '../ui/toast.js';
import { go } from '../router.js';

const forwardPortsHint = 'Users connect to these ports here. A bare port goes to the same port on the kharej; '
  + '443=8080 sends 443 to its 8080. Separate several with commas.';

export function addView(ctx, replaceName = '') {
  return openScreen('add', {
    pick: '.dlg',
    bind: async (root, close) => {
      let stopSetupStatus = () => {};
      let stopFieldCheck = () => {};
      ctx.setTeardown(() => { stopFieldCheck(); stopSetupStatus(); close(); });
      let replacement;
      try {
        replacement = replaceName ? await api.tunnelRebuildInfo(replaceName) : null;
      } catch (err) {
        close();
        throw err;
      }
      if (!root.isConnected) return;
      dialogSubtitle(root, store.get().stats, 'this server’s end — the other is built from its setup link');
      let opts = { families: [], presets: [] };
      try { opts = await api.tunnelOptions(); } catch (e) { oops(e); }
      const coreWarning = el('p', { class: 'core-setup-error', role: 'alert', hidden: true });
      // Run before screen.js changes the selected card or dispatches a pick.
      root.addEventListener('click', event => {
        const next = event.target.closest('[data-fn="go"]');
        if (next && Number(next.dataset.args) > 0 &&
            [...root.querySelectorAll('.step[data-s]')].findIndex(step => !step.hidden) >= 1 &&
            !requireCore(chosen.direction === 'direct' ? chosen.carrier : chosen.transport)) {
          event.preventDefault();
          event.stopImmediatePropagation();
          return;
        }
        const selection = event.target.closest('[data-fn="setTr"], [data-fn="setCar"], [data-fn="setReverseFamily"], [data-fn="setDirectFamily"], [data-kind]');
        if (selection) coreWarning.hidden = true;
        const button = event.target.closest('[data-core-error]');
        if (!button || !root.contains(button)) return;
        event.preventDefault();
        event.stopImmediatePropagation();
        (button.closest('.trgrid') || button.parentElement).after(coreWarning);
        coreWarning.textContent = button.dataset.coreError;
        coreWarning.hidden = false;
        oops(new Error(button.dataset.coreError));
      }, true);
      const markCores = container => container.querySelectorAll('[data-fn="setTr"], [data-fn="setCar"]').forEach(button => {
        const transport = button.dataset.car || button.dataset.args.replaceAll("'", '');
        markCoreAvailability(button, transport, opts.cores, chosen.side);
      });
      const requireCore = transport => {
        const message = transport ? coreError(transport, opts.cores, chosen.side) : 'Select a transport to continue.';
        if (message) oops(new Error(message));
        return !message;
      };

      const [omniChoices, backhaulChoices, daggerChoices, penguChoices, cTunnelChoices, cpTunnelChoices, watTunnelChoices, udp2rawChoices, ezTunnelChoices] = await Promise.all([
        api.omniOptions().catch(e => { oops(e); return []; }),
        api.backhaulOptions().catch(e => { oops(e); return []; }),
        api.daggerOptions().catch(e => { oops(e); return []; }),
        api.penguOptions().catch(e => { oops(e); return []; }),
        api.cTunnelOptions().catch(e => { oops(e); return []; }),
        api.cpTunnelOptions().catch(e => { oops(e); return []; }),
        api.watTunnelOptions().catch(e => { oops(e); return []; }),
        api.udp2rawOptions().catch(e => { oops(e); return []; }),
        api.ezTunnelOptions().catch(() => []),
      ]);
      const omniEntries = direction => omniChoices.filter(item => item.direction === direction).map(item => {
        const value = 'omni-' + item.value;
        return [value, { ...item, value, mode: item.value }];
      });
      const daggerEntries = direction => daggerChoices
        .filter(item => item.direction === direction)
        .map(item => ['dagger-' + item.value, {
          ...item, dagger: true, mode: item.value, value: 'dagger-' + item.value, port: item.value !== 'tun',
        }]);
      const penguEntries = direction => penguChoices
        .filter(item => !(item.ipx || item.dualway) || direction === 'direct')
        .map(item => {
          const value = 'pengu-' + item.id;
          return [value, { ...item, value, mode: item.id, pengu: true, port: !item.ipx,
            network: ['udp', 'dns', 'udp-dualway'].includes(item.id) ? 'UDP' : 'TCP',
            forward: true, needsRoot: item.tun, setupFamilies: item.ipx ? ['ipv4'] : ['ipv4', 'ipv6'] }];
        });
      const matrixEntry = direction => {
        const value = 'matrix-' + direction;
        return [value, { value, mode: 'matrix', label: 'Matrix', port: true,
          forward: true, udp: true, needsRoot: true, setupFamilies: ['ipv4', 'ipv6'] }];
      };
      const cTunnelEntries = cTunnelChoices.map(({id, label, network}) => [id, {
        value: id, mode: id.slice('ctunnel-'.length), label, ctunnel: true,
        network: network?.toUpperCase() || 'UDP', needsRoot: id === 'ctunnel-pck',
        port: true, forward: true, secret: false, setupFamilies: ['ipv4'],
      }]);
      const cpTunnelEntries = cpTunnelChoices.map(({id, label, families}) => [id, {
        value: id, mode: id.slice('cptunnel-'.length), label, cptunnel: true,
        network: 'TCP', port: true, forward: true, udp: true, secret: false,
        setupFamilies: families || ['ipv4', 'ipv6'],
        desc: 'Standalone two-node split-path VLESS/XHTTP relay (mTLS upload backhaul + separate TLS download path).',
      }]);
      const ezTunnelEntries = direction => ezTunnelChoices.filter(item => direction === 'direct' || item.reverse).map(item => [item.id, {
        ...item, value: item.id, mode: item.method || item.id.slice('eztunnel-parallax-'.length), ezTunnel: true,
        port: true, forward: true, secret: false, setupFamilies: item.families || ['ipv4','ipv6'],
        desc: item.raw ? 'Native raw peer pair · requires root and an Ethernet interface' : item.method === 'game' ? 'FEC UDP with authenticated low-latency game datagrams' : '',
      }]);
      const watTunnelEntries = direction => watTunnelChoices
        .filter(option => direction === 'direct' || option.reverse)
        .map(({id, label, port, network, needsRoot}) => [id, {
        value: id, mode: id.slice('wattunnel-'.length), label, wattunnel: true,
        port, network: network.toUpperCase(), needsRoot, forward: true,
        udp: true, secret: false, setupFamilies: ['ipv4'],
        desc: id === 'wattunnel-ptcp' ? 'Experimental native carrier. Check stability with Connection test on your path.' : '',
      }]);
      const managedReverse = new Map([
        ['pahlavi-tcp', { value: 'pahlavi-tcp', mode: 'pahlavi', label: 'TCP', pahlavi: true,
          port: true, forward: true, secret: false, setupFamilies: ['ipv4'] }],
        ...backhaulChoices.filter(item => item.direction === 'reverse').map(item => [item.id, {
          ...item, backhaul: true, port: true, value: item.id, mode: item.value,
        }]),
        ...omniEntries('reverse'),
        ...daggerEntries('reverse'),
        ...penguEntries('reverse'),
        ...cTunnelEntries,
        ...watTunnelEntries('reverse'),
        ...ezTunnelEntries('reverse'),
        matrixEntry('reverse'),
        ['easytier-reverse', { value: 'easytier-reverse', mode: 'easytier', label: easyMeshName,
          port: true, forward: true, udp: true, setupFamilies: ['ipv4', 'ipv6'],
          desc: 'Private mesh network. Needs root.' }],
      ]);
      const managedDirect = new Map([
        ['paqet-kcp', {value: 'paqet-kcp', mode: 'paqet', label: 'KCP', paqet: true, port: true, secret: true, forward: true, udp: true, setupFamilies: ['ipv4']}],
        ...omniEntries('direct'),
        ...daggerEntries('direct'),
        ...penguEntries('direct'),
        ...cTunnelEntries,
        ...cpTunnelEntries,
        ...watTunnelEntries('direct'),
        ...ezTunnelEntries('direct'),
        ...udp2rawChoices.map(({id, label}) => [id, {
          value: id, mode: id.slice('udp2raw-'.length), label, udp2raw: true,
          port: true, forward: true, secret: false, needsRoot: true, setupFamilies: ['ipv4'],
        }]),
        ...backhaulChoices.filter(item => item.value === 'tun-ipx').map(item => ['backhaul-tun-ipx', {
          ...item, value: 'backhaul-tun-ipx', mode: item.value, port: false, secret: false,
          forward: true, needsRoot: true, setupFamilies: ['ipv4'],
        }]),
        matrixEntry('direct'),
        ['gost-direct', { value: 'gost-direct', mode: 'gost-direct', label: 'GOST 3',
          port: true, secret: true, forward: true }],
        ['gost-direct-v2', { value: 'gost-direct-v2', mode: 'gost-direct-v2', label: 'GOST 2',
          port: true, secret: true, forward: true }],
      ]);
      /* Steps and the pick-one groups are the preview's own handlers, rebound
         in screen.js. What is chosen is remembered here, and the form follows:
         reverse and direct are two different shapes, and each side of a tunnel
         is asked for different things — the Iran side owns the forwarded ports,
         the kharej side owns the address that is dialled. */
      const chosen = {
        side: 'server',
        direction: replacement?.direction || 'reverse',
        transport: replacement?.direction === 'reverse' ? replacement.transport : null,
        carrier: replacement?.direction === 'direct' ? replacement.transport : null,
        preset: null,
      };
      const mtMode = el('select', { id: 'addMTPMode' }, [
        el('option', { value: '', text: 'Off' }),
        el('option', { value: 'native', text: 'MTProto · Fake TLS' }),
        el('option', { value: 'web', text: 'MTProto WEB' }),
      ]);
      const mtEntry = el('input', { id: 'addMTPEntry', type: 'text', inputmode: 'numeric' });
      const mtExit = el('input', { id: 'addMTPExit', type: 'text', inputmode: 'numeric' });
      const mtHint = el('div', { class: 'hint' });
      const mtPorts = el('div', { class: 'fgrid', hidden: true }, [
        el('div', { class: 'f3' }, [el('label', { for: mtEntry.id, text: 'Port on this server' }), mtEntry]),
        el('div', { class: 'f3' }, [el('label', { for: mtExit.id, text: 'Port on Kharej' }), mtExit]),
      ]);
      const mtOptional = el('div', { class: 'grp3', id: 'addMTPOptional' }, [
        el('div', { class: 'gl3', text: 'Telegram MTProxy' }),
        el('div', { class: 'fgrid' }, [
          el('div', { class: 'f3 full' }, [
            el('label', { for: mtMode.id, text: 'Proxy mode' }), mtMode, mtHint,
          ]),
        ]),
        mtPorts,
      ]);
      const reverseSetup = () => chosen.direction === 'reverse' && managedReverse.get(chosen.transport);
      const nativeMuxOptional = () => ['xtcpmux', 'xwsmux'].includes(reverseSetup()?.mode);
      const daggerUpgrade = () => ['dagger-http', 'dagger-https'].includes(reverseSetup()?.mode);
      const daggerRoute = () => daggerUpgrade() || reverseSetup()?.mode === 'dagger-xhttp';
      const directSetup = () => chosen.direction === 'direct' && managedDirect.get(chosen.carrier);
      const cTunnelSetup = () => {
        const choice = directSetup() || reverseSetup();
        return choice?.ctunnel || choice?.cptunnel || choice?.wattunnel || choice?.ezTunnel || choice?.udp2raw ? choice : null;
      };
      const omniMTProxy = () => (directSetup() || reverseSetup())?.value?.startsWith('omni-');
      // Only add a rule in this step when both ends can use that exact mapping.
      // All other modes use the same post-setup form as the tunnel card.
      const deferProxyPorts = () => {
        const choice = directSetup() || reverseSetup();
        if (choice?.mode?.startsWith('gost-direct') || choice?.mode === 'reverse-mux') return true;
        if (mtMode.value !== 'web') return false;
        return !!(omniMTProxy() || choice?.ctunnel || choice?.wattunnel || choice?.dagger ||
          choice?.pahlavi || choice?.pengu && choice.tun || choice?.mode === 'matrix' ||
          choice?.mode === 'easytier' || chosen.direction === 'direct' && !choice && chosen.carrier !== 'pck');
      };

      function mtProxyModes() {
        const choice = directSetup() || reverseSetup();
        if (choice?.udp2raw || choice?.cptunnel || (choice?.pahlavi && pahlaviAuto?.checked())) return [];
        if (choice || chosen.direction === 'direct') return ['native', 'web'];
        const carrier = (chosen.transport || '').replace(/^(native|backhaul)-/, '$1/');
        return (opts.mtProxyReverse || []).includes(carrier) ? ['native', 'web'] : [];
      }
      function paintMTProxyOptional() {
        const modes = mtProxyModes();
        mtMode.disabled = !modes.length;
        for (const option of mtMode.options) option.disabled = !!option.value && !modes.includes(option.value);
        if (mtMode.value && !modes.includes(mtMode.value)) mtMode.value = '';
        const pahlavi = !!reverseSetup()?.pahlavi;
        mtPorts.hidden = !mtMode.value || deferProxyPorts();
        if (mtMode.value && deferProxyPorts()) {
          const choice = directSetup() || reverseSetup();
          const paired = choice?.mode?.startsWith('gost-direct') || choice?.mode === 'reverse-mux' || choice?.wattunnel;
          mtHint.textContent = mtMode.value === 'web'
            ? (paired ? 'Reserve a forward from TCP 443 on Iran in Tunnel. ' : '') + 'Finish HTTPS setup from MTProxy after Kharej joins.'
            : 'Reserve a dedicated TCP forward in Tunnel. Finish MTProxy setup after Kharej joins.';
          return;
        }
        mtExit.closest('.f3').hidden = pahlavi;
        mtPorts.querySelector('label').textContent = pahlavi ? 'TCP port on both servers' : 'Port on this server';
        if (pahlavi && (modes.length || pahlaviAuto?.checked())) {
          mtHint.textContent = modes.length
            ? 'The same TCP port is used on Iran and Kharej.'
            : 'Turn off AutoSync to reserve a TCP port for MTProxy.';
          return;
        }
        mtHint.textContent = !modes.length
          ? cTunnelSetup()?.cptunnel
            ? 'MTProxy is not supported on CP-Tunnel (split-path XHTTP is for VPN clients using downloadSettings).'
            : 'This transport has no supported TCP forwarding rule for MTProxy.'
          : cTunnelSetup()?.ctunnel ? 'The proxy uses a TCP forward through C-Tunnel.'
            : cTunnelSetup()?.wattunnel ? 'The proxy uses a TCP forward configured on both WatTunnel endpoints.'
            : cTunnelSetup()?.ezTunnel ? 'The proxy uses a TCP forward configured on both EZTunnel endpoints. WEB requires a loopback-only mapping.'
            : mtMode.value === 'web' ? 'Uses a loopback forwarding rule. The public HTTPS endpoint needs a domain and a certificate on port 443.'
            : modes.includes('web')
              ? 'Reserve a TCP port to set up MTProxy after the tunnel is created.'
              : 'This routed tunnel can forward native MTProto to the private Kharej address.';
      }
      mtMode.addEventListener('change', paintMTProxyOptional);
      const penguSetup = () => {
        const selected = reverseSetup() || directSetup();
        return selected?.pengu ? selected : null;
      };
      const backhaulTUN = () => {
        if (directSetup()?.mode === 'tun-ipx') return 'tun-ipx';
        if (reverseSetup()?.mode === 'tun-tcp') return 'tun-tcp';
        return '';
      };
      const backhaulProfile = el('select', { id: 'backhaulIPXProfile' },
        ['tcp', 'udp', 'icmp', 'gre', 'ipip', 'bip'].map(value =>
          el('option', { value, selected: value === 'icmp', text: value.toUpperCase() })));
      const backhaulProfileRow = el('div', { class: 'f3 full' },
        el('label', { for: backhaulProfile.id, text: 'IPX profile' }), backhaulProfile,
        el('div', { class: 'hint', text: 'Uses the Backhaul core on both servers.' }));
      const backhaulIranTUN = el('input', { id: 'backhaulIranTUN', type: 'text', placeholder: 'Automatically assigned' });
      const backhaulKharejTUN = el('input', { id: 'backhaulKharejTUN', type: 'text', placeholder: 'Automatically assigned' });
      const backhaulHealthPort = el('input', { id: 'backhaulHealthPort', type: 'number',
        min: 1, max: 65535, placeholder: 'Automatically assigned' });
      const backhaulHealthRow = el('div', { class: 'f3 full' },
        el('label', { for: backhaulHealthPort.id, text: 'Health check port' }), backhaulHealthPort);
      const backhaulTUNFields = el('div', { class: 'full', hidden: true },
        backhaulProfileRow,
        el('div', { class: 'f3 full' }, el('label', { for: backhaulIranTUN.id, text: 'Iran tunnel IPv4/CIDR' }), backhaulIranTUN),
        el('div', { class: 'f3 full' }, el('label', { for: backhaulKharejTUN.id, text: 'Kharej tunnel IPv4/CIDR' }), backhaulKharejTUN,
          el('div', { class: 'hint', text: 'Leave both blank to allocate a private subnet.' })),
        backhaulHealthRow);
      const matrixSelected = () => (reverseSetup() || directSetup())?.mode === 'matrix';
      const easyTierSelected = () => chosen.direction === 'direct'
        ? chosen.carrier === 'easytier' : reverseSetup()?.mode === 'easytier';
      const easyTierProtocol = el('select', { id: 'easyTierProtocol' },
        ['tcp', 'udp', 'ws', 'wss'].map(value => el('option', { value, text: value.toUpperCase() })));
      const easyTierProtocolRow = el('div', { class: 'f3 full', hidden: true },
        el('label', { for: 'easyTierProtocol', text: 'Mesh transport' }), easyTierProtocol);
      const officialDagger = () => {
        const setup = reverseSetup() || directSetup();
        return setup?.dagger ? setup.mode : '';
      };
      const waterWallSelected = () => chosen.direction === 'direct' && chosen.carrier === 'waterwall-packet';
      const waterWallField = (id, label, min, max) => {
        const field = tuningField(id, label);
        field.input.min = min;
        field.input.max = max;
        return field;
      };
      const wwIranWorkers = waterWallField('waterWallIranWorkers', 'Iran workers', 0, 64);
      const wwPeerWorkers = waterWallField('waterWallPeerWorkers', 'Kharej workers', 0, 64);
      wwIranWorkers.input.placeholder = wwPeerWorkers.input.placeholder = '0 (automatic)';
      const waterWallDefaultProtocol = Number(opts.waterwallProtocolDefault) || 17;
      const waterWallProtocol = el('input', { id: 'waterWallProtocol', type: 'number', min: 1, max: 254, value: waterWallDefaultProtocol });
      const waterWallProtocolRow = el('div', { class: 'f3' },
        el('label', { for: waterWallProtocol.id, text: 'Outer IP protocol number' }), waterWallProtocol,
        el('div', { class: 'hint', text: `Default: ${waterWallDefaultProtocol}. Protocol 17 requires the network to preserve DSCP markings for permanent tunnels.` }),
        el('div', { class: 'hint' }, [
          el('a', { href: 'https://en.wikipedia.org/wiki/List_of_IP_protocol_numbers', target: '_blank',
            rel: 'noopener noreferrer', text: 'List of IP protocol numbers' }),
        ]));
      const waterWallIranIP = el('input', { id: 'waterWallIranIP', type: 'text', placeholder: 'Automatic', spellcheck: 'false' });
      const waterWallPeerIP = el('input', { id: 'waterWallPeerIP', type: 'text', placeholder: 'Automatic', spellcheck: 'false' });
      const waterWallRandom = el('button', { type: 'button', class: 'mini3 subnet-random', text: 'Random',
        'aria-label': 'Choose a random private IPv4 subnet for both sides', 'aria-controls': waterWallIranIP.id + ' ' + waterWallPeerIP.id });
      const waterWallOptions = el('div', { class: 'fgrid waterwall-options', hidden: true }, [
        waterWallProtocolRow,
        el('div', { class: 'f3' }, el('label', { for: waterWallIranIP.id, text: 'Iran tunnel IPv4/CIDR' }), waterWallIranIP),
        el('div', { class: 'f3' }, el('label', { for: waterWallPeerIP.id, text: 'Kharej tunnel IPv4/CIDR' }), waterWallPeerIP),
        waterWallRandom,
        wwIranWorkers.row, wwPeerWorkers.row,
      ]);
      waterWallRandom.addEventListener('click', async () => {
        const before = [waterWallIranIP.value, waterWallPeerIP.value];
        waterWallRandom.disabled = true;
        try {
          const { localIp, peerIp } = await api.directSuggestSubnet(before[0]);
          if (waterWallIranIP.value === before[0] && waterWallPeerIP.value === before[1]) {
            waterWallIranIP.value = localIp;
            waterWallPeerIP.value = peerIp + '/' + localIp.split('/')[1];
          }
        } catch (e) {
          oops(e);
        } finally {
          waterWallRandom.disabled = false;
        }
      });
      root.querySelector('[name="peerAddr"]').closest('.f3').after(waterWallOptions);
      const pairedDirect = () => chosen.side === 'server' && chosen.direction === 'direct' &&
        ['gretap', 'l2tpv3', 'easytier', 'waterwall-packet'].includes(chosen.carrier);
      const greSelected = () => chosen.direction === 'direct' && ['gre', 'ip6gre', 'gretap'].includes(chosen.carrier);
      const routedGRE = () => greSelected() && chosen.carrier !== 'gretap';
      const ezTunnelProfile = {label: 'Tunnel connections', overrideLabel: 'Tunnel connections',
        values: {balance: 2, turbo: 3, aggressive: 6}};
      const ezTunnelRawProfile = {...ezTunnelProfile,label:'Raw socket buffer (MiB)',overrideLabel:'Raw socket buffer (MiB)'};
      const watTunnelProfile = {label: 'Carrier connections', overrideLabel: 'Carrier connections',
        values: {balance: 4, turbo: 8, aggressive: 16}};
      const watTunnelDatagramProfile = {label: 'Receive window (MiB)', overrideLabel: 'Receive window (MiB)',
        values: {balance: 4, turbo: 8, aggressive: 16}};
      const cpTunnelProfile = {label: 'Backhaul rotation (s)', overrideLabel: 'Backhaul rotation (s)',
        values: {balance: 300, turbo: 120, aggressive: 60}};
      const setupProfile = () => cTunnelSetup()?.ezTunnel ? (cTunnelSetup().raw ? ezTunnelRawProfile : ezTunnelProfile)
        : cTunnelSetup()?.cptunnel ? cpTunnelProfile
        : cTunnelSetup()?.wattunnel
          ? (cTunnelSetup().network === 'TCP' && cTunnelSetup().mode !== 'ptcp' ? watTunnelProfile : watTunnelDatagramProfile)
          : opts.setupPerformance?.[currentSetupID()];
      const setupChoices = new Map();
      let greMTUChanged = false;
      let nativeMTU, nativeMTUCarrier, nativeFECAuth;
      const nativeTunMTU = () => chosen.direction === 'direct' && ['xdi','spoof','sni'].includes(chosen.carrier);
      let defaultsRequest = 0;
      let pckPresetShown = null;
      let savedCustomTune = null;
      let paqetFields;
      let cTunnelSecret, cTunnelProfile, cTunnelSNI, cTunnelSecretRow, cTunnelPerformance, udp2rawFields, ezTunnelFields, watTunnelFields, cpTunnelFields;
      let setupGroups, lastSetupProfile, daggerFields, backhaulFields, penguFields, pahlaviGroup, pahlaviSync, pahlaviAuto;
      const addressChoice = el('select', { id: 'setupAddressFamily' }, [
        el('option', { value: 'ipv4', text: 'IPv4', selected: true }),
        el('option', { value: 'ipv6', text: 'IPv6' }),
      ]);
      const addressHint = el('div', { class: 'hint' });
      const addressRow = el('div', { class: 'f3 full' },
        el('label', { for: 'setupAddressFamily', text: 'Tunnel IP family' }), addressChoice, addressHint);
      const automaticDirect = () => chosen.direction === 'direct' && chosen.carrier !== 'spoof';
      const setupFamilies = () => {
        const direct = chosen.direction === 'direct';
        const setup = direct ? directSetup() : reverseSetup();
        if (setup) return setup.setupFamilies || (setup.backhaul ? ['ipv4', 'ipv6'] : ['ipv4']);
        return direct
          ? opts.directSetupFamilies?.[chosen.carrier] || ['ipv4']
          : opts.reverseSetupFamilies?.[chosen.transport] || ['ipv4', 'ipv6'];
      };
      const familyHint = () => {
        addressHint.textContent = addressChoice.value === 'ipv6' && officialDagger() === 'dc6'
          ? 'DC6 uses IPv6 for the tunnel. BackPack detects the IPv4 address used for the license separately.'
          : 'BackPack detects the address for the Setup command.';
      };
      let preferredFamily = 'ipv4';
      addressChoice.addEventListener('change', () => {
        preferredFamily = addressChoice.value;
        familyHint();
      });
      const randomGreKey = root.querySelector('#randomGreKey');
      const greKeyInput = root.querySelector('#directGreKey');
      const [tunnelLocalIP, tunnelPeerIP] = ['localIp', 'peerIp'].map(name => root.querySelector(`[name="${name}"]`));
      tunnelLocalIP.id = 'directLocalIP';
      tunnelPeerIP.id = 'directPeerIP';
      tunnelLocalIP.previousElementSibling.htmlFor = tunnelLocalIP.id;
      tunnelPeerIP.previousElementSibling.htmlFor = tunnelPeerIP.id;
      const randomGRESubnet = el('button', { type: 'button', class: 'mini3 subnet-random full', text: 'Random', hidden: true,
        'aria-label': 'Choose a random private tunnel subnet', 'aria-controls': tunnelLocalIP.id + ' ' + tunnelPeerIP.id });
      tunnelPeerIP.closest('.f3').after(randomGRESubnet);
      const nativeAddress = el('details', { class: 'f3 full', hidden: true });
      nativeAddress.append(el('summary', { text: 'Use a custom Iran address' }),
        el('label', { text: 'Iran IP or hostname' }, [
          el('input', { name: 'iranHost', type: 'text', autocomplete: 'off', placeholder: 'Automatically detected' }),
        ]));

      const directArea = root.querySelector('.step3direct');
      const directChoices = directArea.querySelector('.trgrid').closest('.grp3');
      const directFields = directArea.querySelector('[name="name"]').closest('.grp3');
      const directPeer = directFields.querySelector('[data-when="server"] [name="peerAddr"]');
      const directPort = directFields.querySelector('[name="tunnelPort"]');
      const vortexLocal = el('input', {type: 'text', autocomplete: 'off', spellcheck: 'false', placeholder: '10.42.0.1/30'});
      const vortexPeer = el('input', {type: 'text', autocomplete: 'off', spellcheck: 'false', placeholder: '10.42.0.2'});
      const vortexAddresses = el('details', {class: 'f3 full', hidden: true}, [
        el('summary', {text: 'Private tunnel addresses'}),
        el('div', {class: 'fgrid'}, [
          el('label', {text: 'Iran tunnel address'}, [vortexLocal]),
          el('label', {text: 'Kharej tunnel address'}, [vortexPeer]),
        ]),
        el('p', {class: 'hint', text: 'Leave both blank for automatic selection. If Kharej already uses that subnet, enter a free pair on both servers and generate a new Setup command.'}),
      ]);
      directFields.querySelector('[name="ports"]').closest('.f3').after(vortexAddresses);
      const omniGreKey = el('input', { id: 'omniGreKey', type: 'number', min: 1, max: 65535, step: 1,
        placeholder: 'Automatic', 'aria-describedby': 'omniGreKeyHint' });
      const randomOmniKey = el('button', { type: 'button', class: 'mini3 rnd', text: 'Random',
        'aria-label': 'Generate a random OmniTunnel GRE key', 'aria-controls': omniGreKey.id });
      randomOmniKey.addEventListener('click', () => {
        omniGreKey.value = 1 + (crypto.getRandomValues(new Uint16Array(1))[0] % 65535);
      });
      const omniGreKeyRow = el('div', { class: 'f3', hidden: true },
        el('label', { for: omniGreKey.id, text: 'GRE key' }),
        el('div', {class: 'withb'}, omniGreKey, randomOmniKey),
        el('div', { id: 'omniGreKeyHint', class: 'hint',
          text: 'Optional number from 1 to 65535. The Setup link shares the key with Kharej.' }));
      const omniLocal = el('input', { id: 'omniGreLocal', type: 'text', placeholder: 'Automatic or 10.10.1.1/30' });
      const omniPeer = el('input', { id: 'omniGrePeer', type: 'text', placeholder: 'Automatic or 10.10.1.2' });
      const randomOmniSubnet = el('button', { type: 'button', class: 'mini3 subnet-random full',
        text: 'Random', 'aria-label': 'Choose a random GRE private network' });
      const omniGreNetwork = el('div', { class: 'grp3', 'data-mode': 'dir', hidden: true },
        el('div', { class: 'gl3', text: 'Private network' }),
        el('div', { class: 'fgrid' },
          el('div', { class: 'f3' }, el('label', { for: omniLocal.id, text: 'This end' }), omniLocal),
          el('div', { class: 'f3' }, el('label', { for: omniPeer.id, text: 'The other end' }), omniPeer),
          randomOmniSubnet,
          el('div', { class: 'hint full', text: 'Keep both blank to allocate a pair automatically.' })));
      randomOmniSubnet.addEventListener('click', async () => {
        randomOmniSubnet.disabled = true;
        const before = [omniLocal.value, omniPeer.value];
        try {
          const { localIp, peerIp } = await api.directSuggestSubnet(before[0]);
          if (omniLocal.value === before[0] && omniPeer.value === before[1]) {
            omniLocal.value = localIp;
            omniPeer.value = peerIp;
          }
        } catch (e) { oops(e); }
        finally { randomOmniSubnet.disabled = false; }
      });
      directPort.closest('.f3').after(omniGreKeyRow);
      directFields.after(omniGreNetwork);
      const directToken = directFields.querySelector('[data-when="server-!gre"] [name="token"]');
      const directForward = directFields.querySelector('[name="ports"]');
      const directNameRow = directFields.querySelector('[name="name"]').closest('.f3');
      const reverseNameRow = root.querySelector('#aname').closest('.f3');
      const reversePort = root.querySelector('#aport');
      const reversePortHint = reversePort.closest('.f3').querySelector('.hint');
      const standardReversePortHint = reversePortHint?.textContent;
      const reverseForward = root.querySelector('#aports');
      let previousFields;
      const fieldCheck = tunnelFieldCheck(root, readTunnelFields);
      stopFieldCheck = fieldCheck.stop;
      const matrixSubnet = el('input', { id: 'matrixSubnet', type: 'text', placeholder: 'Automatic or 10.203.42.0/24', spellcheck: 'false' });
      const randomMatrixSubnet = el('button', { type: 'button', class: 'mini3 rnd', text: 'Random', 'aria-label': 'Choose a random private network', 'aria-controls': matrixSubnet.id });
      randomMatrixSubnet.addEventListener('click', async () => {
        const previous = matrixSubnet.value;
        randomMatrixSubnet.disabled = true;
        try {
          const { subnet } = await api.matrixSuggestSubnet(previous);
          if (matrixSubnet.value === previous) matrixSubnet.value = subnet;
        } catch (e) { oops(e); }
        finally { randomMatrixSubnet.disabled = false; }
      });
      const matrixSubnetRow = el('div', { class: 'f3', hidden: true }, el('label', { for: 'matrixSubnet', text: 'Private network' }),
        el('div', { class: 'withb' }, matrixSubnet, randomMatrixSubnet));
      directNameRow.after(matrixSubnetRow);
      const tokenWrap = el('div', { class: 'withb' });
      const copyToken = el('button', { type: 'button', class: 'mini3', text: 'Copy' });
      directToken.before(tokenWrap);
      tokenWrap.append(directToken, copyToken);
      copyToken.addEventListener('click', async () => {
        if (directToken.value) flashCopied(copyToken, await copyText(directToken.value.trim()));
      });
      const forwardUDP = tuningSwitch('Carry UDP as well as TCP',
        'Off forwards TCP. On adds UDP for the same ports.');
      forwardUDP.row.hidden = true;
      const forwardUDPGroup = el('div', { class: 'grp3', hidden: true },
        el('div', { class: 'gl3', text: 'Port forwarding' }), forwardUDP.row);
      const acceptForwardUDP = () => !forwardUDP.row.hidden && forwardUDP.checked();
      forwardUDP.row.querySelector('button').addEventListener('click', scheduleForwardCheck);
      const directPortValues = { native: '', routed: '', matrix: '' };
      let directPortMode = 'native';

      /* The preset the form is already showing counts as chosen.
       *
       * It started as null and was only filled when somebody pressed one of
       * the buttons — but one of them is marked `on` in the markup, so the
       * form opens with Balance visibly selected. Accepting what is on screen
       * therefore sent no preset at all, and the tunnel was written without
       * one: the config had no preset line, the edit dialog read back an empty
       * value, and its menu fell to whichever option the preview was drawn
       * with. What the operator saw when they made the tunnel and what they
       * saw when they edited it disagreed, and neither was wrong about the
       * other — nothing had been recorded either way.
       *
       * Read from the markup rather than hard-coded, so the default is
       * whichever button carries `on`, and it stays right if that changes. */
      /* Reverse and direct each have a row of presets, and both are in the
         page. The first `.rp.on` in the document is the reverse row's, so a
         direct tunnel read Balance from a row it could not see. Only the row
         in the shape on screen counts — a step being hidden is not the row
         being hidden, which is why steps are passed over. */
      const inShape = n => {
        for (let at = n; at && at !== root; at = at.parentElement) {
          if (at.hidden && !at.classList.contains('step')) return false;
        }
        return true;
      };
      const markedPreset = () => {
        if (savedCustomTune && chosen.direction === 'reverse') return null;
        const live = [...root.querySelectorAll('.rp')].filter(inShape);
        const b = live.find(x => x.classList.contains('on')) || live[0];
        return (b?.querySelector('.key2, .k3')?.textContent || b?.dataset.pre || '')
          .trim().toLowerCase() || null;
      };

      const show = (sel, on) => root.querySelectorAll(sel)
        .forEach(n => { n.hidden = !on; });

      /* What each transport actually has, taken from the predicates in
         internal/manage/config.go rather than guessed:
           isMux   tcpmux, wsmux, wssmux, kcp, xdi, spoof, pck  -> the mux_* knobs
           isKCP   kcp, xdi, spoof, pck                          -> the kcp_* knobs and FEC
           needsTLS wss, wssmux                                  -> a certificate
         and the two raw carriers own their own drawer. A field that does not
         belong to the chosen transport is not shown, because writing it would
         put a key in the config that transport never reads. */
      const isMux = t => ['tcpmux', 'sudoku', 'ledger', 'tide', 'chameleon', 'wsmux', 'wssmux', 'kcp', 'xdi', 'spoof', 'pck'].includes(t);
      const isKCP = t => ['kcp', 'xdi', 'spoof', 'pck'].includes(t);
      const isManaged = t => ['naive', 'anytls', 'xhttp', 'reality', 'gost'].includes(t);
      const needsTLS = t => ['wss', 'wssmux'].includes(t);
      /* Both taken from internal/manage/config.go, because the server refuses
         these combinations by name and a form that offers them is a form that
         collects an answer only to have it rejected. */
      const isWS = t => ['ws', 'wss', 'wsmux', 'wssmux'].includes(t);
      const isDatagram = t => ['udp', 'udp-padder', 'kcp', 'xdi', 'quic', 'pck'].includes(t);

      /* dw-ft fine tune · dw-sp spoof · dw-pk packet carrier · dw-cn connection */
      const drawer = id => root.querySelector('#dw-' + id);

      function applyFields() {
        const t = chosen.transport || '';
        const on = (sel, yes) => root.querySelectorAll(sel).forEach(n => {
          const row = n.closest('.f3, .tg3, .fhead') || n;
          row.hidden = !yes;
        });
        on('[name^="tune.mux"]', isMux(t));
        on('[name^="tune.kcp"]', isKCP(t));
        on('[data-when="tls"]', needsTLS(t));

        /* The packet-carrier drawer only means anything on its own transport —
           on plain TCP it was offering settings nothing reads. The spoof drawer
           is not here at all any more: spoof is a direct carrier, so applyShape
           decides it. */
        const pk = drawer('pk');
        if (pk) { pk.hidden = t !== 'pck'; if (t !== 'pck') pk.classList.remove('open'); }


        /* Managed transports are built here on the Iran side only, so their
           note, and REALITY's cover, show only there. */
        const https = isManaged(t) && chosen.side === 'server';
        const hr = root.querySelector('#httpsRow');
        if (hr) {
          hr.hidden = !https;
          hr.querySelector('code').textContent = t === 'gost' || t === 'anytls' ? 'BP_HELPERS=' + t : 'BP_HELPERS=naive,xray';
        }
        const cr = root.querySelector('#coverRow');
        if (cr) cr.hidden = !(https && t === 'reality');
        const tn = root.querySelector('#tlsNameRow');
        if (tn) tn.hidden = !(https && t === 'xhttp');
      }

      /* The settings every transport shows, hidden where this one ignores them.
         The same rules the server applies (spec.SupportsProxyProtocol,
         FineTune.apply, managedFromPanel) and the CLI asks by: a switch that
         is drawn and then dropped on save is a setting that seems to work. Run
         after the side rules, which would otherwise show them again. */
      function transportRows() {
        const t = chosen.transport || '';
        const iran = chosen.side === 'server';
        const row = sel => root.querySelector(sel)?.closest('.f3, .tg3');
        const set = (sel, yes) => { const r = row(sel); if (r) r.hidden = !yes; };
        const setup = reverseSetup();
        const proxyOK = ['tcp', 'tcpmux', 'sudoku', 'ledger', 'tide', 'chameleon', 'kcp', 'wsmux', 'wssmux', 'stealth', 'quic', 'pck', 'xdi'].includes(t);
        set('[data-name="proxyProtocol"]', iran && !setup && proxyOK);
        // udp and udp-padder forward UDP ports by nature; the managed helpers carry TCP only.
        set('#ft-portProtocol', iran && !setup && t !== 'udp' && t !== 'udp-padder' && !isManaged(t));
        set('#ft-zeroCopy', !setup && t === 'tcp');
        set('[name="tune.covers"]', !setup && t === 'chameleon'); // Chameleon's covers and their ports
        // Encryption: offered where the transport carries more than none, with
        // only the modes it carries; a mode it does not falls back to none.
        const modes = (opts.encryption || {})[t] || [];
        set('#ft-encryption', !setup && modes.length > 1); // managed helpers get their list from the server
        const enc = root.querySelector('#ft-encryption');
        if (enc) {
          enc.querySelectorAll('.sel4opt').forEach(b => { b.hidden = !modes.includes(b.dataset.value); });
          const inp = enc.nextElementSibling;
          if (inp && inp.name === 'tune.encryption' && !modes.includes(inp.value)) {
            inp.value = 'none';
            inp.dataset.drawn = '1';
            if (enc.childNodes[0]) enc.childNodes[0].textContent = 'None';
          }
        }
        // Splash needs encrypted traffic: wss, wssmux, or an encryption
        // (config.SplashAllowed); the switch shows where it can be on.
        const encOn = (root.querySelector('input[name="tune.encryption"]')?.value || 'none') !== 'none';
        set('#ft-splash', !setup && !isManaged(t) && (['wss', 'wssmux'].includes(t) || (modes.length > 1 && encOn)));
        // Speed: stripe where the transport carries it (manage.StripeTransports);
        // elsewhere it falls back to none.
        const speedOK = !setup && (opts.speed || []).includes(t);
        set('#ft-speed', speedOK);
        const spd = root.querySelector('#ft-speed');
        const spdIn = spd?.nextElementSibling;
        if (spdIn && spdIn.name === 'tune.speed' && !speedOK && spdIn.value !== 'none') {
          spdIn.value = 'none';
          spdIn.dataset.drawn = '1';
          if (spd.childNodes[0]) spd.childNodes[0].textContent = 'None';
        }
        set('[name="tune.stripeConns"]', speedOK && spdIn?.value === 'stripe');
        set('#ft-mss', !isDatagram(t));
        // The pool is the dialling side's; Iran never opens one.
        set('#ft-connectionPool', !iran);
        set('#ft-aggressivePool', !iran);
        // What the setup link hands the kharej: an edge only means anything
        // to a websocket transport, and the managed helpers take no backups.
        set('[name="kharejEdge"]', isWS(t));
        set('[name="kharejBackups"]', !isManaged(t));
      }

      /* Throughput is offered only where it applies — presetSuitsTransport. */
      function applyPresets() {
        const t = chosen.transport || '';
        root.querySelectorAll('.rp').forEach(b => {
          const key = b.querySelector('.key2')?.textContent.trim();
          const hide = key === 'throughput' && t !== 'kcp';
          b.hidden = hide;
          if (hide && b.classList.contains('on')) {
            b.classList.remove('on');
            root.querySelector('.rp:not([hidden])')?.classList.add('on');
          }
        });
        /* Whatever is marked is what will be sent. The `on` class is what the
           operator can see, so it is the one source of truth here — and it is
           re-read after the list changes, because Throughput disappearing moves
           the selection and the payload has to follow the screen. */
        chosen.preset = markedPreset();
      }

      /* The direct carriers, painted from the server rather than written into
         the page.

         They were a fourth hardcoded list — after the CLI wizard's, the panel's
         options endpoint and the create path's — and the four drifted: a
         carrier added to the others was offered nowhere here, and the endpoint
         behind this screen refused what this screen did not know about. There
         is one list now and this reads it. */
      /* What /api/direct/options said: the presets with what each sets in the PCK
         engine, and the lists its fine-tune menus offer. */
      let directOpts = null;
      const directCarriers = () => directOpts?.carriers || [];
      const reverseGrid = root.querySelector('#trlist');
      const directGrid = directChoices.querySelector('.trgrid');
      function familyRow(grid) {
        const row = el('div', { class: 'fam', role: 'group', 'aria-label': 'Transport family' });
        const label = el('div', { class: 'gl3', text: 'Transport family' });
        grid.before(label, row);
        const heading = grid.closest('.grp3')?.querySelector(':scope > .gl3');
        if (heading && heading !== label) heading.hidden = true;
        return row;
      }
      const familyRows = { reverse: familyRow(reverseGrid), direct: familyRow(directGrid) };

      function paintMenu(direction, entries, requested) {
        const direct = direction === 'direct';
        const grid = direct ? directGrid : reverseGrid;
        const field = direct ? 'carrier' : 'transport';
        const groups = groupTransportOptions(opts.transportMenu?.[direction], entries);
        const current = chosen[field];
        const family = chooseTransportGroup(groups, current, requested);
        const options = family?.entries || [];
        if (!options.some(item => item.value === current)) {
          // On an edit, retain the unavailable-selection warning until the
          // operator explicitly chooses a family or transport.
          const preserve = replacement?.direction === direction && requested === undefined;
          chosen[field] = preserve ? null : (options.find(item => !coreError(item.value, opts.cores, chosen.side)) || options[0])?.value || null;
        }
        if (direction === 'reverse' && current !== chosen[field] && requested !== undefined) resetPresetFields();
        const row = familyRows[direction];
        const restoreFocus = row.contains(document.activeElement);
        row.innerHTML = groups.map(group => `<button type="button" class="${group === family ? 'on' : ''}"
          aria-pressed="${group === family}" data-fn="${direct ? 'setDirectFamily' : 'setReverseFamily'}"
          data-args="'${esc(group.id)}'"><b>${esc(group.label)}</b></button>`).join('');
        if (restoreFocus) row.querySelector('.on')?.focus({ preventScroll: true });
        grid.innerHTML = options.map(item => {
          const root2 = item.needsRoot || /needs root/i.test(item.desc || '') ? '<span class="root2">needs root</span>' : '';
          return `<button type="button" class="${direct ? 'dc' : 'tr'}${item.value === chosen[field] ? ' on' : ''}"
            ${direct ? 'data-car="' + esc(item.value) + '"' : ''}
            data-fn="${direct ? 'setCar' : 'setTr'}" data-args="'${esc(item.value)}'" title="${esc(item.desc || '')}">
            <span class="tn2">${transportOption(item.value, item.label)}${root2}</span></button>`;
        }).join('');
        markCores(grid);
      }

      function paintDirectMenu(requested) {
        const entries = [...directCarriers(), ...managedDirect.values()];
        paintMenu('direct', entries, requested);
      }
      async function paintCarriers() {
        try { directOpts = await api.directOptions(); } catch (e) { oops(e); }
        paintDirectMenu();
        applyShape();
        showPresetDefaults();
      }
      const carriersReady = paintCarriers();

      function paintTransports(requested) {
        const entries = (opts.families || []).flatMap(family => family.entries)
          .filter(item => chosen.side === 'server' || !item.iranOnly)
          .concat(chosen.side === 'server' ? [...managedReverse.values()] : []);
        paintMenu('reverse', entries, requested);
        applyFields();
        applyPresets();
      }

      /* The drawers' controls were drawings.
       *
       * Every switch in the advanced drawers is a <div class="sw3"> and every
       * dropdown a <div class="sel4"> — the preview drew them that way, and
       * nothing ever made them controls. They have no name, so nothing they
       * showed was ever submitted, and the dropdowns opened no menu at all
       * because there was none to open. Fourteen switches and nine menus, all
       * of them ornamental.
       *
       * The ids already say what each one is: ft-nodelay, pk-flags, sp-profile,
       * cn-simpleAuth — a drawer prefix and the field's own name. So the wiring
       * is derived rather than listed: a hidden input named after the field
       * carries the value, and the drawing in front of it drives that input.
       * Nothing here invents a setting; every name below exists in FineTune,
       * SpoofTune, PckTune or ConnTune.
       */
      const DRAWER_GROUP = { ft: 'tune', sp: 'spoof', pk: 'pck', cn: 'conn' };

      const nameOfControl = (id, explicit) => {
        // A control outside the drawers says what it sets outright: the naming
        // convention only holds where there is a drawer to take the prefix from.
        if (explicit) return explicit;
        const at = id.indexOf('-');
        if (at < 0) return '';
        const group = DRAWER_GROUP[id.slice(0, at)];
        const field = id.slice(at + 1);
        return group && field ? `${group}.${field}` : '';
      };

      /* What each menu can be set to. The lists the server sends are used where
         it sends one, so the panel never offers an interface the machine does
         not have or a profile the engine does not know. */
      function choicesFor(id) {
        const auto = { value: '', label: 'Automatic — let the kernel choose the route' };
        const ifaces = () => [auto, ...(opts.interfaces || []).map(v => ({ value: v, label: v }))];
        switch (id) {
          case 'ft-logLevel':
            return ['debug', 'info', 'warn', 'error'].map(v => ({ value: v, label: v }));
          case 'ft-encryption':
            return (opts.encryptionChoices || []).map(c => ({ value: c.value, label: c.label }));
          case 'ft-speed':
            return (opts.speedChoices || []).map(c => ({ value: c.value, label: c.label }));
          case 'ft-portProtocol':
          case 'dt-portProtocol':
            return [{ value: 'tcp', label: 'TCP' }, { value: 'udp', label: 'UDP' },
              { value: 'both', label: 'TCP + UDP' }];
          case 'sp-profile':
            return (opts.spoofProfiles || []).map(v => ({ value: v, label: v }));
          case 'sp-uplink':
          case 'sp-downlink':
            return [{ value: '', label: 'Same as the packet profile' },
              ...(opts.spoofProfiles || []).map(v => ({ value: v, label: v }))];
          case 'pck-mode':
            return [{ value: '', label: 'From the preset' },
              ...(directOpts?.pckModes || []).map(v => ({ value: v, label: v }))];
          case 'pck-block':
            return [{ value: '', label: 'From the preset (aes)' },
              ...(directOpts?.pckBlocks || []).filter(v => v !== 'aes').map(v => ({ value: v, label: v }))];
          case 'pk-flags':
            return [{ value: '', label: 'Default — push+ack, what a connection carrying data sends' },
              ...(opts.pckFlags || []).map(v => ({ value: v, label: v }))];
          default:
            return id.endsWith('interface') || id.endsWith('Iface') ? ifaces() : [];
        }
      }

      function wireDrawerControls() {
        /* Plain inputs in the drawers had ids and no names either — sp-mtu,
           sp-portMin, sp-sockBuf and the rest. Same convention, same fix: the
           id says which field it is, so it gets that name. */
        root.querySelectorAll('input[id]:not([name])').forEach(i => {
          const name = nameOfControl(i.id, i.dataset.name);
          if (name) i.name = name;
        });

        root.querySelectorAll('.sw3[id], .sw3[data-name]').forEach(sw => {
          const name = nameOfControl(sw.id || '', sw.dataset.name);
          if (!name || sw.dataset.wired) return;
          sw.dataset.wired = '1';
          const input = el('input', { type: 'checkbox', name, hidden: true });
          input.checked = sw.classList.contains('on');
          input.dataset.drawn = '1';
          sw.after(input);
          sw.setAttribute('role', 'switch');
          sw.setAttribute('aria-checked', String(input.checked));
          sw.tabIndex = 0;
          const flip = () => {
            sw.classList.toggle('on');
            input.checked = sw.classList.contains('on');
            delete input.dataset.drawn;
            sw.setAttribute('aria-checked', String(input.checked));
          };
          sw.addEventListener('click', flip);
          sw.addEventListener('keydown', ev => {
            if (ev.key === ' ' || ev.key === 'Enter') { ev.preventDefault(); flip(); }
          });
        });

        root.querySelectorAll('.sel4[id], .sel4[data-name]').forEach(sel => {
          const name = nameOfControl(sel.id || '', sel.dataset.name);
          const choices = choicesFor(sel.id);
          if (!name || !choices.length || sel.dataset.wired) return;
          sel.dataset.wired = '1';

          const input = el('input', { type: 'text', name, hidden: true });
          // The label it was drawn with is the default, so an untouched menu
          // means what it appears to mean.
          const shown = sel.childNodes[0]?.textContent?.trim() || '';
          const start = choices.find(c => c.label === shown) || choices[0];
          input.value = start.value;
          input.dataset.drawn = '1';
          sel.after(input);
          sel.setAttribute('role', 'combobox');
          sel.tabIndex = 0;

          const menu = el('div', { class: 'sel4menu', hidden: true });
          choices.forEach(c => {
            const opt = el('button', { type: 'button', class: 'sel4opt', text: c.label });
            opt.dataset.value = c.value;
            opt.addEventListener('click', ev => {
              ev.stopPropagation();
              input.value = c.value;
              delete input.dataset.drawn;
              sel.childNodes[0].textContent = c.label;
              close4();
              // Splash is offered with an encryption; see transportRows.
              if (sel.id === 'ft-encryption' || sel.id === 'ft-speed') transportRows();
              if (sel.id === 'ft-portProtocol' || sel.id === 'dt-portProtocol') scheduleForwardCheck();
            });
            menu.append(opt);
          });
          sel.append(menu);

          const close4 = () => { menu.hidden = true; sel.classList.remove('open4'); };
          const open4 = () => {
            // One at a time: two menus open at once is two answers to one
            // question, and the second click lands on whichever is on top.
            root.querySelectorAll('.sel4menu').forEach(m => { m.hidden = true; });
            root.querySelectorAll('.sel4.open4').forEach(x => x.classList.remove('open4'));
            menu.hidden = false;
            sel.classList.add('open4');
          };
          sel.addEventListener('click', ev => {
            if (ev.target.closest('.sel4opt')) return;
            menu.hidden ? open4() : close4();
          });
          sel.addEventListener('keydown', ev => {
            if (ev.key === ' ' || ev.key === 'Enter') { ev.preventDefault(); menu.hidden ? open4() : close4(); }
            if (ev.key === 'Escape') close4();
          });
        });

        // A click anywhere else closes whatever is open.
        root.addEventListener('click', ev => {
          if (ev.target.closest('.sel4')) return;
          root.querySelectorAll('.sel4menu').forEach(m => { m.hidden = true; });
          root.querySelectorAll('.sel4.open4').forEach(x => x.classList.remove('open4'));
        });
      }

      /* What a direct tunnel should start out as.
       *
       * /api/direct/defaults answers with a subnet nothing on this machine is
       * using, a free interface name and a preset. The route and the handler
       * were both registered; the wrapper that calls them was never written, so
       * the panel never asked. The two fields that endpoint exists for are the
       * two an operator is least able to guess — the tunnel's own /30 has to
       * avoid every subnet already on the box, and picking one by hand is how
       * you end up with a tunnel that comes up and blackholes the route it was
       * built for.
       *
       * Only empty fields are filled, and only once per side: this runs from
       * applyShape, which fires on every change, and overwriting what somebody
       * has typed because they clicked something else is worse than not
       * suggesting at all. */
      /* The fields this fills, and only these.
       *
       * The endpoint also answers with a preset and a tunnel port. The preset
       * is a row of buttons rather than a field, and the tunnel port exists on
       * both shapes of this form and already has a Random button beside it —
       * filling either from here would be reaching past what the endpoint is
       * for. The subnet is what it is for: a tunnel's own /30 has to avoid
       * every subnet already on the box, and picking one by hand is how you get
       * a tunnel that comes up and blackholes the route it was built for. */
      const SUGGESTED_FIELDS = ['localIp', 'peerIp'];

      const suggestedFor = {};
      let suggestion = null;

      /* Fetched once per side, applied every time the shape is drawn.
       *
       * Applying it on the fetch alone does not work, and the reason is worth
       * writing down: this bind rearranges the form into five steps after the
       * template loads, so the field that exists when the answer arrives is not
       * the field the operator ends up typing into. Re-applying is free — it
       * only ever writes into a field that is still empty — and it lands
       * whenever the field appears, in whatever order the rest of the bind
       * happens to run. */
      function applySuggestion() {
        if (!suggestion || replacement && currentSetupID() === replacement.transport) return;
        for (const name of SUGGESTED_FIELDS) {
          const value = suggestion[name];
          if (!value) continue;
          for (const f of root.querySelectorAll(`[name="${name}"]`)) {
            if (!f.value) f.value = value;
          }
        }
        /* A free tunnel port too, but only on the direct form (the row marked !gre; the reverse
           form has a tunnel port of its own, which this is not the answer to). */
        if (suggestion.tunnelPort && directPortMode === 'native' && !directPort.value) {
          directPort.value = suggestion.tunnelPort;
        }
      }

      async function suggestDirect(side) {
        applySuggestion();
        if (suggestedFor[side]) return;
        suggestedFor[side] = true;
        try {
          suggestion = await api.directDefaults(side === 'server' ? 'iran' : 'kharej');
        } catch (e) {
          suggestedFor[side] = false;
          return;
        }
        applySuggestion();
      }

      function applyShape() {
        const direct = chosen.direction === 'direct';
        const routed = directSetup();
        const setup = reverseSetup();
        const reverseMatrix = setup?.mode === 'matrix';
        const reverseEasyTier = setup?.mode === 'easytier';
        const tunMode = backhaulTUN();
        const ipx = tunMode === 'tun-ipx';
        const tunAnchor = (direct ? directForward : reverseForward).closest('.f3');
        if (backhaulTUNFields.previousElementSibling !== tunAnchor) tunAnchor.after(backhaulTUNFields);
        backhaulTUNFields.hidden = !tunMode;
        backhaulProfileRow.hidden = !ipx;
        backhaulHealthRow.hidden = !tunMode;
        const isEasyTier = easyTierSelected();
        const isWaterWall = waterWallSelected();
        waterWallOptions.hidden = !isWaterWall;
        vortexAddresses.hidden = !direct || chosen.carrier !== 'l2tpv3';
        const isMatrix = matrixSelected();
        show('.step3rev', !direct);
        show('.step3direct', direct);
        /* The line above the carriers was the markup's, written for Reverse,
           and nothing changed it: a direct tunnel — GRE included — was set up
           under "Reverse — the kharej server dials in to Iran". */
        const note = root.querySelector('#dirnote');
        if (note) note.textContent = direct
          ? chosen.carrier === 'gretap'
            ? 'Direct: GRETAP carries Ethernet frames between two IPv4 endpoints.'
            : chosen.carrier === 'l2tpv3'
              ? 'Direct: L2TPv3 carries Ethernet over IP protocol 115.'
              : chosen.carrier === 'easytier'
                ? 'Direct: Iran connects to Kharej using an encrypted mesh network.'
                : officialDagger() === 'tun'
                  ? 'Direct: DaggerConnect pairs both IPv4 endpoints using the Setup command.'
                  : 'Direct: Iran connects to Kharej. Peer-to-peer carriers exchange packets in both directions.'
          : 'Reverse — the kharej dials in to Iran. Try this first.';
        if (note && isWaterWall) note.textContent = 'Direct: WaterWall exchanges raw IPv4 packets between the two servers.';
        if (note && penguSetup()?.ipx) note.textContent = 'PenguTunnel IPX exchanges packets between fixed IPv4 endpoints.';
        const gretap = chosen.carrier === 'gretap';
        root.querySelector('#greEncryptionNote').textContent = isWaterWall ? 'WaterWall Packet Tunnel traffic is unencrypted.' : gretap
          ? 'GRETAP traffic is unencrypted. Use WireGuard, TLS or SSH inside it when encryption is needed.'
          : 'GRE traffic is unencrypted. Use WireGuard, TLS or SSH inside it when encryption is needed.';
        root.querySelector('#directGreKeyHint').textContent = gretap
          ? 'Optional 32-bit number. Blank or 0 omits the key. The Setup command shares the key with Kharej.'
          : '32-bit number. Leave blank to generate a key. The Setup command shares the key with Kharej.';
        randomGreKey.hidden = randomGRESubnet.hidden = !greSelected() || chosen.side !== 'server';

        /* "server" is the Iran side, "client" the kharej side — the words the
           create endpoints use. */
        show('[data-when="server"]', chosen.side === 'server');
        show('[data-when="client"]', chosen.side === 'client');
        /* A field that belongs to one carrier, or to one side of one carrier.
           These read as conditions joined by "-": "client-spoof" is the kharej
           side of the spoof carrier, "sni" is the sni carrier whichever side
           this is. Nothing evaluated them before, so a row marked for one
           carrier was shown on every direct tunnel, on both sides — including
           the one telling the operator it was required. */
        const matchesCarrier = carrier => carrier === 'gre'
          ? ['gre', 'ip6gre', 'gretap', 'l2tpv3', 'waterwall-packet'].includes(chosen.carrier)
          : chosen.carrier === carrier;
        root.querySelectorAll('[data-when]').forEach(n => {
          const when = n.dataset.when;
          if (when === 'server' || when === 'client' || when === 'tls') return;
          const row = n.closest('.f3, .tg3, .f, .row') || n;
          /* "!gre" is every carrier but that one: the rows a kernel GRE link
             has no use for — a tunnel port, a token, error correction. */
          const ok = when.split('-').every(part => {
            if (part === 'server' || part === 'client') return chosen.side === part;
            if (part.startsWith('!')) return !matchesCarrier(part.slice(1));
            return matchesCarrier(part);
          });
          row.hidden = !ok;
        });
        if (isWaterWall) root.querySelector('[name="greKey"]').closest('.f3').hidden = true;
        directPeer.placeholder = routed || isWaterWall ? 'Automatically detected' : '203.0.113.9';
        directPeer.closest('.f3').querySelector('.hint').textContent = routed || pairedDirect()
          ? 'Leave blank to detect the address from the Setup connection.'
          : 'The server this side dials out to.';
        const subnetAnchor = reverseMatrix ? reverseNameRow : directNameRow;
        if (matrixSubnetRow.previousElementSibling !== subnetAnchor) subnetAnchor.after(matrixSubnetRow);
        matrixSubnetRow.hidden = !isMatrix;
        const protocolAnchor = direct ? directPort : reversePort;
        const protocolPortRow = protocolAnchor.closest('.f3');
        if (easyTierProtocolRow.previousElementSibling !== protocolPortRow) protocolPortRow.after(easyTierProtocolRow);
        easyTierProtocolRow.hidden = !isEasyTier;
        const portMode = routed?.mode === 'matrix' ? 'matrix' : routed ? 'routed' : 'native';
        if (portMode !== directPortMode) {
          directPortValues[directPortMode] = directPort.value;
          directPort.value = directPortValues[portMode];
          directPortMode = portMode;
        }
        const gost = routed?.mode?.startsWith('gost-direct');
        directPort.placeholder = isEasyTier ? '2090' : isMatrix ? '2097' : gost ? '1–65535' : routed ? 'Automatic' : 'e.g. 9000';
        directPort.closest('.f3').querySelector('.hint').textContent = routed
          ? (isMatrix ? 'Tinc uses this port for TCP and UDP. Blank uses 2097.' :
            gost ? 'Enter the port GOST listens on in Kharej.' : 'Leave blank to allocate a tunnel port automatically.')
          : isEasyTier ? 'Kharej listens on this port. Blank uses 2090.'
            : 'Kharej binds it; Iran reaches it. On PCK nothing else may use this port on the kharej.';
        omniGreKeyRow.hidden = !routed?.greKey;
        omniGreNetwork.hidden = !direct || !routed?.greKey;
        if (routed?.greKey) {
          root.querySelector('#greEncryptionNote').closest('.f3').hidden = false;
          for (const input of [tunnelLocalIP, tunnelPeerIP, greKeyInput, directArea.querySelector('[name="greLocal"]')]) {
            input.closest('.f3').hidden = true;
          }
        }
        if (routed) {
          directPort.closest('.f3').hidden = !routed.port;
          directToken.closest('.f3').hidden = !routed.secret;
          directForward.closest('.f3').hidden = !routed.forward;
        }
        const forwardRow = directForward.closest('.f3');
        forwardRow.querySelector('label').textContent = ipx || isWaterWall ? 'Forwarded TCP ports' : gost ? 'Forwarded TCP port' : 'Forwarded ports';
        forwardRow.querySelector('.hint').textContent = gost
          ? 'Enter one TCP forward. For example, 443=8443 sends Iran port 443 to Kharej port 8443.'
          : ipx ? 'Optional. Forwards TCP to the Kharej tunnel address.'
            : isMatrix ? 'Optional. Enter local ports, or use a peer private address such as 443=10.203.42.1:8443.' : forwardPortsHint;
        directPort.closest('.f3').querySelector('label').textContent = routed?.ctunnel
          ? `Tunnel port (${routed.network})` : routed?.cptunnel ? 'Backhaul port (TCP)' : 'Tunnel port';
        directForward.placeholder = gost ? '443=8443' : routed ? '443, 2053=8443' : '2087';
        const autoMTURow = root.querySelector('[name="autoMtu"]')?.closest('.tg3');
        if (autoMTURow && greSelected()) autoMTURow.hidden = true;
        if (direct && !routed) suggestDirect(chosen.side);
        if (pairedDirect() && !greSelected()) {
          root.querySelectorAll('[name="localIp"], [name="peerIp"]').forEach(input => {
            input.closest('.f3').hidden = true;
          });
        }
        /* A group every one of whose rows that rule hid is a heading over
           nothing — GRE's "Carrier tuning", whose two switches are both
           "!gre". It goes with them, and comes back with them. */
        root.querySelectorAll('.grp3:not([data-setup-performance])').forEach(g => {
          const rows = [...g.querySelectorAll(':scope > .fgrid > *')];
          if (rows.length) g.style.display = rows.every(r => r.hidden) ? 'none' : '';
        });
        /* Groups that were moved out of .step3rev / .step3direct carry the mode
           they belong to, because the container that used to decide it is no
           longer their parent. */
        root.querySelectorAll('[data-mode]').forEach(g => {
          if (g === omniGreNetwork) return;
          const wrong = g.dataset.mode !== (direct ? 'dir' : 'rev');
          g.hidden = wrong ||
            (!!setup && (!g.closest('.step3rev') || g.classList.contains('dr2b'))) ||
            (!!routed && g !== directChoices && g !== directFields);
          // A drawer left open in the other mode would spring back open with
          // its own settings when the operator switched away and back.
          if (g.hidden) g.classList.remove('open');
        });
        paintSetupTuning();
        paintDaggerFields();
        paintBackhaulFields();
        paintPenguFields();
        paintAddressFamily();
        if (automaticDirect()) {
          directPeer.closest('.f3').hidden = true;
          const local = directFields.querySelector('[name="greLocal"]');
          if (local) local.closest('.f3').hidden = true;
        }
        reversePort.closest('.f3').hidden = !!setup && !setup.port;
        reversePort.placeholder = reverseEasyTier ? '2090' : reverseMatrix ? '2097' : setup ? '1–65535' : '4443 or 85.10.11.51:4443';
        reversePort.closest('.f3').querySelector('label').textContent = setup?.pahlavi ? 'Bridge port'
          : setup?.ctunnel ? `Tunnel port (${setup.network})` : 'Tunnel port';
        if (reversePortHint) reversePortHint.textContent = setup?.pahlavi
          ? 'Kharej connects to this TCP port on Iran.' : reverseMatrix
          ? 'Tinc listens on Iran over TCP and UDP. Blank uses 2097.'
          : reverseEasyTier ? 'Iran listens on this port. Blank uses 2090.'
          : setup?.ctunnel ? `Iran listens on this ${setup.network} port.` : standardReversePortHint;
        reverseForward.closest('.f3').querySelector('label').textContent =
          setup && !setup.dagger && !setup.pengu && !reverseMatrix && !reverseEasyTier ? 'Forwarded TCP ports' : 'Forwarded ports';
        reverseForward.placeholder = setup?.pengu ? '443, 8443=443, udp:51820' : 'e.g. 443, 8443';
        reverseForward.closest('.f3').querySelector('.hint').textContent =
          setup?.pengu ? 'Enter TCP ports or use udp: for UDP. Example: 8443=443, udp:51820.'
            : chosen.transport === 'udp-padder' ? 'UDP only. Example: 51820=51821. The original Depadder can remove X bytes at the end of the payload.'
              : setup?.pahlavi ? 'TCP only. Enter port numbers; each forwards to the same TCP port on Kharej.'
                : forwardPortsHint;
        if (routed?.pengu) {
          directForward.placeholder = '443, 8443=443, udp:51820';
          directForward.closest('.f3').querySelector('.hint').textContent =
            'Enter TCP ports or use udp: for UDP. Example: 8443=443, udp:51820.';
        }
        if (routed?.dagger) directFields.hidden = true;
        const forward = direct ? routed : setup;
        const canToggleUDP = forward
          ? !!(forward.udp || forward.ezTunnel || forward.backhaul && forward.mode === 'tcp')
          : false;
        const canPortProto = !forward && (direct
          ? !!chosen.carrier && !isWaterWall
          : !!chosen.transport && !isManaged(chosen.transport) && !['udp', 'udp-padder'].includes(chosen.transport));
        const udpAnchor = (direct ? directForward : reverseForward).closest('.f3');
        forwardUDP.row.hidden = chosen.side !== 'server' || !canToggleUDP || udpAnchor.hidden;
        forwardUDPGroup.hidden = forwardUDP.row.hidden;
        const dtProtoRow = root.querySelector('#dt-portProtocol')?.closest('.f3');
        if (dtProtoRow) dtProtoRow.hidden = !direct || chosen.side !== 'server' || !canPortProto || udpAnchor.hidden;
        if (canToggleUDP || canPortProto) udpAnchor.querySelector('label').textContent = 'Forwarded ports';
        // The token and the far end's address are the panel's business now.
        root.querySelectorAll('.tokgone, .addrgone').forEach(n => { n.hidden = true; });
        paintMTProxyOptional();
        scheduleForwardCheck();
        if (!direct) transportRows();
        paintRail();
        if (root.dataset.staged) paintNav(Number(root.querySelector('.step[data-s]:not([hidden])')?.dataset.s));

        /* The spoof settings belong to the spoof carrier. They used to hang off
           a reverse transport that no longer exists, which left every one of
           them unreachable — the drawer was in a section where its condition
           could never be true. */
        const sp = drawer('sp');
        if (sp) {
          const wanted = direct && chosen.carrier === 'spoof';
          sp.hidden = !wanted;
          if (!wanted) sp.classList.remove('open');
        }

        /* PCK's fine-tuning belongs to PCK, on the same terms as the spoof
           drawer above: a drawer left open in another carrier's form would post
           pck_* keys that carrier never reads. */
        const pk = drawer('pck');
        if (pk) {
          const wanted = direct && chosen.carrier === 'pck';
          pk.hidden = !wanted;
          if (!wanted) pk.classList.remove('open');
        }

        /* The forged source cannot be learned from the traffic, so the kharej
           side of a spoof carrier has to be told where its peer is. */
        const spoofField = root.querySelector('[name="spoofPeerIp"]')?.closest('.f3, div');
        if (spoofField) spoofField.hidden = !(direct && chosen.carrier === 'spoof'
                                              && chosen.side === 'client');
        if (!direct) { applyFields(); applyPresets(); }
        /* Direct has no applyPresets, so without this an untouched direct
           form sent no preset and the server took its default: Turbo, under a
           row showing Balance. */
        else chosen.preset = markedPreset();
      }

      /* The last step is not a summary.
         A reverse tunnel is set up on Iran first and finished on kharej; a
         direct one waits on kharej and is finished from Iran. On the side that
         finishes it there is nothing left to copy anywhere — what you want to
         know is whether it came up. So that side watches it come up, and the
         side that still has work to do gets the handoff instead. */
      /* The last step is not a summary.
         A reverse tunnel is set up on Iran first and finished on kharej; a
         direct one waits on kharej and is finished from Iran. On the side that
         finishes it there is nothing left to carry anywhere — the only question
         is whether it came up, so that side watches it come up. The side that
         still has work to do gets the handoff instead. */
      async function showSetupProxy(result, name, mode, host, port, destination) {
        const query = new URLSearchParams({ mode });
        if (port) query.set('port', port);
        if (destination) query.set('destination', destination);
        const button = el('button', { type: 'button', class: 'nb', text: 'Set up MTProxy' });
        button.addEventListener('click', () => go(`/t/${encodeURIComponent(name)}/mtproxy?${query}`));
        result.append(button);
        if (!port || mode === 'web') return;
        const status = el('p', { class: 'hint', role: 'status', text: 'Preparing MTProxy…' });
        result.append(status);
        try {
          const draft = await api.mtProxyAction(name, {
            action: 'create', host, port, destination, domain: 'www.google.com',
          }, mode);
          status.textContent = 'MTProxy is ready to set up on Kharej.';
          button.textContent = 'View MTProxy setup';
          const copy = el('button', { type: 'button', class: 'nb', text: 'Copy Telegram link' });
          copy.addEventListener('click', async () => flashCopied(copy, await copyText(draft.link)));
          result.append(copy);
        } catch (e) {
          status.textContent = e.message || 'MTProxy setup could not be prepared.';
        }
      }

      function finish() {
        if (!requireCore(chosen.direction === 'direct' ? chosen.carrier : chosen.transport)) return;
        const steps = [...root.querySelectorAll('.step[data-s]')];
        const step = steps[steps.length - 1];
        if (!step) return;

        /* One shape, because there is only one way to make a tunnel here now.
         *
         * This step used to have two: a pane that watched the tunnel come up,
         * and a pane that handed the operator a setup link and four values to
         * type into a second panel on the other server. The second one is gone.
         * The panel writes both ends over SSH, so there is nothing to carry
         * anywhere and nothing to type twice — and a form that still offered to
         * would be offering a way to build half a tunnel. */
        const hand = step.querySelector('.handpane');
        const conn = step.querySelector('.connpane');
        if (hand) hand.remove();
        if (conn) conn.hidden = false;
        if (conn) runBuild(conn);
      }

      /* Building this end, said out loud.
       *
       * Two stages, each a fact from the answer rather than a timer: the config
       * written, and the service up. Then the setup link — the other end is
       * the operator's to build, and the line that does it is what this screen
       * owes them, the way the menu's wizard prints it. */
      let building = false;
      async function runBuild(conn) {
        if (!conn || building) return;
        building = true;
        const rows = [...conn.querySelectorAll('.sg')];
        const title = conn.querySelector('#connTitle');
        const sub = conn.querySelector('#connSub');
        const result = conn.querySelector('#connResult');
        const spin = conn.querySelector('.spin');
        const t0 = Date.now();

        spin?.removeAttribute('hidden');
        result?.replaceChildren();
        rows.slice(2).forEach(r => r.remove());
        ['Checking the configuration', 'Starting it here'].forEach((lb, i) => {
          const tx = rows[i]?.querySelector('.tx6');
          if (tx) tx.textContent = lb;
          const duration = rows[i]?.querySelector('.dur');
          if (duration) duration.textContent = '';
          if (rows[i]) rows[i].hidden = false;
          rows[i]?.classList.remove('done', 'doing', 'failed');
        });
        if (title) title.textContent = 'Building…';
        if (sub) sub.textContent = 'This server’s end, from what you filled in.';

        const settle = (i, ok) => {
          if (!rows[i]) return;
          rows[i].classList.remove('doing');
          rows[i].classList.add(ok ? 'done' : 'failed');
          const d = rows[i].querySelector('.dur');
          if (d) d.textContent = ((Date.now() - t0) / 1000).toFixed(1) + 's';
        };
        const start = i => rows[i]?.classList.add('doing');
        const pause = ms => new Promise(r => setTimeout(r, ms));

        start(0);
        let out;
        try {
          const conflict = await fieldCheck.check();
          if (!root.isConnected || conn.closest('.step').hidden) {
            building = false;
            return;
          }
          if (conflict) {
            building = false;
            const pane = conflict.closest('.step');
            const panes = paneList();
            panes.forEach(p => { p.hidden = p !== pane; });
            root.dispatchEvent(new CustomEvent('step', { detail: { at: panes.indexOf(pane), of: panes.length } }));
            conflict.focus();
            return;
          }
          out = await submitTunnel();
        } catch (e) {
          settle(0, false);
          spin?.setAttribute('hidden', '');
          if (title) title.textContent = replacement ? 'Tunnel could not be rebuilt' : 'Nothing was created';
          const timedOut = e.name === 'TimeoutError';
          if (sub) sub.textContent = timedOut ? 'The panel did not receive a reply.' : 'This server refused the settings.';
          if (result) {
            result.innerHTML = `<div class="doneline warn"><span class="tick">!</span><div>
              <b>${esc(timedOut ? 'The save request timed out' : e.message || 'The panel could not build the tunnel')}</b>
              <span>${timedOut ? 'Reopen the tunnel to check whether the settings were saved.' : 'Go back and correct the settings, then try again.'}</span>
            </div></div>`;
          }
          building = false;
          return;
        }

        const { r, name } = out;
        settle(0, true);
        const savedLabel = rows[0]?.querySelector('.tx6');
        if (savedLabel) savedLabel.textContent = r.unchanged ? 'Checked the configuration' : 'Configuration saved';
        if (out.savedInPlace) {
          if (rows[1]) rows[1].hidden = true;
          spin?.setAttribute('hidden', '');
          if (title) title.textContent = r.unchanged ? 'No settings changed' : 'Settings saved on Iran';
          if (sub) sub.textContent = r.node ? `Also saved on ${r.node}.`
            : r.setup ? 'Run the command on Kharej to apply the shared settings there.' : '';
          if (result) {
            result.innerHTML = r.setup ? setupLinkHTML({ ...r.setup, update: true }) : '';
            if (r.setup) bindSetupLink(result);
            if (omniMTProxy() && mtMode.value) {
              await showSetupProxy(result, replaceName, mtMode.value, r.setup?.host || store.get().stats?.ipv4,
                deferProxyPorts() ? 0 : Number(mtEntry.value), deferProxyPorts() ? 0 : Number(mtExit.value));
            }
          }
          store.refresh();
          building = false;
          return;
        }
        if (r.pending) {
          const label = rows[0]?.querySelector('.tx6');
          if (label) label.textContent = 'Setup command ready';
          if (rows[1]) rows[1].hidden = true;
          spin?.setAttribute('hidden', '');
          if (title) title.textContent = 'Waiting for Kharej';
          if (sub) sub.textContent = replacement
            ? 'Run the Setup command on Kharej to apply the replacement. The current tunnel runs until then.'
            : 'Run this Setup command on the other server.';
          if (result) {
            result.innerHTML = setupLinkHTML(r);
            bindSetupLink(result);
            if (mtMode.value) {
              const hint = 'MTProxy setup will appear after Kharej joins.';
              result.append(el('p', { class: 'hint', 'data-mtproxy-wait': '', text: hint }));
            }
          }
          if (!replacement) {
            let closed = false;
            let hasTunnel = false;
            let preparedProxy = false;
            const prepareProxy = !!mtMode.value;
            const routedProxy = omniMTProxy() || directSetup()?.mode?.startsWith('gost-direct');
            const mode = mtMode.value, port = deferProxyPorts() ? 0 : Number(mtEntry.value), destination = deferProxyPorts() ? 0 : Number(mtExit.value);
            const unsubscribe = store.subscribe(({ tunnels }) => {
              const tunnel = tunnels.find(t => t.name === (r.name || name) &&
                (t.state === 'setup-failed' || (routedProxy ? t.routedID && t.transport === currentSetupID() : !t.routedID)));
              if (!tunnel || tunnel.state === 'waiting-peer') return;
              if (tunnel.state === 'setup-failed') {
                if (title) title.textContent = 'Setup failed';
                if (sub) sub.textContent = 'Check the error in the Kharej terminal.';
                return;
              }
              const connected = peerConnected(tunnel) && !dataPathDown(tunnel);
              if (title) title.textContent = connected ? 'Tunnel connected' : 'Tunnel created on Iran';
              if (sub) sub.textContent = connected ? 'Both ends are connected.'
                : tunnel.dataPathDown || 'The local configuration is ready. Checking the connection to Kharej.';
              if (label) label.textContent = 'Local configuration created';
              if (!hasTunnel && waterWallSelected()) {
                hasTunnel = true;
                api.tunnelLink(tunnel.name).then(info => {
                  if (closed || info.pending) return;
                  const setup = result?.querySelector('.sl');
                  if (setup) setup.outerHTML = setupLinkHTML(info);
                }).catch(() => {});
              }
              if (result && prepareProxy && connected && tunnel.mtproxy && !preparedProxy) {
                preparedProxy = true;
                result.querySelector('[data-mtproxy-wait]')?.remove();
                void showSetupProxy(result, tunnel.routedID || tunnel.name, mode, r.host, port, destination);
              }
            });
            stopSetupStatus = () => { closed = true; unsubscribe(); };
          }
          void store.loadTunnels();
          building = false;
          return;
        }
        await pause(240);
        start(1); await pause(200);
        const up = r.active !== false;
        settle(1, up);
        spin?.setAttribute('hidden', '');
        store.refresh();

        if (title) title.textContent = replacement ? 'Tunnel rebuilt on Iran'
          : up ? 'Built on this server' : 'Created, not up yet';
        if (sub) sub.textContent = replacement ? 'Run the Setup command to switch the existing Kharej tunnel.'
          : up ? 'Now build the other end with the line below.'
          : 'Config written, service not started — its log says why.';
        if (result) {
          result.innerHTML = `<div class="sl-wait">Building the setup link…</div>`;
          bindSetupLink(result);
          try {
            result.innerHTML = setupLinkHTML(r.setup || await api.tunnelLink(name));
          } catch (e) {
            result.innerHTML = `<div class="doneline warn"><span class="tick">!</span><div>
              <b>${esc(e.message)}</b><span>Open the tunnel's menu → Setup link to try again.</span></div></div>`;
          }
        }
        if (result && mtMode.value) {
          const pahlavi = !!reverseSetup()?.pahlavi;
          const prepare = (pahlavi || cTunnelSetup()?.ctunnel || cTunnelSetup()?.wattunnel || cTunnelSetup()?.ezTunnel) && !replacement && up;
          const port = prepare && !deferProxyPorts() ? Number(mtEntry.value) : 0;
          const destination = pahlavi ? port : Number(mtExit.value);
          const tunnelID = omniMTProxy() ? 'routed:backpack-omni-' + name
            : directSetup()?.mode?.startsWith('gost-direct') ? 'routed:bp-gost-direct-' + name : name;
          await showSetupProxy(result, tunnelID, mtMode.value, r.host, port, prepare ? destination : 0);
        }
        building = false;
      }

      /* The single-ended flow, unchanged: nothing is created here, the tunnel
         already exists, and this only waits to see it come up. */

      /* The numbered header moved with the step in the preview; it is wired to
         the same event the Back and Continue buttons raise. */
      root.addEventListener('step', ev => {
        stopSetupStatus();
        const { at, of } = ev.detail;
        if (skipEmpty(at)) return;
        lastStep = at;
        root.querySelectorAll('.steps .st2').forEach(x =>
          x.classList.toggle('on', Number(x.dataset.s) === at));
        const back = root.querySelector('#backb');
        if (back) back.disabled = at === 0;
        paintNav(at);
        if (at === of - 1) finish();
      });

      root.addEventListener('pick', ev => {
        const { fn, value, el } = ev.detail;
        if (fn === 'setSide') {
          chosen.side = value;
          paintTransports();
          markCores(root);
        }
        if (fn === 'mode3') chosen.direction = value === 'dir' ? 'direct' : 'reverse';
        if (fn === 'setReverseFamily') paintTransports(value);
        if (fn === 'setDirectFamily') paintDirectMenu(value);
        if (fn === 'setTr') {
          if (chosen.transport !== value) resetPresetFields();
          chosen.transport = value;
          applyFields();
          applyPresets();
        }
        if (fn === 'setCar') chosen.carrier = value;
        if (fn === 'setPre' && chosen.direction === 'reverse') resetPresetFields();
        applyShape();
        if (['setPre', 'setTr', 'setSide', 'mode3', 'setCar', 'setReverseFamily', 'setDirectFamily'].includes(fn)) showPresetDefaults(fn === 'setPre');
      });

      // A deliberate preset selection replaces the preceding profile's values,
      // including restored overrides. Keep independent options and allow the
      // operator to type the previous number again as a new manual override.
      function resetPresetFields() {
        savedCustomTune = null;
        for (const input of root.querySelectorAll('input[name^="tune."]')) {
          if (!/^tune\.(keepAlive|heartbeat|channelSize|connectionPool|aggressivePool|nodelay|mux\w+|kcp\w+)$/.test(input.name)) continue;
          if (input.type === 'checkbox') input.dataset.drawn = '1';
          else input.value = '';
        }
      }

      function setTuneSwitch(input, checked) {
        input.checked = !!checked;
        const control = input.previousElementSibling;
        if (control?.getAttribute('role') === 'switch') {
          control.classList.toggle('on', input.checked);
          control.setAttribute('aria-checked', String(input.checked));
        }
      }

      async function showPresetDefaults(selected = false) {
        const request = ++defaultsRequest;
        if (chosen.direction === 'direct' && chosen.carrier === 'pck') paintPckDefaults(selected);
        if (savedCustomTune && chosen.direction === 'reverse') {
          paintPresetSets(savedCustomTune);
          return;
        }
        let d = {};
        try {
          d = await api.tunnelDefaults({
            preset: chosen.preset || '',
            role: chosen.side || 'server',
            transport: chosen.transport || '',
          }) || {};
        } catch (e) { return; }
        if (request !== defaultsRequest || !root.isConnected) return;
        root.querySelectorAll('input[name^="tune."]').forEach(inp => {
          const key = inp.name.slice('tune.'.length);
          const v = d[key];
          if (inp.dataset.drawn && typeof v === 'boolean' && (key === 'nodelay' || key === 'aggressivePool')) {
            setTuneSwitch(inp, v);
          }
          inp.placeholder = (v === undefined || v === null || v === '') ? '' : String(v);
        });
        paintPresetSets(d);
      }

      /* The fine-tune boxes show what the chosen preset sets as their grey text,
         and choosing another preset clears whatever was typed in them: a value
         left from the previous preset would hold the new one to the old numbers,
         which is not what choosing a preset means. A value is posted only while
         it is typed. */
      function paintPckDefaults(selected) {
        const p = chosen.preset || 'turbo';
        const o = (directOpts?.presets || []).find(x => x.value === p);
        if (!o || !o.pckConns) return;
        const clear = selected && pckPresetShown !== null && pckPresetShown !== p;
        pckPresetShown = p;
        const set = (name, v) => root.querySelectorAll(`input[name="${name}"]`).forEach(i => {
          i.placeholder = v;
          if (clear) i.value = '';
        });
        set('pckConns', o.pckConns); set('pckKcpSndWnd', o.pckSndWnd);
        set('pckKcpRcvWnd', o.pckRcvWnd); set('pckKcpMtu', o.pckMtu);
        if (clear) {
          const mode = root.querySelector('input[name="pckKcpMode"]');
          const menu = root.querySelector('#pck-mode');
          if (mode && menu) {
            mode.value = ''; mode.dataset.drawn = '1';
            menu.childNodes[0].textContent = 'From the preset';
          }
        }
      }

      /* Under the preset cards: what the chosen one actually sets on this
         transport, read from the same answer the Fine Tune drawer shows. The
         step was three buttons and a screen of nothing; this is the thing an
         operator comparing them wants to see. */
      const DIRECT_SETS = {
        turbo: [['Socket buffer', '8 MB'], ['Queue', 'fq_codel'], ['Suits', 'most links']],
        balance: [['Socket buffer', 'smallest'], ['Queue', 'fq_codel'], ['Suits', 'small VPS']],
        aggressive: [['Socket buffer', '32 MB'], ['Queue', 'deep'], ['Suits', 'fast, bursty links']],
      };
      function paintPresetSets(d) {
        root.querySelectorAll('.rpgrid').forEach(grid => {
          if (grid.closest('[data-setup-performance]')) return;
          let box = grid.nextElementSibling;
          if (!box || !box.classList.contains('rp-sets')) {
            box = el('div', { class: 'rp-sets' });
            grid.after(box);
          }
          const direct = !!grid.closest('[data-mode="dir"], .step3direct');
          box.hidden = direct && ['gretap', 'l2tpv3', 'easytier', 'waterwall-packet'].includes(chosen.carrier);
          if (box.hidden) return;
          const p = chosen.preset || 'turbo';
          const watTunnel = cTunnelSetup()?.wattunnel;
          const cpTunnel = cTunnelSetup()?.cptunnel;
          let cells;
          if (watTunnel || cpTunnel) {
            const profile = setupProfile();
            cells = [[profile.label, profile.values[p] ?? profile.values.turbo]];
          } else if (direct && chosen.carrier === 'pck') {
            /* PCK has no queue and no socket buffer: what a preset sets is the
               KCP engine's own parameters, which the server spells out. */
            const o = (directOpts?.presets || []).find(x => x.value === p) || {};
            cells = o.pckConns ? [['KCP sessions', o.pckConns], ['Speed mode', o.pckMode],
              ['Window', `${o.pckSndWnd} packets`], ['Buffers', o.pckBuf], ['Capture ring', o.pckCapture],
              ...(o.pckSuits ? [['Suits', o.pckSuits]] : [])] : [];
          } else if (direct) cells = DIRECT_SETS[p] || [];
          else {
            const n = (k, unit = '') => (d[k] ? [d[k] + unit] : []);
            cells = [
              ['Keepalive', ...n('keepAlive', ' s')], ['Heartbeat', ...n('heartbeat', ' s')],
              ['Channel', ...n('channelSize')],
              ...(isMux(chosen.transport) ? [['Mux streams', ...n('muxCon')]] : []),
              ...(isKCP(chosen.transport) ? [
                ['KCP window', ...(d.kcpSndWnd ? [`${d.kcpSndWnd}/${d.kcpRcvWnd}`] : [])],
                ['FEC', ...(d.kcpDataShards ? [`${d.kcpDataShards}+${d.kcpParityShards}`] : [])]] : []),
              ['No-delay', d.nodelay ? 'on' : 'off'],
            ].filter(c => c.length === 2);
          }
          const label = !direct && savedCustomTune ? 'Custom' : p[0].toUpperCase() + p.slice(1);
          const presetHint = watTunnel ? 'WatTunnel' : cpTunnel ? 'CP-Tunnel' : `${direct ? (chosen.carrier === 'pck' ? 'on PCK' : 'on this direct tunnel') : `on ${esc((chosen.transport || '').toUpperCase())}`} · change any of it under ${direct && chosen.carrier === 'pck' ? 'PCK fine-tune' : 'Optional → Fine Tune'}`;
          box.innerHTML = `<div class="rp-sets-h"><b>What ${esc(label)} sets</b>
              <small>${presetHint}</small></div>
            <div class="rp-sets-g">${cells.map(([k, v], i) =>
              `<div style="--d:${i * 35}ms"><span>${esc(k)}</span><b>${esc(String(v))}</b></div>`).join('')}</div>`;
        });
      }
      showPresetDefaults();

      /* Setup Iran and Setup Kharej are two entries in the CLI menu, so they are
         two links here; ?step= opens the wizard part-way, which is what a
         "now do the other side" link needs. */
      const q = ctx.query;
      if (q.get('side')) chosen.side = q.get('side') === 'kharej' ? 'client' : 'server';
      if (!replacement && q.get('kind')) chosen.direction = q.get('kind') === 'direct' ? 'direct' : 'reverse';
      const markGroup = (fn, value) => {
        const b = [...root.querySelectorAll(`[data-fn="${fn}"]`)]
          .find(x => (x.dataset.args || '').includes(value));
        if (b) [...b.parentElement.children].forEach(x => x.classList.toggle('on', x === b));
      };
      markGroup('setSide', chosen.side);
      markGroup('mode3', chosen.direction === 'direct' ? 'dir' : 'rev');

      paintTransports();
      wireDrawerControls();
      applyShape();

      const stepTo = replacement ? 0 : Number(q.get('step') || 0);
      if (stepTo) {
        const steps = [...root.querySelectorAll('.step[data-s]')];
        const at = Math.min(stepTo, steps.length - 1);
        steps.forEach((x, i) => { x.hidden = i !== at; });
        /* the same event Continue raises, so the header and the last step
           behave identically however the step was reached */
        setTimeout(() => root.dispatchEvent(
          new CustomEvent('step', { detail: { at, of: steps.length } })), 0);
      }

      /* Random asks the server for a port that is free on THIS machine, which
         is the right answer for exactly one field: the tunnel port, which this
         side binds.
       *
       * It used to be bound to every button labelled Random, and one of those
       * sat beside Forwarded ports — a field whose own hint says the value is
       * forwarded to the same port on the kharej machine. A port chosen for
       * being free here is, by construction, one nothing is listening on
       * there, so the button could only ever produce a tunnel that comes up,
       * reports a peer, and refuses every connection at the last hop. */
      [...root.querySelectorAll('.withb')]
        .filter(w => w.querySelector('input[name="tunnelPort"]'))
        .forEach(wrap => wrap.querySelectorAll('button').forEach(b => {
          if (!/^random$/i.test(b.textContent.trim())) return;
          b.addEventListener('click', async () => {
            try {
              const r = await api.tunnelSuggest();
              const field = wrap.querySelector('input[name="tunnelPort"]');
              if (field && r.port) {
                field.value = r.port;
                scheduleForwardCheck();
              }
            } catch (e) { oops(e); }
          });
        }));

      /* Forwarded ports get a Random of their own, asked for by name: a port
         free on this server, added to the list. It is a port for users to
         reach this server on, and the kharej hands it to the same port there —
         which the hint under the field now says in as many words, because the
         service on the kharej has to be listening on it. */
      root.querySelectorAll('input[name="ports"]').forEach(inp => {
        if (inp.closest('.withb')) return;
        const wrap = el('div', { class: 'withb' });
        inp.before(wrap);
        wrap.append(inp);
        const b = el('button', { type: 'button', class: 'mini3 rnd', text: 'Random' });
        wrap.append(b);
        b.addEventListener('click', async () => {
          try {
            const r = await api.tunnelSuggest();
            if (!r.port) return;
            if (inp === directForward && directSetup()?.mode?.startsWith('gost-direct')) {
              const target = inp.value.split('=', 2)[1]?.trim();
              inp.value = target ? r.port + '=' + target : String(r.port);
            } else {
              const have = inp.value.split(',').map(x => x.trim()).filter(Boolean);
              if (!have.includes(String(r.port))) have.push(String(r.port));
              inp.value = have.join(', ');
            }
            inp.dispatchEvent(new Event('input', { bubbles: true }));
          } catch (e) { oops(e); }
        });
        const hint = wrap.parentElement?.querySelector('.hint');
        if (hint) hint.textContent = forwardPortsHint;
      });

      [...root.querySelectorAll('button')]
        .filter(b => /show as a cli command/i.test(b.textContent.trim()))
        .forEach(b => b.addEventListener('click', async () => {
          const get = n => root.querySelector(`[name="${n}"], #${n}`)?.value?.trim() || '';
          const line = ['sudo backpack',
            chosen.direction === 'direct' ? 'direct' : 'reverse',
            chosen.side === 'server' ? '--iran' : '--kharej',
            chosen.transport ? '--transport ' + chosen.transport : '',
            get('aname') ? '--name ' + get('aname') : '',
          ].filter(Boolean).join(' ');
          try { await navigator.clipboard.writeText(line); toast('Command copied.'); }
          catch (e) { toast(line); }
        }));

      /* Neither the setup link nor the pane that pasted one back is here any
         more. Both existed for a second panel on the other server, typing the
         same values in again; the panel writes that end itself now. */

      /* A step with nothing in it is not a step.
       *
       * The five are the parts of a reverse tunnel. A direct one has no
       * connectivity drawer for the far end and no Optional group at all, so
       * two of the panes hold groups that are all hidden for it — and pressing
       * Continue landed on a blank screen with a Continue button, twice.
       *
       * Rather than build filler for them, the wizard skips what is empty and
       * says so in the rail: the steps that exist are the ones that have
       * something to ask. It is recomputed on every change because the answer
       * depends on the mode and the transport, not on the shape of the form.
       */
      const paneList = () => [...root.querySelectorAll('.step[data-s]')];

      function paneEmpty(pane, i, of) {
        // The last one is the result, which is not made of groups.
        if (i === of - 1) return false;
        if (pane.querySelector('.choices')) return false;
        return ![...pane.querySelectorAll('.grp3, .dr2b')].some(g => {
          const hidden = g.closest('[hidden]');
          return !hidden || hidden === pane;
        });
      }

      function paintRail() {
        if (!root.dataset.staged) return;
        const panes = paneList();
        const rail = root.querySelector('.steps');
        if (!rail) return;
        let n = 0;
        panes.forEach((pane, i) => {
          const entry = rail.querySelector(`.st2[data-s="${i}"]`);
          if (!entry) return;
          const skip = paneEmpty(pane, i, panes.length);
          entry.hidden = skip;
          const bar = entry.nextElementSibling;
          if (bar && bar.classList.contains('bar4')) bar.hidden = skip;
          if (!skip) {
            n += 1;
            const num = entry.querySelector('.n3');
            if (num) num.textContent = String(n);
          }
        });
      }

      /* Travelling on from a step that has nothing to show, in the direction
         the operator was already going. */
      let lastStep = 0;
      function skipEmpty(at) {
        const panes = paneList();
        if (!root.dataset.staged || !panes[at]) return false;
        if (!paneEmpty(panes[at], at, panes.length)) return false;
        const dir = at >= lastStep ? 1 : -1;
        const to = at + dir;
        if (to < 0 || to >= panes.length) return false;
        panes.forEach((x, i) => { x.hidden = i !== to; });
        root.dispatchEvent(new CustomEvent('step', { detail: { at: to, of: panes.length } }));
        return true;
      }

      /* The footer says what the next press does. On the step before the last
         one it is not "continue" — it is the moment the tunnel gets built, and a
         button that does something irreversible should say so. */
      function paintNav(at) {
        const next = root.querySelector('#nextb');
        const note = root.querySelector('#note4');
        if (!next || !root.dataset.staged) return;
        const last = root.querySelectorAll('.step[data-s]').length - 1;
        if (at === last) {
          next.textContent = 'Close';
          next.disabled = false;
          next.dataset.fn = 'closeAdd';
        } else {
          const panes = paneList();
          const creates = panes.slice(at + 1, last).every((pane, i) => paneEmpty(pane, at + 1 + i, panes.length));
          next.textContent = creates ? (replacement ? 'Save changes' : 'Create the tunnel') : 'Continue';
          next.dataset.fn = 'go';
        }
        if (note) note.textContent = at === last - 1
          ? 'This server’s end is written when you press this.' : '';
      }

      /* The wizard is held back until the fleet has answered.
       *
       * Whether there are managed servers decides how many steps there are and
       * what the first one is, and that answer arrives a moment after the
       * dialog opens. Showing the old first step and then rearranging it under
       * the operator is worse than showing nothing for that moment — they were
       * reading it. The hiding is in add.css, because the markup is on screen
       * before this runs.
       */
      const reveal = () => root.classList.add('ready');
      // Never left hidden by a request that hangs.
      setTimeout(reveal, 2500);

      /* One server: this one.
       *
       * The wizard used to need a managed server to write the far end on, and
       * refused to build anything without one. Servers is out of the panel, so
       * the form is what the CLI wizard is — Setup Iran or Setup Kharej, on the
       * machine in front of you — and the other end is built from the setup
       * link this screen hands over at the end. Six steps, in the order the
       * menu asks: which side, which kind, the tunnel, how fast, what else,
       * and what happened. */
      const SINGLE = ['Type', 'Tunnel', 'Performance', 'Optional', 'Done'];

      /* The preset cards: the three (four, on udp+kcp) profiles as cards that
         fill the row, each with its own mark and what it costs — they were
         three small buttons in an empty step. The button keeps its class, its
         data-pre and its .key2, because those are what the rest of the form
         reads. */
      const PRESET_ART = {
        balance: { icon: '<svg viewBox="0 0 24 24"><path d="M12 3v18"/><path d="M5 7h14"/><path d="M5 7l-3 7a3.5 3.5 0 006 0z"/><path d="M19 7l-3 7a3.5 3.5 0 006 0z"/><path d="M8 21h8"/></svg>',
          line: 'Light on CPU and memory', fits: 'Small or shared VPS · several tunnels on one box', load: 1 },
        turbo: { icon: '<svg viewBox="0 0 24 24"><path d="M13 2L4.5 13.5H11L10 22l8.5-11.5H12z"/></svg>',
          line: 'The tuned default', fits: 'Most Iran → abroad links', load: 2, rec: true },
        aggressive: { icon: '<svg viewBox="0 0 24 24"><path d="M12 22c4.4 0 7-2.9 7-6.8 0-3.6-2.4-6-4.2-8.2-.4 2.2-1.6 3.4-2.8 4C12.3 7.6 10.4 4.6 8 2c.2 3.5-3 6-3 11.2C5 18.9 7.6 22 12 22z"/><path d="M12 22c-1.7 0-3-1.3-3-3.2 0-1.8 1.4-2.9 3-4.8 1.6 1.9 3 3 3 4.8 0 1.9-1.3 3.2-3 3.2z"/></svg>',
          line: 'Maximum headroom', fits: 'Strong servers · gaming · fast links with bursts', load: 3 },
        throughput: { icon: '<svg viewBox="0 0 24 24"><path d="M4 18a8 8 0 1116 0"/><path d="M12 18l4.5-6"/><circle cx="12" cy="18" r="1.4"/></svg>',
          line: 'Bandwidth over steady ping', fits: 'udp + kcp + fec only', load: 3 },
      };
      function dressPresets() {
        root.querySelectorAll('.rp').forEach(b => {
          const v = (b.dataset.pre || b.querySelector('.key2')?.textContent || '').trim().toLowerCase();
          const a = PRESET_ART[v];
          if (!a || b.dataset.dressed) return;
          b.dataset.dressed = '1';
          const label = v[0].toUpperCase() + v.slice(1);
          b.classList.add('rp2');
          b.innerHTML = `<span class="rp-ic">${a.icon}</span>
            <span class="rp-tx"><b>${label}${a.rec ? '<em>recommended</em>' : ''}</b>
              <span class="rp-line">${a.line}</span><small>${a.fits}</small></span>
            <span class="rp-load" title="CPU and memory it takes">${[1, 2, 3].map(i => `<i class="${i <= a.load ? 'on' : ''}"></i>`).join('')}</span>
            <span class="key2" hidden>${v}</span>`;
        });
        root.querySelectorAll('.rp2').forEach(b => b.parentElement?.classList.add('rpgrid'));
      }

      function tuningField(id, label) {
        const input = el('input', { id, type: 'number', step: '1' });
        const title = el('label', { for: id, text: label });
        const row = el('div', { class: 'f3' }, [title, input]);
        return { row, title, input };
      }

      function addPaqetFields(details, performance) {
        const select = (id, label, values, current) => {
          const input = el('select', {id}, values.map(value => el('option', {value, text: value, selected: value === current})));
          return {input, row: el('div', {class: 'f3'}, el('label', {for: id, text: label}), input)};
        };
        const mode = select('paqetKCPMode', 'KCP mode', ['normal', 'fast', 'fast2', 'fast3', 'manual'], 'fast');
        const cipher = select('paqetCipher', 'Encryption', ['aes-128-gcm', 'aes', 'aes-128', 'aes-192', 'salsa20', 'sm4', 'blowfish', 'twofish', 'xor', 'none', 'null'], 'aes');
        const options = new Map();
        const number = (key, label, max) => {
          const field = tuningField('paqet_' + key, label);
          field.input.min = 0; field.input.max = max; field.input.placeholder = 'Core default';
          options.set(key, field); return field.row;
        };
        const buffers = ['pcapSockbuf', 'tcpbuf', 'udpbuf'].map((key, index) => number(key,
          ['PCAP socket buffer (bytes)', 'TCP buffer (bytes)', 'UDP buffer (bytes)'][index], 268435456));
        const manualRows = [['nodelay', 'No delay', 1], ['interval', 'Interval (ms)', 5000],
          ['resend', 'Fast resend', 10], ['nocongestion', 'Disable congestion control', 1],
          ['rcvwnd', 'Receive window (packets)', 65536], ['sndwnd', 'Send window (packets)', 65536],
          ['smuxbuf', 'SMUX buffer (bytes)', 268435456], ['streambuf', 'Stream buffer (bytes)', 268435456],
          ['dshard', 'FEC data shards', 128], ['pshard', 'FEC parity shards', 128]].map(args => number(...args));
        for (const [key, label] of [['wdelay', 'Delayed writes'], ['acknodelay', 'Immediate ACK']]) {
          const field = select('paqet_' + key, label, ['', 'true', 'false'], '');
          field.input.options[0].textContent = 'Core default'; options.set(key, field); manualRows.push(field.row);
        }
        const manual = tuningDrawer('Manual KCP settings', manualRows, 'core defaults');
        const paint = () => { manual.hidden = mode.input.value !== 'manual'; };
        mode.input.addEventListener('change', paint); paint();
        const group = el('div', {class: 'grp3', hidden: true}, [
          el('div', {class: 'gl3', text: 'Paqet settings'}), el('div', {class: 'fgrid'}, mode.row, cipher.row),
          el('div', {class: 'hint', text: 'Iran runs the original client; Kharej runs the original server. Interface, local IPv4 and gateway MAC are detected separately on each server.'}),
        ]);
        const advanced = el('div', {class: 'grp3', hidden: true}, tuningDrawer('Paqet buffers', buffers, 'core defaults'), manual);
        details.append(group); performance.append(advanced);
        return {group, mode: mode.input, cipher: cipher.input, options, paint,
          payload() {
            const result = {};
            for (const [key, field] of options) {
              if (mode.input.value !== 'manual' && !['pcapSockbuf', 'tcpbuf', 'udpbuf'].includes(key)) continue;
              const value = field.input.value.trim(); if (!value) continue;
              if (!field.input.checkValidity()) throw new Error('Check ' + field.row.querySelector('label').textContent + '.');
              result[key] = field.input.tagName === 'SELECT' ? value === 'true' : Number(value);
            }
            return result;
          }, advanced};
      }

      function tuningDrawer(title, rows, note = '') {
        const header = el('button', { type: 'button', class: 'h4b', 'aria-expanded': 'false' }, [
          title, el('span', { class: 'drawcount', text: note }),
        ]);
        header.insertAdjacentHTML('beforeend', '<svg class="cv2" viewBox="0 0 24 24"><path d="M6 9l6 6 6-6"/></svg>');
        const grid = el('div', { class: 'fgrid' }, rows);
        const box = el('div', { class: 'dr2b' }, [header, el('div', { class: 'b4b' }, grid)]);
        header.addEventListener('click', () => header.setAttribute('aria-expanded', String(box.classList.toggle('open'))));
        return box;
      }

      function tuningSwitch(title, hint) {
        const button = el('button', { type: 'button', class: 'sw3', role: 'switch', 'aria-checked': 'false', 'aria-label': title }, el('i'));
        const checked = () => button.classList.contains('on');
        const setChecked = value => {
          button.classList.toggle('on', value);
          button.setAttribute('aria-checked', String(value));
        };
        button.addEventListener('click', () => setChecked(!checked()));
        const row = el('div', { class: 'tg3 full' }, [el('div', { class: 'tx' }, [
          el('b', { text: title }), el('span', { text: hint }),
        ]), button]);
        return { row, checked, setChecked };
      }

      function addMuxOptional(opt) {
        const address = (name, id) => {
          const row = opt.querySelector(`[name="${name}"]`).closest('.f3').cloneNode(true);
          const input = row.querySelector('input');
          input.removeAttribute('name');
          input.id = id;
          row.querySelector('label').htmlFor = id;
          return { row, input };
        };
        const dial = address('kharejDial', 'nativeMuxDial');
        dial.row.querySelector('.hint').textContent = 'A hostname or an IP address. Empty uses this server’s detected address.';
        const field = (id, name, min, max, placeholder) => {
          const f = tuningField(id, name);
          f.input.min = min;
          f.input.max = max;
          f.input.placeholder = placeholder;
          return f;
        };
        const heartbeat = field('nativeMuxHeartbeat', 'Heartbeat interval (seconds)', 1, 300, '10');
        const timeout = field('nativeMuxTimeout', 'Heartbeat timeout (seconds)', 1, 900, '25');
        timeout.row.append(el('div', { class: 'hint', text: 'Must be longer than the heartbeat interval.' }));
        const fine = tuningDrawer('Fine Tune', [heartbeat.row, timeout.row], 'core defaults');
        const ipv6 = tuningSwitch('Listen on IPv6 as well', 'Bind the v6 address too, where this server has one.');
        const proxy = tuningSwitch('PROXY protocol', 'Sends the real client IP. Turn on only if the forwarded service accepts PROXY protocol v2.');
        const group = el('div', { class: 'grp3', hidden: true, 'data-native-mux-optional': '' }, [
          el('div', { class: 'gl3', text: 'Optional' }),
          el('div', { class: 'fgrid kharejgrid' }, [dial.row]),
          fine, ipv6.row, proxy.row,
        ]);
        opt.append(group);
        return { group, dial, heartbeat, timeout, ipv6, proxy };
      }

      function addSetupTuning(tunnelFields, perf, opt) {
        const cards = el('div', { class: 'trgrid' });
        const summary = el('div', { class: 'rp-sets' });
        const performanceFields = el('div', { class: 'fgrid', hidden: true });
        const group = el('div', { class: 'grp3', hidden: true, 'data-setup-performance': '' }, [
          el('div', { class: 'gl3', text: 'Performance' }), cards, summary, performanceFields,
        ]);
        const value = tuningField('setupTuningValue', '');
        const greMTUHint = el('div', { class: 'hint', hidden: true });
        value.row.append(greMTUHint);
        const wwIranMTU = waterWallField('waterWallIranMTU', 'Iran MTU (bytes)', 576, 1500);
        const wwPeerMTU = waterWallField('waterWallPeerMTU', 'Kharej MTU (bytes)', 576, 1500);
        const waterWallFields = el('div', { class: 'fgrid waterwall-options', hidden: true },
          wwIranMTU.row, wwPeerMTU.row);
        performanceFields.append(waterWallFields);
        const delay = tuningField('setupRestartSeconds', 'Restart delay after failure (seconds)');
        delay.input.min = 1;
        delay.input.max = 60;
        const mtu = tuningField('setupTunnelMTU', 'MTU (bytes)');
        mtu.input.min = 576;
        mtu.input.max = 1400;
        mtu.input.placeholder = '1400';
        const omniMTUHint = el('div', { class: 'hint', hidden: true, id: 'omniMTUHint',
          text: '' });
        mtu.row.append(omniMTUHint);
        const httpField = (id, label, placeholder, maxlength) => {
          const input = el('input', { id, type: 'text', placeholder, maxlength, autocomplete: 'off' });
          return { input, row: el('div', { class: 'f3', hidden: true }, [el('label', { for: id, text: label }), input]) };
        };
        const httpPath = httpField('nativeDaggerHTTPPath', 'HTTP path', '/tunnel', 256);
        const httpHost = httpField('nativeDaggerHTTPHost', 'HTTP Host header', 'Use the dial address', 253);
        httpPath.row.append(el('div', { class: 'hint', text: 'Leave blank for /tunnel. The setup link shares the HTTP settings with Kharej.' }));
        httpHost.row.append(el('div', { class: 'hint', text: 'Sets the Host header when Kharej makes the HTTP request.' }));
        tunnelFields.append(httpPath.row, httpHost.row);
        const optionalFields = el('div', { class: 'fgrid' }, [mtu.row, delay.row, nativeAddress]);
        const optional = el('div', { class: 'grp3', hidden: true }, [
          el('div', { class: 'gl3', text: 'Fine Tune' }), optionalFields,
        ]);
        for (const preset of ['balance', 'turbo', 'aggressive']) {
          const card = el('button', { type: 'button', class: 'rp', 'data-pre': preset });
          card.addEventListener('click', () => {
            const id = currentSetupID();
            setupChoices.set(id, preset);
            if (routedGRE()) greMTUChanged = true;
            // Some direct profiles set queue length and expose an independent MTU.
            const profile = setupProfile();
            if (routedGRE() || profile.label === profile.overrideLabel) value.input.value = '';
            if (waterWallSelected()) wwIranMTU.input.value = wwPeerMTU.input.value = '';
            paintSetupTuning();
          });
          cards.append(card);
        }
        value.input.addEventListener('input', () => {
          if (greSelected()) greMTUChanged = true;
        });
        perf.append(group);
        opt.append(optional);
        return { group, cards, summary, tunnelFields, performanceFields, optional, optionalFields,
          value, greMTUHint, delay, mtu, omniMTUHint, httpPath, httpHost, mux: addMuxOptional(opt),
          waterWallFields, wwIranMTU, wwPeerMTU };
      }

      function currentSetupID() {
        return chosen.direction === 'direct' ? chosen.carrier : chosen.transport;
      }

      function paintSetupTuning() {
        if (!setupGroups) return;
        if (nativeMTU) {
          const selected = nativeTunMTU() ? chosen.carrier : '';
          if (nativeMTUCarrier !== selected) {
            nativeMTU.value = '';
            nativeFECAuth.checked = false;
            nativeMTUCarrier = selected;
          }
          nativeMTU.group.hidden = !selected;
        }
        if (cTunnelSecretRow) {
          const setup = cTunnelSetup();
          cTunnelSecretRow.hidden = !setup || !!setup.ezTunnel;
          watTunnelFields.group.hidden = !setup?.wattunnel;
          watTunnelFields.portEndRow.hidden = !setup?.wattunnel || setup.mode !== 'spray';
          if (cpTunnelFields) cpTunnelFields.group.hidden = !setup?.cptunnel;
          ezTunnelFields.keyRow.hidden = !setup?.ezTunnel;
          ezTunnelFields.lanesRow.hidden = !setup?.ezTunnel || setup.mode !== 'packet';
          for (const [key, field] of Object.entries(ezTunnelFields.settings)) {
            field.row.hidden = !setup?.ezTunnel || !field.modes.includes(setup.mode);
          }
          cTunnelPerformance.hidden = !setup?.ctunnel;
          cTunnelSNI.closest('.f3').hidden = !setup?.ctunnel || !setup.mode.startsWith('ws');
          if (udp2rawFields) {
            const {group, seqRow, manualRow} = udp2rawFields;
            group.hidden = !setup?.udp2raw;
            seqRow.hidden = !setup?.mode?.endsWith('faketcp');
            manualRow.hidden = setup?.mode === 'easy-faketcp';
          }
          if (setup) {
            const direct = chosen.direction === 'direct';
            const port = direct ? directPort : reversePort;
            const protocol = setup.network || (setup.ctunnel ? 'UDP' : 'TCP');
            const portHint = port.closest('.f3').querySelector('.hint');
            if (portHint) portHint.textContent = setup.cptunnel
              ? 'Kharej mTLS upload backhaul TCP port (Download TLS defaults to backhaul port + 1).'
              : direct
                ? `Kharej listens on this ${protocol} port.` : `This server listens on this ${protocol} port.`;
            const forward = direct ? directForward : reverseForward;
            forward.closest('.f3').querySelector('.hint').textContent =
              setup.ctunnel ? 'Enter 443 or 443=8443. C-Tunnel forwards TCP and UDP to Kharej.'
                : setup.cptunnel ? 'Enter your Kharej XHTTP inbound port, e.g. 2087 or 2087=2087. Upload goes through Iran; download comes directly from Kharej via downloadSettings.'
                : setup.ezTunnel ? 'Enter 443 or 443=8443. This forwards to a port on Kharej.'
                  : 'Enter 443 or 443=8443. Use udp:443 for UDP only, or enable UDP forwarding for both protocols.';
            if (setup.udp2raw) {
              const icmp = setup.mode === 'icmp';
              port.closest('.f3').querySelector('label').textContent = icmp ? 'ICMP identifier' : 'Tunnel port';
              port.closest('.f3').querySelector('.hint').textContent = icmp ? 'ICMP uses no TCP or UDP tunnel port.'
                : `Kharej receives ${setup.mode === 'udp' ? 'UDP' : 'TCP'} transport traffic on this port.`;
              forward.closest('.f3').querySelector('label').textContent = 'UDP forward';
              forward.closest('.f3').querySelector('.hint').textContent =
                'Enter 51820=51821 for a loopback listener and target. Use 0.0.0.0:51820=127.0.0.1:51821 to listen on all interfaces.';
              forward.placeholder = '51820=51821';
            }
            if (direct) {
              directPeer.closest('.f3').hidden = true;
              root.querySelectorAll('[name="localIp"], [name="peerIp"], [name="greKey"]').forEach(i => { i.closest('.f3').hidden = true; });
            } else {
              root.querySelector('#atok').closest('.f3').hidden = true;
            }
          }
        }
        if (paqetFields) {
          const active = !!directSetup()?.paqet;
          paqetFields.group.hidden = paqetFields.advanced.hidden = !active;
          if (active) {
            directPeer.closest('.f3').hidden = true;
            directPort.closest('.f3').querySelector('.hint').textContent = 'Enter the raw TCP port that Paqet listens on in Kharej.';
            root.querySelectorAll('[name="localIp"], [name="peerIp"], [name="greKey"]').forEach(input => input.closest('.f3').hidden = true);
          }
        }
        if (pahlaviGroup) {
          const active = !!reverseSetup()?.pahlavi;
          pahlaviGroup.hidden = !active;
          if (active) {
            reverseForward.closest('.f3').hidden = pahlaviAuto.checked();
            root.querySelector('#atok').closest('.f3').hidden = true;
          }
        }
        const profile = setupProfile(), id = currentSetupID();
        const { group, optional, cards, summary, tunnelFields, performanceFields, optionalFields,
          value, greMTUHint, delay, mtu, omniMTUHint, httpPath, httpHost, mux, waterWallFields, wwIranMTU, wwPeerMTU } = setupGroups;
        const nativeMux = !!profile && nativeMuxOptional();
        const hasDaggerRoute = daggerRoute();
        const showAddress = !!reverseSetup()?.backhaul && !nativeMux && !hasDaggerRoute;
        const sameKnob = !!profile && profile.label === profile.overrideLabel;
        const omniGRE = id === 'omni-gre';
        const nativeGRE = greSelected();
        const valueInPerformance = sameKnob || nativeGRE;
        group.hidden = !profile;
        const waterWall = waterWallSelected();
        performanceFields.hidden = !valueInPerformance;
        greMTUHint.hidden = !nativeGRE;
        greMTUHint.textContent = routedGRE()
          ? 'Blank uses the preset. Automatic measures the path and can lower the MTU. A number fixes the MTU on both ends.'
          : 'Blank derives the MTU from the outgoing interface and measures the path. A number fixes the MTU on both ends.';
        waterWallFields.hidden = !waterWall;
        value.row.hidden = waterWall || [ezTunnelProfile,ezTunnelRawProfile].includes(profile) || [watTunnelProfile,watTunnelDatagramProfile,cpTunnelProfile].includes(profile);
        optional.hidden = !profile || nativeMux ||
          (valueInPerformance && !profile.restart && (!profile.mtu || omniGRE) && !(showAddress && !hasDaggerRoute));
        optional.style.display = '';
        mux.group.hidden = !nativeMux;
        httpPath.row.hidden = !hasDaggerRoute;
        httpHost.row.hidden = !daggerUpgrade();
        nativeAddress.hidden = !showAddress;
        const addressFields = hasDaggerRoute ? tunnelFields : optionalFields;
        if (nativeAddress.parentElement !== addressFields) addressFields.append(nativeAddress);
        if (!profile) {
          lastSetupProfile = null;
          return;
        }
        if ([ezTunnelProfile,ezTunnelRawProfile].includes(profile) || [watTunnelProfile,watTunnelDatagramProfile,cpTunnelProfile].includes(profile)) {
          group.parentElement.querySelectorAll('[data-mode]').forEach(standard => { standard.hidden = true; });
        }
        if (greSelected() || pairedDirect() || officialDagger() === 'tun' || directSetup()?.mode === 'matrix' || directSetup()?.pengu || directSetup()?.paqet) {
          const standard = group.parentElement.querySelector('[data-mode="dir"]');
          if (standard) standard.hidden = true;
        }
        if (id !== lastSetupProfile) {
          value.input.value = delay.input.value = mtu.input.value = '';
          lastSetupProfile = id;
        }
        const preset = setupChoices.get(id) || 'turbo';
        const applies = profile.values[preset];
        const displayedValue = routedGRE() && applies === 0 ? 'Automatic' : String(applies);
        if (waterWall) wwIranMTU.input.placeholder = wwPeerMTU.input.placeholder = String(applies);
        for (const card of cards.children) {
          const key = card.dataset.pre;
          const selected = key === preset;
          card.classList.toggle('on', selected);
          card.setAttribute('aria-pressed', String(selected));
          card.querySelector('.rp-line').textContent = routedGRE()
            ? (key === 'turbo' ? 'Automatic MTU' : 'Fixed MTU')
            : nativeGRE || omniGRE ? profile.label : PRESET_ART[key].line;
          const setting = profile.values[key];
          card.querySelector('small').textContent = routedGRE()
            ? (setting ? `${setting} bytes` : 'Uses the route and measures the path')
            : nativeGRE || omniGRE ? String(setting) : PRESET_ART[key].fits;
          card.querySelector('.rp-load').hidden = nativeGRE || omniGRE;
        }
        const presetDetails = [[profile.label, displayedValue]];
        if (nativeGRE && !routedGRE()) presetDetails.push(['MTU (bytes)', 'Automatic']);
        if (omniGRE) presetDetails.push(['MTU (bytes)', profile.defaultMtu]);
        summary.innerHTML = `<div class="rp-sets-h"><b>What ${preset[0].toUpperCase() + preset.slice(1)} sets</b></div>
          <div class="rp-sets-g">${presetDetails.map(([label, setting]) =>
            `<div><span>${esc(label)}</span><b>${esc(String(setting))}</b></div>`).join('')}</div>`;
        const valueFields = valueInPerformance ? performanceFields : optionalFields;
        if (value.row.parentElement !== valueFields) valueFields.prepend(value.row);
        value.title.textContent = profile.overrideLabel;
        value.input.min = profile.min;
        value.input.max = profile.max;
        value.input.placeholder = sameKnob || routedGRE() ? displayedValue : 'Automatic';
        delay.row.hidden = !profile.restart;
        delay.input.placeholder = id?.startsWith('gost-direct') || id === 'omni-hysteria' ? '3' : '2';
        mtu.row.hidden = !profile.mtu;
        const mtuParent = omniGRE || directSetup()?.paqet ? performanceFields : optionalFields;
        if (omniGRE) performanceFields.hidden = false;
        if (mtu.row.parentElement !== mtuParent) mtuParent.append(mtu.row);
        mtu.input.max = profile.mtuMax ?? 1400;
        omniMTUHint.hidden = !omniGRE;
        if (omniGRE) omniMTUHint.textContent = `Blank uses ${profile.defaultMtu} bytes. The Setup command shares the fixed MTU with Kharej.`;
        if (omniMTUHint.hidden) mtu.input.removeAttribute('aria-describedby');
        else mtu.input.setAttribute('aria-describedby', omniMTUHint.id);
        mtu.input.placeholder = omniGRE ? String(profile.defaultMtu) : directSetup()?.paqet ? '1350' : '1400';
      }

      function setupTuningPayload() {
        const profile = setupProfile();
        if (!profile) return undefined;
        return {
          preset: setupChoices.get(currentSetupID()) || 'turbo',
          value: readTuningField(setupGroups.value),
          restartSeconds: readTuningField(setupGroups.delay),
          mtu: readTuningField(setupGroups.mtu),
        };
      }

      function readTuningField({ input, row, title }) {
        if (!inShape(row) || !input.value) return undefined;
        if (!input.checkValidity()) throw new Error(`${title.textContent} must be between ${input.min} and ${input.max}.`);
        return input.valueAsNumber;
      }

      function backhaulMuxPayload() {
        if (!nativeMuxOptional()) return undefined;
        const m = setupGroups.mux;
        return {
          kharejDial: m.dial.input.value.trim(),
          heartbeatSeconds: readTuningField(m.heartbeat),
          timeoutSeconds: readTuningField(m.timeout),
          ipv6: m.ipv6.checked(),
          proxyProtocol: m.proxy.checked(),
        };
      }

      function addBackhaulFields(details) {
        const field = (key, label, attrs = {}) => {
          const id = 'backhaul-' + key;
          const input = el('input', { id, type: 'text', autocomplete: 'off', ...attrs });
          return { input, row: el('div', { class: 'f3' }, el('label', { for: id, text: label }), input) };
        };
        const certFile = field('certFile', 'TLS certificate path on Iran', { required: true, pattern: '/.*', placeholder: '/etc/ssl/certs/tunnel.pem' });
        const keyFile = field('keyFile', 'TLS private key path on Iran', { required: true, pattern: '/.*', placeholder: '/etc/ssl/private/tunnel.key' });
        const tlsSNI = field('tlsSNI', 'TLS server name', { placeholder: opts.backhaulAnyTLSSNI || 'www.digikala.com', maxlength: 253 });
        tlsSNI.row.append(el('div', { class: 'hint', text: 'Use a DNS hostname, not an IP address. Leave blank to use the Iran hostname or the core installer’s default SNI.' }));
        const edge = field('edge', 'WebSocket edge address', { placeholder: 'Optional', maxlength: 253 });
        const group = el('div', { class: 'grp3', hidden: true }, [
          el('div', { class: 'gl3', text: 'Backhaul settings' }),
          el('div', { class: 'fgrid' }, certFile.row, keyFile.row, tlsSNI.row, edge.row),
        ]);
        details.append(group);
        return { group, certFile, keyFile, tlsSNI, edge };
      }

      function paintBackhaulFields() {
        if (!backhaulFields) return;
        const mode = reverseSetup();
        const { group, certFile, keyFile, tlsSNI, edge } = backhaulFields;
        group.hidden = !mode?.tls && !mode?.websocket;
        group.style.display = '';
        certFile.row.hidden = keyFile.row.hidden = !mode?.tls;
        tlsSNI.row.hidden = mode?.value !== 'backhaul-anytls';
        edge.row.hidden = !mode?.websocket;
      }

      function addDaggerFields(details) {
        const reverse = details.querySelector('#atok').closest('.grp3');
        const group = el('div', { class: 'grp3', hidden: true });
        const title = el('div', { class: 'gl3', text: 'DaggerConnect settings' });
        const grid = el('div', { class: 'fgrid' });
        const rows = new Map();
        const add = (name, label, modes, attrs = {}, hint = '') => {
          const id = 'dagger-' + name;
          const row = el('div', { class: 'f3' }, el('label', { for: id, text: label }));
          const { choices, ...inputAttrs } = attrs;
          const input = choices
            ? el('select', { id }, choices.map(([v, text]) => el('option', { value: v, text })))
            : el('input', { id, type: 'text', autocomplete: 'off', ...inputAttrs });
          row.append(input);
          if (hint) row.append(el('div', { class: 'hint', text: hint }));
          grid.append(row);
          rows.set(name, { row, input, modes });
          return input;
        };
        add('name', 'Tunnel name', ['tun']);
        const license = add('license', 'DaggerConnect license PSK (optional)', null, {
          type: 'password', maxlength: 4096, spellcheck: 'false', autocomplete: 'new-password',
        }, 'Leave blank to use DaggerConnect Free. BackPack generates the shared key for the Setup link.');
        const show = el('button', { type: 'button', class: 'mini3', text: 'Show', 'aria-controls': license.id });
        const secret = el('div', { class: 'withb' });
        license.before(secret);
        secret.append(license, show);
        show.addEventListener('click', () => {
          const reveal = license.type === 'password';
          license.type = reveal ? 'text' : 'password';
          show.textContent = reveal ? 'Hide' : 'Show';
        });
        add('iranTunnelIP', 'Iran TUN address', ['tun'], { placeholder: 'Automatic' },
          'Leave both TUN addresses blank to allocate a private pair and share it with Kharej.');
        add('kharejTunnelIP', 'Kharej TUN address', ['tun'], { placeholder: 'Automatic' });
        const profile = add('tunProfile', 'TUN encapsulation', ['tun'], {
          choices: ['tcp', 'udp', 'icmp', 'gre', 'ipip', 'bip'].map(name => [name, name.toUpperCase()]),
        });
        profile.addEventListener('change', paintDaggerFields);
        add('tunPort', 'TUN service port', ['tun'], { type: 'number', min: 1, max: 65535, value: 443 });
        add('ports', 'Forwarded ports (optional)', ['tun'], { placeholder: 'tcp:443=8443, udp:53' });
        const quantumModes = ['quantum', 'quantum-gaming'];
        add('quantumMTU', 'Quantum MTU', quantumModes, { type: 'number', min: 512, max: 9000, placeholder: '1350' });
        add('quantumCipher', 'Quantum header cipher', quantumModes, { choices: [['aes', 'AES'], ['salsa20', 'Salsa20'], ['none', 'None']] });
        add('httpHost', 'HTTP hostname', ['http', 'https'], { required: true, maxlength: 253 });
        add('httpPath', 'HTTP path', ['ws', 'wss', 'http', 'https', 'xhttp', 'xhttps'], { maxlength: 512 },
          'The Setup link shares this path with Kharej.');
        add('uploadMode', 'Upload mode', ['xhttp', 'xhttps'], {
          choices: [['auto', 'Auto'], ['stream-up', 'Streaming'], ['packet-up', 'Sequenced']],
        });
        const tlsModes = ['wss', 'https', 'xhttps'];
        add('certFile', 'TLS certificate path on Iran', tlsModes, { required: true, placeholder: '/etc/ssl/certs/tunnel.pem' },
          'Use an existing PEM certificate and its matching private key on Iran.');
        add('keyFile', 'TLS private key path on Iran', tlsModes, { required: true, placeholder: '/etc/ssl/private/tunnel.key' });
        group.append(title, grid);
        reverse.after(group);
        return { group, reverse, rows };
      }

      function paintDaggerFields() {
        if (!daggerFields) return;
        const mode = officialDagger();
        const { group, reverse, rows } = daggerFields;
        group.hidden = !mode;
        if (!mode) return;
        const anchor = mode === 'tun' ? directFields : reverse;
        if (group.previousElementSibling !== anchor) anchor.after(group);
        group.style.display = '';
        for (const { row, modes } of rows.values()) row.hidden = !!modes && !modes.includes(mode);
        const route = rows.get('httpPath');
        if (!route.row.hidden) {
          const websocket = mode === 'ws' || mode === 'wss';
          route.row.querySelector('label').textContent = websocket ? 'WebSocket path' : 'HTTP path';
          route.input.placeholder = websocket ? '/ws' : mode.startsWith('x') ? '/api/v2' : '/search';
        }
        const profile = rows.get('tunProfile').input.value;
        rows.get('tunPort').row.hidden = mode !== 'tun' || !['tcp', 'udp'].includes(profile);
      }

      function addPenguFields(details, opt) {
        const settings = el('div', { class: 'grp3', hidden: true }, [
          el('div', { class: 'gl3', text: 'PenguTunnel settings' }),
        ]);
        const optional = el('div', { class: 'grp3', hidden: true }, [
          el('div', { class: 'gl3', text: 'PenguTunnel options' }),
        ]);
        const grid = el('div', { class: 'fgrid' });
        const fine = el('div', { class: 'fgrid' });
        settings.append(grid);
        optional.append(fine);
        details.append(settings);
        opt.append(optional);
        const rows = new Map();
        const add = (parent, key, title, attrs, when, hint) => {
          const { choices, ...inputAttrs } = attrs;
          const id = 'pengu-' + key;
          const input = choices
            ? el('select', { id }, choices.map(([value, text]) => el('option', { value, text })))
            : el('input', { id, type: 'text', ...inputAttrs });
          const row = el('div', { class: 'f3 full' }, el('label', { for: id, text: title }), input);
          if (hint) row.append(el('div', { class: 'hint', text: hint }));
          rows.set(key, { row, input, when });
          parent.append(row);
          return input;
        };
        const num = (min, max, placeholder = 'Automatic') => ({ type: 'number', min, max, placeholder });
        const only = id => mode => mode.id === id;
        const peerHint = el('p', { class: 'hint full', text: 'Run the Setup command on Kharej to detect its address and finish configuring both endpoints.' });
        grid.append(peerHint);
        const iranPort = add(grid, 'iranPort', 'Iran listener port', { type: 'number', min: 1, max: 65535, required: true },
          mode => mode.dualway, 'Dualway listens on both servers. Tunnel port above is the Kharej listener.');
        const randomPort = el('button', { type: 'button', class: 'mini3', text: 'Random' });
        const portButtons = el('div', { class: 'btns' }, randomPort);
        iranPort.after(portButtons);
        randomPort.addEventListener('click', async () => {
          randomPort.disabled = true;
          try {
            const suggestion = await api.tunnelSuggest();
            if (suggestion.port) {
              iranPort.value = String(suggestion.port);
              iranPort.dispatchEvent(new Event('input', { bubbles: true }));
            }
          } catch (e) { oops(e); }
          finally { randomPort.disabled = false; }
        });
        const key = add(grid, 'secret', 'Security token', { placeholder: 'Automatically generated', autocomplete: 'off', maxlength: 44 });
        const random = el('button', { type: 'button', class: 'mini3', text: 'Random' });
        const withButton = el('div', { class: 'withb' });
        key.before(withButton);
        withButton.append(key, random);
        random.addEventListener('click', () => {
          key.value = btoa(String.fromCharCode(...crypto.getRandomValues(new Uint8Array(32))));
        });
        add(grid, 'iranTunnel', 'Iran tunnel IPv4/CIDR', { placeholder: 'Automatically assigned' }, mode => mode.tun);
        add(grid, 'kharejTunnel', 'Kharej tunnel IPv4/CIDR', { placeholder: 'Automatically assigned' }, mode => mode.tun,
          'Leave both blank to have BackPack allocate a private subnet.');
        add(grid, 'httpPath', 'HTTP path', { placeholder: '/xhttp', maxlength: 256 },
          mode => ['xhttp', 'xhttps', 'ws', 'wss'].includes(mode.id));
        add(grid, 'tlsName', 'TLS server name', { placeholder: 'Use the core default' },
          mode => ['tls', 'xhttps', 'wss'].includes(mode.id));
        add(fine, 'iranHost', 'Iran IP or hostname', { placeholder: 'Automatically detected' });
        add(fine, 'healthPort', 'Health check port', num(1, 65535));
        add(fine, 'workers', 'Worker CPU limit', num(0, 64, '0 = automatic'));
        add(fine, 'window', 'Stream window (MB)', num(0, 256, '0 = automatic'), mode => !mode.tun);
        add(fine, 'cipher', 'Encryption', { choices: [['aes-256-gcm', 'AES-256-GCM'], ['chacha20-poly1305', 'ChaCha20-Poly1305']] });
        add(fine, 'header', 'TCP carrier header',
          { choices: [['', 'Plain TCP'], ...[1, 2, 3].map(n => ['PGprotocol-NUM' + n, 'PGprotocol-NUM' + n])] },
          only('tcpfwd'));
        add(fine, 'icmpType', 'ICMP type', num(0, 255, 'Core default'), only('icmp'));
        add(fine, 'icmpCode', 'ICMP code', num(0, 255, '0'), only('icmp'));
        return { settings, optional, rows, peerHint };
      }

      function paintPenguFields() {
        if (!penguFields) return;
        const mode = penguSetup();
        const { settings, optional, rows, peerHint } = penguFields;
        settings.hidden = optional.hidden = !mode;
        if (!mode) return;
        settings.style.display = optional.style.display = '';
        peerHint.hidden = chosen.direction !== 'direct';
        for (const { row, when } of rows.values()) row.hidden = !!when && !when(mode);
        if (!mode.ipx) {
          const port = chosen.direction === 'direct' ? directPort : reversePort;
          const protocol = mode.network;
          port.placeholder = mode.id === 'dns' ? '53' : mode.id === 'ssh' ? '2020' : '1–65535';
          const hint = port.closest('.f3').querySelector('.hint');
          if (hint) hint.textContent = chosen.direction === 'direct'
            ? `Kharej listens on this ${protocol} port.`
            : `This server listens on this ${protocol} port.`;
        }
        const route = rows.get('httpPath');
        const websocket = mode.id === 'ws' || mode.id === 'wss';
        route.row.querySelector('label').textContent = websocket ? 'WebSocket path' : 'HTTP POST path';
        route.input.placeholder = websocket ? '/ws' : '/xhttp';
      }

      function paintAddressFamily() {
        if (!setupGroups) return;
        const direct = chosen.direction === 'direct';
        if (direct) {
          if (addressRow.nextElementSibling !== directFields) directFields.before(addressRow);
        } else if (addressRow.parentElement !== setupGroups.tunnelFields) {
          setupGroups.tunnelFields.prepend(addressRow);
        }
        const allowed = setupFamilies();
        for (const option of addressChoice.options) option.disabled = !allowed.includes(option.value);
        addressChoice.value = allowed.includes(preferredFamily) ? preferredFamily : allowed[0];
        addressChoice.disabled = allowed.length === 1;
        familyHint();
      }

      function stageSingle() {
        const body = root.querySelector('.body5');
        const side = root.querySelector('.step[data-s="0"]');
        const details = root.querySelector('.step[data-s="1"]');
        if (!body || !side || !details || root.dataset.staged) return;
        root.dataset.staged = '1';
        root.querySelector('#nodeGrp')?.remove();

        root.querySelectorAll('.step3rev .grp3, .step3rev .dr2b')
          .forEach(g => { g.dataset.mode = 'rev'; });
        root.querySelectorAll('.step3direct .grp3, .step3direct .dr2b')
          .forEach(g => { g.dataset.mode = 'dir'; });

        /* This server is the Iran end.
         *
         * The panel runs where tunnels are started from, and that is Iran: the
         * kharej end is made from the setup link at the end, with one line, and
         * a kharej-side form here was a second way to do the same thing that
         * nobody needed. The side question is gone; the side buttons stay in
         * the markup, hidden, because the rest of the form listens to them. */
        chosen.side = 'server';
        root.querySelector('[data-fn="setSide"][data-args*="server"]')?.click();
        side.querySelector('.choices')?.setAttribute('hidden', '');
        const lede = side.querySelector('.lede2');
        if (lede) lede.hidden = true;

        /* Reverse or direct, in cards under that. It was a small switch above
           the transport list, easy to miss and the one choice that changes
           every field after it. The switch is kept, hidden, because it is what
           the rest of the form listens to. */
        const kind = el('div', { class: 'typegrp' });
        kind.innerHTML = `<div class="here-card">
            <span class="here-flag"><svg viewBox="0 0 24 24"><rect x="3" y="3" width="18" height="7" rx="2"/><rect x="3" y="14" width="18" height="7" rx="2"/><path d="M7 6.5h.01M7 17.5h.01"/></svg></span>
            <div><b>Iran — this server</b><small>This end is built here. The kharej is set up from the one line
              you get at the end: paste it there and the tunnel comes up.</small></div></div>
          <div class="lede2 kindq">How do the two servers reach each other?</div>
          <div class="grp3 kindgrp"><div class="choices">
            <button type="button" class="ch4" data-kind="rev">
              <span class="ic4"><svg viewBox="0 0 24 24"><path d="M20 12H4"/><path d="M10 6l-6 6 6 6"/></svg></span>
              <b>Reverse<span class="rec">usual</span></b>
              <i>The kharej dials in to this server. TCP, UDP, WebSocket or HTTPS — try this first.</i>
              <div class="diagram"><span class="route"><span>kharej</span><i class="rt"></i><span>Iran</span></span></div></button>
            <button type="button" class="ch4" data-kind="dir">
              <span class="ic4"><svg viewBox="0 0 24 24"><path d="M4 12h16"/><path d="M14 6l6 6-6 6"/></svg></span>
              <b>Direct</b>
              <i>Iran connects to Kharej, or both ends exchange packets directly.</i>
              <div class="diagram"><span class="route"><span>Iran</span><i class="rt"></i><span>kharej</span></span></div></button>
          </div></div>`;
        side.append(kind);
        const swap = root.querySelector('.modeswap');
        const markKind = () => kind.querySelectorAll('[data-kind]').forEach(b =>
          b.classList.toggle('on', b.dataset.kind === (chosen.direction === 'direct' ? 'dir' : 'rev')));
        kind.addEventListener('click', ev => {
          const b = ev.target.closest('[data-kind]');
          if (!b) return;
          swap?.querySelector(`[data-args*="${b.dataset.kind}"]`)?.click();
          markKind();
        });
        if (swap) swap.hidden = true;
        markKind();
        const pane = () => el('div', { class: 'step', hidden: true });
        const perf = pane(), opt = pane();
        root.querySelectorAll('.grp3').forEach(g => {
          const head = g.querySelector('.gl3')?.childNodes[0]?.textContent?.trim();
          if (head === 'Performance') perf.append(g);
          if (head === 'Optional') opt.append(g);
        });
        opt.prepend(forwardUDPGroup);
        const directPerformance = perf.querySelector('[data-mode="dir"]');
        const directLimits = directPerformance?.querySelector(':scope > .fgrid');
        nativeMTU = el('input', { id: 'native-tun-mtu', type: 'number', min: 576, max: 9000, step: 1, placeholder: 'Automatic' });
        nativeFECAuth = el('input', {id:'native-fec-auth',type:'checkbox'});
        nativeMTU.group = el('div', { class: 'grp3', 'data-native-mtu': '', hidden: true }, [
          el('div', { class: 'gl3', text: 'Tunnel interface' }),
          el('div', { class: 'fgrid' }, el('div', { class: 'f3' }, [
            el('label', { for: nativeMTU.id, text: 'MTU (bytes)' }), nativeMTU,
            el('div', { class: 'hint', text: 'Leave blank to measure the path automatically. A fixed value applies only to this tunnel interface and is sent to Kharej.' }),
            el('label', {for:nativeFECAuth.id}, [nativeFECAuth, ' Authenticate FEC frames']),
            el('div', { class: 'hint', text: 'Enables error correction with signed frames. Both ends need this version; authentication adds 16 bytes per frame.' }),
          ])),
        ]);
        perf.append(nativeMTU.group);
        if (directLimits) opt.append(el('div', { class: 'grp3', 'data-mode': 'dir' }, [
          el('div', { class: 'gl3', text: 'Forwarding limits' }), directLimits,
        ]));
        setupGroups = addSetupTuning(details.querySelector('#atok').closest('.fgrid'), perf, opt);
        daggerFields = addDaggerFields(details);
        backhaulFields = addBackhaulFields(details);
        penguFields = addPenguFields(details, opt);
        paqetFields = addPaqetFields(details, perf);
        cTunnelSecret = el('input', {id: 'ctunnelSecret', type: 'text', pattern: '[0-9A-Fa-f]{64}', maxlength: 64,
          autocomplete: 'off', spellcheck: 'false', placeholder: 'Automatically generated'});
        const cTunnelRandom = el('button', {type: 'button', class: 'mini3', text: 'Random'});
        cTunnelRandom.addEventListener('click', () => {
          cTunnelSecret.value = Array.from(crypto.getRandomValues(new Uint8Array(32)), n => n.toString(16).padStart(2, '0')).join('');
        });
        cTunnelSecretRow = el('div', {class: 'f3 full', hidden: true},
          el('label', {for: cTunnelSecret.id, text: 'Security token'}),
          el('div', {class: 'withb'}, cTunnelSecret, cTunnelRandom));
        cTunnelSNI = el('input', {id: 'ctunnelSNI', type: 'text', maxlength: 253,
          autocomplete: 'off', spellcheck: 'false', placeholder: 'Peer IP (default)'});
        details.append(cTunnelSecretRow, el('div', {class: 'f3 full', hidden: true},
          el('label', {for: cTunnelSNI.id, text: 'Host / SNI'}), cTunnelSNI));
        cTunnelProfile = el('select', {id: 'ctunnelProfile'}, ['Eco', 'Turbo', 'Hyper'].map(text =>
          el('option', {text, value: text.toLowerCase(), selected: text === 'Turbo'})));
        cTunnelPerformance = el('div', {class: 'grp3', hidden: true},
          el('div', {class: 'f3'}, el('label', {for: cTunnelProfile.id, text: 'C-Tunnel performance profile'}), cTunnelProfile));
        perf.append(cTunnelPerformance);
        udp2rawFields = addUDP2RawFields(perf);
        const watMTU = el('input', {id: 'wattunnel-mtu', type: 'number', min: 256, max: 16384, placeholder: 'Core default'});
        const watPortEnd = el('input', {id: 'wattunnel-port-end', type: 'number', min: 1, max: 65535, placeholder: 'Same as the tunnel port'});
        const watPortEndRow = el('div', {class: 'f3'}, el('label', {for: watPortEnd.id, text: 'Last Spray UDP port'}), watPortEnd,
          el('div', {class: 'hint', text: 'Up to 128 consecutive UDP ports. Blank uses a single destination port.'}));
        const watGroup = el('div', {class: 'grp3', hidden: true},
          el('div', {class: 'f3'}, el('label', {for: watMTU.id, text: 'MTU (bytes)'}), watMTU,
            el('div', {class: 'hint', text: 'Blank uses the native carrier MTU. Both ends receive the same value.'})),
          watPortEndRow);
        perf.append(watGroup);
        watTunnelFields = {group: watGroup, mtu: watMTU, portEnd: watPortEnd, portEndRow: watPortEndRow};
        const cpDownloadPort = el('input', {id: 'cptunnel-download-port', type: 'number', min: 1, max: 65535, placeholder: 'Backhaul port + 1'});
        const cpSNI = el('input', {id: 'cptunnel-sni', type: 'text', maxlength: 253, autocomplete: 'off', spellcheck: 'false', placeholder: 'www.cloudflare.com (default)'});
        const cpMaxStreams = el('input', {id: 'cptunnel-max-streams', type: 'number', min: 0, max: 100000, placeholder: '0 (unlimited)'});
        const cpMaxAge = el('input', {id: 'cptunnel-max-age', type: 'number', min: 30, max: 86400, placeholder: 'Preset default'});
        const cpGroup = el('div', {class: 'grp3', hidden: true},
          el('div', {class: 'gl3', text: 'CP-Tunnel split-path options'}),
          el('div', {class: 'fgrid'},
            el('div', {class: 'f3'}, el('label', {for: cpDownloadPort.id, text: 'Download TLS port'}), cpDownloadPort,
              el('div', {class: 'hint', text: 'Separate TLS download port on Kharej. Blank uses backhaul port + 1.'})),
            el('div', {class: 'f3'}, el('label', {for: cpSNI.id, text: 'Download TLS SNI'}), cpSNI,
              el('div', {class: 'hint', text: 'Optional hostname for TLS SNI (DownloadTLSName). Blank uses www.cloudflare.com.'})),
            el('div', {class: 'f3'}, el('label', {for: cpMaxStreams.id, text: 'Max concurrent streams'}), cpMaxStreams,
              el('div', {class: 'hint', text: '0 or blank disables stream limits (CP-Tunnel default).'})),
            el('div', {class: 'f3'}, el('label', {for: cpMaxAge.id, text: 'Backhaul rotation (seconds)'}), cpMaxAge,
              el('div', {class: 'hint', text: 'Rotates upload HTTP/2 connections every 30–86400s. Blank uses preset default.'}))));
        perf.append(cpGroup);
        cpTunnelFields = {group: cpGroup, downloadPort: cpDownloadPort, sni: cpSNI, maxStreams: cpMaxStreams, maxAge: cpMaxAge};
        const key = el('input', {id: 'eztunnel-key', type: 'text', autocomplete: 'off', maxlength: 64, placeholder: 'Automatically generated'});
        const keyRow = el('div', {class: 'f3 full', hidden: true}, el('label', {for: key.id, text: 'EZTunnel key'}), key);
        details.append(keyRow);
        const lanes = el('input', {id: 'eztunnel-lanes', type: 'number', min: 1, max: 16, placeholder: '2 (default)'});
        const lanesRow = el('div', {class: 'f3', hidden: true}, el('label', {for: lanes.id, text: 'TCP lanes per connection'}), lanes);
        setupGroups.performanceFields.append(lanesRow);
        const settings = {};
        const ezField = (name, label, modes, choices, min, max, hint) => {
          const id = 'eztunnel-' + name;
          const input = choices ? el('select', {id}, choices.map(value => el('option', {value, text: value || 'Core default'}))) :
            el('input', {id, type: min === undefined ? 'text' : 'number', min, max, placeholder: 'Core default'});
          const row = el('div', {class:'f3', hidden:true}, el('label', {for:id,text:label}),input,hint && el('div',{class:'hint',text:hint}));
          settings[name] = {input,row,modes};setupGroups.performanceFields.append(row);
        };
        const packets = ['kcp','fec-udp','game','packet','fec-raw','fec-raw-gaming'];
        ezField('mtu','Packet MTU',packets,null,512,9000,'Blank uses the native MTU. Both ends receive the same setting.');
        ezField('window','Packet window',packets,null,16,8192);
        ezField('httpPath','HTTP path',['http','https','ws','wss','xhttp','xhttps'],null,undefined,undefined,'Default: /tunnel');
        ezField('httpHost','HTTP Host',['xhttp','xhttps']);
        ezField('xhttpMode','XHTTP mode',['xhttp','xhttps'],['','auto','stream-up','packet-up']);
        ezField('rawProfile','Raw packet profile',['fec-raw','fec-raw-gaming','tun'],['tcp','udp','icmp','icmpv6','bip','gre','ipip','raw','dns'],undefined,undefined,'icmpv6 and bip use IPv4 protocol 58. Raw carriers need an Ethernet interface and root privileges.');
        ezField('tunMtu','Inner TUN MTU',['tun'],null,576,1400,'Default: 1280. Private tunnel addresses are assigned from the shared key.');
        ezField('tunIran','Iran private TUN IPv4',['tun'],null,undefined,undefined,'Optional. Blank assigns a private address from the shared tunnel key.');
        ezField('tunKharej','Kharej private TUN IPv4',['tun']);
        ezField('gamePort','GAME control / UDP port',['game'],null,1,65535,'Default: tunnel port + 1. This additional port is required on both ends.');
        ezField('gameCopies','Datagram copies',['game'],null,1,4,'Default: 3. Extra copies increase bandwidth use.');
        ezField('mirageIran','Iran alternative source IPv4',['mirage'],null,undefined,undefined,'Use an additional address you are authorized to use. This does not replace automatic endpoint discovery.');
        ezField('mirageKharej','Kharej alternative source IPv4',['mirage']);
        const mirageAck=el('input',{id:'eztunnel-mirageAcknowledged',type:'checkbox'});
        const ackRow=el('div',{class:'f3 full',hidden:true},el('label',{for:mirageAck.id,class:'ck3'},mirageAck,' I acknowledge Mirage is experimental and these alternative source addresses are authorized for this network.'));
        settings.mirageAcknowledged={input:mirageAck,row:ackRow,modes:['mirage']};setupGroups.performanceFields.append(ackRow);
        ezTunnelFields = {key,keyRow,lanes,lanesRow,settings};
        const sync = tuningField('pahlaviSyncPort', 'Sync port');
        pahlaviSync = sync.input;
        pahlaviSync.value = '7001';
        pahlaviSync.min = 1;
        pahlaviSync.max = 65535;
        const random = el('button', { type: 'button', class: 'mini3', text: 'Random',
          'aria-label': 'Choose an unused sync port' });
        random.addEventListener('click', async () => {
          try {
            pahlaviSync.value = (await api.tunnelSuggest()).port;
            scheduleForwardCheck();
          }
          catch (e) { oops(e); }
        });
        sync.row.append(el('div', { class: 'withb' }, pahlaviSync, random));
        pahlaviAuto = tuningSwitch('AutoSync listening TCP ports from Kharej',
          'On exposes detected listening ports on Kharej. Off uses only your selected ports.');
        pahlaviAuto.row.addEventListener('click', event => {
          if (!event.target.closest('[role="switch"]')) return;
          applyShape();
          scheduleForwardCheck();
        });
        pahlaviGroup = el('div', { class: 'grp3', hidden: true }, [
          el('div', { class: 'gl3', text: 'Pahlavi settings' }),
          el('div', { class: 'fgrid' }, sync.row),
          pahlaviAuto.row,
          el('div', { class: 'hint', text: 'The original transport is unencrypted and has no peer authentication.' }),
        ]);
        details.append(pahlaviGroup);
        opt.append(mtOptional);
        /* PCK's fine-tuning goes with the presets it overrides, on the same
           step, rather than among the fields that name the tunnel. */
        const pckDrawer = root.querySelector('#dw-pck');
        if (pckDrawer) perf.append(pckDrawer);
        details.after(perf);
        perf.after(opt);
        dressPresets();

        [...body.querySelectorAll('.step')].forEach((x, i) => {
          x.dataset.s = String(i);
          x.hidden = i !== 0;
        });
        const rail = root.querySelector('.steps');
        if (rail) {
          rail.innerHTML = '';
          SINGLE.forEach((lb, i) => {
            if (i) rail.append(el('span', { class: 'bar4' }));
            rail.append(el('span', { class: 'st2' + (i ? '' : ' on'), dataset: { s: String(i) } }, [
              el('span', { class: 'n3', text: String(i + 1) }),
              el('span', { class: 'lb4', text: lb }),
            ]));
          });
        }
        const back = root.querySelector('#backb');
        if (back) back.disabled = true;
        paintNav(0);
        applyShape();
      }
      function addUDP2RawFields(perf) {
        const group = el('section', {class: 'grp3', hidden: true}, el('div', {class: 'gl3', text: 'udp2raw settings'}));
        const fields = el('div', {class: 'fgrid'});
        const row = (id, label, field, hint) => el('div', {class: 'f3'},
          el('label', {for: id, text: label}), field, hint && el('p', {class: 'hint', text: hint}));
        const count = (id, label, min, max, value, hint) => {
          const input = el('input', {id, type: 'number', min, max, step: 1, value});
          fields.append(row(id, label, input, hint));
          return input;
        };
        const choice = (id, values) => el('select', {id}, values.map(([value, text]) => el('option', {value, text})));
        const cipher = choice('udp2raw-cipher', [['aes128cbc', 'AES-128-CBC'], ['aes128cfb', 'AES-128-CFB']]);
        fields.append(row(cipher.id, 'Cipher', cipher, 'HMAC-SHA1 authentication and anti-replay are enabled on both ends.'));
        const bufferKiB = count('udp2raw-buffer', 'Socket buffer (KiB)', 10, 10240, 1024);
        const mtuWarning = count('udp2raw-mtu', 'MTU warning (bytes)', 500, 1500, 1375, 'Warns on large UDP packets. It does not change interface MTU.');
        const heartbeatBytes = count('udp2raw-heartbeat', 'Heartbeat payload (bytes)', 0, 1500, 0);
        const sequenceMode = choice('udp2raw-sequence', [['', 'Upstream default'], ['0', '0'], ['1', '1'], ['2', '2'], ['3', '3'], ['4', '4']]);
        const seqRow = row(sequenceMode.id, 'FakeTCP sequence mode', sequenceMode);
        const check = (id, label, hint) => {
          const input = el('input', {id, type: 'checkbox'});
          const wrap = el('div', {class: 'f3'}, el('label', {for: id}, input, ' ' + label), el('p', {class: 'hint', text: hint}));
          fields.append(wrap);
          return {input, wrap};
        };
        fields.append(seqRow);
        const gro = check('udp2raw-gro', 'Fix GRO', 'Enable the core’s receive workaround for oversized packets from GRO.');
        const manual = check('udp2raw-firewall', 'Manage firewall manually',
          'With this off, BackPack adds a scoped iptables rule and removes it when the tunnel stops.');
        group.append(fields);
        perf.append(group);
        return {group, cipher, bufferKiB, mtuWarning, heartbeatBytes, sequenceMode, seqRow, fixGRO: gro.input,
          manualFirewall: manual.input, manualRow: manual.wrap};
      }
      function restoreWizardFields(values) {
        for (const input of root.querySelectorAll('input[name], select[name]')) {
          if (!inShape(input.parentElement) || ['name', 'ports', 'token', 'tunnelPort'].includes(input.name)) continue;
          const value = input.name.split('.').reduce((target, key) => target?.[key], values);
          if (value === undefined || value === null) continue;
          if (input.type === 'checkbox') {
            setTuneSwitch(input, value);
          } else {
            input.value = String(value);
            const control = input.previousElementSibling;
            if (control?.classList.contains('sel4')) {
              const selected = choicesFor(control.id).find(option => option.value === input.value);
              if (selected) control.childNodes[0].textContent = selected.label;
            }
            if (input.name === 'tune.encryption' || input.name === 'tune.speed') transportRows();
          }
          delete input.dataset.drawn;
        }
      }

      function restoreTuning(tuning) {
        setupGroups.value.input.value = tuning.value ?? '';
        setupGroups.delay.input.value = tuning.restartSeconds ?? '';
        setupGroups.mtu.input.value = tuning.mtu ?? '';
      }

      function restoreDirectSettings(direct) {
        preferredFamily = direct.setupFamily;
        paintAddressFamily();
        restoreWizardFields(direct);
        if (nativeTunMTU() && nativeMTU) {
          if (!direct.autoMtu) nativeMTU.value = direct.mtu || '';
          nativeFECAuth.checked = !!direct.fecAuth;
        }
        if (chosen.carrier === 'l2tpv3') {
          vortexLocal.value = direct.localIp || '';
          vortexPeer.value = direct.peerIp || '';
        }
        if (easyTierSelected()) easyTierProtocol.value = direct.easytierProtocol || 'tcp';
        if (waterWallSelected()) {
          waterWallProtocol.value = direct.waterwallProtocol || waterWallDefaultProtocol;
          waterWallIranIP.value = direct.localIp;
          waterWallPeerIP.value = direct.peerIp;
          wwIranWorkers.input.value = direct.waterwallWorkers ?? '';
          wwPeerWorkers.input.value = direct.waterwallPeerWorkers ?? '';
          setupGroups.wwIranMTU.input.value = direct.mtu || '';
          setupGroups.wwPeerMTU.input.value = direct.waterwallPeerMtu || '';
        }
      }

      function stageReplacement() {
        const steps = paneList();
        root.querySelector('.dh .ttl > div').textContent = 'Edit ' + replacement.name;
        root.querySelector('#dlgSub').textContent = 'Edit the tunnel settings or select another transport.';
        const settings = el('button', { type: 'button', class: 'mini3', text: 'Edit settings' });
        settings.addEventListener('click', () => go('/t/' + encodeURIComponent(replacement.name) + '/edit?settings=1'));
        root.querySelector('.dh button.x').before(settings);
        const direct = chosen.direction === 'direct';
        const grid = direct ? directChoices.querySelector('.trgrid') : root.querySelector('#trlist');
        if (!(direct ? chosen.carrier : chosen.transport)) {
          const notice = el('p', { class: 'core-setup-error', role: 'status',
            text: 'The current transport is unavailable in this list. Select a transport to continue.' });
          grid.before(notice);
          grid.addEventListener('click', event => {
            if (event.target.closest('button')) notice.remove();
          });
        }

        for (const field of [root.querySelector('#aname'), directNameRow.querySelector('input')]) {
          field.value = replacement.name;
          field.readOnly = true;
        }
        const ports = (replacement.ports || []).filter(Boolean).join(', ');
        reverseForward.value = directForward.value = ports;
        if (replacement.port) {
          (chosen.direction === 'direct' ? directPort : reversePort).value = replacement.port;
        }
        const preset = replacement.tuning?.preset || replacement.preset;
        if (preset && setupProfile()) {
          setupChoices.set(currentSetupID(), preset === 'custom' ? 'turbo' : preset);
          paintSetupTuning();
        }
        if (preset && !setupProfile()) {
          [...root.querySelectorAll('.rp')].find(b => inShape(b) &&
            (b.dataset.pre || b.querySelector('.key2')?.textContent) === preset)?.click();
        }
        if (replacement.tuning) restoreTuning(replacement.tuning);
        if (replacement.omniGRE) {
          omniGreKey.value = replacement.omniGRE.greKey;
          omniLocal.value = replacement.omniGRE.localIp;
          omniPeer.value = replacement.omniGRE.peerIp;
          directPeer.value = replacement.omniGRE.peerAddr;
          settings.hidden = true;
        }
        if (replacement.direct) restoreDirectSettings(replacement.direct);
        if (replacement.reverse) {
          restoreWizardFields(replacement.reverse);
          if (!preset && replacement.reverse.tune) {
            savedCustomTune = replacement.reverse.tune;
            root.querySelectorAll('.rp.on').forEach(b => {
              if (inShape(b)) b.classList.remove('on');
            });
            showPresetDefaults();
          }
        }
        if (matrixSelected()) {
          matrixSubnet.value = replacement.matrixSubnet || '';
        }
        if (replacement.paqet) {
          const c = replacement.paqet;
          setupChoices.set('paqet-kcp', preset === 'custom' ? 'turbo' : preset || 'turbo');
          paqetFields.mode.value = c.Mode; paqetFields.cipher.value = c.Cipher;
          for (const [key, field] of paqetFields.options) field.input.value = String(c.options?.[key] ?? '');
          setupGroups.value.input.value = c.Connections; setupGroups.mtu.input.value = c.MTU;
          paqetFields.paint(); paintSetupTuning();
        }
        if (replacement.watTunnel) {
          watTunnelFields.mtu.value = replacement.watTunnel.MTU || '';
          watTunnelFields.portEnd.value = replacement.watTunnel.PortEnd || '';
        }
        if (replacement.cpTunnel && cpTunnelFields) {
          cpTunnelFields.downloadPort.value = replacement.cpTunnel.DownloadPort || '';
          cpTunnelFields.sni.value = replacement.cpTunnel.SNI || '';
          cpTunnelFields.maxStreams.value = replacement.cpTunnel.MaxStreams || '';
          cpTunnelFields.maxAge.value = replacement.cpTunnel.BackhaulMaxAge || '';
        }
        if (replacement.ctunnelProfile) cTunnelProfile.value = replacement.ctunnelProfile;
        if (replacement.ctunnelSNI) cTunnelSNI.value = replacement.ctunnelSNI;
        if (replacement.dagger && officialDagger()) {
          const { connectionPool, ...fields } = replacement.dagger;
          for (const [key, value] of Object.entries(fields)) {
            const field = daggerFields.rows.get(key);
            if (field) field.input.value = value;
          }
          if (!replacement.tuning && connectionPool) setupGroups.value.input.value = connectionPool;
          if (officialDagger() === 'tun') {
            const name = daggerFields.rows.get('name').input;
            name.value = replacement.name;
            name.readOnly = true;
            paintDaggerFields();
          }
        }
        if (replacement.backhaul && (reverseSetup()?.backhaul || backhaulTUN())) {
          const { connectionPool, iranHost, iranTunnel, kharejTunnel,
            ipxProfile, healthPort, httpPath, httpHost, mux, ...fields } = replacement.backhaul;
          for (const [key, value] of Object.entries(fields)) {
            if (backhaulFields[key]) backhaulFields[key].input.value = value;
          }
          if (!replacement.tuning && connectionPool) setupGroups.value.input.value = connectionPool;
          nativeAddress.querySelector('input').value = iranHost || '';
          backhaulIranTUN.value = iranTunnel || '';
          backhaulKharejTUN.value = kharejTunnel || '';
          if (ipxProfile) backhaulProfile.value = ipxProfile;
          backhaulHealthPort.value = healthPort || '';
          setupGroups.httpPath.input.value = httpPath || '';
          setupGroups.httpHost.input.value = httpHost || '';
          if (mux && nativeMuxOptional()) {
            const {dial, heartbeat, timeout, ipv6, proxy} = setupGroups.mux;
            dial.input.value = iranHost || '';
            heartbeat.input.value = mux.HeartbeatSeconds || '';
            timeout.input.value = mux.TimeoutSeconds || '';
            if (mux.IPv6) ipv6.row.querySelector('button').click();
            if (mux.ProxyProtocol) proxy.row.querySelector('button').click();
          }
        }
        if (cTunnelSetup()?.ezTunnel) {
          setupChoices.set(currentSetupID(), preset || 'turbo');
          ezTunnelFields.lanes.value = replacement.ezTunnelLanes || '';
          for (const [key,field] of Object.entries(ezTunnelFields.settings)) {
            if(field.input.type==='checkbox') field.input.checked=!!replacement.ezTunnelSettings?.[key];
            else field.input.value=replacement.ezTunnelSettings?.[key] ?? (key==='rawProfile'?'tcp':'');
          }
          paintSetupTuning();
        }
        if (replacement.udp2rawSettings) {
          for (const [key, value] of Object.entries(replacement.udp2rawSettings)) {
            const input = udp2rawFields[key];
            if (input?.type === 'checkbox') input.checked = value;
            else if (input) input.value = value;
          }
        }
        if (replacement.pengu && penguSetup()) {
          const c = replacement.pengu;
          preferredFamily = c.family || 'ipv4';
          paintAddressFamily();
          for (const [key, { input }] of penguFields.rows) {
            if (c[key] !== null && c[key] !== undefined) input.value = String(c[key]);
          }
          const mode = penguSetup();
          setupChoices.set(mode.value, preset === 'custom' ? 'turbo' : preset || 'turbo');
          setupGroups.value.input.value = mode.ipx || mode.oneLane ? c.mtu : c.pool;
          if (setupGroups.mtu && mode.tun && !mode.ipx && !mode.oneLane) setupGroups.mtu.input.value = c.mtu;
          setupGroups.value.input.dispatchEvent(new Event('input'));
          paintSetupTuning();
        }
        if (replacement.pahlavi) {
          setupChoices.set('pahlavi-tcp', preset === 'custom' ? 'turbo' : preset || 'turbo');
          pahlaviSync.value = replacement.pahlavi.syncPort;
          const auto = pahlaviAuto.row.querySelector('[role="switch"]');
          auto.classList.toggle('on', replacement.pahlavi.autoSync);
          auto.setAttribute('aria-checked', String(replacement.pahlavi.autoSync));
          setupGroups.value.input.value = replacement.pahlavi.pool;
          setupGroups.value.input.dispatchEvent(new Event('input'));
          paintSetupTuning();
        }
        applyShape();
        const savedUDP = replacement.direct?.acceptUdp ?? replacement.reverse?.tune?.acceptUDP ??
          replacement.watTunnel?.AcceptUDP ?? replacement.cpTunnel?.AcceptUDP ?? replacement.paqet?.AcceptUDP ?? replacement.backhaul?.acceptUDP ??
          replacement.ezTunnelUDP ?? replacement.acceptUdp ?? false;
        forwardUDP.setChecked(savedUDP);
        steps.forEach((pane, i) => { pane.hidden = i !== 1; });
        root.dispatchEvent(new CustomEvent('step', { detail: { at: 1, of: steps.length } }));
      }

      stageSingle();
      if (replacement) {
        await carriersReady;
        if (!root.isConnected) return;
        stageReplacement();
        previousFields = readTunnelFields().body;
      }
      reveal();
      randomGreKey.addEventListener('click', async () => {
        const carrier = chosen.carrier;
        const before = greKeyInput.value;
        randomGreKey.disabled = true;
        try {
          const { greKey } = await api.directDefaults('iran');
          if (chosen.carrier === carrier && !randomGreKey.hidden && greKeyInput.value === before) greKeyInput.value = String(greKey);
        } catch (e) { oops(e); }
        finally { randomGreKey.disabled = false; }
      });
      randomGRESubnet.addEventListener('click', async () => {
        const carrier = chosen.carrier;
        const before = [tunnelLocalIP.value, tunnelPeerIP.value];
        randomGRESubnet.disabled = true;
        try {
          const { localIp, peerIp } = await api.directSuggestSubnet(before[0]);
          if (chosen.carrier === carrier && !randomGRESubnet.hidden &&
            tunnelLocalIP.value === before[0] && tunnelPeerIP.value === before[1]) {
            tunnelLocalIP.value = localIp;
            tunnelPeerIP.value = peerIp;
          }
        } catch (e) { oops(e); }
        finally { randomGRESubnet.disabled = false; }
      });

      /* The token, made here.
       *
       * The form still has the two-pass wording: one side "creates" the secret
       * with a Copy button and the other "pastes" it. With the setup link that
       * split is gone — whichever end is built first makes the token and the
       * link carries it to the other one. So every token field starts filled
       * with a fresh one from the server and stays editable, for the case where
       * the other end already exists and its token is the one to use. The
       * creating field on the reverse side was drawn with no name at all, which
       * is why a create from here used to be refused for having no token. */
      const tokenFields = [...root.querySelectorAll('#atok, [name="token"]')];
      tokenFields.forEach(i => {
        i.name = 'token';
        i.removeAttribute('data-unwired');
        const hint = i.closest('.f3')?.querySelector('.hint');
        if (hint) hint.textContent = 'Made for this tunnel — the setup link carries it to the other server. '
          + 'If that server is already set up, paste its token here instead.';
      });
      const reverseToken = root.querySelector('#atok');
      const randomToken = el('button', { type: 'button', class: 'mini3', text: 'Random' });
      reverseToken.closest('.withb').append(randomToken);
      randomToken.addEventListener('click', async () => {
        randomToken.disabled = true;
        try {
          reverseToken.value = (await api.tunnelToken()).token || '';
        } catch (e) { oops(e); }
        finally { randomToken.disabled = false; }
      });
      api.tunnelToken()
        .then(r => tokenFields.forEach(i => { if (!i.value || i.defaultValue === i.value) i.value = r.token || ''; }))
        .catch(() => tokenFields.forEach(i => { i.value = ''; i.placeholder = 'type a long random token'; }));

      function mtProxyMapping() {
        if (!mtMode.value || deferProxyPorts()) return '';
        const entry = mtEntry.value.trim();
        const valid = port => /^\d+$/.test(port) && Number(port) >= 1 && Number(port) <= 65535;
        if (!valid(entry)) return '';
        if (reverseSetup()?.pahlavi) return entry;
        if (cTunnelSetup()?.ctunnel || cTunnelSetup()?.wattunnel) return entry + '=' + mtExit.value.trim();
        return (mtMode.value === 'web' ? '127.0.0.1:' : '') + entry + '=' + mtExit.value.trim();
      }

      function scheduleForwardCheck() { fieldCheck.schedule(); }

      function readTunnelFields() {
        const direct = chosen.direction === 'direct';
        const localForward = chosen.side === 'server';
        const setup = directSetup() || reverseSetup();
        const relevant = node => node && !node.parentElement.closest('[hidden]:not(.step)');
        const name = (direct ? directNameRow : reverseNameRow).querySelector('input');
        const port = direct ? directPort : reversePort;
        const forward = direct ? directForward : reverseForward;
        const transport = direct ? chosen.carrier : chosen.transport;
        const udpOnly = !!setup?.udp2raw || ['udp', 'udp-padder'].includes(transport);
        const localCarrier = matrixSelected() || ['omni-fou', 'omni-vxlan'].includes(transport) ||
          (direct ? !localForward : localForward) && !setup?.udp2raw;
        const fields = { name, tunnelPort: port, ports: forward, proxy: mtEntry };
        const protoInput = direct
          ? root.querySelector('#dt-portProtocol')?.nextElementSibling
          : root.querySelector('#ft-portProtocol')?.nextElementSibling;
        const protoVisible = protoInput && !protoInput.closest('.f3')?.hidden;
        const protoVal = protoVisible ? (protoInput.value || 'tcp') : '';
        const body = {
          name: relevant(name) ? name.value.trim() : '',
          editing: replacement?.name || '',
          editingID: replaceName?.startsWith('routed:') ? replaceName : undefined,
          ports: localForward && relevant(forward) ? forward.value.trim() : '',
          proxy: localForward ? mtProxyMapping() : '',
          tcp: protoVal ? protoVal !== 'udp' : !udpOnly,
          udp: protoVal ? protoVal !== 'tcp' : (udpOnly || !!setup?.ctunnel || acceptForwardUDP()),
          tunnelPort: relevant(port) ? port.value.trim() : '',
          tunnelTransport: transport || '',
          tunnelNetwork: matrixSelected() ? 'both' : easyTierSelected() ? easyTierProtocol.value === 'udp' ? 'udp' : 'tcp'
            : setup?.network?.toLowerCase() || '',
          tunnelRemote: !localCarrier,
        };
        if (relevant(port) && !body.tunnelPort) {
          if (matrixSelected()) body.tunnelPort = '2097';
          else if (easyTierSelected()) body.tunnelPort = '2090';
        }
        const extra = (key, field, network = 'tcp') => {
          if (!relevant(field) || !field.value.trim()) return;
          fields[key] = field;
          (body.auxiliary ||= []).push({ field: key, address: field.value.trim(), network });
        };
        if (setup?.pahlavi && localForward) extra('syncPort', pahlaviSync);
        if (penguSetup()?.dualway && localForward) {
          extra('iranPort', penguFields?.rows.get('iranPort')?.input, setup.mode.startsWith('udp') ? 'udp' : 'tcp');
        }
        if (penguSetup() || backhaulTUN()) {
          extra('healthPort', penguSetup() ? penguFields?.rows.get('healthPort')?.input : backhaulHealthPort);
        }
        if (previousFields) body.previous = previousFields;
        return { fields, body };
      }

      root.addEventListener('focusout', ev => {
        if (ev.target.matches('input[name="ports"], #dagger-ports')) {
          ev.target.value = normalizeForwardPorts(ev.target.value);
        }
      });
      root.addEventListener('input', ev => {
        const input = ev.target;
        if ([reverseForward, directForward, reversePort, directPort, mtEntry, mtExit,
          pahlaviSync, backhaulHealthPort, penguFields?.rows.get('iranPort')?.input,
          penguFields?.rows.get('healthPort')?.input].includes(input) || input.name === 'name') scheduleForwardCheck();
      });
      for (const field of [mtMode, easyTierProtocol]) field.addEventListener('change', scheduleForwardCheck);

      root.querySelector('#nextb').addEventListener('click', ev => {
        const pane = root.querySelector('.step[data-s]:not([hidden])');
        const conflict = [...(pane?.querySelectorAll('[aria-invalid="true"]') || [])]
          .find(field => !field.closest('[hidden]'));
        if (!conflict) return;
        ev.preventDefault();
        ev.stopImmediatePropagation();
        conflict.focus();
      }, true);

      /* Building the tunnel.
       *
       * It used to hang off a button that is not in this markup, so the form
       * collected everything and posted it nowhere. It is a function now, run
       * when the wizard reaches its last step — which is also where the result
       * is shown, so pressing Continue on the step before it is the commit.
       */
      async function saveHelperOptions(name, changes) {
        const r = Object.keys(changes).length
          ? await api.tunnelEdit({name, helper: {revision: replacement.revision, changes}})
          : {unchanged: true};
        return {r, name, savedInPlace: true};
      }

      async function createDestination(kind, form, create, response = r => r) {
        if (!replacement) return { r: response(await create(form)), name: form.name };
        if (kind === 'ctunnel' && currentSetupID() === replacement.transport &&
            form.direction === replacement.direction && form.port === Number(replacement.port) &&
            !form.secret &&
            (form.sni || '').toLowerCase() === (replacement.ctunnelSNI || '').toLowerCase() && !mtMode.value) {
          const changes = {};
          if (form.profile !== replacement.ctunnelProfile) changes.profile = form.profile;
          if (form.ports !== (replacement.ports || []).join(', ')) changes.ports = form.ports;
          return saveHelperOptions(form.name, changes);
        }
        if (kind === 'cptunnel' && currentSetupID() === replacement.transport &&
            form.port === Number(replacement.port || 0) && !form.secret) {
          const changes = {};
          const saved = replacement.cpTunnel || {};
          if (form.profile !== replacement.preset) changes.profile = form.profile;
          if (form.ports !== (replacement.ports || []).join(', ')) changes.ports = form.ports;
          if ((form.downloadPort || 0) !== (saved.DownloadPort || 0)) changes.download_port = form.downloadPort || 0;
          if ((form.sni || '').toLowerCase() !== (saved.SNI || '').toLowerCase()) changes.sni = form.sni || '';
          if ((form.maxStreams || 0) !== (saved.MaxStreams || 0)) changes.max_streams = form.maxStreams || 0;
          if ((form.backhaulMaxAge || 0) !== (saved.BackhaulMaxAge || 0)) changes.backhaul_max_age = form.backhaulMaxAge || 0;
          if (!!form.acceptUdp !== !!saved.AcceptUDP) changes.accept_udp = !!form.acceptUdp;
          return saveHelperOptions(form.name, changes);
        }
        if (['wattunnel', 'eztunnel'].includes(kind) && currentSetupID() === replacement.transport &&
            form.direction === replacement.direction && form.port === Number(replacement.port || 0) && !form.secret) {
          const changes = {};
          if (form.profile !== replacement.preset) changes.profile = form.profile;
          if (form.ports !== (replacement.ports || []).join(', ')) changes.ports = form.ports;
          if (kind === 'eztunnel') {
            if (form.lanes !== (replacement.ezTunnelLanes || 0)) changes.lanes = form.lanes;
            if (form.acceptUDP !== !!replacement.ezTunnelUDP) changes.accept_udp = form.acceptUDP;
            const keys={mtu:'mtu',window:'window',httpPath:'http_path',httpHost:'http_host',xhttpMode:'xhttp_mode',rawProfile:'raw_profile',tunMtu:'tun_mtu',tunIran:'tun_iran',tunKharej:'tun_kharej',gameCopies:'game_copies',gamePort:'game_port',mirageIran:'mirage_iran',mirageKharej:'mirage_kharej',mirageAcknowledged:'mirage_acknowledged'};
            for(const [key,field] of Object.entries(ezTunnelFields.settings)) {
              if(field.row.hidden) continue;
              const value=form.settings[key];const before=replacement.ezTunnelSettings?.[key] ?? (field.input.type==='number'?0:'');
              if(value !== before) {
                changes['settings.'+keys[key]]=value;
              }
            }
          } else {
            const saved = replacement.watTunnel || {};
            if (form.mtu !== (saved.MTU || 0)) changes.mtu = form.mtu;
            if (form.acceptUdp !== !!saved.AcceptUDP) changes.accept_udp = form.acceptUdp;
            if (form.method === 'spray' && form.portEnd !== (saved.PortEnd || saved.Port)) changes.port_end = form.portEnd;
          }
          return saveHelperOptions(form.name, changes);
        }
        if (kind === 'matrix' && currentSetupID() === replacement.transport && form.subnet === replacement.matrixSubnet &&
            form.direction === replacement.direction && form.port === Number(replacement.port)) {
          const changes = {};
          const saved = replacement.tuning || {};
          const profile = setupProfile();
          const queue = form.tuning.value ?? profile.values[form.tuning.preset];
          if (queue !== (saved.value ?? profile.values[saved.preset])) changes.txqueuelen = queue;
          if ((form.tuning.mtu ?? 0) !== (saved.mtu ?? 0)) changes.mtu = form.tuning.mtu ?? 0;
          if (form.acceptUdp !== !!replacement.acceptUdp) changes.accept_udp = form.acceptUdp;
          if (form.ports !== (replacement.ports || []).join(', ')) changes.ports = form.ports;
          return saveHelperOptions(form.name, changes);
        }
        const result = await api.tunnelRebuild({ name: replaceName || replacement.name, revision: replacement.revision, kind, form });
        return { r: result.setup?.pending ? result.setup : result, name: form.name, savedInPlace: result.saved };
      }

      async function submitTunnel() {
        for (const input of root.querySelectorAll('input[name="ports"], #dagger-ports')) {
          input.value = normalizeForwardPorts(input.value);
        }
        /* Only what applies: a hidden field belongs to the other side or the
           other kind of tunnel, and sending it would describe a tunnel nobody
           asked for.

           A step that is not the one on screen is hidden too, and that is a
           different thing entirely. The tunnel is built from the last step, by
           which point every step holding a field is hidden — so testing for any
           hidden ancestor collected nothing at all and posted an empty form.
           The panes are skipped over; everything else still counts. */
        const irrelevant = n => {
          for (let at = n.parentElement; at && at !== root; at = at.parentElement) {
            if (at.hidden && !at.classList.contains('step')) return true;
          }
          return false;
        };
        const payload = {};
        root.querySelectorAll('input[name], select[name]').forEach(n => {
          if (irrelevant(n)) return;
          /* A drawer switch or menu nobody touched says nothing. Posting what
             it was drawn with sent every knob in Fine Tune on every create, and
             a tunnel given its own numbers is a tunnel off its preset: pick
             Aggressive, get no preset line and the drawing's buffers — which
             are Turbo's. Touched, it is sent, off included. */
          if (n.dataset.drawn) return;
          const wired = n.hidden && n.type === 'checkbox';
          const v = n.type === 'checkbox' ? n.checked : n.value.trim();
          if (v === '' || (v === false && !wired)) return;
          const keys = n.name.split('.'), last = keys.pop();
          let at = payload;
          for (const k of keys) at = at[k] ??= {};
          if (NUMERIC.has(n.name) && !Number.isInteger(Number(v))) {
            throw new Error(`Enter a whole number for ${n.closest('.f3')?.querySelector('label')?.textContent || n.name}.`);
          }
          at[last] = NUMERIC.has(n.name) ? Number(v) : v;
        });
        payload.name ||= '';
        if (mtMode.value && !deferProxyPorts()) {
          const range = /^\d+$/;
          const entry = mtEntry.value.trim();
          const exit = reverseSetup()?.pahlavi ? entry : mtExit.value.trim();
          if (![entry, exit].every(port => range.test(port) && Number(port) >= 1 && Number(port) <= 65535)) {
            throw new Error('In Optional → Telegram MTProxy, enter both TCP ports between 1 and 65535.');
          }
          if (!omniMTProxy() || directSetup()?.mode === 'hysteria') payload.ports = [payload.ports, mtProxyMapping()].filter(Boolean).join(', ');
        }
        if (chosen.direction === 'direct') {
          payload.side = chosen.side === 'server' ? 'iran' : 'kharej';
          payload.carrier = chosen.carrier;
        } else {
          payload.role = chosen.side;
          payload.transport = chosen.transport;
        }
        if (chosen.preset) payload.preset = chosen.preset;
        const key = payload.greKey;
        if (key !== undefined && (!/^\d+$/.test(greKeyInput.value.trim()) || key > 4294967295)) {
          throw new Error('Enter a GRE key from 0 to 4294967295.');
        }

        const setup = reverseSetup();
        const acceptUDP = acceptForwardUDP();
        if (!forwardUDP.row.hidden && !setup && !directSetup()) {
          if (chosen.direction === 'direct') payload.acceptUdp = acceptUDP;
          else (payload.tune ??= {}).acceptUDP = acceptUDP;
        }
        if (nativeTunMTU()) {
          if (!nativeMTU.reportValidity()) throw new Error('MTU must be a whole number from 576 to 9000.');
          payload.mtu = nativeMTU.value === '' ? 0 : Number(nativeMTU.value);
          payload.autoMtu = nativeMTU.value === '';
          payload.fecAuth = nativeFECAuth.checked;
          if (payload.fecAuth) payload.fec = true;
        }
        const tuning = setupTuningPayload();
        const dagger = officialDagger();
        const setupFamily = addressChoice.value;
        const pengu = penguSetup();
        const cTunnel = cTunnelSetup();
        if (cTunnel) {
          const port = Number(payload.tunnelPort);
          if (cTunnel.cptunnel) {
            if (!Number.isInteger(port) || port < 1 || port > 65535) throw new Error('Enter a CP-Tunnel backhaul port from 1 to 65535.');
            if (!cTunnelSecret.checkValidity()) throw new Error('Enter a 64-character hexadecimal token.');
            const {downloadPort, sni, maxStreams, maxAge} = cpTunnelFields;
            for (const input of [downloadPort, maxStreams, maxAge]) {
              if (input.value !== '' && !input.checkValidity()) throw new Error('Check ' + input.closest('.f3').querySelector('label').textContent + '.');
            }
            return createDestination('cptunnel', {
              name: payload.name, method: cTunnel.mode, port,
              downloadPort: downloadPort.value ? Number(downloadPort.value) : 0,
              secret: cTunnelSecret.value, ports: payload.ports || '', acceptUdp: acceptUDP,
              profile: tuning.preset, sni: sni.value.trim(),
              maxStreams: maxStreams.value ? Number(maxStreams.value) : 0,
              backhaulMaxAge: maxAge.value ? Number(maxAge.value) : 0,
              setupFamily,
            }, api.cpTunnelCreate);
          }
          const wattunnel = cTunnel.wattunnel;
          if (wattunnel) {
            const mtu = Number(watTunnelFields.mtu.value || 0);
            const portEnd = cTunnel.mode === 'spray' ? Number(watTunnelFields.portEnd.value || port) : 0;
            if (cTunnel.port && (!Number.isInteger(port) || port < 1 || port > 65535)) throw new Error('Enter a tunnel port from 1 to 65535.');
            if (!watTunnelFields.mtu.checkValidity() || cTunnel.mode === 'spray' && !watTunnelFields.portEnd.checkValidity()) {
              throw new Error('Check the WatTunnel MTU or port range.');
            }
            return createDestination('wattunnel', {name: payload.name, method: cTunnel.mode, direction: chosen.direction,
              port: cTunnel.port ? port : 0, portEnd, mtu, acceptUdp: acceptUDP,
              secret: cTunnelSecret.value, ports: payload.ports || '', profile: tuning.preset, setupFamily}, api.watTunnelCreate);
          }
          if (cTunnel.ezTunnel) {
            if (!Number.isInteger(port) || port < 1 || port > 65535) throw new Error('Enter a tunnel port from 1 to 65535.');
            const {key,lanes} = ezTunnelFields;
            const settings={};
            for(const [name,field] of Object.entries(ezTunnelFields.settings)){if(field.row.hidden)continue;
              if(!field.input.checkValidity()) throw new Error('Check '+field.row.querySelector('label').textContent+'.');
              settings[name]=field.input.type==='checkbox'?field.input.checked:field.input.type==='number'?Number(field.input.value):field.input.value;
            }
            const packet = cTunnel.mode === 'packet';
            if (packet && !lanes.checkValidity()) throw new Error('Enter 1 to 16 TCP lanes.');
            const profile = tuning.preset;
            return createDestination('eztunnel', {name: payload.name, method: cTunnel.mode, direction: chosen.direction,
              port, secret: key.value, ports: payload.ports || '', profile, setupFamily,
              lanes: packet ? Number(lanes.value) : 0, acceptUDP, settings}, api.ezTunnelCreate);
          }
          if (cTunnel.udp2raw) {
            if (!Number.isInteger(port) || port < 1 || port > 65535) throw new Error('Enter a tunnel port or ICMP identifier from 1 to 65535.');
            if (!cTunnelSecret.checkValidity()) throw new Error('Enter a 64-character hexadecimal key.');
            const {cipher, bufferKiB, mtuWarning, heartbeatBytes, sequenceMode, seqRow, manualFirewall, manualRow, fixGRO} = udp2rawFields;
            for (const input of [bufferKiB, mtuWarning, heartbeatBytes]) {
              if (input.value !== '' && !input.checkValidity()) throw new Error('Check ' + input.closest('.f3').querySelector('label').textContent + '.');
            }
            const settings = {cipher: cipher.value, bufferKiB: Number(bufferKiB.value), mtuWarning: Number(mtuWarning.value),
              heartbeatBytes: Number(heartbeatBytes.value), manualFirewall: !manualRow.hidden && manualFirewall.checked, fixGRO: fixGRO.checked};
            if (!seqRow.hidden && sequenceMode.value !== '') settings.sequenceMode = Number(sequenceMode.value);
            return createDestination('udp2raw', {name: payload.name, method: cTunnel.mode, port,
              secret: cTunnelSecret.value, ports: payload.ports || '', setupFamily, settings}, api.udp2rawCreate);
          }
          if (!Number.isInteger(port) || port < 1 || port > 65535) throw new Error('Enter a tunnel port from 1 to 65535.');
          if (!cTunnelSecret.checkValidity()) throw new Error('Enter a 64-character hexadecimal token.');
          return createDestination(wattunnel ? 'wattunnel' : 'ctunnel',
            {name: payload.name, method: cTunnel.mode, direction: chosen.direction, port, secret: cTunnelSecret.value,
              ports: payload.ports || '', profile: wattunnel ? tuning.preset : cTunnelProfile.value,
              ...(cTunnel.ctunnel && cTunnel.mode.startsWith('ws') ? {sni: cTunnelSNI.value.trim()} : {}),
              setupFamily},
            wattunnel ? api.watTunnelCreate : api.cTunnelCreate);
        }
        if (directSetup()?.paqet) {
          const port = String(payload.tunnelPort || '');
          if (!/^\d+$/.test(port) || Number(port) < 1 || Number(port) > 65535) throw new Error('Enter a Paqet tunnel port from 1 to 65535.');
          return createDestination('paqet', {name: payload.name, port: Number(port), secret: payload.token || '',
            ports: payload.ports || '', acceptUdp: acceptUDP, setupFamily, tuning,
            mode: paqetFields.mode.value, cipher: paqetFields.cipher.value, options: paqetFields.payload()}, api.paqetCreate, r => r.setup);
        }
        if (setup?.pahlavi) {
          if (!pahlaviSync.checkValidity()) throw new Error('Enter a sync port from 1 to 65535.');
          return createDestination('pahlavi', { name: payload.name, port: Number(payload.tunnelPort),
            syncPort: Number(pahlaviSync.value), autoSync: pahlaviAuto.checked(),
            ports: payload.ports || '', setupFamily, tuning }, api.pahlaviCreate, r => ({ ...r.setup, active: r.active }));
        }
        if (pengu) {
          const form = { name: payload.name, transport: pengu.mode, direction: chosen.direction,
            family: setupFamily, ports: payload.ports || '', preset: tuning?.preset };
          if (!pengu.ipx) {
            const port = String(payload.tunnelPort || '');
            if (!/^\d+$/.test(port) || Number(port) < 1 || Number(port) > 65535) {
              throw new Error('Enter a PenguTunnel port from 1 to 65535.');
            }
            form.port = Number(port);
            if (!pengu.oneLane) form.pool = tuning?.value;
          }
          if (pengu.tun) form.mtu = pengu.ipx || pengu.oneLane ? tuning?.value : tuning?.mtu;
          for (const [name, { row, input }] of penguFields.rows) {
            if (row.hidden) continue;
            if (!input.checkValidity()) throw new Error('Check ' + row.querySelector('label').textContent + '.');
            if (input.value.trim() !== '') form[name] = input.type === 'number' ? input.valueAsNumber : input.value.trim();
          }
          return createDestination('pengu', form, api.penguCreate, r => r.setup);
        }
        if (easyTierSelected()) {
          const port = String(payload.tunnelPort || '2090').trim();
          if (!/^\d+$/.test(port) || Number(port) < 1 || Number(port) > 65535) {
            throw new Error('Enter a mesh port from 1 to 65535.');
          }
          return createDestination('direct-peer', {
            name: payload.name, token: payload.token, ports: payload.ports,
            side: 'iran', carrier: 'easytier', tunnelPort: port, setupFamily,
            peerAddr: payload.peerAddr, localIp: payload.localIp, peerIp: payload.peerIp, autoMtu: payload.autoMtu,
            maxConnections: payload.maxConnections, bandwidthMbps: payload.bandwidthMbps,
            easytierProtocol: easyTierProtocol.value, easytierReverse: chosen.direction === 'reverse',
            acceptUdp: acceptUDP, preset: tuning?.preset, mtu: tuning?.value,
          }, api.directPeerSetup);
        }
        if (matrixSelected()) {
          const port = String(payload.tunnelPort || '').trim();
          if (port && (!/^\d+$/.test(port) || Number(port) < 1 || Number(port) > 65535)) {
            throw new Error('Enter a Tinc port from 1 to 65535.');
          }
          return createDestination('matrix', {
            name: payload.name, direction: chosen.direction, subnet: matrixSubnet.value.trim(), port: Number(port),
            ports: payload.ports || '', acceptUdp: acceptUDP, tuning, setupFamily,
          }, api.matrixCreate);
        }
        if (dagger) {
          const form = { name: payload.name, port: Number(payload.tunnelPort || 0), ports: payload.ports || '',
            transport: dagger, tuning, setupFamily };
          if (dagger === 'quantum' && replacement?.transport === currentSetupID() && replacement.dagger?.quantumProfile) {
            form.quantumProfile = replacement.dagger.quantumProfile;
          }
          for (const [name, { row, input }] of daggerFields.rows) {
            if (row.hidden) continue;
            if (!input.checkValidity()) throw new Error('Check ' + row.querySelector('label').textContent + '.');
            if (input.type === 'number') {
              if (input.value) form[name] = input.valueAsNumber;
            } else {
              form[name] = input.value.trim();
            }
          }
          if (dagger !== 'tun' && (!/^\d+$/.test(payload.tunnelPort || '') || form.port < 1 || form.port > 65535)) {
            throw new Error('Enter a tunnel port from 1 to 65535.');
          }
          return createDestination('dagger', form, api.daggerCreate, r => r.setup?.pending ? r.setup : r);
        }
        if (backhaulTUN() === 'tun-ipx') {
          if (!backhaulHealthPort.checkValidity()) throw new Error('Enter a health port from 1 to 65535.');
          return createDestination('backhaul', {
            name: payload.name, transport: 'tun-ipx', setupFamily, tuning, ports: payload.ports || '',
            ipxProfile: backhaulProfile.value, healthPort: Number(backhaulHealthPort.value || 0),
            iranTunnel: backhaulIranTUN.value.trim(), kharejTunnel: backhaulKharejTUN.value.trim(),
          }, api.backhaulCreate, r => r.setup);
        }
        if (setup?.backhaul) {
          if (backhaulTUN() && !backhaulHealthPort.checkValidity()) throw new Error('Enter a health port from 1 to 65535.');
          if (!/^\d+$/.test(payload.tunnelPort || '') || Number(payload.tunnelPort) < 1 || Number(payload.tunnelPort) > 65535) {
            throw new Error('Enter a tunnel port from 1 to 65535.');
          }
          const { certFile, keyFile, tlsSNI, edge } = backhaulFields;
          if (setup.tls && (!certFile.input.checkValidity() || !keyFile.input.checkValidity())) {
            throw new Error('Enter absolute paths to the Backhaul TLS certificate and private key.');
          }
          return createDestination('backhaul', {
            name: payload.name, transport: setup.mode, port: Number(payload.tunnelPort),
            ports: payload.ports || '', secret: payload.token || '', iranHost: payload.iranHost || '',
            tuning, setupFamily, mux: backhaulMuxPayload(),
            iranTunnel: backhaulTUN() ? backhaulIranTUN.value.trim() : undefined,
            kharejTunnel: backhaulTUN() ? backhaulKharejTUN.value.trim() : undefined,
            healthPort: backhaulTUN() ? Number(backhaulHealthPort.value || 0) : undefined,
            httpPath: daggerRoute() ? setupGroups.httpPath.input.value.trim() : undefined,
            httpHost: daggerUpgrade() ? setupGroups.httpHost.input.value.trim() : undefined,
            certFile: setup.tls ? certFile.input.value.trim() : undefined,
            keyFile: setup.tls ? keyFile.input.value.trim() : undefined,
            tlsSNI: setup.mode === 'anytls' ? tlsSNI.input.value.trim() : undefined,
            edge: setup.websocket ? edge.input.value.trim() : undefined,
            acceptUDP,
          }, api.backhaulCreate);
        }
        const routed = setup || directSetup();
        if (routed) {
          if (routed.greKey && !omniGreKey.checkValidity()) throw new Error('Enter a GRE key from 1 to 65535.');
          return createDestination('routed', {
            name: payload.name, transport: routed.mode, ports: payload.ports || '', secret: payload.token || '',
            peerAddr: payload.peerAddr || '', port: payload.tunnelPort || '', acceptUdp: acceptUDP, tuning,
            greKey: routed.greKey ? omniGreKey.value : undefined,
            localIp: routed.greKey ? omniLocal.value.trim() : undefined,
            peerIp: routed.greKey ? omniPeer.value.trim() : undefined,
          }, api.routedPeerSetup);
        }
        if (waterWallSelected()) {
          const protocol = waterWallProtocol.valueAsNumber;
          if (!waterWallProtocol.checkValidity() || !Number.isInteger(protocol)) {
            throw new Error('Enter an IP protocol number from 1 to 254.');
          }
          if (protocol === 6) {
            throw new Error("Choose an IP protocol other than 6 to keep the peer's native TCP traffic separate.");
          }
          const localIp = waterWallIranIP.value.trim(), peerIp = waterWallPeerIP.value.trim();
          if (Boolean(localIp) !== Boolean(peerIp)) throw new Error('Enter both tunnel IPv4 addresses or leave both empty.');
          const { wwIranMTU, wwPeerMTU } = setupGroups;
          const mtu = setupProfile().values[tuning.preset];
          return createDestination('direct-peer', {
            ...payload, setupFamily, preset: tuning.preset, localIp, peerIp,
            waterwallProtocol: protocol,
            mtu: readTuningField(wwIranMTU) ?? mtu,
            waterwallPeerMtu: readTuningField(wwPeerMTU) ?? mtu,
            waterwallWorkers: readTuningField(wwIranWorkers) ?? 0,
            waterwallPeerWorkers: readTuningField(wwPeerWorkers) ?? 0,
          }, api.directPeerSetup);
        }
        if (automaticDirect()) {
          if (greSelected() && greMTUChanged) {
            const mtu = tuning.value ?? (routedGRE() ? setupProfile().values[tuning.preset] : 0);
            payload.autoMtu = mtu === 0;
          }
          if (chosen.carrier === 'l2tpv3') {
            payload.localIp = vortexLocal.value.trim();
            payload.peerIp = vortexPeer.value.trim();
          }
          if (tuning) {
            payload.preset = tuning.preset;
            payload.mtu = tuning.value;
          }
          payload.setupFamily = setupFamily;
          return createDestination('direct-peer', payload, api.directPeerSetup);
        }
        if (chosen.direction === 'reverse') payload.setupFamily = setupFamily;
        // Only this end: the other is built from its setup link.
        return chosen.direction === 'direct'
          ? createDestination('direct', payload, api.directCreate)
          : createDestination('reverse', payload, api.tunnelCreate);
      }
    },
  }).catch(oops);
}
