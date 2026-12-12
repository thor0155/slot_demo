import assert from 'node:assert/strict';
import { test } from 'node:test';

import { ApiError } from '../assets/scripts/net/errors';
import { HttpClient } from '../assets/scripts/net/http';
import { KeyValueStore, Session } from '../assets/scripts/net/session';

class MemStore implements KeyValueStore {
    m = new Map<string, string>();
    getItem(k: string) { return this.m.get(k) ?? null; }
    setItem(k: string, v: string) { this.m.set(k, v); }
    removeItem(k: string) { this.m.delete(k); }
}

function json(status: number, body: unknown): Response {
    return new Response(JSON.stringify(body), { status, headers: { 'Content-Type': 'application/json' } });
}

function newSession(): Session {
    const s = new Session(new MemStore());
    s.start('access1', 'g');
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
        json(401, { error: { code: 'InvalidToken', message: 'invalid token', request_id: 'r1' } }));
    await assert.rejects(http.post('/sessions', {}, false), (e: unknown) =>
        e instanceof ApiError && e.code === 'InvalidToken' && e.status === 401 && e.requestId === 'r1');
});

test('network failure and non-JSON answers', async () => {
    const down = new HttpClient('http://x', null, async () => { throw new TypeError('fetch failed'); });
    await assert.rejects(down.get('/a'), (e: unknown) => e instanceof ApiError && e.code === 'NetworkError');
    const html = new HttpClient('http://x', null, async () => new Response('<html>', { status: 502 }));
    await assert.rejects(html.get('/a'), (e: unknown) => e instanceof ApiError && e.code === 'BadResponse' && e.status === 502);
});

test('204 resolves undefined', async () => {
    const http = new HttpClient('http://x', null, async () => new Response(null, { status: 204 }));
    assert.equal(await http.post('/x', {}, false), undefined);
});

for (const code of ['TokenExpired', 'InvalidToken']) {
    test(`${code} ends the game session: there is no refresh token`, async () => {
        const session = newSession();
        let ended = 0;
        session.onEnded = () => ended++;
        const http = new HttpClient('http://x', session, async () => json(401, { error: { code, message: 'no' } }));
        await assert.rejects(http.get('/a'), (e: unknown) => e instanceof ApiError && e.code === code);
        assert.equal(session.active, false);
        assert.equal(ended, 1);
    });
}

test('other errors keep the session', async () => {
    const session = newSession();
    const http = new HttpClient('http://x', session, async () => json(503, { error: { code: 'Maintenance', message: 'later' } }));
    await assert.rejects(http.get('/a'), (e: unknown) => e instanceof ApiError && e.code === 'Maintenance');
    assert.equal(session.active, true);
});

test('a request without the token (the launch) does not end the session', async () => {
    const session = newSession();
    const http = new HttpClient('http://x', session, async () => json(401, { error: { code: 'InvalidToken', message: 'used' } }));
    await assert.rejects(http.post('/sessions', { launch_token: 'x' }, false));
    assert.equal(session.active, true);
});
