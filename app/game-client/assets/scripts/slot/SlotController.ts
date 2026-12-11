// Spin flow of the slot screen: bet selection, single and auto spins, free
// spins, turbo. Pure (no engine imports): the view implements Presenter and
// animates, the controller decides what happens next. Every amount comes
// from the server; the controller only holds back a spin's win from the
// displayed balance until its playback has shown it.
import type { Store } from '../core/Store';
import type { GameState, SpinResult } from '../net/protocol/messages';

/** Auto play stops after a single spin that wins at least this many total bets. */
export const AUTO_STOP_WIN_X = 20;
/** Auto play choices offered by the view. */
export const AUTO_COUNTS = [10, 50, 100] as const;
/** Pause between automatic spins, and before free spins start. */
export const AUTO_PAUSE_MS = 600;
export const TURBO_PAUSE_MS = 200;

export interface FreeSpins {
    left: number;
    bet: number;
    totalWin: number;
    multiplier: number;
}

export interface Snapshot {
    bets: number[];
    bet: number;
    /** A spin is requested or playing. */
    busy: boolean;
    /** A spin sequence (single, auto or free spins) is running: bet, auto and back are locked. */
    locked: boolean;
    /** Automatic spins left (0 = off). */
    auto: number;
    turbo: boolean;
    free: FreeSpins | null;
    /** The balance to display: the server's, minus wins not yet shown. */
    balance: number;
    /** Total win of the last finished spin. */
    lastWin: number;
}

export type Banner =
    | { kind: 'freeStart'; spins: number }
    | { kind: 'freeMore'; spins: number }
    | { kind: 'freeResume'; spins: number }
    | { kind: 'freeEnd'; win: number };

export interface Presenter {
    render(s: Snapshot): void;
    /** Plays the spin back; resolves when the animation has finished. */
    play(r: SpinResult, turbo: boolean): Promise<void>;
    /** Shows a feature message; resolves when it may continue. */
    banner(b: Banner): Promise<void>;
    error(code: string): void;
}

export interface ControllerDeps {
    gameCode: string;
    store: Store;
    spin(reqId: string, gameCode: string, bet: number): Promise<SpinResult>;
    presenter: Presenter;
    newReqId(): string;
    wait(ms: number): Promise<void>;
}

export class SlotController {
    private bets: number[] = [];
    private betIndex = 0;
    private busy = false;
    private auto = 0;
    private turbo = false;
    private free: FreeSpins | null = null;
    private hiddenWin = 0;
    /**
     * The balance shown while a spin awaits its result. A reconnect in that
     * window brings a Welcome whose balance may already include the spin's
     * win, which must not show before the playback.
     */
    private heldBalance: number | null = null;
    private lastWin = 0;
    private running = false;
    private disposed = false;
    private unsubscribe: () => void = () => undefined;

    constructor(private readonly d: ControllerDeps) {}

    /** Sets the bet options (GET /games/:code) and resumes free spins left from an earlier session. */
    init(bets: number[], preferred?: number): void {
        this.bets = bets.slice();
        this.unsubscribe();
        this.unsubscribe = this.d.store.subscribe(() => this.render()); // balance pushes
        const i = preferred === undefined ? -1 : this.bets.indexOf(preferred);
        this.betIndex = i >= 0 ? i : 0;
        const gs = this.d.store.gameState(this.d.gameCode);
        if (gs && gs.free_spins_left > 0) {
            this.free = {
                left: gs.free_spins_left, bet: gs.free_spin_bet,
                totalWin: gs.free_spin_total_win, multiplier: gs.free_spin_multiplier,
            };
            this.render();
            void this.run({ kind: 'freeResume', spins: gs.free_spins_left });
            return;
        }
        this.render();
    }

    dispose(): void {
        this.disposed = true;
        this.auto = 0;
        this.unsubscribe();
    }

    get snapshot(): Snapshot {
        return {
            bets: this.bets, bet: this.bets[this.betIndex] ?? 0, busy: this.busy, locked: this.running, auto: this.auto,
            turbo: this.turbo, free: this.free ? { ...this.free } : null,
            balance: this.heldBalance ?? this.d.store.state.balance - this.hiddenWin, lastWin: this.lastWin,
        };
    }

    /** True while a spin sequence runs (see Snapshot.locked). */
    get locked(): boolean {
        return this.running;
    }

    changeBet(delta: number): void {
        if (this.running || this.free) return;
        this.betIndex = Math.max(0, Math.min(this.bets.length - 1, this.betIndex + delta));
        this.render();
    }

    spin(): void {
        if (this.running || this.disposed) return;
        void this.run();
    }

    startAuto(count: number): void {
        if (this.running || this.disposed) return;
        this.auto = count;
        void this.run();
    }

    stopAuto(): void {
        this.auto = 0;
        this.render();
    }

    toggleTurbo(): void {
        this.turbo = !this.turbo;
        this.render();
    }

    private render(): void {
        if (!this.disposed) this.d.presenter.render(this.snapshot);
    }

    /** Spins until nothing asks for another: free spins left, or auto play. */
    private async run(intro?: Banner): Promise<void> {
        this.running = true;
        try {
            if (intro) {
                this.render();
                await this.d.presenter.banner(intro);
            }
            for (;;) {
                if (this.disposed) return;
                const bet = this.free ? this.free.bet : this.bets[this.betIndex];
                if (!this.free && this.d.store.state.balance < bet) {
                    this.auto = 0;
                    this.d.presenter.error('InsufficientBalance');
                    return;
                }
                if (!this.free && this.auto > 0) this.auto--;
                const result = await this.spinOnce(bet);
                if (!result) return;
                if (!(await this.afterSpin(result))) return;
                await this.d.wait(this.turbo ? TURBO_PAUSE_MS : AUTO_PAUSE_MS);
            }
        } finally {
            this.running = false;
            this.busy = false;
            this.render();
        }
    }

    /** One spin: request, then playback with its win held back. null on error. */
    private async spinOnce(bet: number): Promise<SpinResult | null> {
        this.busy = true;
        this.lastWin = 0;
        const before = this.d.store.state.balance;
        this.heldBalance = before;
        this.render();
        let r: SpinResult;
        try {
            r = await this.d.spin(this.d.newReqId(), this.d.gameCode, bet);
        } catch (err) {
            this.heldBalance = null;
            this.auto = 0;
            this.busy = false;
            if (!this.disposed) this.d.presenter.error((err as { code?: string }).code ?? 'unknown');
            return null;
        }
        this.heldBalance = null;
        if (this.disposed) return null;
        // The server's balance already includes the win: hide it until it is shown.
        // A free spin whose win is not paid yet has no balance: show the one it
        // will make (a free spin costs nothing); the payout push corrects it.
        this.hiddenWin = r.total_win;
        const balance = r.balance_pending ? before + r.total_win : r.balance;
        this.d.store.set({ balance, gamesState: this.nextGamesState(r) });
        try {
            await this.d.presenter.play(r, this.turbo);
        } finally {
            this.hiddenWin = 0;
            this.lastWin = r.total_win;
            this.busy = false;
            this.render();
        }
        return r;
    }

    /** Updates free spin state, shows banners, and says whether to spin again. */
    private async afterSpin(r: SpinResult): Promise<boolean> {
        const fs = r.free_spin;
        if (fs && fs.left > 0) {
            const wasFree = this.free !== null;
            this.free = { left: fs.left, bet: r.bet, totalWin: fs.total_win, multiplier: fs.accumulated_multiplier };
            this.render();
            if (fs.triggered) {
                this.auto = 0; // a trigger always stops auto play
                await this.d.presenter.banner({ kind: 'freeStart', spins: fs.added });
            } else if (wasFree && fs.added > 0) {
                await this.d.presenter.banner({ kind: 'freeMore', spins: fs.added });
            }
            return !this.disposed;
        }
        if (this.free) {
            const win = fs?.total_win ?? this.free.totalWin;
            this.free = null;
            this.render();
            await this.d.presenter.banner({ kind: 'freeEnd', win });
            return false;
        }
        if (this.auto <= 0) return false;
        if (r.total_win >= AUTO_STOP_WIN_X * r.bet) {
            this.auto = 0;
            return false;
        }
        return true;
    }

    private nextGamesState(r: SpinResult): GameState[] {
        const others = this.d.store.state.gamesState.filter((g) => g.game_code !== this.d.gameCode);
        const fs = r.free_spin;
        if (!fs || fs.left <= 0) return others;
        return [...others, {
            game_code: this.d.gameCode, free_spins_left: fs.left, free_spin_bet: r.bet,
            free_spin_total_win: fs.total_win, free_spin_multiplier: fs.accumulated_multiplier,
        }];
    }
}
