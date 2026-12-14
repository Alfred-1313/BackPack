import test from 'node:test';
import assert from 'node:assert/strict';

import { setupLinkHTML, moveKharejHTML } from '../panel/js/ui/setuplink.js';

test('Setup dialog places Move On Kharej directly below Move On Iran', () => {
  const html = setupLinkHTML({
    for: 'kharej',
    kind: 'reverse',
    apply: "sudo backpack link apply 'backpack://demo'",
    movePeerApply: "sudo backpack link apply --move-peer --host 198.51.100.15 'backpack://demo'",
    canMoveKharej: true,
    install: "bash install.sh 'link' 'apply' 'backpack://demo'",
    link: 'backpack://demo',
    where: 'sudo backpack link apply',
  });
  const iranIdx = html.indexOf('Move On Iran');
  const kharejIdx = html.indexOf('Move On Kharej');
  const installIdx = html.indexOf('Install Backpack on Kharej');
  assert.ok(iranIdx > 0, 'Move On Iran section missing');
  assert.ok(kharejIdx > iranIdx, 'Move On Kharej must appear below Move On Iran');
  assert.ok(installIdx > kharejIdx, 'Install Backpack should appear after Move On Kharej');
});

test('moveKharejHTML renders existing Kharej, fresh Kharej install, and one-time token', () => {
  const html = moveKharejHTML({
    apply: "sudo backpack link apply 'backpack://p.token123'",
    install: "curl -fsSL https://example/install.sh | bash",
    link: 'backpack://p.token123',
  });
  assert.match(html, /On the new Kharej, as root/);
  assert.match(html, /New Kharej without BackPack/);
  assert.match(html, /backpack:\/\/p\.token123/);
  assert.match(html, /Generate new token/);
});
