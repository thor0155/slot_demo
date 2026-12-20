import { describe, expect, it } from 'vitest';
import { createApi } from '../../src/api';
import { ApiError } from '../../src/api/errors';
import { Session, type LockFn } from '../../src/api/session';
import { MemStore, fakeFetch, pair } from './helpers';

const config = { authUrl: 'http://auth', platformUrl: 'http://platform', paymentUrl: 'http://payment' };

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

    it('keeps the re-enroll window of a recovery-code sign-in until it is used, ends or the session does', () => {
        const store = new MemStore();
        const s = new Session(store);
        const until = new Date(Date.now() + 60_000).toISOString();
        s.set({ ...pair(1), reenroll: { token: 'r1', until } });
        s.set(pair(2)); // a refresh keeps it
        expect(new Session(store).reenroll).toEqual({ token: 'r1', until });
        s.endReenroll();
        expect(new Session(store).reenroll).toBeNull();

        s.set({ ...pair(3), reenroll: { token: 'r2', until: new Date(Date.now() - 1).toISOString() } });
        expect(s.reenroll).toBeNull(); // ended
        s.set({ ...pair(4), reenroll: { token: 'r3', until } });
        s.clear();
        expect(s.reenroll).toBeNull();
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

/** A lock shared by sessions in one test, like the Web Lock shared by tabs. */
function sharedLock(): LockFn {
    let tail: Promise<unknown> = Promise.resolve();
    return (fn) => {
        const run = tail.then(fn, fn);
        tail = run.catch(() => undefined);
        return run;
    };
}

describe('Session across tabs', () => {
    /** auth's rotation: each refresh token works once; a reused one is refused. */
    function rotatingAuth() {
        let n = 1;
        const sent: string[] = [];
        const refresh = async (token: string) => {
            sent.push(token);
            await new Promise((r) => setTimeout(r, 5));
            if (token !== `refresh-${n}`) throw new ApiError('TokenReused', 'reuse', 401);
            n++;
            return pair(n);
        };
        return { refresh, sent };
    }

    it('refreshes with the token another tab rotated to', async () => {
        const store = new MemStore();
        const auth = rotatingAuth();
        const a = new Session(store, sharedLock());
        a.setRefresher(auth.refresh);
        a.set(pair(1));
        const b = new Session(store, sharedLock());
        b.setRefresher(auth.refresh);

        expect(await b.refresh()).toBe(true); // the new tab rotates refresh-1 to refresh-2
        expect(await a.refresh()).toBe(true); // the old tab must not send refresh-1 again
        expect(auth.sent).toEqual(['refresh-1', 'refresh-2']);
        expect(a.loggedIn && b.loggedIn).toBe(true);
    });

    it('serializes refreshes that two tabs start together', async () => {
        const store = new MemStore();
        const auth = rotatingAuth();
        const lock = sharedLock();
        const a = new Session(store, lock);
        a.set(pair(1));
        const b = new Session(store, lock);
        a.setRefresher(auth.refresh);
        b.setRefresher(auth.refresh);

        expect(await Promise.all([a.refresh(), b.refresh()])).toEqual([true, true]);
        expect(auth.sent).toEqual(['refresh-1', 'refresh-2']);
    });

    it('follows a sign-out in another tab', () => {
        const store = new MemStore();
        const a = new Session(store);
        a.set(pair(1));
        const b = new Session(store);
        let changed = 0;
        b.subscribe(() => changed++);
        const listeners: ((e: StorageEvent) => void)[] = [];
        b.listen({ addEventListener: (_: string, fn: (e: StorageEvent) => void) => listeners.push(fn) } as never);

        a.clear();
        listeners.forEach((fn) => fn({ key: 'slotdemo.platform.session' } as StorageEvent));
        expect(b.loggedIn).toBe(false);
        expect(changed).toBe(1);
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
