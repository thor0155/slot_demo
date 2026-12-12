// One player's way through the site: sign up, lobby, wallet history, top-up,
// reload, language, sign out and in again.
import { expect, test, type Page } from '@playwright/test';

const mailpit = process.env.MAILPIT_URL ?? 'http://127.0.0.1:8025';

async function mailCode(to: string): Promise<string> {
    for (let i = 0; i < 40; i++) {
        const list = await (await fetch(`${mailpit}/api/v1/search?query=${encodeURIComponent(`to:"${to}"`)}`)).json();
        if (list.messages?.length) {
            const msg = await (await fetch(`${mailpit}/api/v1/message/${list.messages[0].ID}`)).json();
            const m = /\b\d{6}\b/.exec(msg.Text ?? '');
            if (m) return m[0];
        }
        await new Promise((r) => setTimeout(r, 300));
    }
    throw new Error(`no verification mail for ${to}`);
}

async function signIn(page: Page, email: string, password: string) {
    await page.getByLabel('Email').fill(email);
    await page.getByLabel('Password').fill(password);
    await page.getByRole('button', { name: 'Sign in' }).click();
}

test('a player signs up, tops up and signs in again', async ({ page }) => {
    const email = `web-${Date.now()}@example.test`;
    const password = 'webTest1234';

    // a signed-out visitor lands on the sign-in page
    await page.goto('/member/wallet');
    await expect(page).toHaveURL(/\/login$/);

    await page.getByRole('link', { name: 'Create an account' }).click();
    await expect(page.getByRole('heading', { name: 'Create an account' })).toBeVisible();
    await page.getByLabel('Email').fill(email);
    await page.getByLabel('Password').fill(password);
    await page.getByLabel('Nickname').fill('Web Tester');
    await page.getByRole('button', { name: 'Create account' }).click();
    await expect(page.getByText(`We sent a 6-digit code to ${email}.`)).toBeVisible();
    await page.getByLabel('Code').fill(await mailCode(email));
    await page.getByRole('button', { name: 'Verify' }).click();

    // the lobby: the seeded game and the signup bonus
    await expect(page.getByText('Cosmic Cascade')).toBeVisible();
    await expect(page.getByTestId('balance')).toHaveText('Balance: 10,000.00');

    await page.getByRole('link', { name: 'Member center' }).click();
    await expect(page.getByText(email)).toBeVisible();
    await page.getByRole('link', { name: 'Wallet history' }).click();
    await expect(page.getByRole('cell', { name: 'Signup bonus' })).toBeVisible();

    // top-up through the mock checkout
    await page.getByRole('link', { name: 'Top up' }).first().click();
    await expect(page.getByText('Choose a pack')).toBeVisible();
    await page.getByRole('button', { name: 'Buy' }).first().click();
    await expect(page.getByTestId('order')).toContainText('waiting for payment');
    const payUrl = new URL((await page.getByTestId('pay-link').getAttribute('href'))!);
    const res = await fetch(`${payUrl.origin}${payUrl.pathname}`, {
        method: 'POST',
        redirect: 'manual',
        headers: { 'Content-Type': 'application/x-www-form-urlencoded' },
        body: new URLSearchParams({ t: payUrl.searchParams.get('t')!, action: 'pay' }),
    });
    expect(res.status).toBe(303);
    await expect(page.getByTestId('order')).toContainText('credited', { timeout: 20_000 });
    await expect(page.getByTestId('balance')).not.toHaveText('Balance: 10,000.00');
    const balance = await page.getByTestId('balance').textContent();

    // a reload keeps the session (refresh token) without a stored access token
    await page.reload();
    await expect(page.getByTestId('balance')).toHaveText(balance!);
    const stored = await page.evaluate(() => JSON.stringify(localStorage));
    expect(stored).not.toContain('access_token');

    // the language switch
    await page.getByRole('button', { name: '中文' }).click();
    await expect(page.getByRole('link', { name: '會員中心' })).toBeVisible();
    await page.getByRole('button', { name: 'English' }).click();

    // a second tab: its first request rotates the shared refresh token; the
    // first tab follows (it would otherwise send the rotated token later and
    // auth would revoke the session), and signing out in one ends both
    const tab2 = await page.context().newPage();
    await tab2.goto('/member/wallet');
    await expect(tab2.getByTestId('balance')).toHaveText(balance!);
    await tab2.getByRole('button', { name: 'Sign out' }).click();
    await expect(tab2.getByRole('heading', { name: 'Sign in' })).toBeVisible();
    await expect(page.getByRole('heading', { name: 'Sign in' })).toBeVisible();
    await tab2.close();
    await signIn(page, email, 'wrong-password1');
    await expect(page.getByRole('alert')).toBeVisible();
    await signIn(page, email, password);
    await expect(page.getByTestId('balance')).toHaveText(balance!);
});
