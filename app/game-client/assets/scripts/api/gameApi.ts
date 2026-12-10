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

    wallet(): Promise<Wallet> {
        return this.http.get('/wallet');
    }
}
