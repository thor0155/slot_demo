// Player tokens (docs/01-auth-service.md): a short-lived access token kept in
// memory only, and the rotating refresh token in localStorage so a reload or
// a new tab stays signed in. A page load starts without an access token and
// gets one with the refresh token on its first request (http.ts).
import { ApiError } from './errors';

export interface UserInfo {
    id: string;
    email: string;
    nickname: string;
    status: string;
    totp_enabled: boolean;
    last_login_at?: string;
    created_at?: string;
}

export interface TokenPair {
    access_token: string;
    refresh_token: string;
    token_type: string;
    expires_in: number;
    user: UserInfo;
}

/** The part of Storage the session uses, so tests can pass a Map-backed one. */
export interface KeyValueStore {
    getItem(key: string): string | null;
    setItem(key: string, value: string): void;
    removeItem(key: string): void;
}

const KEY = 'slotdemo.platform.session';

interface Saved {
    refresh: string;
    user: UserInfo | null;
}

/** Calls POST /token/refresh; injected so the session does not depend on the HTTP client. */
export type RefreshFn = (refreshToken: string) => Promise<TokenPair>;

export class Session {
    private saved: Saved | null;
    private access = '';
    private refreshing: Promise<boolean> | null = null;
    private refreshFn: RefreshFn | null = null;
    private listeners = new Set<() => void>();

    constructor(private readonly store: KeyValueStore) {
        this.saved = Session.load(store);
    }

    private static load(store: KeyValueStore): Saved | null {
        try {
            const raw = store.getItem(KEY);
            const v = raw ? (JSON.parse(raw) as Saved) : null;
            return v && v.refresh ? v : null;
        } catch {
            return null;
        }
    }

    setRefresher(fn: RefreshFn): void {
        this.refreshFn = fn;
    }

    /** Calls fn whenever the user or the signed-in state changes; returns the unsubscribe. */
    subscribe(fn: () => void): () => void {
        this.listeners.add(fn);
        return () => this.listeners.delete(fn);
    }

    private changed(): void {
        for (const fn of this.listeners) fn();
    }

    get accessToken(): string {
        return this.access;
    }

    get refreshToken(): string {
        return this.saved?.refresh ?? '';
    }

    get user(): UserInfo | null {
        return this.saved?.user ?? null;
    }

    get loggedIn(): boolean {
        return this.saved !== null;
    }

    set(pair: TokenPair): void {
        this.access = pair.access_token;
        this.saved = { refresh: pair.refresh_token, user: pair.user ?? this.saved?.user ?? null };
        this.store.setItem(KEY, JSON.stringify(this.saved));
        this.changed();
    }

    setUser(user: UserInfo): void {
        if (this.saved) {
            this.saved.user = user;
            this.store.setItem(KEY, JSON.stringify(this.saved));
            this.changed();
        }
    }

    clear(): void {
        const was = this.saved !== null;
        this.saved = null;
        this.access = '';
        this.store.removeItem(KEY);
        if (was) this.changed();
    }

    /**
     * Exchanges the refresh token for a new pair. Concurrent callers share one
     * request: refresh tokens rotate, so a second request with the same token
     * would look like reuse and revoke the whole family.
     * Resolves false (and ends the session) when the server refuses the token;
     * a network failure rejects and keeps the session for a later retry.
     */
    refresh(): Promise<boolean> {
        if (!this.refreshing) {
            this.refreshing = this.doRefresh().finally(() => {
                this.refreshing = null;
            });
        }
        return this.refreshing;
    }

    private async doRefresh(): Promise<boolean> {
        const token = this.refreshToken;
        if (!token || !this.refreshFn) {
            return false;
        }
        try {
            const pair = await this.refreshFn(token);
            if (this.refreshToken === token) {
                this.set(pair);
            }
            return true;
        } catch (err) {
            if (err instanceof ApiError && err.status >= 400 && err.status < 500 && err.status !== 429) {
                if (this.refreshToken === token) {
                    this.clear();
                }
                return false;
            }
            throw err;
        }
    }
}
