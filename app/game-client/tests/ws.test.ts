import assert from 'node:assert/strict';
import { beforeEach, mock, test } from 'node:test';

import { ApiError } from '../assets/scripts/net/errors';
import { decodeFrame, encodeFrame } from '../assets/scripts/net/protocol/frame';
import { MsgType, packPayload, unpackPayload } from '../assets/scripts/net/protocol/messages';
import { KeyValueStore, Session } from '../assets/scripts/net/session';
import { GameSocket, PING_INTERVAL_MS, SILENCE_TIMEOUT_MS, WebSocketLike } from '../assets/scripts/net/ws';

class MemStore implements KeyValueStore {
    m = new Map<string, string>();
    getItem(k: string) { return this.m.get(k) ?? null; }
    setItem(k: string, v: string) { this.m.set(k, v); }
    removeItem(k: string) { this.m.delete(k); }
}

class FakeWS implements WebSocketLike {
    binaryType = '';
    readyState = 0;
    onopen: ((ev: unknown) => void) | null = null;
    onmessage: ((ev: { data: unknown }) => void) | null = null;
    onclose: ((ev: { code: number; reason: string }) => void) | null = null;
    onerror: ((ev: unknown) => void) | null = null;
    sent: { type: number; body: any }[] = [];
    closed = false;

    send(data: Uint8Array) {
        const f = decodeFrame(data);
        this.sent.push({ type: f.type, body: unpackPayload(f.payload) });
    }
    close() {
        if (this.closed) return;
        this.closed = true;
        this.readyState = 3;
        queueMicrotask(() => this.onclose?.({ code: 1000, reason: '' }));
    }
    // server side
    open() { this.readyState = 1; this.onopen?.({}); }
    push(type: number, body: unknown) {
        this.onmessage?.({ data: encodeFrame(type, packPayload(body)).buffer });
    }
    drop() { this.closed = true; this.readyState = 3; this.onclose?.({ code: 1006, reason: '' }); }
    types() { return this.sent.map((s) => s.type); }
}

const welcome = { user_id: '7', balance: 1000, games_state: [], server_time: 0 };
const flush = () => new Promise<void>((r) => setImmediate(r));

let sockets: FakeWS[];
let session: Session;

function newSocket(): GameSocket {
    return new GameSocket({
        url: 'ws://x/ws', session, clientVersion: 't',
        factory: () => { const s = new FakeWS(); sockets.push(s); return s; },
    });
}

beforeEach(() => {
    sockets = [];
    session = new Session(new MemStore());
    session.start('access1', 'g');
    mock.timers.reset();
    mock.timers.enable({ apis: ['setTimeout', 'setInterval'] });
});

test('handshake sends Hello with the access token, Welcome opens', () => {
    const gs = newSocket();
    const states: string[] = [];
    gs.onState = (s) => states.push(s);
    let w: unknown;
    gs.onWelcome = (x) => { w = x; };
    gs.start();
    sockets[0].open();
    assert.deepEqual(sockets[0].sent, [{ type: MsgType.Hello, body: { token: 'access1', client_version: 't' } }]);
    assert.equal(sockets[0].binaryType, 'arraybuffer');
    sockets[0].push(MsgType.Welcome, welcome);
    assert.deepEqual(w, welcome);
    assert.deepEqual(states, ['connecting', 'open']);
});

test('spin resolves by req_id; spin errors reject only that spin', async () => {
    const gs = newSocket();
    gs.start();
    sockets[0].open();
    sockets[0].push(MsgType.Welcome, welcome);
    const a = gs.spin('reqAAAAAAA', 'cosmic-cascade', 100);
    const b = gs.spin('reqBBBBBBB', 'cosmic-cascade', 100);
    assert.deepEqual(sockets[0].sent[1], { type: MsgType.SpinRequest, body: { req_id: 'reqAAAAAAA', game_code: 'cosmic-cascade', bet: 100 } });
    sockets[0].push(MsgType.Error, { code: 'InsufficientBalance', message: 'insufficient balance', req_id: 'reqBBBBBBB' });
    sockets[0].push(MsgType.SpinResult, { req_id: 'reqAAAAAAA', round_id: '9', total_win: 0, balance: 900 });
    assert.equal((await a).round_id, '9');
    await assert.rejects(b, (e: unknown) => e instanceof ApiError && e.code === 'InsufficientBalance');
    void gs.spin('reqDUPLICATE', 'x', 1);
    await assert.rejects(gs.spin('reqDUPLICATE', 'x', 1), /duplicate req_id/);
});

test('reconnects with backoff and resends unanswered spins with the same req_id', async () => {
    const gs = newSocket();
    const welcomes: unknown[] = [];
    gs.onWelcome = (w) => welcomes.push(w);
    gs.start();
    sockets[0].open();
    sockets[0].push(MsgType.Welcome, welcome);
    const spin = gs.spin('reqRETRY01', 'cosmic-cascade', 100);
    sockets[0].drop();
    assert.equal(gs.state, 'reconnecting');

    mock.timers.tick(999);
    assert.equal(sockets.length, 1);
    mock.timers.tick(1);
    assert.equal(sockets.length, 2, 'first retry after 1s');
    sockets[1].drop(); // connection refused
    mock.timers.tick(1999);
    assert.equal(sockets.length, 2);
    mock.timers.tick(1);
    assert.equal(sockets.length, 3, 'second retry after 2s');

    sockets[2].open();
    sockets[2].push(MsgType.Welcome, { ...welcome, balance: 900 });
    assert.deepEqual(sockets[2].types(), [MsgType.Hello, MsgType.SpinRequest]);
    assert.equal(sockets[2].sent[1].body.req_id, 'reqRETRY01');
    assert.equal(welcomes.length, 2, 'Welcome after a reconnect re-syncs the balance');
    sockets[2].push(MsgType.SpinResult, { req_id: 'reqRETRY01', round_id: '1', balance: 900 });
    assert.equal((await spin).round_id, '1');

    sockets[2].drop();
    mock.timers.tick(1000);
    assert.equal(sockets.length, 4, 'backoff resets after a successful handshake');
});

test('backoff is capped at 30s', () => {
    const gs = newSocket();
    gs.start();
    for (let i = 0; i < 8; i++) {
        sockets[sockets.length - 1].drop();
        mock.timers.tick(30_000);
    }
    const n = sockets.length;
    sockets[n - 1].drop();
    mock.timers.tick(29_999);
    assert.equal(sockets.length, n);
    mock.timers.tick(1);
    assert.equal(sockets.length, n + 1);
});

test('pings every 15s and drops a silent connection after 45s', () => {
    const gs = newSocket();
    gs.start();
    sockets[0].open();
    sockets[0].push(MsgType.Welcome, welcome);
    mock.timers.tick(PING_INTERVAL_MS);
    assert.deepEqual(sockets[0].types(), [MsgType.Hello, MsgType.Ping]);
    sockets[0].push(MsgType.Pong, {});
    mock.timers.tick(SILENCE_TIMEOUT_MS - 1);
    assert.equal(sockets[0].closed, false);
    mock.timers.tick(1);
    assert.equal(sockets[0].closed, true);
    assert.equal(gs.state, 'reconnecting');
});

test('expired token at handshake: the session is over, nothing reconnects', async () => {
    const gs = newSocket();
    let lost = 0;
    gs.onAuthLost = () => lost++;
    gs.start();
    sockets[0].open();
    sockets[0].push(MsgType.Error, { code: 'TokenExpired', message: 'token expired' });
    await flush();
    assert.equal(lost, 1);
    assert.equal(gs.state, 'stopped');
    mock.timers.tick(60_000);
    assert.equal(sockets.length, 1);
});

test('a token revoked mid-session stops the socket and fails pending spins', async () => {
    const gs = newSocket();
    let lost = 0;
    gs.onAuthLost = () => lost++;
    gs.start();
    sockets[0].open();
    sockets[0].push(MsgType.Welcome, welcome);
    const spin = gs.spin('reqREVOKED', 'cosmic-cascade', 100);
    sockets[0].push(MsgType.Error, { code: 'InvalidToken', message: 'token revoked', req_id: 'reqREVOKED' });
    await assert.rejects(spin, (e: unknown) => e instanceof ApiError && e.code === 'Unauthorized');
    assert.equal(lost, 1);
    assert.equal(gs.state, 'stopped');
    assert.equal(sockets.length, 1);
});

test('start() with a new session connects again', async () => {
    const gs = newSocket();
    gs.start();
    sockets[0].open();
    sockets[0].push(MsgType.Error, { code: 'InvalidToken', message: 'bad' });
    await flush();
    session.start('access2', 'g'); // launched again
    gs.start();
    sockets[1].open();
    assert.equal(sockets[1].sent[0].body.token, 'access2');
});

test('Kicked: no reconnect', async () => {
    const gs = newSocket();
    let reason = '';
    gs.onKicked = (r) => { reason = r; };
    gs.start();
    sockets[0].open();
    sockets[0].push(MsgType.Welcome, welcome);
    const spin = gs.spin('reqKICKED1', 'cosmic-cascade', 100);
    sockets[0].push(MsgType.Kicked, { reason: 'duplicate_login' });
    await assert.rejects(spin);
    assert.equal(reason, 'duplicate_login');
    assert.equal(gs.state, 'kicked');
    mock.timers.tick(60_000);
    assert.equal(sockets.length, 1);
});

test('BalanceUpdate is forwarded', () => {
    const gs = newSocket();
    let bal = 0;
    gs.onBalance = (b) => { bal = b.balance; };
    gs.start();
    sockets[0].open();
    sockets[0].push(MsgType.Welcome, welcome);
    sockets[0].push(MsgType.BalanceUpdate, { balance: 5000, reason: 'deposit', ref_id: '1' });
    assert.equal(bal, 5000);
});

test('demoRefill: sent once welcomed, not before; the answer is a BalanceUpdate', () => {
    const gs = newSocket();
    const got: unknown[] = [];
    gs.onBalance = (b) => got.push(b);
    gs.start();
    sockets[0].open();
    gs.demoRefill(); // not welcomed yet: nothing to send
    assert.deepEqual(sockets[0].types(), [MsgType.Hello]);
    sockets[0].push(MsgType.Welcome, { ...welcome, user_id: '', demo: true });
    gs.demoRefill();
    assert.deepEqual(sockets[0].types(), [MsgType.Hello, MsgType.DemoRefill]);
    sockets[0].push(MsgType.BalanceUpdate, { balance: 1_000_000, reason: 'demo_refill', ref_id: '' });
    assert.deepEqual(got, [{ balance: 1_000_000, reason: 'demo_refill', ref_id: '' }]);
});

test('an error that answers no spin (a refused refill) goes to onError; the socket stays', () => {
    const gs = newSocket();
    const errors: string[] = [];
    gs.onError = (code) => errors.push(code);
    gs.start();
    sockets[0].open();
    sockets[0].push(MsgType.Welcome, { ...welcome, user_id: '', demo: true });
    gs.demoRefill();
    sockets[0].push(MsgType.Error, { code: 'Conflict', message: 'demo credits left', req_id: '' });
    assert.deepEqual(errors, ['Conflict']);
    assert.equal(gs.state, 'open');
});
