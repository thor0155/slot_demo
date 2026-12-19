// Players and rounds for the browser flows, through the stack's own APIs:
// a player signs up with auth (the code from Mailpit), and a test provider
// of platform's plays a round for them (docs/13-provider-integration.md).
// Platform's internal API is gRPC only: the provider and its game are set up
// with platformctl, run in the stack (docker compose run platform-onboard).
import { expect, type APIRequestContext } from '@playwright/test';
import { execFileSync } from 'node:child_process';
import { createHash, createHmac } from 'node:crypto';

const authURL = process.env.AUTH_URL ?? 'http://localhost:8081';
const platformURL = process.env.PLATFORM_URL ?? 'http://localhost:8087';
const mailpitURL = process.env.MAILPIT_URL ?? 'http://127.0.0.1:8025';
const composeFile = process.env.COMPOSE_FILE ?? '../docker-compose.yaml';

/** Runs platformctl in the stack, against platform's gRPC API; returns its output. */
function platformctl(...args: string[]): string {
    return execFileSync('docker', ['compose', '-f', composeFile, 'run', '--rm', '--no-deps', '-T', 'platform-onboard', ...args], {
        encoding: 'utf8',
        stdio: ['ignore', 'pipe', 'inherit'],
    });
}

export interface Player {
    id: string;
    email: string;
    access: string;
}

/** Signs up and verifies a player named nickname. */
export async function newPlayer(request: APIRequestContext, nickname = 'UI Player'): Promise<Player> {
    const mail = `ui-player-${Date.now()}@example.test`;
    const pw = 'Passw0rd!';
    expect((await request.post(`${authURL}/api/auth/v1/register`, { data: { email: mail, password: pw, nickname } })).status()).toBe(202);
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
    const verified = await request.post(`${authURL}/api/auth/v1/register/verify`, { data: { email: mail, password: pw, code } });
    expect(verified.status()).toBe(200);
    const access: string = (await verified.json()).data.access_token;
    const me = await request.get(`${authURL}/api/auth/v1/me`, { headers: { Authorization: `Bearer ${access}` } });
    return { id: (await me.json()).data.id, email: mail, access };
}

/** A provider of the test's own, with one game; remove() takes both away. */
export async function newProvider(request: APIRequestContext) {
    const code = `ui-p${Date.now() % 1e12}`;
    const game = `ui-g${Date.now() % 1e12}`;
    platformctl('provider', 'put', code, '--name', 'UI Provider');
    const secret = /: (\S+)\s*$/.exec(platformctl('provider', 'secret', code))?.[1] ?? '';
    expect(secret).not.toBe('');

    /** A signed call to the provider API. */
    const call = (method: 'PUT' | 'POST', path: string, body: unknown) => {
        const raw = JSON.stringify(body);
        const full = `/api/platform/v1/provider${path}`;
        const ts = String(Math.floor(Date.now() / 1000));
        const digest = createHash('sha256').update(raw).digest('hex');
        const signature = createHmac('sha256', secret).update([code, ts, method, full, digest].join('\n')).digest('hex');
        return request.fetch(`${platformURL}${full}`, {
            method,
            headers: { 'Content-Type': 'application/json', 'X-Provider': code, 'X-Timestamp': ts, 'X-Signature': signature },
            data: raw,
        });
    };

    const launchURL = 'http://localhost:5173/';
    expect((await call('PUT', `/games/${game}`, { name: 'UI Game', launch_url: launchURL })).status()).toBe(200);
    platformctl('game', 'put', game, '--provider', code, '--name', 'UI Game', '--sort', '99', '--launch-url', launchURL);

    return {
        game,
        /** Opens the game for the player, which links them to the provider. */
        async launch(p: Player) {
            const r = await request.post(`${platformURL}/api/platform/v1/games/${game}/launch`, { headers: { Authorization: `Bearer ${p.access}` }, data: { lang: 'en' } });
            expect(r.status()).toBe(200);
            const token = new URL((await r.json()).data.url).searchParams.get('launch');
            expect((await call('POST', '/launch/redeem', { token })).status()).toBe(200);
        },
        /** Settles a round of bet and win (cents) for the player; returns its ID. */
        async settle(p: Player, bet: number, win: number) {
            const round = `ui-${Date.now()}`;
            const r = await call('POST', '/rounds/settle', { user_id: p.id, game_code: game, round_id: round, bet, win });
            expect(r.status()).toBe(200);
            return round;
        },
        remove() {
            platformctl('game', 'delete', game);
            platformctl('provider', 'delete', code);
        },
    };
}
