// Member center: nickname → two-step verification on → password change →
// a spin, then bet history and wallet history → a top-up paid on the mock
// payment page → sign in again with the new password and a TOTP code.
import { randomBytes } from 'node:crypto';

import { signUp, totp, ui } from './helpers.mjs';

export default async function (page) {
  const email = `ui-member-${randomBytes(5).toString('hex')}@e2e.test`;
  const password = 'uiPassw0rd';
  const newPassword = 'uiPassw0rd2';
  const pair = await signUp(email, password, 'Member Tester');
  const u = ui(page);
  const view = 'window.slotDemo.views.view';
  const tab = `${view}.tab`;

  await page.goto();
  await page.eval(`localStorage.clear(); localStorage.setItem('slotdemo.lang', 'en')`);
  await page.goto();
  await page.eval(`window.slotDemo.nav.signedIn(${JSON.stringify(pair)})`);
  await u.see('Online');

  // profile
  await u.click('Member center');
  await u.see(email, 'the profile');
  await page.eval(`${tab}.nicknameBox.string = 'Renamed Tester'`);
  await u.click('Save');
  await u.see('Nickname updated.');

  // two-step verification
  await u.click('Security');
  await u.click('Set up');
  await u.see((s) => /^[A-Z2-7]{4}( [A-Z2-7]{1,4})+$/.test(s), 'the TOTP key');
  const secret = (await page.eval(`${tab}.totp.getChildByName('TotpKey').getComponent('cc.Label').string`)).replace(/ /g, '');
  await u.fill('6-digit code', await totp(secret));
  await u.click('Enable');
  await u.see('Two-step verification is on.');
  const enabledAt = Date.now() / 1000;
  await page.shot('security');

  // password
  await u.fill('Current password', password);
  await u.fill('New password', newPassword);
  await u.fill('Confirm new password', newPassword);
  await u.click('Change password');
  await u.see('Password changed. Other devices were signed out.');

  // a spin for the histories
  await u.click('‹ Lobby');
  await u.click('Play');
  await u.see('SPIN');
  await u.click('SPIN');
  for (let i = 0; i < 100 && await page.eval(`${view}.ctrl.locked`); i++) await page.wait(200);
  await u.click('‹ Lobby');
  await u.click('Member center');
  await u.click('Bet history');
  await u.see('Page 1 / 1');
  const roundId = await page.eval(`(() => { let id = null; const walk = (n) => { const b = n.getComponent('cc.Button'); const l = n.getComponentInChildren('cc.Label'); if (!id && b && l && /^\\d+$/.test(l.string)) id = l.string; n.children.forEach(walk); }; walk(${view}.root); return id; })()`);
  if (!roundId) throw new Error('no round in the bet history');
  await u.click(roundId);
  await u.see(`Round ${roundId}`);
  await u.see('Starting grid');
  await page.shot('round');
  await u.click('OK');
  await u.click('Wallet history');
  await u.see('Signup bonus');
  await u.see('Bet');

  // top-up on the mock payment page
  await u.click('Top up');
  await u.see('Choose a pack');
  await u.click('Buy');
  await u.see((s) => /^Order \d+: waiting for payment$/.test(s), 'the pending order');
  const payUrl = await page.eval(`${tab}.order.pay_url`);
  const url = new URL(payUrl);
  const res = await fetch(`${url.origin}${url.pathname}`, {
    method: 'POST', redirect: 'manual',
    headers: { 'Content-Type': 'application/x-www-form-urlencoded' },
    body: new URLSearchParams({ t: url.searchParams.get('t'), action: 'pay' }),
  });
  if (res.status !== 303) throw new Error(`mock checkout answered ${res.status}`);
  await u.see((s) => s.startsWith('Top-up credited. Balance:'), 'the deposit toast');
  await u.see((s) => /^Order \d+: credited$/.test(s), 'the credited order');
  await page.shot('deposit');

  // sign in again: new password, then a TOTP code from a later time step
  await u.click('‹ Lobby');
  await u.click('Sign out');
  await u.fill('Email', email);
  await u.fill('Password', newPassword);
  const wait = (Math.floor(enabledAt / 30) + 1) * 30 - Date.now() / 1000 + 1;
  if (wait > 0) await page.wait(wait * 1000);
  await u.click('Sign in');
  await u.see('Enter the code from your authenticator app');
  await u.fill('6-digit code', await totp(secret));
  await u.click('Confirm');
  await u.see('Renamed Tester', 'the lobby after two-step sign-in');
}
