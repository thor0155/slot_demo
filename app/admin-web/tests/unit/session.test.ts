import { describe, expect, it } from 'vitest';
import { createServices } from '../../src/context';
import { SessionManager, type Channel } from '../../src/session';
import { admin, fail, fakeFetch, noLock, ok, session } from './helpers';

describe('session', () => {
    it('restores a page load from the cookie, with the CSRF header and no bearer', async () => {
        const f = fakeFetch(() => ok(session(1)));
        const { session: s } = createServices(f.fn, new SessionManager(noLock, null));
        await s.start();
        expect(s.store.getState().status).toBe('signedIn');
        expect(s.accessToken).toBe('access-1');
        expect(f.calls[0].url).toBe('/api/admin/v1/auth/refresh');
        expect(f.calls[0].headers['X-Requested-With']).toBe('XMLHttpRequest');
        expect(f.calls[0].headers.Authorization).toBeUndefined();
    });

    it('is signed out when the cookie is refused', async () => {
        const f = fakeFetch(() => fail(401, 'InvalidToken'));
        const { session: s } = createServices(f.fn, new SessionManager(noLock, null));
        await s.start();
        expect(s.store.getState().status).toBe('signedOut');
    });

    it('refreshes once for concurrent expired requests and retries them', async () => {
        let refreshes = 0;
        const f = fakeFetch((c) => {
            if (c.url.endsWith('/auth/refresh')) return ok(session(++refreshes + 1));
            return c.headers.Authorization === 'Bearer access-1' ? fail(401, 'TokenExpired') : ok(admin());
        });
        const { api, session: s } = createServices(f.fn, new SessionManager(noLock, null));
        s.started(session(1));
        const [a, b] = await Promise.all([api.me(), api.me()]);
        expect(a.email).toBe('root@example.test');
        expect(b.email).toBe('root@example.test');
        expect(refreshes).toBe(1);
        expect(s.accessToken).toBe('access-2');
    });

    it('keeps the session when the server cannot be reached', async () => {
        const { session: s } = createServices(async () => {
            throw new TypeError('offline');
        }, new SessionManager(noLock, null));
        s.started(session(1));
        await expect(s.refresh()).rejects.toThrow();
        expect(s.store.getState().status).toBe('signedIn');
    });

    it('keeps the session when the refresh is rate limited', async () => {
        const f = fakeFetch(() => fail(429, 'TooManyRequests'));
        const { session: s } = createServices(f.fn, new SessionManager(noLock, null));
        s.started(session(1));
        await expect(s.refresh()).rejects.toThrow();
        expect(s.store.getState().status).toBe('signedIn');
    });

    it('signs out every tab', async () => {
        const sent: unknown[] = [];
        const mine: Channel = { postMessage: (m) => sent.push(m), onmessage: null };
        const f = fakeFetch(() => ({ status: 204 }));
        const { session: s } = createServices(f.fn, new SessionManager(noLock, mine));
        s.started(session(1));
        await s.logout();
        expect(f.calls[0].url).toBe('/api/admin/v1/auth/logout');
        expect(f.calls[0].headers['X-Requested-With']).toBe('XMLHttpRequest');
        expect(sent).toEqual(['signed-in', 'signed-out']);
        expect(s.store.getState().status).toBe('signedOut');

        // another tab's sign-out reaches this one
        const other: Channel = { postMessage: () => {}, onmessage: null };
        const t = new SessionManager(noLock, other);
        t.started(session(2));
        other.onmessage!({ data: 'signed-out' } as MessageEvent);
        expect(t.store.getState().status).toBe('signedOut');
        expect(t.accessToken).toBe('');
    });
});
