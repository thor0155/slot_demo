// Shared client state that several views show: balance, free spin state and
// the connection state. Pure (no engine imports).
import type { GameState } from '../net/protocol/messages';
import type { SocketState } from '../net/ws';

export interface StoreState {
    balance: number;
    gamesState: GameState[];
    conn: SocketState;
    /** Demo play (from Welcome): virtual credits, no bet history. */
    demo: boolean;
}

type Listener = (s: StoreState) => void;

export class Store {
    private s: StoreState = { balance: 0, gamesState: [], conn: 'idle', demo: false };
    private readonly listeners = new Set<Listener>();

    get state(): Readonly<StoreState> {
        return this.s;
    }

    set(patch: Partial<StoreState>): void {
        this.s = { ...this.s, ...patch };
        for (const l of Array.from(this.listeners)) l(this.s);
    }

    /** Calls fn now and on every change; returns the unsubscribe function. */
    subscribe(fn: Listener): () => void {
        this.listeners.add(fn);
        fn(this.s);
        return () => this.listeners.delete(fn);
    }

    /** Resolves true once pred holds (now or later), false when ms pass first. */
    when(pred: (s: StoreState) => boolean, ms: number): Promise<boolean> {
        return new Promise((done) => {
            let finished = false;
            let off = () => {};
            const finish = (ok: boolean) => {
                if (finished) return;
                finished = true;
                clearTimeout(timer);
                off();
                done(ok);
            };
            const timer = setTimeout(() => finish(false), ms);
            off = this.subscribe((s) => {
                if (pred(s)) finish(true);
            });
            if (finished) off(); // held already: subscribe called back before off was set
        });
    }

    gameState(code: string): GameState | undefined {
        return this.s.gamesState.find((g) => g.game_code === code);
    }
}
