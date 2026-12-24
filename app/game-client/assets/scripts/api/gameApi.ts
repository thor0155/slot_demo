// game service, /api/game/v1 (docs/02-game-service.md): the game session, the
// game's rules and the player's rounds. Wallet and lobby are the platform site's.
import { HttpClient, ListResult } from '../net/http';
import { SpinResult } from '../net/protocol/messages';

/** POST /sessions: a game session from a platform launch token. */
export interface GameSession {
    token: string;
    token_type: string;
    expires_in: number;
    user_id: string;
    game_code: string;
    lang: string;
}

/** GET /games/:code: rules and paytable (the rules screen, slot/rules.ts). */
export interface SymbolInfo {
    id: number;
    name: string;
    /** Pays in hundredths of the total bet for counts 8–9, 10–11 and 12+; absent for the scatter. */
    pays?: number[];
}

export interface GameDetail {
    code: string;
    name: string;
    /** The math model's version. */
    version: string;
    reels: number;
    rows: number;
    min_count: number;
    /** Allowed total bets, in cents, ascending. */
    bets: number[];
    symbols: SymbolInfo[];
    orb_values: number[];
    /** Scatter count → pay in total bets. */
    scatter_pays: Record<string, number>;
    /** Base game: black holes that award free_spins. */
    trigger_scatters: number;
    free_spins: number;
    /** Free spins: black holes that add retrigger_spins. */
    retrigger_scatters: number;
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
