// Launched as the platform site does it → slot → rules → bet up → spin →
// turbo → auto 10, stopped early → bet history and a round's detail → Close.
// The balance on screen must match the server's wallet.
import { randomBytes } from 'node:crypto';

import { launchUrl, signUp, ui, walletBalance } from './helpers.mjs';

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

  const url = new URL(await launchUrl(pair.access_token, 'en'));
  url.searchParams.set('uitest', '1'); // the debug handle (App.ts)
  await page.goto(url.toString());
  await u.see('SPIN', 'the slot screen');
  if ((await page.eval('location.search')).includes('launch=')) throw new Error('the launch token stayed in the address bar');
  await u.see('1.00', 'the smallest bet');

  await u.click('Rules');
  await u.see('Pays for a total bet of 1.00');
  await u.see('Page 1 / 6', 'the first rules page');
  await page.shot('rules');
  for (let i = 2; i <= 6; i++) {
    await u.click('Next ›');
    await u.see(`Page ${i} / 6`, `rules page ${i}`);
  }
  await u.see((s) => s.includes('A malfunction voids all pays and plays.'), 'the game information page');
  await page.shot('rules-info');
  await u.click('Close');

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

  await u.click('History');
  await u.see('Bet history');
  await u.see((s) => /^Page 1 \/ \d+$/.test(s), 'the first page');
  await page.shot('history');
  await u.click('Close');

  // opened on its own (not in the platform site's iframe): it asks to close the tab
  await u.click('‹ Close');
  await u.see((s) => s.includes('close this tab'), 'the close-tab hint');
}
