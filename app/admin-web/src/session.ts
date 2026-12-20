// The admin's session in this tab. The access token stays in memory; the
// refresh token is the HttpOnly cookie, shared by every tab. A page load
// restores the session by refreshing. Refreshes rotate the cookie, so they
// run one at a time across tabs (a Web Lock): a tab that waited sends the
// cookie the previous one rotated to, never a used one (which would look
// like theft and end the session). Sign-ins and sign-outs reach the other
// tabs through a BroadcastChannel.
//
// A sensitive action needs a fresh TOTP code (step-up): the grant it opens
// stays in this tab's memory, like the access token, until it ends.
import { createStore } from 'zustand/vanilla';
import type { Admin, AdminApi, Session } from './api/admin';
import { ApiError } from './api/errors';
import type { TokenSource } from './api/http';
import type { Permission } from './api/admin';

export type Status = 'loading' | 'signedOut' | 'signedIn';

export interface SessionState {
    status: Status;
    admin: Admin | null;
}

/** Runs fn while holding a lock shared by every tab. */
export type LockFn = <T>(fn: () => Promise<T>) => Promise<T>;

export const webLock: LockFn = (fn) => {
    const locks = globalThis.navigator?.locks;
    return locks ? locks.request('slotdemo.admin.refresh', fn) : fn();
};

/** The part of BroadcastChannel the session uses. */
export interface Channel {
    postMessage(msg: unknown): void;
    onmessage: ((e: MessageEvent) => void) | null;
}

export function openChannel(): Channel | null {
    return typeof BroadcastChannel === 'undefined' ? null : new BroadcastChannel('slotdemo.admin.session');
}

export class SessionManager implements TokenSource {
    readonly store = createStore<SessionState>(() => ({ status: 'loading', admin: null }));
    private access = '';
    private refreshing: Promise<boolean> | null = null;
    private api: AdminApi | null = null;
    private grant: { token: string; until: number } | null = null;
    private asking: Promise<boolean> | null = null;
    /**
     * Asks the admin for a fresh code (the step-up dialog sets it while
     * mounted) and resolves false if they cancel.
     */
    askStepUp: (() => Promise<boolean>) | null = null;

    constructor(
        private readonly lock: LockFn = webLock,
        private readonly channel: Channel | null = null,
    ) {
        if (channel) {
            channel.onmessage = (e) => {
                if (e.data === 'signed-out') this.clear();
                if (e.data === 'signed-in' && this.store.getState().status !== 'signedIn') void this.refresh().catch(() => {});
            };
        }
    }

    attach(api: AdminApi): void {
        this.api = api;
    }

    get accessToken(): string {
        return this.access;
    }

    get stepUpToken(): string {
        return this.grant && this.grant.until > Date.now() ? this.grant.token : '';
    }

    /**
     * A grant was refused: asks for a code, one dialog for every request
     * waiting. A grant opened since the refused request was sent is used
     * as it is.
     */
    stepUp(refused: string): Promise<boolean> {
        if (this.asking) return this.asking;
        if (this.stepUpToken && this.stepUpToken !== refused) return Promise.resolve(true);
        this.grant = null;
        if (!this.askStepUp) return Promise.resolve(false);
        this.asking = this.askStepUp().finally(() => {
            this.asking = null;
        });
        return this.asking;
    }

    /** Checks a code and keeps its grant; a wrong code rejects with the API error. */
    async confirmStepUp(code: string): Promise<void> {
        if (!this.api) throw new Error('no api');
        const g = await this.api.stepUp(code);
        this.grant = { token: g.step_up_token, until: Date.parse(g.until) };
    }

    get admin(): Admin | null {
        return this.store.getState().admin;
    }

    can(p: Permission): boolean {
        return this.admin?.permissions.includes(p) ?? false;
    }

    /** Restores the session of a page load from the cookie. */
    async start(): Promise<void> {
        try {
            if (!(await this.refresh())) this.store.setState({ status: 'signedOut', admin: null });
        } catch {
            this.store.setState({ status: 'signedOut', admin: null });
        }
    }

    /** A session started by a sign-in (or a password change). */
    started(s: Session): void {
        this.access = s.access_token;
        this.grant = null;
        const was = this.store.getState().status;
        this.store.setState({ status: 'signedIn', admin: s.admin });
        if (was !== 'signedIn') this.channel?.postMessage('signed-in');
    }

    setAdmin(admin: Admin): void {
        this.store.setState({ admin });
    }

    /**
     * Gets a new access token with the cookie. Concurrent callers share one
     * request. Resolves false (and signs out) when the server refuses it; a
     * network failure rejects and keeps the session.
     */
    refresh(): Promise<boolean> {
        if (!this.refreshing) {
            this.refreshing = this.lock(() => this.doRefresh()).finally(() => {
                this.refreshing = null;
            });
        }
        return this.refreshing;
    }

    private async doRefresh(): Promise<boolean> {
        if (!this.api) return false;
        try {
            const s = await this.api.refresh();
            this.access = s.access_token;
            this.store.setState({ status: 'signedIn', admin: s.admin });
            return true;
        } catch (err) {
            // only a refused cookie ends the session; a rate limit (429), like
            // a network failure, leaves it for a later try
            if (err instanceof ApiError && err.status >= 400 && err.status < 500 && err.status !== 429) {
                this.clear();
                return false;
            }
            throw err;
        }
    }

    /** Signs out here and in every other tab. */
    async logout(): Promise<void> {
        try {
            await this.api?.logout();
        } finally {
            this.clear();
            this.channel?.postMessage('signed-out');
        }
    }

    private clear(): void {
        this.access = '';
        this.grant = null;
        this.store.setState({ status: 'signedOut', admin: null });
    }
}
