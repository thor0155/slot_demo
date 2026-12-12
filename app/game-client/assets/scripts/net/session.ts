// The game session (docs/11-platform-web.md): game's own token from a
// platform launch, 2 hours, with no refresh token. It is kept in
// sessionStorage so it stays with the tab (or iframe) that was launched, and a
// reload goes on playing. When it expires or is revoked the session ends and
// the player launches the game again from the platform site.

/** The part of Storage the session uses, so tests can pass a Map-backed one. */
export interface KeyValueStore {
    getItem(key: string): string | null;
    setItem(key: string, value: string): void;
    removeItem(key: string): void;
}

/** Where the game session is kept (sessionStorage). */
export const GAME_KEY = 'slotdemo.game';

export class Session {
    private token: string;
    /** Called when the session ends: expired, revoked or left. */
    onEnded: (() => void) | null = null;

    constructor(
        private readonly store: KeyValueStore,
        private readonly key = GAME_KEY,
    ) {
        this.token = Session.load(store, key);
    }

    private static load(store: KeyValueStore, key: string): string {
        try {
            const raw = store.getItem(key);
            const v = raw ? (JSON.parse(raw) as { access?: unknown }) : null;
            return typeof v?.access === 'string' ? v.access : '';
        } catch {
            return '';
        }
    }

    get accessToken(): string {
        return this.token;
    }

    get active(): boolean {
        return this.token !== '';
    }

    /** Holds the game session token a launch was traded for. */
    start(token: string): void {
        this.token = token;
        this.store.setItem(this.key, JSON.stringify({ access: token }));
    }

    /** Forgets the token; onEnded runs if there was one. */
    clear(): void {
        const was = this.active;
        this.token = '';
        this.store.removeItem(this.key);
        if (was) {
            this.onEnded?.();
        }
    }
}
