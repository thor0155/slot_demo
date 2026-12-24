// platform service, /api/platform/v1 (docs/10-platform.md): lobby, wallet,
// ledger and the player's rounds. Amounts are in cents.
import type { HttpClient, ListResult } from './http';

export interface PageQuery {
    page?: number;
    size?: number;
    from?: string;
    to?: string;
}

export interface LobbyGame {
    code: string;
    name: string;
    status: 'active' | 'maintenance';
    /** The icon's path, relative to platform's origin (platformAsset); null: none. */
    icon_url?: string | null;
    /** What the info dialog shows, from the game's provider; null: none. */
    info?: GameInfo | null;
}

export type Volatility = 'low' | 'medium' | 'high' | 'very_high';

export interface GameInfo {
    /** Return to player in basis points: 9600 is 96.00%. */
    rtp_bp: number;
    volatility: Volatility;
    /** The maximum win, in total bets. */
    max_win_x: number;
    /** A short text by language; en is always there. */
    description: Partial<Record<'en' | 'zh-TW', string>>;
}

/** What the lobby shows anyone, signed in or not. */
export interface Showcase {
    games: LobbyGame[];
    announcements: { id: string; text: string }[];
}

/** A signed-in player's lobby: the showcase and the balance. */
export interface Lobby extends Showcase {
    balance: number;
}

export interface Wallet {
    user_id: string;
    balance: number;
    updated_at: string;
}

export const ledgerTypes = ['signup_bonus', 'bet', 'payout', 'bet_rollback', 'deposit', 'bonus', 'admin_adjust'] as const;
export type LedgerType = (typeof ledgerTypes)[number];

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
    round_id: string;
    status: 'open' | 'closed';
    bet: number;
    win: number;
    balance_after: number;
    created_at: string;
}

export interface Launch {
    url: string;
    expires_in: number;
}

export class PlatformApi {
    constructor(private readonly http: HttpClient) {}

    lobby(): Promise<Lobby> {
        return this.http.get('/lobby');
    }

    /** The lobby's games and announcements, with no sign-in. */
    showcase(): Promise<Showcase> {
        return this.http.get('/games');
    }

    /** The game's launch URL with a one-time token (docs/11-platform-web.md). */
    launch(code: string, lang: string): Promise<Launch> {
        return this.http.post(`/games/${encodeURIComponent(code)}/launch`, { lang });
    }

    /** A launch URL for demo play, with virtual credits: no sign-in needed (docs/11-platform-web.md#demo-play). */
    demo(code: string, lang: string): Promise<Launch> {
        return this.http.post(`/games/${encodeURIComponent(code)}/demo`, { lang }, false);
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
}
