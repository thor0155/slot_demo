// game service, /api/game/v1 (docs/02-game-service.md).
import { HttpClient } from '../net/http';
import { GameState } from '../net/protocol/messages';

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
}
