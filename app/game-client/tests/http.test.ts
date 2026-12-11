import assert from 'node:assert/strict';
import { test } from 'node:test';

import { ApiError } from '../assets/scripts/net/errors';
import { HttpClient } from '../assets/scripts/net/http';
import { KeyValueStore, Session, TokenPair } from '../assets/scripts/net/session';

class MemStore implements KeyValueStore {
    m = new Map<string, string>();
    getItem(k: string) { return this.m.get(k) ?? null; }
    setItem(k: string, v: string) { this.m.set(k, v); }
    removeItem(k: string) { this.m.delete(k); }
}

const user = { id: '1', email: 'a@b.c', nickname: 'n', status: 'active', totp_enabled: false };
const pair = (n: number): TokenPair => ({
    access_token: `access${n}`, refresh_token: `refresh${n}`, token_type: 'Bearer', expires_in: 900, user,
});

function json(status: number, body: unknown): Response {
    return new Response(JSON.stringify(body), { status, headers: { 'Content-Type': 'application/json' } });
}

function newSession(): Session {
    const s = new Session(new MemStore());
    s.set(pair(1));
    return s;
}

test('unwraps data and page, sends bearer and query', async () => {
    const calls: { url: string; init?: RequestInit }[] = [];
    const http = new HttpClient('http://x/api', newSession(), async (url, init) => {
        calls.push({ url, init });
        return json(200, { data: [{ id: '1' }], page: { page: 2, size: 5, total: 7 } });
    });
    const r = await http.list<{ id: string }>('/rounds', { page: 2, size: 5, type: '', from: undefined });
    assert.deepEqual(r, { items: [{ id: '1' }], page: { page: 2, size: 5, total: 7 } });
    assert.equal(calls[0].url, 'http://x/api/rounds?page=2&size=5');
    assert.equal((calls[0].init!.headers as Record<string, string>).Authorization, 'Bearer access1');
});

test('error envelope becomes ApiError', async () => {
    const http = new HttpClient('http://x', null, async () =>
        json(401, { error: { code: 'InvalidCredentials', message: 'invalid credentials', request_id: 'r1' } }));
    await assert.rejects(http.post('/login', {}, false), (e: unknown) =>
        e instanceof ApiError && e.code === 'InvalidCredentials' && e.status === 401 && e.requestId === 'r1');
});

test('network failure and non-JSON answers', async () => {
    const down = new HttpClient('http://x', null, async () => { throw new TypeError('fetch failed'); });
    await assert.rejects(down.get('/a'), (e: unknown) => e instanceof ApiError && e.code === 'NetworkError');
    const html = new HttpClient('http://x', null, async () => new Response('<html>', { status: 502 }));
    await assert.rejects(html.get('/a'), (e: unknown) => e instanceof ApiError && e.code === 'BadResponse' && e.status === 502);
});

test('204 resolves undefined', async () => {
    const http = new HttpClient('http://x', null, async () => new Response(null, { status: 204 }));
    assert.equal(await http.post('/logout', {}, false), undefined);
});

test('expired access token: one shared refresh, then retry', async () => {
    const session = newSession();
    let refreshes = 0;
    session.setRefresher(async (rt) => {
        assert.equal(rt, 'refresh1');
        refreshes++;
        await new Promise((r) => setTimeout(r, 10));
        return pair(2);
    });
    const http = new HttpClient('http://x', session, async (_url, init) => {
        const auth = (init!.headers as Record<string, string>).Authorization;
        return auth === 'Bearer access2'
            ? json(200, { data: { ok: true } })
            : json(401, { error: { code: 'TokenExpired', message: 'token expired' } });
    });
    const results = await Promise.all([http.get('/a'), http.get('/b'), http.get('/c')]);
    assert.deepEqual(results, [{ ok: true }, { ok: true }, { ok: true }]);
    assert.equal(refreshes, 1, 'rotating refresh tokens must not be sent twice');
    assert.equal(session.refreshToken, 'refresh2');
});

test('refused refresh ends the session', async () => {
    const session = newSession();
    let ended = 0;
    session.onEnded = () => ended++;
    session.setRefresher(async () => { throw new ApiError('Unauthorized', 'revoked', 401); });
    const http = new HttpClient('http://x', session, async () =>
        json(401, { error: { code: 'TokenExpired', message: 'token expired' } }));
    await assert.rejects(http.get('/a'), (e: unknown) => e instanceof ApiError && e.code === 'TokenExpired');
    assert.equal(session.loggedIn, false);
    assert.equal(ended, 1);
});

test('refresh that cannot reach auth keeps the session', async () => {
    const session = newSession();
    session.setRefresher(async () => { throw new ApiError('NetworkError', 'down'); });
    await assert.rejects(session.refresh());
    assert.equal(session.loggedIn, true);
});

test('session survives a reload', () => {
    const store = new MemStore();
    new Session(store).set(pair(3));
    const s = new Session(store);
    assert.equal(s.accessToken, 'access3');
    assert.equal(s.user?.nickname, 'n');
    store.setItem('slotdemo.session', '{broken');
    assert.equal(new Session(store).loggedIn, false);
});
