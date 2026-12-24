// Launched as the platform site does it → loading screen → intro, "Don't show again" → slot
// (reloaded: no intro) → rules → bet up → spin →
// turbo → auto 10, stopped early → bet history and a round's detail → Close.
// The balance on screen must match the server's wallet.
import { randomBytes } from 'node:crypto';

import { launchUrl, signUp, ui, walletBalance } from './helpers.mjs';

const credits = (c) => `${Math.floor(c / 100).toLocaleString('en-US')}.${String(c % 100).padStart(2, '0')}`;

export default async function (page) {
  const email = `ui-slot-${randomBytes(5).toString('hex')}@e2e.test`;
  const pair = await signUp(email, 'uiPassw0rd', 'Slot Tester');
  const u = ui(page);
  const texts = () => u.texts();
  const view = 'window.slotDemo.views.view';
  const idle = async () => {
    for (let i = 0; i < 150; i++) {
      if (await page.eval(`${view}.ctrl && !${view}.ctrl.locked`)) return;
      await page.wait(200);
    }
    throw new Error('the spin never finished');
  };
  // the loading screen holds the logo (config.loading, ~3 s by default), then fades
  const coverGone = async () => {
    for (let i = 0; ; i++) {
      if (!(await page.eval('window.slotDemo.views.overlay.children.some((c) => c.name === "Cover")'))) return;
      if (i >= 50) throw new Error('the loading screen did not go');
      await page.wait(200);
    }
  };

  const url = new URL(await launchUrl(pair.access_token, 'en'));
  url.searchParams.set('uitest', '1'); // the debug handle (App.ts)
  await page.goto(url.toString());
  const opened = Date.now();
  if (!(await page.eval('window.slotDemo.views.covered'))) throw new Error('no loading screen when the game opens');
  await u.see('SPIN', 'the slot screen');
  if ((await page.eval('location.search')).includes('launch=')) throw new Error('the launch token stayed in the address bar');
  await u.see('Welcome to Cosmic Cascade', 'the intro');
  // the intro is built under the loading screen, which holds the logo for holdMs, then fades
  await coverGone();
  const hold = await page.eval('window.slotDemo.config.loading.holdMs');
  if (Date.now() - opened < hold) throw new Error(`the loading screen went after ${Date.now() - opened} ms, before holdMs (${hold})`);
  await u.see('Pay anywhere', 'the first intro card');
  await page.shot('intro');
  await u.click("Don't show again");
  await u.see('✓', 'the ticked box');
  await u.click('✓'); // the box itself toggles too
  await page.wait(200);
  if ((await texts()).includes('✓')) throw new Error('clicking the box did not untick it');
  await u.click("Don't show again");
  await u.see('✓', 'ticked again');
  await u.click('Play');
  await u.see('1.00', 'the smallest bet');
  if ((await texts()).includes('Welcome to Cosmic Cascade')) throw new Error('the intro stayed open');

  // reloaded (the game session is in sessionStorage): the intro stays hidden
  await page.goto(await page.eval('location.href'));
  await u.see('SPIN', 'the slot screen after a reload');
  await coverGone();
  await u.see('1.00', 'the smallest bet after a reload');
  if ((await texts()).includes('Welcome to Cosmic Cascade')) throw new Error('the intro came back');

  // a feature's first hint (spins land on orbs at random, so it is called)
  const hint = "Multiplier orbs! The orbs on the grid add up and multiply this spin's win.";
  await page.eval(`${view}.hintOnce('multiplier')`);
  await u.see(hint, 'the multiplier hint');
  await page.shot('hint');
  await page.eval(`${view}.hintOnce('multiplier')`); // the second time: nothing new
  if ((await texts()).filter((s) => s === hint).length !== 1) throw new Error('the hint showed twice');
  // a second feature's hint waits for the first to fade instead of replacing it
  const freeHint = 'Free spins play by themselves. The orbs of every winning spin add to a multiplier that lasts the whole feature.';
  await page.eval(`${view}.hintOnce('freeSpins')`);
  if ((await texts()).includes(freeHint)) throw new Error('the free spins hint replaced the one showing');
  for (let i = 0; i < 40 && !(await texts()).includes(freeHint); i++) await page.wait(250);
  if (!(await texts()).includes(freeHint)) throw new Error('the free spins hint never came after the first');
  if ((await texts()).includes(hint)) throw new Error('the first hint stayed');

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
