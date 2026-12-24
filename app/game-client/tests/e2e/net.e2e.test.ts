// The client's own net layer against a running stack (task docker:up): a
// platform launch traded for a game session, the REST envelope against game,
// and the WebSocket frame and msgpack codec. The player is registered and the
// game launched with plain fetch, as the platform site would. AUTH_URL,
// GAME_URL, GAME_WS_URL, PLATFORM_URL and MAILPIT_URL override the local
// defaults.
import assert from 'node:assert/strict';
import { randomBytes } from 'node:crypto';
import { after, before, test } from 'node:test';

import { GameApi } from '../../assets/scripts/api/gameApi';
import { ApiError } from '../../assets/scripts/net/errors';
import { HttpClient } from '../../assets/scripts/net/http';
import { readLaunch } from '../../assets/scripts/net/launch';
import { SpinResult, Welcome } from '../../assets/scripts/net/protocol/messages';
import { KeyValueStore, Session } from '../../assets/scripts/net/session';
import { GameSocket } from '../../assets/scripts/net/ws';

const authURL = process.env.AUTH_URL ?? 'http://localhost:8081';
const gameURL = process.env.GAME_URL ?? 'http://localhost:8082';
const platformURL = process.env.PLATFORM_URL ?? 'http://localhost:8087';
const wsURL = process.env.GAME_WS_URL ?? 'ws://localhost:8083/ws';
const mailpitURL = process.env.MAILPIT_URL ?? 'http://127.0.0.1:8025';

class MemStore implements KeyValueStore {
    m = new Map<string, string>();
    getItem(k: string) { return this.m.get(k) ?? null; }
    setItem(k: string, v: string) { this.m.set(k, v); }
    removeItem(k: string) { this.m.delete(k); }
}

function client() {
    const session = new Session(new MemStore());
    const game = new GameApi(new HttpClient(`${gameURL}/api/game/v1`, session));
    return { session, game };
}

async function call(method: string, url: string, body?: unknown, token?: string): Promise<any> {
    const headers: Record<string, string> = { 'Content-Type': 'application/json' };
    if (token) headers.Authorization = `Bearer ${token}`;
    const res = await fetch(url, { method, headers, body: body === undefined ? undefined : JSON.stringify(body) });
    const json = await res.json();
    if (!res.ok) throw new Error(`${method} ${url}: ${res.status} ${JSON.stringify(json)}`);
    return json.data;
}

async function mailCode(to: string): Promise<string> {
    const deadline = Date.now() + 10_000;
    while (Date.now() < deadline) {
        const list = await (await fetch(`${mailpitURL}/api/v1/search?query=${encodeURIComponent(`to:"${to}"`)}`)).json();
        if (list.messages?.length) {
            const msg = await (await fetch(`${mailpitURL}/api/v1/message/${list.messages[0].ID}`)).json();
            const m = /\b\d{6}\b/.exec(msg.Text ?? '');
            if (m) return m[0];
        }
        await new Promise((r) => setTimeout(r, 300));
    }
    throw new Error(`no verification mail for ${to}`);
}

const password = 'e2e-Passw0rd';
const email = `client-${randomBytes(6).toString('hex')}@e2e.test`;
let playerToken = '';
const c = client();
const sockets: GameSocket[] = [];

/** What the platform site does on Play: a launch URL, read as the client reads it. */
async function launch(): Promise<string> {
    const { url } = await call('POST', `${platformURL}/api/platform/v1/games/cosmic-cascade/launch`, { lang: 'en' }, playerToken);
    const p = readLaunch(new URL(url).search);
    assert.ok(p, `no launch token in ${url}`);
    assert.equal(p.lang, 'en');
    return p.token;
}

async function balance(): Promise<number> {
    return (await call('GET', `${platformURL}/api/platform/v1/wallet`, undefined, playerToken)).balance;
}

function socketFor(session: Session) {
    const gs = new GameSocket({ url: wsURL, session, clientVersion: 'e2e' });
    sockets.push(gs);
    const welcome = new Promise<Welcome>((resolve) => { gs.onWelcome = resolve; });
    return { gs, welcome };
}

before(async () => {
    await call('POST', `${authURL}/api/auth/v1/register`, { email, password, nickname: 'client-e2e' });
    const pair = await call('POST', `${authURL}/api/auth/v1/register/verify`, { email, password, code: await mailCode(email) });
    playerToken = pair.access_token;
});

after(() => sockets.forEach((s) => s.stop()));

test('a launch token becomes a game session, once', async () => {
    const token = await launch();
    const s = await c.game.startSession(token);
    assert.equal(s.game_code, 'cosmic-cascade');
    assert.equal(s.lang, 'en');
    c.session.start(s.token, s.game_code);
    await assert.rejects(c.game.startSession(token), (e: unknown) => e instanceof ApiError && e.code === 'InvalidToken');
    assert.equal(c.session.active, true, 'a refused launch is not the session ending');
});

test('game detail: bets, paytable and rules for the slot screen', async () => {
    const d = await c.game.gameDetail('cosmic-cascade');
    assert.equal(d.reels * d.rows, 30);
    assert.ok(d.bets.length > 0 && d.bets.every((b, i) => i === 0 || b > d.bets[i - 1]));
    const paying = d.symbols.filter((s) => s.pays);
    assert.equal(paying.length, 9);
    assert.ok(paying.every((s) => s.pays!.length === 3));
    assert.ok(d.scatter_pays['4'] > 0);
    // the rules screen's figures (slot/rules.ts)
    assert.ok(d.version);
    assert.ok(d.trigger_scatters > 0 && d.retrigger_scatters > 0);
    assert.ok(d.free_spins > 0 && d.retrigger_spins > 0 && d.max_win_x > 0 && d.rtp > 0);
    await assert.rejects(c.game.gameDetail('nope'), (e: unknown) => e instanceof ApiError && e.status === 404);
});

test('WebSocket: Welcome, spin result decoded, idempotent retry', async () => {
    const { gs, welcome } = socketFor(c.session);
    gs.start();
    const w = await welcome;
    assert.ok(w.user_id);
    const startBalance = w.balance;

    const reqId = `e2e-${randomBytes(8).toString('hex')}`;
    const r: SpinResult = await gs.spin(reqId, 'cosmic-cascade', 100);
    assert.equal(r.req_id, reqId);
    assert.ok(r.round_id);
    assert.equal(r.grid.length, 30);
    assert.equal(r.bet, 100);
    assert.equal(r.balance, startBalance - 100 + r.total_win);
    for (const step of r.cascades ?? []) {
        assert.equal(step.drops.length, 6);
        assert.equal(step.grid_after.length, 30);
    }

    // a new connection kicks this one; the retry of the same req_id moves no money
    const second = socketFor(c.session);
    const kicked = new Promise<string>((resolve) => { gs.onKicked = resolve; });
    second.gs.start();
    assert.equal(await kicked, 'duplicate_login');
    await second.welcome;
    const again = await second.gs.spin(reqId, 'cosmic-cascade', 100);
    assert.equal(again.round_id, r.round_id);
    assert.equal(await balance(), r.balance);

    await assert.rejects(second.gs.spin(`e2e-${randomBytes(8).toString('hex')}`, 'cosmic-cascade', 7),
        (e: unknown) => e instanceof ApiError && e.code === 'InvalidRequest');
});

test('history panel: rounds page and round detail', async () => {
    const rounds = await c.game.rounds({ page: 1, size: 10 });
    assert.ok(rounds.items.length > 0, 'the WebSocket test played a round');
    assert.equal(rounds.page.size, 10);
    const r = await c.game.round(rounds.items[0].id);
    assert.equal(r.result?.grid.length, 30);
});

test("game refuses auth's player token, which ends the session", async () => {
    const other = client();
    other.session.start(playerToken, 'cosmic-cascade');
    let ended = 0;
    other.session.onEnded = () => ended++;
    await assert.rejects(other.game.rounds({ page: 1 }), (e: unknown) => e instanceof ApiError && e.code === 'InvalidToken');
    assert.equal(other.session.active, false);
    assert.equal(ended, 1);
});

test('WebSocket: bad token at handshake ends the session', async () => {
    const other = client();
    other.session.start('garbage', 'cosmic-cascade');
    const gs = new GameSocket({ url: wsURL, session: other.session, clientVersion: 'e2e' });
    sockets.push(gs);
    const lost = new Promise<void>((resolve) => { gs.onAuthLost = resolve; });
    gs.start();
    await lost;
    assert.equal(gs.state, 'stopped');
});
