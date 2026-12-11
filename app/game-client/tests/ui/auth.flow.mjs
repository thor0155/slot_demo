// Register → verify by email → lobby → sign out → sign in (wrong, then right
// password) → kicked by a second login → play here → switch language.
import { encode } from '@msgpack/msgpack';
import { randomBytes } from 'node:crypto';

import { env, mailCode, ui } from './helpers.mjs';

export default async function (page) {
  const email = `ui-${randomBytes(5).toString('hex')}@e2e.test`;
  const password = 'uiPassw0rd';
  const u = ui(page);

  await page.goto();
  await page.eval(`localStorage.clear(); localStorage.setItem('slotdemo.lang', 'en')`);
  await page.goto();

  await u.click('Create an account');
  await u.fill('Email', email);
  await u.fill('Nickname', 'UI Tester');
  await u.fill('Password', password);
  await u.fill('Confirm password', `${password}x`);
  await u.click('Register');
  await u.see('The passwords do not match.');
  await page.eval(`window.slotDemo.views.view.confirmBox.string = ${JSON.stringify(password)}`);
  await u.click('Register');
  await u.see((s) => s === `We sent a code to ${email}`, 'the verify view');
  await u.fill('6-digit code', await mailCode(email));
  await u.click('Verify');
  await u.see('10,000.00', 'the signup bonus in the lobby');
  await u.see('Online');
  await page.shot('lobby');

  await u.click('Sign out');
  await u.see('Forgot password?', 'the login view');
  await u.fill('Email', email);
  await u.fill('Password', 'wrongPassw0rd');
  await u.click('Sign in');
  await u.see('Wrong email or password.');
  await page.eval(`window.slotDemo.views.view.passwordBox.string = ${JSON.stringify(password)}`);
  await u.click('Sign in');
  await u.see('UI Tester', 'the lobby after signing in');
  await u.see('Online');

  // A second connection of the same player kicks this tab.
  const login = await (await fetch(`${env.authUrl}/api/auth/v1/login`, {
    method: 'POST', headers: { 'Content-Type': 'application/json' }, body: JSON.stringify({ email, password }),
  })).json();
  const ws = new WebSocket(env.wsUrl);
  await new Promise((r, j) => { ws.addEventListener('open', r); ws.addEventListener('error', j); });
  const payload = encode({ token: login.data.tokens.access_token, client_version: 'ui-test' });
  const frame = new Uint8Array(9 + payload.length);
  const dv = new DataView(frame.buffer);
  dv.setUint16(0, 0x5754);
  frame[2] = 1; // version
  frame[3] = 1; // Hello
  dv.setUint32(5, payload.length);
  frame.set(payload, 9);
  ws.send(frame);
  await u.see('You signed in on another device or tab.');
  await page.shot('kicked');
  ws.close();
  await u.click('Play here');
  await u.see('Online', 'reconnected after Play here');

  await u.click('中文');
  await u.see('登出', 'the lobby in Chinese');
}
