// Play: the platform site asks platform for a launch URL and opens the game in
// an iframe on its own page; the game trades the one-time token for its own
// session, and its close message brings the player back to the lobby.
import { expect, test } from '@playwright/test';

const authUrl = process.env.AUTH_URL ?? 'http://localhost:8081';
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

/** Registers and verifies a player through auth's API. */
async function signUp(email: string, password: string) {
    const post = (path: string, body: unknown) =>
        fetch(`${authUrl}/api/auth/v1${path}`, { method: 'POST', headers: { 'Content-Type': 'application/json' }, body: JSON.stringify(body) });
    expect((await post('/register', { email, password, nickname: 'Launcher' })).status).toBe(202);
    expect((await post('/register/verify', { email, password, code: await mailCode(email) })).status).toBe(200);
}

test('Play opens the game in an iframe with a one-time launch token', async ({ page, context }) => {
    const email = `web-launch-${Date.now()}@example.test`;
    const password = 'webTest1234';
    await signUp(email, password);

    await page.goto('/login');
    await page.getByLabel('Email').fill(email);
    await page.getByLabel('Password').fill(password);
    await page.getByRole('button', { name: 'Sign in' }).click();
    await expect(page.getByText('Cosmic Cascade')).toBeVisible();

    // sockets of the iframe are reported on the page
    const sockets: { sent: number; received: number; closed: boolean }[] = [];
    page.on('websocket', (ws) => {
        const s = { sent: 0, received: 0, closed: false };
        sockets.push(s);
        ws.on('framesent', () => s.sent++);
        ws.on('framereceived', () => s.received++);
        ws.on('close', () => (s.closed = true));
    });
    const [launchRes, session] = await Promise.all([
        page.waitForResponse((r) => r.url().endsWith('/games/cosmic-cascade/launch')),
        page.waitForResponse((r) => r.url().endsWith('/api/game/v1/sessions')),
        page
            .getByRole('listitem')
            .filter({ hasText: 'Cosmic Cascade' })
            .getByRole('link', { name: 'Play' })
            .click(),
    ]);
    await expect(page).toHaveURL(/\/play\/cosmic-cascade$/);
    expect(context.pages()).toHaveLength(1); // no new tab
    const launchUrl: string = (await launchRes.json()).data.url;
    expect(new URL(launchUrl).searchParams.get('lang')).toBe('en');
    expect(session.status()).toBe(200);

    // the game runs in the frame, with the token gone from its address and
    // the game session kept in the frame's sessionStorage
    const iframe = page.locator('iframe.game-frame');
    await expect(iframe).toHaveAttribute('sandbox', 'allow-scripts allow-same-origin');
    const game = page.frames().find((f) => f.url().startsWith('http://localhost:5173'))!;
    expect(game).toBeTruthy();
    await expect.poll(() => new URL(game.url()).searchParams.has('launch')).toBe(false);
    expect(await game.evaluate(() => sessionStorage.getItem('slotdemo.game'))).toContain('access');

    // Hello with the game session token is answered (Welcome) and the socket stays open
    await expect.poll(() => sockets.some((s) => s.sent > 0 && s.received > 0 && !s.closed), { timeout: 20_000 }).toBe(true);

    // a close message from another window does nothing; the game's own closes it
    await page.evaluate(() => window.postMessage({ type: 'close' }, '*'));
    await page.waitForTimeout(300);
    await expect(iframe).toBeVisible();
    const wallet = page.waitForResponse((r) => r.url().endsWith('/api/platform/v1/wallet'));
    await game.evaluate(() => window.parent.postMessage({ type: 'close' }, '*'));
    await expect(page).toHaveURL(/\/$/);
    await expect(iframe).toHaveCount(0);
    await wallet; // the balance is fetched again
    await expect.poll(() => sockets.every((s) => s.closed)).toBe(true);

    // the launch URL works once
    const again = await context.newPage();
    const [retry] = await Promise.all([
        again.waitForResponse((r) => r.url().endsWith('/api/game/v1/sessions')),
        again.goto(launchUrl),
    ]);
    expect(retry.status()).toBe(401);
});
