// The live dashboard end to end: it opens on admin's WebSocket through
// nginx, and a round a provider settles reaches it as it closes, a big win
// in both feeds.
import { expect, test } from '@playwright/test';
import { newPlayer, newProvider } from './players';
import { signInSuper } from './signin';

test('the dashboard shows a round as it closes', async ({ page, request }) => {
    const player = await newPlayer(request, `Dash${Date.now() % 1e6}`);
    const provider = await newProvider(request);
    try {
        await provider.launch(player);
        await signInSuper(page, '/');
        await expect(page.getByRole('heading', { name: 'Dashboard' })).toBeVisible();
        await expect(page.getByTestId('dashboard-status')).toHaveText('Live');
        const rounds = Number((await page.getByTestId('stat-rounds').locator('.ant-statistic-content-value').textContent())!.replace(/,/g, ''));

        await provider.settle(player, 200, 15000); // 75×: a big win
        const nickname = (await (await request.get(`${process.env.AUTH_URL ?? 'http://localhost:8081'}/api/auth/v1/me`, { headers: { Authorization: `Bearer ${player.access}` } })).json()).data.nickname;
        const feed = page.getByTestId('feed-table').getByRole('row').filter({ hasText: nickname });
        await expect(feed).toContainText('150.00');
        await expect(feed).toContainText(provider.game);
        await expect(page.getByTestId('bigwins-table').getByRole('row').filter({ hasText: nickname })).toContainText('75×');
        await expect
            .poll(async () => Number((await page.getByTestId('stat-rounds').locator('.ant-statistic-content-value').textContent())!.replace(/,/g, '')))
            .toBeGreaterThan(rounds);
    } finally {
        await provider.remove();
    }
});
