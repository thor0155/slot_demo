// Demo play, as the platform site opens it for a visitor: a demo launch with
// no sign-in → the slot with a DEMO badge and no bet history → a spin on the
// demo credits → out of them, a dialog offers a refill.
import { env, ui } from './helpers.mjs';

const credits = (c) => `${Math.floor(c / 100).toLocaleString('en-US')}.${String(c % 100).padStart(2, '0')}`;

export default async function (page) {
  const res = await fetch(`${env.platformUrl}/api/platform/v1/games/cosmic-cascade/demo`, {
    method: 'POST', headers: { 'Content-Type': 'application/json' }, body: JSON.stringify({ lang: 'en' }),
  });
  if (!res.ok) throw new Error(`demo launch: ${res.status} ${await res.text()}`);
  const url = new URL((await res.json()).data.url);
  url.searchParams.set('uitest', '1');
  const u = ui(page);
  const view = 'window.slotDemo.views.view';
  const store = 'window.slotDemo.store.state';
  await page.goto(url.toString());
  await u.see('SPIN', 'the slot screen');
  for (let i = 0; i < 50 && (await page.eval('window.slotDemo.views.covered')); i++) await page.wait(200);
  await u.click('Play'); // the intro
  await u.see('DEMO', 'the demo badge');
  if (!(await page.eval(`${store}.demo`))) throw new Error('the store does not know it is demo play');
  if ((await u.texts()).includes('History')) throw new Error('demo play shows a bet history button');
  await u.see('10,000.00', 'the demo balance');
  await page.shot('demo');

  await u.click('SPIN');
  for (let i = 0; i < 150 && !(await page.eval(`${view}.ctrl && !${view}.ctrl.locked`)); i++) await page.wait(200);
  const balance = await page.eval(`${store}.balance`);
  await u.see(credits(balance), `the demo balance after the spin, ${credits(balance)}`);

  // short of the bet chosen, with credits left: an error, no refill
  await page.eval(`${view}.onError('InsufficientBalance')`);
  await u.see('Not enough balance.', 'the insufficient balance toast');
  if ((await u.texts()).includes('Out of demo credits')) throw new Error('a refill offered with credits left');

  // out of demo credits (shown as such here; the server still has them): a dialog offers them back
  await page.eval(`window.slotDemo.store.set({ balance: 0 }), ${view}.onError('InsufficientBalance')`);
  await u.see('Out of demo credits', 'the out-of-credits dialog');
  await page.shot('demo-out');
  await u.click('Refill demo credits');
  await u.see('Already in progress.', 'the server refusing a refill with credits left, shown'); // Conflict
  if ((await u.texts()).includes('Out of demo credits')) throw new Error('the dialog stayed');
}
