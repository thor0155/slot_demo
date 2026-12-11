import { describe, expect, it } from 'vitest';
import { createApi } from '../../src/api';
import { Session } from '../../src/api/session';
import { MemStore, fakeFetch, pair } from './helpers';

const config = { authUrl: 'http://auth', platformUrl: 'http://platform', paymentUrl: 'http://payment', gameClientUrl: 'http://game' };

describe('Session', () => {
    it('keeps the access token out of storage', () => {
        const store = new MemStore();
        const s = new Session(store);
        s.set(pair(1));
        const saved = [...store.items.values()].join('');
        expect(saved).toContain('refresh-1');
        expect(saved).not.toContain('access-1');

        const reloaded = new Session(store);
        expect(reloaded.loggedIn).toBe(true);
        expect(reloaded.accessToken).toBe('');
        expect(reloaded.user?.email).toBe('a@b.c');
    });

    it('shares one refresh between concurrent callers', async () => {
        const s = new Session(new MemStore());
        s.set(pair(1));
        let n = 0;
        s.setRefresher(async () => {
            n++;
            await new Promise((r) => setTimeout(r, 5));
            return pair(2);
        });
        expect(await Promise.all([s.refresh(), s.refresh(), s.refresh()])).toEqual([true, true, true]);
        expect(n).toBe(1);
        expect(s.accessToken).toBe('access-2');
    });

    it('notifies subscribers on sign-in and sign-out', () => {
        const s = new Session(new MemStore());
        let n = 0;
        const off = s.subscribe(() => n++);
        s.set(pair(1));
        s.clear();
        s.clear();
        off();
        s.set(pair(2));
        expect(n).toBe(2);
    });
});

describe('HttpClient', () => {
    it('refreshes before the first request after a reload', async () => {
        const store = new MemStore();
        new Session(store).set(pair(1));
        const f = fakeFetch((c) => {
            if (c.url === 'http://auth/token/refresh') return { status: 200, body: { data: pair(2) } };
            return { status: 200, body: { data: { balance: 100 } } };
        });
        const api = createApi(config, store, f.fn);
        await api.platform.wallet();
        expect(f.calls.map((c) => c.url)).toEqual(['http://auth/token/refresh', 'http://platform/wallet']);
        expect(f.calls[0].body).toEqual({ refresh_token: 'refresh-1' });
        expect(f.calls[1].auth).toBe('Bearer access-2');
    });

    it('refreshes once and retries on TokenExpired', async () => {
        const store = new MemStore();
        let walletCalls = 0;
        const f = fakeFetch((c) => {
            if (c.url === 'http://auth/token/refresh') return { status: 200, body: { data: pair(2) } };
            walletCalls++;
            if (c.auth === 'Bearer access-1') return { status: 401, body: { error: { code: 'TokenExpired', message: 'expired' } } };
            return { status: 200, body: { data: { balance: 100 } } };
        });
        const api = createApi(config, store, f.fn);
        api.session.set(pair(1));
        await api.platform.wallet();
        expect(walletCalls).toBe(2);
        expect(f.calls.filter((c) => c.url.endsWith('/token/refresh'))).toHaveLength(1);
    });

    it('ends the session when the refresh token is refused', async () => {
        const store = new MemStore();
        new Session(store).set(pair(1));
        const f = fakeFetch((c) => {
            if (c.url === 'http://auth/token/refresh') return { status: 401, body: { error: { code: 'TokenRevoked', message: 'no' } } };
            return { status: 401, body: { error: { code: 'Unauthorized', message: 'no' } } };
        });
        const api = createApi(config, store, f.fn);
        await expect(api.platform.wallet()).rejects.toMatchObject({ status: 401 });
        expect(api.session.loggedIn).toBe(false);
        expect(store.items.size).toBe(0);
    });

    it('keeps the session when the refresh fails on the network', async () => {
        const store = new MemStore();
        new Session(store).set(pair(1));
        const api = createApi(config, store, async () => {
            throw new TypeError('offline');
        });
        await expect(api.platform.wallet()).rejects.toMatchObject({ code: 'NetworkError' });
        expect(api.session.loggedIn).toBe(true);
    });
});
