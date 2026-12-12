// game service, /api/game/v1 (docs/02-game-service.md). The wallet is
// platform's (platformApi.ts).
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

/** POST /sessions: a game session from a platform launch token. */
export interface GameSession {
    token: string;
    token_type: string;
    expires_in: number;
    user_id: string;
    game_code: string;
    lang: string;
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

    /** Trades a one-time launch token for a game session (no auth: the token is the credential). */
    startSession(launchToken: string): Promise<GameSession> {
        return this.http.post('/sessions', { launch_token: launchToken }, false);
    }

    lobby(): Promise<Lobby> {
        return this.http.get('/lobby');
    }

    gameDetail(code: string): Promise<GameDetail> {
        return this.http.get(`/games/${encodeURIComponent(code)}`);
    }

    rounds(q: PageQuery): Promise<ListResult<Round>> {
        return this.http.list('/rounds', { ...q });
    }

    round(id: string): Promise<Round> {
        return this.http.get(`/rounds/${encodeURIComponent(id)}`);
    }
}
