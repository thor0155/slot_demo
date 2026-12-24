// Demo play: a visitor, signed out, sees the lobby, opens a game's demo in
// the iframe (a demo launch, a demo game session), and is sent to sign in
// for real play.
import { expect, test } from '@playwright/test';

test('a visitor tries a game in demo from the public lobby', async ({ page }) => {
    await page.goto('/');
    await expect(page.getByRole('heading', { name: 'Welcome to Slot Demo' })).toBeVisible();
    const card = page.getByRole('listitem').filter({ hasText: 'Cosmic Cascade' });
    await expect(card).toBeVisible();
    await expect(page.getByRole('button', { name: 'Sign in' })).toBeVisible();
    await page.screenshot({ path: test.info().outputPath('visitor-lobby.png') });

    const sockets: { sent: number; received: number }[] = [];
    page.on('websocket', (ws) => {
        const s = { sent: 0, received: 0 };
        sockets.push(s);
        ws.on('framesent', () => s.sent++);
        ws.on('framereceived', () => s.received++);
    });
    const [demo, session] = await Promise.all([
        page.waitForResponse((r) => r.url().endsWith('/games/cosmic-cascade/demo')),
        page.waitForResponse((r) => r.url().endsWith('/api/game/v1/sessions')),
        card.getByRole('link', { name: 'Try Cosmic Cascade in demo' }).click(),
    ]);
    await expect(page).toHaveURL(/\/demo\/cosmic-cascade$/);
    expect(demo.status()).toBe(200);
    expect(demo.request().headers().authorization).toBeUndefined();
    expect(session.status()).toBe(200);
    const s = (await session.json()).data;
    expect(s.demo).toBe(true);
    expect(s.user_id).toBe('');
    await expect(page.getByText('Demo · virtual credits')).toBeVisible();
    await expect(page.locator('iframe.game-frame')).toBeVisible();
    // the demo session's Hello is answered
    await expect.poll(() => sockets.some((x) => x.sent > 0 && x.received > 0), { timeout: 20_000 }).toBe(true);

    // back to the lobby; real play asks to sign in first
    await page.getByRole('button', { name: 'Back to the lobby' }).click();
    await page.getByRole('listitem').filter({ hasText: 'Cosmic Cascade' }).getByRole('link', { name: 'Play' }).click();
    await expect(page).toHaveURL(/\/login$/);
    await expect(page.getByRole('link', { name: 'Browse the games' })).toBeVisible();
});
