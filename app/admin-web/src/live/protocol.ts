// The live dashboard's WebSocket messages (docs/07-protocol.md#admin-web-opcodes),
// mirroring the backend's admin/internal/protocol. A frame is a 9-byte
// header (magic 0x5754, version 1, type, flags, payload length) and a
// msgpack payload.
import { decode, encode } from '@msgpack/msgpack';

export const MessageType = {
    Hello: 1,
    Welcome: 2,
    Ping: 3,
    Pong: 4,
    DashboardTick: 40,
    RoundFeed: 41,
    BigWin: 42,
    Error: 99,
} as const;

/** Today's totals so far, in the report timezone. Amounts are cents. */
export interface Today {
    date: string;
    bet: number;
    win: number;
    ggr: number;
    rtp: number;
    rounds: number;
    players: number;
}

/** One minute of the trend; at is its start (unix milliseconds). */
export interface Minute {
    at: number;
    bet: number;
    win: number;
    rounds: number;
}

/** What DashboardTick carries and GET /dashboard/summary answers. online is -1 when unknown. */
export interface Dashboard {
    at: number;
    online: number;
    today: Today;
    minutes: Minute[];
}

/** A closed round in the feeds; closed_at is unix milliseconds. */
export interface Round {
    game_code: string;
    round_id: string;
    user_id: string;
    nickname: string;
    bet: number;
    win: number;
    multiple: number;
    big: boolean;
    closed_at: number;
}

export interface Feed {
    rounds: Round[];
    big_wins: Round[];
}

export interface ErrorMessage {
    code: string;
    message: string;
}

const MAGIC = 0x5754;
const VERSION = 1;
const HEADER = 9;

/** A frame of type t with payload encoded as msgpack (none when undefined). */
export function encodeFrame(t: number, payload?: unknown): Uint8Array<ArrayBuffer> {
    const body = payload === undefined ? new Uint8Array() : encode(payload);
    const buf = new Uint8Array(HEADER + body.length);
    const view = new DataView(buf.buffer);
    view.setUint16(0, MAGIC);
    buf[2] = VERSION;
    buf[3] = t;
    buf[4] = 0;
    view.setUint32(5, body.length);
    buf.set(body, HEADER);
    return buf;
}

/** The type and decoded payload of a frame, or null for anything else (a control frame, a bad one). */
export function decodeFrame(data: ArrayBuffer): { type: number; payload: unknown } | null {
    const buf = new Uint8Array(data);
    if (buf.length < HEADER) return null;
    const view = new DataView(data);
    if (view.getUint16(0) !== MAGIC || buf[2] !== VERSION || buf[4] !== 0) return null;
    const len = view.getUint32(5);
    if (HEADER + len !== buf.length) return null;
    const body = buf.subarray(HEADER);
    return { type: buf[3], payload: len ? decode(body) : undefined };
}
