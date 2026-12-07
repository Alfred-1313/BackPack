import {test} from 'node:test';
import assert from 'node:assert/strict';
import {coreError} from '../panel/js/lib/core-availability.js';
import {transportDisplay, tunnelCardBadges} from '../panel/js/lib/transports.js';

test('every EZTunnel carrier keeps its own core requirement and source label', () => {
  const labels = {tcp:'TCP', tcp6:'TCP (IPv6)', http:'HTTP', https:'HTTPS', ws:'WebSocket', wss:'WebSocket TLS',
    xhttp:'XHTTP', xhttps:'XHTTPS', kcp:'KCP', 'fec-udp':'FEC UDP', game:'GAME',
    stream:'Parallax Stream', packet:'Parallax Packet', 'fec-raw':'FEC Raw', 'fec-raw-gaming':'FEC Raw Gaming', tun:'Raw TUN', mirage:'Mirage'};
  for (const [method,name] of Object.entries(labels)) {
    const id = `eztunnel-${['stream','packet'].includes(method) ? 'parallax-' : ''}${method}`;
    assert.match(coreError(id,{}),/EZTunnel/);
    assert.equal(coreError(id,{EZTunnel:true}),'');
    assert.deepEqual(transportDisplay(id),{name,source:'EZTunnel'});
    assert.deepEqual(transportDisplay('eztunnel/'+method),{name,source:'EZTunnel'});
    const badges=tunnelCardBadges({direction:'direct',transport:id,preset:'Turbo'});
    assert.deepEqual(badges.split(/<[^>]+>/).map(s=>s.trim()).filter(Boolean),['Direct',name,'EZTunnel','Turbo']);
  }
});
