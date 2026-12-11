// The client's own net layer against a running stack (task docker:up):
// REST envelope and token refresh against auth/game, and the WebSocket frame
// and msgpack codec against game, member center and top-up calls. AUTH_URL,
// GAME_URL, GAME_WS_URL, PAYMENT_URL and MAILPIT_URL override the local defaults.
import assert from 'node:assert/strict';
import { randomBytes } from 'node:crypto';
import { after, before, test } from 'node:test';

import { AuthApi } from '../../assets/scripts/api/authApi';
import { GameApi } from '../../assets/scripts/api/gameApi';
import { PaymentApi } from '../../assets/scripts/api/paymentApi';
import { PlatformApi } from '../../assets/scripts/api/platformApi';
import { ApiError } from '../../assets/scripts/net/errors';
import { HttpClient } from '../../assets/scripts/net/http';
import { SpinResult, Welcome } from '../../assets/scripts/net/protocol/messages';
import { KeyValueStore, Session } from '../../assets/scripts/net/session';
import { GameSocket } from '../../assets/scripts/net/ws';

const authURL = process.env.AUTH_URL ?? 'http://localhost:8081';
const gameURL = process.env.GAME_URL ?? 'http://localhost:8082';
const paymentURL = process.env.PAYMENT_URL ?? 'http://localhost:8086';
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
    const auth = new AuthApi(new HttpClient(`${authURL}/api/auth/v1`, session));
    session.setRefresher((rt) => auth.refresh(rt));
    const game = new GameApi(new HttpClient(`${gameURL}/api/game/v1`, session));
    const payment = new PaymentApi(new HttpClient(`${paymentURL}/api/payment/v1`, session));
    const platform = new PlatformApi(new HttpClient(`${platformURL}/api/platform/v1`, session));
    return { session, auth, game, payment, platform };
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
const c = client();
const sockets: GameSocket[] = [];

function socketFor(session: Session) {
    const gs = new GameSocket({ url: wsURL, session, clientVersion: 'e2e' });
    sockets.push(gs);
    const welcome = new Promise<Welcome>((resolve) => { gs.onWelcome = resolve; });
    return { gs, welcome };
}

before(async () => {
    await c.auth.register(email, password, 'client-e2e');
    const pair = await c.auth.verify(email, password, await mailCode(email));
    c.session.set(pair);
});

after(() => sockets.forEach((s) => s.stop()));

test('login answers tokens, API errors carry codes', async () => {
    const r = await c.auth.login(email, password);
    assert.equal(r.mfa_required, false);
    assert.ok(r.tokens?.access_token);
    assert.equal(r.tokens?.user.email, email);
    await assert.rejects(c.auth.login(email, 'wrong-Passw0rd'),
        (e: unknown) => e instanceof ApiError && e.code === 'InvalidCredentials' && e.status === 401);
});

test('lobby with the signup bonus', async () => {
    const lobby = await c.game.lobby();
    assert.equal(lobby.games[0].code, 'cosmic-cascade');
    assert.ok(lobby.balance > 0);
    // field names as in Welcome (snake_case), so the lobby can show free spins left
    assert.deepEqual(lobby.games_state, [{
        game_code: 'cosmic-cascade', free_spins_left: 0, free_spin_bet: 0, free_spin_total_win: 0, free_spin_multiplier: 0,
    }]);
});

test('game detail: bets and paytable for the slot screen', async () => {
    const d = await c.game.gameDetail('cosmic-cascade');
    assert.equal(d.reels * d.rows, 30);
    assert.ok(d.bets.length > 0 && d.bets.every((b, i) => i === 0 || b > d.bets[i - 1]));
    const paying = d.symbols.filter((s) => s.pays);
    assert.equal(paying.length, 9);
    assert.ok(paying.every((s) => s.pays!.length === 3));
    assert.ok(d.scatter_pays['4'] > 0);
    await assert.rejects(c.game.gameDetail('nope'), (e: unknown) => e instanceof ApiError && e.status === 404);
});

test('a rejected (not expired) access token is not refreshed; refresh rotates', async () => {
    const before = c.session.refreshToken;
    // a token the server rejects as expired is hard to make; a garbled one
    // answers Unauthorized/InvalidToken, which must NOT trigger a refresh
    c.session.set({ ...(await c.auth.refresh(before)), access_token: 'garbage' });
    await assert.rejects(c.platform.wallet(), (e: unknown) => e instanceof ApiError && e.status === 401 && e.code !== 'TokenExpired');
    const ok = await c.session.refresh();
    assert.equal(ok, true);
    assert.notEqual(c.session.refreshToken, before);
    assert.ok((await c.platform.wallet()).balance > 0);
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
    assert.equal((await c.platform.wallet()).balance, r.balance);

    await assert.rejects(second.gs.spin(`e2e-${randomBytes(8).toString('hex')}`, 'cosmic-cascade', 7),
        (e: unknown) => e instanceof ApiError && e.code === 'InvalidRequest');
});

test('WebSocket: bad token at handshake ends the session', async () => {
    const other = client();
    other.session.set({ access_token: 'garbage', refresh_token: 'garbage', token_type: 'Bearer', expires_in: 1, user: null! });
    const gs = new GameSocket({ url: wsURL, session: other.session, clientVersion: 'e2e' });
    sockets.push(gs);
    const lost = new Promise<void>((resolve) => { gs.onAuthLost = resolve; });
    gs.start();
    await lost;
    assert.equal(gs.state, 'stopped');
    assert.equal(other.session.loggedIn, false);
});

test('member center: ledger and rounds pages, round detail', async () => {
    const ledger = await c.platform.ledger({ page: 1, size: 5 });
    assert.ok(ledger.items.some((e) => e.type === 'signup_bonus'));
    assert.equal(ledger.page.size, 5);
    const bets = await c.platform.ledger({ page: 1, size: 5, type: 'bet' });
    assert.ok(bets.items.every((e) => e.type === 'bet' && e.amount < 0));
    const rounds = await c.game.rounds({ page: 1, size: 5 });
    assert.ok(rounds.items.length > 0, 'the WebSocket test played a round');
    const r = await c.game.round(rounds.items[0].id);
    assert.equal(r.result?.grid.length, 30);
});

test('member center: nickname and TOTP setup', async () => {
    const u = await c.auth.updateNickname('E2E Renamed');
    assert.equal(u.nickname, 'E2E Renamed');
    const setup = await c.auth.totpSetup();
    assert.match(setup.secret, /^[A-Z2-7]+$/);
    assert.ok(setup.otpauth_uri.startsWith('otpauth://totp/'));
    await assert.rejects(c.auth.totpEnable('000000'), (e: unknown) => e instanceof ApiError && e.code === 'InvalidOTP');
});

test('top-up: packs, an order with a pay_url, my orders', async () => {
    const packs = await c.payment.packs();
    assert.ok(packs.length > 0 && packs.every((p) => p.credits > 0 && p.price > 0));
    const o = await c.payment.createOrder(packs[0].code);
    assert.equal(o.status, 'pending');
    assert.ok(o.pay_url && new URL(o.pay_url).searchParams.get('t'));
    assert.equal((await c.payment.order(o.id)).status, 'pending');
    assert.equal((await c.payment.orders({ page: 1, size: 5 })).items[0].id, o.id);
    await assert.rejects(c.payment.order('999999999'), (e: unknown) => e instanceof ApiError && e.status === 404);
});
