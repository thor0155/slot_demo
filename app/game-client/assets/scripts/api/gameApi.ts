// game service, /api/game/v1 (docs/02-game-service.md).
import { HttpClient, ListResult } from '../net/http';
import { GameState, SpinResult } from '../net/protocol/messages';

export interface GameSummary {
    code: string;
    name: string;
}

export interface Lobby {
    games: GameSummary[];
    announcements: string[];
    balance: number;
    maintenance: boolean;
    games_state: GameState[] | null;
}

/** GET /games/:code: rules and paytable. */
export interface SymbolInfo {
    id: number;
    name: string;
    /** Pays in hundredths of the total bet for counts 8–9, 10–11 and 12+; absent for the scatter. */
    pays?: number[];
}

export interface GameDetail {
    code: string;
    name: string;
    reels: number;
    rows: number;
    min_count: number;
    /** Allowed total bets, in cents, ascending. */
    bets: number[];
    symbols: SymbolInfo[];
    orb_values: number[];
    /** Scatter count → pay in total bets. */
    scatter_pays: Record<string, number>;
    free_spins: number;
    retrigger_spins: number;
    max_win_x: number;
    rtp: number;
}

export interface Wallet {
    user_id: string;
    balance: number;
    updated_at: string;
}

export type LedgerType = 'signup_bonus' | 'bet' | 'payout' | 'deposit' | 'admin_adjust';

export interface LedgerEntry {
    id: string;
    type: LedgerType;
    amount: number;
    balance_after: number;
    ref_type: string;
    ref_id: string;
    remark?: string;
    created_at: string;
}

export interface Round {
    id: string;
    game_code: string;
    /** What was charged: 0 for a free spin. */
    bet: number;
    win: number;
    is_free_spin: boolean;
    balance_after: number;
    created_at: string;
    /** GET /rounds/:id only. */
    result?: Omit<SpinResult, 'req_id' | 'round_id' | 'balance'>;
}

export interface PageQuery {
    page?: number;
    size?: number;
}

export class GameApi {
    constructor(private readonly http: HttpClient) {}

    lobby(): Promise<Lobby> {
        return this.http.get('/lobby');
    }

    gameDetail(code: string): Promise<GameDetail> {
        return this.http.get(`/games/${encodeURIComponent(code)}`);
    }

    wallet(): Promise<Wallet> {
        return this.http.get('/wallet');
    }

    ledger(q: PageQuery & { type?: LedgerType }): Promise<ListResult<LedgerEntry>> {
        return this.http.list('/wallet/ledger', { ...q });
    }

    rounds(q: PageQuery): Promise<ListResult<Round>> {
        return this.http.list('/rounds', { ...q });
    }

    round(id: string): Promise<Round> {
        return this.http.get(`/rounds/${encodeURIComponent(id)}`);
    }
}
