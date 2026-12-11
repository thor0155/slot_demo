import type { KeyValueStore } from '../../src/api/session';

export class MemStore implements KeyValueStore {
    readonly items = new Map<string, string>();
    getItem(k: string) {
        return this.items.get(k) ?? null;
    }
    setItem(k: string, v: string) {
        this.items.set(k, v);
    }
    removeItem(k: string) {
        this.items.delete(k);
    }
}

export interface Call {
    url: string;
    method: string;
    auth: string | null;
    body: unknown;
}

/** A fetch that answers from a list of handlers and records every call. */
export function fakeFetch(handler: (c: Call) => { status: number; body?: unknown }) {
    const calls: Call[] = [];
    const fn = async (url: string, init?: RequestInit): Promise<Response> => {
        const headers = (init?.headers ?? {}) as Record<string, string>;
        const c: Call = {
            url,
            method: init?.method ?? 'GET',
            auth: headers.Authorization ?? null,
            body: init?.body ? JSON.parse(String(init.body)) : undefined,
        };
        calls.push(c);
        const r = handler(c);
        return new Response(r.body === undefined ? null : JSON.stringify(r.body), { status: r.status });
    };
    return { fn, calls };
}

export const user = { id: '1', email: 'a@b.c', nickname: 'A', status: 'active', totp_enabled: false };

export function pair(n: number) {
    return { access_token: `access-${n}`, refresh_token: `refresh-${n}`, token_type: 'Bearer', expires_in: 900, user };
}
