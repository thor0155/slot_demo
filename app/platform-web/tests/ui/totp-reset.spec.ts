// Turning two-step verification off by email, with no app and no recovery
// code: asked for on the sign-in page, it waits 72 hours, and a signed-in
// session sees it on every page and cancels it. (That it takes effect after
// the wait is covered by auth's tests.)
import { expect, test } from '@playwright/test';
import { signIn, signUp } from './helpers';
import { step, totp } from './totp';

test('a player asks to turn two-step verification off, and a signed-in session cancels it', async ({ page }) => {
    const email = `web-reset-${Date.now()}@example.test`;
    const password = 'webTest1234';
    await page.goto('/login');
    await signUp(page, email, password);
    await expect(page.getByTestId('balance')).toBeVisible();

    // two-step verification on; the codes are not needed here
    await page.goto('/member/security');
    await page.getByRole('button', { name: 'Set up' }).click();
    const key = (await page.getByTestId('totp-key').textContent())!.replace(/\s/g, '');
    const now = step();
    await page.getByLabel('Code').fill(totp(key, now));
    await page.getByRole('button', { name: 'Turn on' }).click();
    await expect(page.getByTestId('recovery-codes')).toBeVisible();

    // signed out, with neither the app nor a code: ask
    await page.getByRole('button', { name: 'Sign out' }).click();
    await signIn(page, email, password);
    await page.getByRole('button', { name: 'Use a recovery code' }).click();
    await page.getByRole('button', { name: 'No recovery codes either?' }).click();
    await expect(page.getByText(/it waits 72 hours/)).toBeVisible();
    await page.getByRole('button', { name: 'Ask to turn it off' }).click();
    await expect(page.getByText(/We emailed you about it/)).toBeVisible();

    // the app turns up after all: signed in, every page says so
    await page.getByRole('button', { name: 'Use the authenticator app' }).click();
    await page.getByLabel('Code').fill(totp(key, now + 1));
    await page.getByRole('button', { name: 'Verify' }).click();
    const banner = page.getByTestId('reset-banner');
    await expect(banner).toContainText('A request to turn off two-step verification takes effect after');
    await banner.getByRole('link', { name: 'Review' }).click();

    // and cancels it
    await expect(page).toHaveURL(/\/member\/security$/);
    await expect(page.getByRole('alert')).toContainText('Someone asked to turn off two-step verification');
    await page.getByRole('button', { name: 'Cancel the request' }).click();
    await expect(page.getByText('The request was cancelled. Two-step verification stays on.')).toBeVisible();
    await page.goto('/');
    await expect(page.getByTestId('balance')).toBeVisible();
    await expect(page.getByTestId('reset-banner')).toHaveCount(0);
});
