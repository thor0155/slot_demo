// The game session (docs/11-platform-web.md): game's own token from a
// platform launch, 2 hours, with no refresh token, and the game it was
// launched for (the session plays that game only). It is kept in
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
    private game: string;
    /** Called when the session ends: expired, revoked or left. */
    onEnded: (() => void) | null = null;

    constructor(
        private readonly store: KeyValueStore,
        private readonly key = GAME_KEY,
    ) {
        [this.token, this.game] = Session.load(store, key);
    }

    /** A kept session without its game (from before games were bound) is none. */
    private static load(store: KeyValueStore, key: string): [string, string] {
        try {
            const raw = store.getItem(key);
            const v = raw ? (JSON.parse(raw) as { access?: unknown; game?: unknown }) : null;
            if (typeof v?.access === 'string' && v.access !== '' && typeof v.game === 'string' && v.game !== '') {
                return [v.access, v.game];
            }
        } catch {
            // unreadable: no session
        }
        return ['', ''];
    }

    get accessToken(): string {
        return this.token;
    }

    /** The game the session was launched for. */
    get gameCode(): string {
        return this.game;
    }

    get active(): boolean {
        return this.token !== '';
    }

    /** Holds the game session token a launch was traded for, and its game. */
    start(token: string, game: string): void {
        this.token = token;
        this.game = game;
        this.store.setItem(this.key, JSON.stringify({ access: token, game }));
    }

    /** Forgets the token; onEnded runs if there was one. */
    clear(): void {
        const was = this.active;
        this.token = '';
        this.game = '';
        this.store.removeItem(this.key);
        if (was) {
            this.onEnded?.();
        }
    }
}
