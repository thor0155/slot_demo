// Game WebSocket messages (docs/07-protocol.md). Mirrors the backend's
// game/internal/protocol/protocol.go: never renumber the types.
// The ESM build by path: Cocos' bundler cannot see the named exports of the
// package's CommonJS main (types: assets/scripts/types/msgpack.d.ts).
import { decode, encode } from '@msgpack/msgpack/dist.esm/index.mjs';

export const MsgType = {
    Hello: 1,
    Welcome: 2,
    Ping: 3,
    Pong: 4,
    SpinRequest: 10,
    SpinResult: 11,
    DemoRefill: 12,
    BalanceUpdate: 20,
    Kicked: 30,
    Error: 99,
} as const;

export type KickReason = 'duplicate_login' | 'banned' | 'maintenance' | 'admin';

export interface Hello {
    token: string;
    client_version: string;
}

export interface GameState {
    game_code: string;
    free_spins_left: number;
    free_spin_bet: number;
    free_spin_total_win: number;
    free_spin_multiplier: number;
}

export interface Welcome {
    /** Empty in demo play. */
    user_id: string;
    balance: number;
    games_state: GameState[] | null;
    server_time: number;
    /** Demo play: virtual demo credits, no bet history (docs/02-game-service.md#demo-play). */
    demo?: boolean;
}

export interface SpinRequest {
    req_id: string;
    game_code: string;
    bet: number;
}

export interface Win {
    symbol: number;
    count: number;
    amount: number;
    positions: number[];
}

export interface Cascade {
    wins: Win[];
    removed: number[];
    /** New cells entering each reel, top to bottom. */
    drops: number[][];
    grid_after: number[];
}

export interface Orb {
    pos: number;
    value: number;
}

export interface FreeSpinInfo {
    triggered: boolean;
    added: number;
    left: number;
    total_win: number;
    accumulated_multiplier: number;
}

export interface SpinResult {
    req_id: string;
    round_id: string;
    bet: number;
    is_free_spin: boolean;
    grid: number[];
    cascades: Cascade[] | null;
    multipliers: Orb[] | null;
    multiplier_total: number;
    base_win: number;
    scatter_win: number;
    total_win: number;
    scatters: number;
    max_win: boolean;
    free_spin?: FreeSpinInfo;
    balance: number;
    /** The win of a free spin is not paid yet: balance is unknown (0). It follows as BalanceUpdate{payout}. */
    balance_pending?: boolean;
}

export interface BalanceUpdate {
    balance: number;
    /** demo_refill: demo credits refilled (demo play only). */
    reason: 'deposit' | 'admin_adjust' | 'bonus' | 'bet_rollback' | 'payout' | 'demo_refill';
    ref_id: string;
}

export interface Kicked {
    reason: KickReason;
}

export interface ServerError {
    code: string;
    message: string;
    req_id?: string;
}

// msgpack ints come back as number; int64 money values stay far below 2^53.
export function packPayload(v: unknown): Uint8Array {
    return encode(v);
}

export function unpackPayload<T>(b: Uint8Array): T {
    return (b.length === 0 ? {} : decode(b)) as T;
}
