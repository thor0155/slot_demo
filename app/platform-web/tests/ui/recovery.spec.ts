// Two-step verification with recovery codes: turn it on and save the codes,
// sign in with a code, make a new set, and turn it off with a code.
import { readFile } from 'node:fs/promises';
import { expect, test } from '@playwright/test';
import { signIn, signUp } from './helpers';
import { step, totp } from './totp';

test('a player signs in and turns two-step verification off with recovery codes', async ({ page }) => {
    const email = `web-recovery-${Date.now()}@example.test`;
    const password = 'webTest1234';
    await page.goto('/login');
    await signUp(page, email, password);
    await expect(page.getByTestId('balance')).toBeVisible();

    // turn it on: the codes are shown once, to download
    await page.goto('/member/security');
    await page.getByRole('button', { name: 'Set up' }).click();
    const key = (await page.getByTestId('totp-key').textContent())!.replace(/\s/g, '');
    const s = step();
    await page.getByLabel('Code').fill(totp(key, s));
    await page.getByRole('button', { name: 'Turn on' }).click();
    const shown = page.getByTestId('recovery-codes');
    await expect(shown.getByRole('listitem')).toHaveCount(10);
    const codes = await shown.getByRole('listitem').allTextContents();
    const download = page.waitForEvent('download');
    await shown.getByRole('button', { name: 'Download' }).click();
    const file = await readFile(await (await download).path(), 'utf8');
    for (const c of codes) expect(file).toContain(c);
    await shown.getByRole('button', { name: "I've saved them" }).click();
    await expect(page.getByTestId('codes-left')).toHaveText('Recovery codes left: 10');

    // sign in with a code instead of the app
    await page.getByRole('button', { name: 'Sign out' }).click();
    await signIn(page, email, password);
    await page.getByRole('button', { name: 'Use a recovery code' }).click();
    await page.getByLabel('Recovery code').fill(codes[0].toUpperCase());
    await page.getByRole('button', { name: 'Verify' }).click();
    await expect(page.getByTestId('balance')).toBeVisible();
    await page.goto('/member/security');
    await expect(page.getByTestId('codes-left')).toHaveText('Recovery codes left: 9');

    // a new set needs an app code and voids the old one
    const form = page.locator('form', { has: page.getByRole('button', { name: 'New recovery codes' }) });
    await form.getByLabel('Code').fill(totp(key, s + 1));
    await form.getByRole('button', { name: 'New recovery codes' }).click();
    await expect(shown.getByRole('listitem')).toHaveCount(10);
    const fresh = await shown.getByRole('listitem').allTextContents();
    expect(fresh).not.toContain(codes[1]);
    await shown.getByRole('button', { name: "I've saved them" }).click();

    // an old code no longer works; a new one turns two-step verification off
    await page.getByRole('button', { name: 'Use a recovery code' }).click();
    await page.getByLabel('Recovery code').fill(codes[1]);
    await page.getByRole('button', { name: 'Turn off' }).click();
    await expect(page.getByRole('alert')).toHaveText('Wrong code.');
    await page.getByLabel('Recovery code').fill(fresh[0]);
    await page.getByRole('button', { name: 'Turn off' }).click();
    await expect(page.getByText('Two-step verification is off.')).toBeVisible();
});
