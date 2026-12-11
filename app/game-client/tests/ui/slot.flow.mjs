// Lobby → slot → paytable → bet up → spin → turbo → auto 10, stopped early
// → back to the lobby. The balance on screen must match the server's wallet.
import { randomBytes } from 'node:crypto';

import { signUp, ui, walletBalance } from './helpers.mjs';

const credits = (c) => `${Math.floor(c / 100).toLocaleString('en-US')}.${String(c % 100).padStart(2, '0')}`;

export default async function (page) {
  const email = `ui-slot-${randomBytes(5).toString('hex')}@e2e.test`;
  const pair = await signUp(email, 'uiPassw0rd', 'Slot Tester');
  const u = ui(page);
  const view = 'window.slotDemo.views.view';
  const idle = async () => {
    for (let i = 0; i < 150; i++) {
      if (await page.eval(`${view}.ctrl && !${view}.ctrl.locked`)) return;
      await page.wait(200);
    }
    throw new Error('the spin never finished');
  };

  await page.goto();
  await page.eval(`localStorage.clear(); localStorage.setItem('slotdemo.lang', 'en')`);
  await page.goto();
  await page.eval(`window.slotDemo.nav.signedIn(${JSON.stringify(pair)})`);
  await u.see('Online');
  await u.click('Play');
  await u.see('SPIN', 'the slot screen');
  await u.see('1.00', 'the smallest bet');

  await u.click('Paytable');
  await u.see('Pays for a total bet of 1.00');
  await page.shot('paytable');
  await u.click('OK');

  await u.click('+');
  await u.see('2.00', 'the next bet');
  await u.click('SPIN');
  await idle();
  await page.shot('after-spin');
  const balance = await walletBalance(pair.access_token);
  await u.see(credits(balance), `the server balance ${credits(balance)}`);

  await u.click('Turbo: Off');
  await u.see('Turbo: On');
  await u.click('Auto 10');
  await u.see((s) => /^STOP \(\d+\)$/.test(s), 'auto play running');
  // the label counts down, so it can change between reading it and clicking
  for (let i = 0; ; i++) {
    try {
      await u.click(await page.eval(`${view}.spinBtn.label.string`));
      break;
    } catch (err) {
      if (i === 4) throw err;
    }
  }
  await idle();
  const spins = await page.eval(`${view}.last.auto`);
  if (spins !== 0) throw new Error(`auto play still has ${spins} spins`);
  const after = await walletBalance(pair.access_token);
  await u.see(credits(after), `the server balance ${credits(after)} after auto play`);

  await u.click('‹ Lobby');
  await u.see('Games', 'back in the lobby');
}
