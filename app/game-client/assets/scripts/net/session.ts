// Player tokens: a short-lived access token and a rotating refresh token
// (docs/01-auth-service.md). Both live in localStorage, a compromise for web
// games: the access token expires in 15 minutes, and auth revokes a whole
// refresh family when an old refresh token is reused.
//
// A client opened by a platform launch holds a game session instead: game's
// own token (2 hours, no refresh token), kept in sessionStorage under another
// key so it stays with that tab (startGame).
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

/** Where a signed-in player's tokens are kept (localStorage). */
export const PLAYER_KEY = 'slotdemo.session';
/** Where a launched game session is kept (sessionStorage). */
export const GAME_KEY = 'slotdemo.game';

interface Saved {
    access: string;
    refresh: string;
    user: UserInfo | null;
}

/** Calls POST /token/refresh; injected so the session does not depend on the HTTP client. */
export type RefreshFn = (refreshToken: string) => Promise<TokenPair>;

export class Session {
    private saved: Saved | null;
    private refreshing: Promise<boolean> | null = null;
    private refreshFn: RefreshFn | null = null;
    /** Called when the session ends: logout, or a refresh the server refused. */
    onEnded: (() => void) | null = null;

    constructor(
        private readonly store: KeyValueStore,
        private readonly key = PLAYER_KEY,
    ) {
        this.saved = Session.load(store, key);
    }

    private static load(store: KeyValueStore, key: string): Saved | null {
        try {
            const raw = store.getItem(key);
            const v = raw ? (JSON.parse(raw) as Saved) : null;
            return v && v.access && (v.refresh || key === GAME_KEY) ? v : null;
        } catch {
            return null;
        }
    }

    setRefresher(fn: RefreshFn): void {
        this.refreshFn = fn;
    }

    get accessToken(): string {
        return this.saved?.access ?? '';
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
        this.saved = { access: pair.access_token, refresh: pair.refresh_token, user: pair.user ?? this.saved?.user ?? null };
        this.store.setItem(this.key, JSON.stringify(this.saved));
    }

    /** Holds a game session token from a launch: no refresh token, so it ends when it expires. */
    startGame(token: string): void {
        this.saved = { access: token, refresh: '', user: null };
        this.store.setItem(this.key, JSON.stringify(this.saved));
    }

    setUser(user: UserInfo): void {
        if (this.saved) {
            this.saved.user = user;
            this.store.setItem(this.key, JSON.stringify(this.saved));
        }
    }

    clear(): void {
        const was = this.saved !== null;
        this.saved = null;
        this.store.removeItem(this.key);
        if (was) {
            this.onEnded?.();
        }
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
