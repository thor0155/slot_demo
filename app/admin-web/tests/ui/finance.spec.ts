// The finance pages end to end: a round played and a top-up charged the
// wrong amount through the stack's own APIs; the super admin reads the
// revenue (and exports it), the top players and the payments, then
// reconciles today with the provider and resolves the wrong charge.
import { expect, test, type APIRequestContext } from '@playwright/test';
import { newPlayer, newProvider, type Player } from './players';
import { signInSuper } from './signin';

const paymentURL = process.env.PAYMENT_URL ?? 'http://localhost:8086';

/** Today's report day (REPORT_TIMEZONE of the stack). */
const today = () => new Intl.DateTimeFormat('en-CA', { timeZone: 'Asia/Taipei' }).format(new Date());

// The internal APIs are gRPC only: the stack rebuilds today's reports every
// 5 seconds (PLATFORM_REPORT_INTERVAL, PAYMENT_REPORT_INTERVAL), and the pages
// are reloaded until they show the round and the order.

/** A pack_100 order the mock provider charges TWD 101 for: the order stays unpaid here. */
async function wrongCharge(request: APIRequestContext, p: Player): Promise<string> {
    const r = await request.post(`${paymentURL}/api/payment/v1/orders`, { headers: { Authorization: `Bearer ${p.access}` }, data: { pack: 'pack_100' } });
    expect(r.status()).toBe(201);
    const o: { id: string; pay_url: string } = (await r.json()).data;
    const u = new URL(o.pay_url);
    const res = await request.post(`${u.origin}${u.pathname}`, { form: { t: u.searchParams.get('t')!, action: 'pay_wrong' }, maxRedirects: 0 });
    expect(res.status()).toBe(303);
    return o.id;
}

test('the finance pages show the books and reconcile a wrong charge', async ({ page, request }) => {
    // the sign-in may wait for the next TOTP step
    test.setTimeout(120_000);
    const player = await newPlayer(request, 'UI Finance');
    const provider = await newProvider(request);
    try {
        await provider.launch(player);
        await provider.settle(player, 500, 0);
        const order = await wrongCharge(request, player);

        // revenue: today is still changing; the game played is listed; CSV export
        await signInSuper(page, '/revenue');
        await expect(page.getByRole('heading', { name: 'Revenue' })).toBeVisible();
        await expect(page.getByTestId('tile-GGR')).toBeVisible();
        await expect(async () => {
            await page.getByRole('button', { name: 'Reload' }).click();
            await expect(page.getByTestId('games-table')).toContainText(provider.game, { timeout: 1_000 });
        }).toPass({ timeout: 20_000 });
        await expect(page.getByTestId('revenue-table').getByRole('row', { name: new RegExp(today()) })).toContainText('still changing');
        const download = page.waitForEvent('download');
        await page.getByTestId('export-revenue').click();
        expect((await download).suggestedFilename()).toMatch(/^revenue_\d{4}-\d{2}-\d{2}_\d{4}-\d{2}-\d{2}\.csv$/);
        await page.getByTestId('group').getByText('Month').click();
        await expect(page.getByTestId('revenue-table').getByRole('row', { name: new RegExp(today().slice(0, 7)) })).toBeVisible();
        // by year, five years: the games too, past 400 days
        await page.getByTestId('group').getByText('Year').click();
        await expect(page.getByTestId('revenue-table').getByRole('row', { name: new RegExp(`^${today().slice(0, 4)}`) })).toBeVisible();
        await expect(page.getByTestId('games-table')).toContainText(provider.game);

        // top players: a row opens the member
        await page.getByTestId('nav').getByText('Top players').click();
        const rows = page.getByTestId('players-table').locator('tbody tr.ant-table-row');
        await expect(rows.first()).toBeVisible();
        await page.getByTestId('sort').getByText('Bets').click();
        await rows.first().getByRole('link').click();
        await expect(page).toHaveURL(/\/members\/\d+$/);

        // payments by pack
        await page.getByTestId('nav').getByText('Payments', { exact: true }).click();
        await page.getByTestId('by-pack').click();
        await expect(async () => {
            await page.getByRole('button', { name: 'Reload' }).click();
            await expect(page.getByTestId('payments-report-table').getByRole('row', { name: /pack_100/ }).first()).toBeVisible({ timeout: 1_000 });
        }).toPass({ timeout: 20_000 });

        // reconcile today with the provider: the wrong charge is an open issue
        await page.getByTestId('nav').getByText('Reconciliation').click();
        // the form starts on yesterday: pick today in the calendar
        await page.getByRole('textbox').first().click();
        await page.locator('.ant-picker-dropdown .ant-picker-cell-today').click();
        await expect(page.locator('.ant-picker-dropdown .ant-picker-cell-today')).toBeHidden();
        await page.getByTestId('start-run').click();
        await expect(page.getByText(`Provider reconciliation of ${today()}`)).toBeVisible();
        await expect(page.getByTestId('run')).toContainText('Done', { timeout: 30_000 });
        // the issue's own row: each side's record is a table of its own
        const issueRow = () => page.getByTestId('items-table').locator('tr.ant-table-row').filter({ hasText: new RegExp(`Order\\s*${order}(?!\\d)`) });
        const issue = issueRow();
        await expect(issue).toContainText('Charged, not paid here');
        await expect(issue).toContainText('TWD 101');

        await issue.getByRole('button', { name: 'Resolve' }).click();
        await page.getByRole('dialog').getByLabel('Note').fill('UI refunded the player');
        await page.getByRole('dialog').getByRole('button', { name: 'Resolve' }).click();
        await expect(page.getByText('Issue resolved')).toBeVisible();
        await page.getByTestId('item-status').getByText('Resolved').click();
        await expect(issueRow()).toContainText('UI refunded the player');
    } finally {
        await provider.remove();
    }
});
