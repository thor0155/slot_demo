// Player tokens (docs/01-auth-service.md): a short-lived access token kept in
// memory only, and the rotating refresh token in localStorage so a reload or
// a new tab stays signed in. A page load starts without an access token and
// gets one with the refresh token on its first request (http.ts).
//
// Every tab shares the stored refresh token, and each refresh rotates it. A
// tab that sent a token another tab has already rotated would look like reuse
// and revoke the whole family, so refreshes run one at a time across tabs (a
// Web Lock) and each one reads the token from storage first.
import { ApiError } from './errors';

export interface UserInfo {
    id: string;
    email: string;
    nickname: string;
    /** The language of the player's mails: en or zh-TW. */
    lang?: string;
    status: string;
    totp_enabled: boolean;
    /** Unused recovery codes, while two-step verification is on. */
    recovery_codes_left?: number;
    /** When a pending request to turn two-step verification off takes effect (from /me). */
    totp_reset_due_at?: string;
    last_login_at?: string;
    created_at?: string;
}

export interface TokenPair {
    access_token: string;
    refresh_token: string;
    token_type: string;
    expires_in: number;
    user: UserInfo;
    /** After a sign-in with a recovery code: replacing the lost authenticator, for this client only. */
    reenroll?: Reenroll;
}

/** The re-enroll window of a recovery-code sign-in: its token and when it ends. */
export interface Reenroll {
    token: string;
    until: string;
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
    reenroll?: Reenroll;
}

/** Calls POST /token/refresh; injected so the session does not depend on the HTTP client. */
export type RefreshFn = (refreshToken: string) => Promise<TokenPair>;

/** Runs fn while holding a lock shared by every tab of the site. */
export type LockFn = <T>(fn: () => Promise<T>) => Promise<T>;

/** The Web Locks API where the browser has it; otherwise no cross-tab lock. */
export const webLock: LockFn = (fn) => {
    const locks = globalThis.navigator?.locks;
    return locks ? locks.request('slotdemo.platform.refresh', fn) : fn();
};

export class Session {
    private saved: Saved | null;
    private access = '';
    private refreshing: Promise<boolean> | null = null;
    private refreshFn: RefreshFn | null = null;
    private listeners = new Set<() => void>();

    constructor(
        private readonly store: KeyValueStore,
        private readonly lock: LockFn = webLock,
    ) {
        this.saved = Session.load(store);
    }

    /** Follows sign-ins, rotations and sign-outs made in other tabs. */
    listen(target: Pick<Window, 'addEventListener'>): void {
        target.addEventListener('storage', (e: StorageEvent) => {
            if (e.key === KEY || e.key === null) this.sync();
        });
    }

    /**
     * Re-reads the stored session, which another tab may have changed. The
     * access token is dropped when the session ended or belongs to someone else.
     */
    sync(): void {
        const next = Session.load(this.store);
        if (next?.refresh === this.saved?.refresh && next?.user?.id === this.saved?.user?.id) return;
        if (!next || next.user?.id !== this.saved?.user?.id) this.access = '';
        this.saved = next;
        this.changed();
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

    /** The open re-enroll window of this session's sign-in, if any. */
    get reenroll(): Reenroll | null {
        const r = this.saved?.reenroll;
        return r && Date.parse(r.until) > Date.now() ? r : null;
    }

    /** Forgets the re-enroll window: used, or TOTP turned off. */
    endReenroll(): void {
        if (this.saved?.reenroll) {
            delete this.saved.reenroll;
            this.store.setItem(KEY, JSON.stringify(this.saved));
            this.changed();
        }
    }

    get loggedIn(): boolean {
        return this.saved !== null;
    }

    set(pair: TokenPair): void {
        this.access = pair.access_token;
        // a refresh or a password change keeps the sign-in's re-enroll window
        const reenroll = pair.reenroll ?? this.saved?.reenroll;
        this.saved = { refresh: pair.refresh_token, user: pair.user ?? this.saved?.user ?? null, ...(reenroll && { reenroll }) };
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

    private doRefresh(): Promise<boolean> {
        return this.lock(async () => {
            // the token another tab rotated to while this one waited for the lock
            this.sync();
            const token = this.refreshToken;
            if (!token || !this.refreshFn) {
                return false;
            }
            try {
                const pair = await this.refreshFn(token);
                this.sync();
                if (this.refreshToken !== token) {
                    return false; // signed out meanwhile
                }
                this.set(pair);
                return true;
            } catch (err) {
                if (err instanceof ApiError && err.status >= 400 && err.status < 500 && err.status !== 429) {
                    this.sync();
                    if (this.refreshToken === token) {
                        this.clear();
                    }
                    return false;
                }
                throw err;
            }
        });
    }
}
