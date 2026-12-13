// Members end to end: a player signs up through auth (the code from
// Mailpit); the super admin finds them, adjusts the balance through the
// review step, bans and unbans them, and finds both in the audit log.
import { expect, test, type APIRequestContext } from '@playwright/test';
import { signInSuper } from './signin';

const authURL = process.env.AUTH_URL ?? 'http://localhost:8081';
const mailpitURL = process.env.MAILPIT_URL ?? 'http://127.0.0.1:8025';

/** Signs up and verifies a player; returns the email. */
async function newPlayer(request: APIRequestContext): Promise<string> {
    const mail = `ui-player-${Date.now()}@example.test`;
    const pw = 'Passw0rd!';
    expect((await request.post(`${authURL}/api/auth/v1/register`, { data: { email: mail, password: pw, nickname: 'UI Player' } })).status()).toBe(202);
    let code = '';
    for (let i = 0; i < 50 && !code; i++) {
        const found = await (await request.get(`${mailpitURL}/api/v1/search?query=${encodeURIComponent(`to:"${mail}"`)}`)).json();
        const id = found.messages?.[0]?.ID;
        if (id) {
            const msg = await (await request.get(`${mailpitURL}/api/v1/message/${id}`)).json();
            code = /\b\d{6}\b/.exec(msg.Text ?? '')?.[0] ?? '';
        }
        if (!code) await new Promise((r) => setTimeout(r, 200));
    }
    expect(code).not.toBe('');
    expect((await request.post(`${authURL}/api/auth/v1/register/verify`, { data: { email: mail, password: pw, code } })).status()).toBe(200);
    return mail;
}

test('a super admin adjusts a balance and bans a member', async ({ page, request }) => {
    const player = await newPlayer(request);
    await signInSuper(page, '/members');

    await page.getByPlaceholder('Email or nickname').fill(player);
    await page.getByRole('button', { name: 'Search' }).click();
    const row = page.getByTestId('members-table').getByRole('row', { name: new RegExp(player) });
    await expect(row).toContainText('Active');
    await row.getByRole('link', { name: 'UI Player' }).click();
    await expect(page.getByText(player).first()).toBeVisible();
    const id = /\/members\/(\d+)/.exec(page.url())![1];
    const balance = page.getByTestId('balance');
    await expect(balance).toBeVisible();
    const before = Number((await balance.locator('.ant-statistic-content-value').textContent())!.replace(/,/g, ''));

    // credit 12.50 through the review step
    await page.getByRole('button', { name: 'Adjust balance' }).click();
    const dialog = page.getByRole('dialog');
    await dialog.getByLabel('Credits').fill('12.5');
    await dialog.getByLabel('Reason').fill('UI goodwill');
    await dialog.getByRole('button', { name: 'Review' }).click();
    await expect(dialog.getByTestId('adjust-review')).toContainText('+12.50 credits');
    await dialog.getByRole('button', { name: 'Confirm adjustment' }).click();
    const after = (before + 12.5).toLocaleString('en-US', { minimumFractionDigits: 2 });
    await expect(balance).toContainText(after);

    // the ledger tab has it
    await page.getByRole('tab', { name: 'Ledger' }).click();
    await expect(page.getByTestId('ledger-table').getByRole('row').filter({ hasText: 'Adjustment' }).first()).toContainText('+12.50');

    // ban, then unban
    await page.getByRole('button', { name: 'Ban' }).click();
    await page.getByRole('dialog').getByLabel('Reason').fill('UI test ban');
    await page.getByRole('dialog').getByRole('button', { name: 'Ban' }).click();
    await expect(page.getByText(`${player} banned`)).toBeVisible();
    await page.getByRole('button', { name: 'Unban' }).click();
    await page.getByRole('dialog').getByLabel('Reason').fill('UI test unban');
    await page.getByRole('dialog').getByRole('button', { name: 'Unban' }).click();
    await expect(page.getByText(`${player} unbanned`)).toBeVisible();

    // both are in the audit log
    await page.getByTestId('nav').getByText('Audit log').click();
    const audit = page.getByTestId('audit-table');
    const ours = audit.getByRole('row').filter({ hasText: new RegExp(`member #${id}(?!\\d)`) });
    await expect(ours.filter({ hasText: 'Wallet adjustment' }).filter({ hasText: 'UI goodwill' })).toBeVisible();
    await expect(ours.filter({ hasText: 'Member ban/unban' }).filter({ hasText: 'UI test unban' })).toBeVisible();

    // and the record pages open
    await page.getByTestId('nav').getByText('Top-up orders').click();
    await expect(page.getByTestId('payments-table')).toBeVisible();
    await page.getByTestId('nav').getByText('Bets').click();
    await expect(page.getByTestId('rounds-table')).toBeVisible();
});
