// Game WebSocket (docs/07-protocol.md): Hello handshake, heartbeat,
// reconnect with backoff and spin requests matched by req_id.
import { ApiError, ClientCode } from './errors';
import { decodeCloseNotice, decodeFrame, encodeFrame } from './protocol/frame';
import {
    BalanceUpdate, Kicked, KickReason, MsgType, packPayload, ServerError, SpinRequest, SpinResult, unpackPayload, Welcome,
} from './protocol/messages';
import { Session } from './session';

export const PING_INTERVAL_MS = 15_000;
/** No frame for this long means the connection is dead. */
export const SILENCE_TIMEOUT_MS = 45_000;
export const BACKOFF_MIN_MS = 1_000;
export const BACKOFF_MAX_MS = 30_000;

export type SocketState = 'idle' | 'connecting' | 'open' | 'reconnecting' | 'kicked' | 'stopped';

/** The browser WebSocket API as the client uses it, so tests can pass a fake. */
export interface WebSocketLike {
    binaryType: string;
    readonly readyState: number;
    onopen: ((ev: unknown) => void) | null;
    onmessage: ((ev: { data: unknown }) => void) | null;
    onclose: ((ev: { code: number; reason: string }) => void) | null;
    onerror: ((ev: unknown) => void) | null;
    send(data: Uint8Array): void;
    close(code?: number, reason?: string): void;
}

export type WebSocketFactory = (url: string) => WebSocketLike;

export interface GameSocketOptions {
    url: string;
    session: Session;
    clientVersion: string;
    factory?: WebSocketFactory;
}

interface PendingSpin {
    req: SpinRequest;
    resolve: (r: SpinResult) => void;
    reject: (e: Error) => void;
}

const OPEN = 1;
const AUTH_CODES = new Set(['TokenExpired', 'InvalidToken', 'Unauthorized']);

export class GameSocket {
    onState: ((s: SocketState) => void) | null = null;
    onWelcome: ((w: Welcome) => void) | null = null;
    onBalance: ((b: BalanceUpdate) => void) | null = null;
    onKicked: ((reason: KickReason) => void) | null = null;
    /** The session can no longer authenticate (refresh refused): log in again. */
    onAuthLost: (() => void) | null = null;

    private ws: WebSocketLike | null = null;
    private _state: SocketState = 'idle';
    private welcomed = false;
    private attempt = 0;
    private authRetried = false;
    private reconnectTimer: ReturnType<typeof setTimeout> | null = null;
    private pingTimer: ReturnType<typeof setInterval> | null = null;
    private silenceTimer: ReturnType<typeof setTimeout> | null = null;
    private readonly pending = new Map<string, PendingSpin>();
    private readonly factory: WebSocketFactory;

    constructor(private readonly opts: GameSocketOptions) {
        this.factory = opts.factory ?? ((url) => new WebSocket(url) as unknown as WebSocketLike);
    }

    get state(): SocketState {
        return this._state;
    }

    start(): void {
        if (this._state === 'idle' || this._state === 'stopped' || this._state === 'kicked') {
            this.attempt = 0;
            this.authRetried = false; // a new session starts with a fresh refresh allowance
            this.connect();
        }
    }

    /** Closes for good: pending spins fail and nothing reconnects. */
    stop(): void {
        this.setState('stopped');
        this.teardown();
        this.failPending(new ApiError(ClientCode.Closed, 'connection stopped'));
    }

    /**
     * Sends a spin and resolves with its result. reqId must be unique per
     * spin; the same id is resent after a reconnect, and the server plays a
     * req_id at most once.
     */
    spin(reqId: string, gameCode: string, bet: number): Promise<SpinResult> {
        if (this._state === 'stopped' || this._state === 'kicked' || this._state === 'idle') {
            return Promise.reject(new ApiError(ClientCode.Closed, 'not connected'));
        }
        if (this.pending.has(reqId)) {
            return Promise.reject(new ApiError('InvalidRequest', 'duplicate req_id'));
        }
        const req: SpinRequest = { req_id: reqId, game_code: gameCode, bet };
        return new Promise<SpinResult>((resolve, reject) => {
            this.pending.set(reqId, { req, resolve, reject });
            if (this.welcomed) {
                this.send(MsgType.SpinRequest, req);
            }
        });
    }

    private connect(): void {
        this.teardown();
        this.welcomed = false;
        this.setState(this.attempt === 0 ? 'connecting' : 'reconnecting');
        const ws = this.factory(this.opts.url);
        ws.binaryType = 'arraybuffer';
        this.ws = ws;
        ws.onopen = () => {
            if (this.ws !== ws) return;
            this.send(MsgType.Hello, { token: this.opts.session.accessToken, client_version: this.opts.clientVersion });
            this.armSilence();
        };
        ws.onmessage = (ev) => {
            if (this.ws !== ws) return;
            this.armSilence();
            this.onFrame(ev.data);
        };
        ws.onclose = () => {
            if (this.ws !== ws) return;
            this.ws = null;
            this.onClosed();
        };
        ws.onerror = () => {
            // onclose follows and handles the reconnect
        };
    }

    private onFrame(data: unknown): void {
        let f;
        try {
            f = decodeFrame(data instanceof ArrayBuffer ? data : (data as Uint8Array));
        } catch {
            return;
        }
        if (decodeCloseNotice(f)) {
            return; // the close itself follows; Kicked / Error already said why
        }
        switch (f.type) {
            case MsgType.Welcome: {
                const w = unpackPayload<Welcome>(f.payload);
                this.welcomed = true;
                this.attempt = 0;
                this.authRetried = false;
                this.setState('open');
                this.startPing();
                this.onWelcome?.(w);
                for (const p of this.pending.values()) {
                    this.send(MsgType.SpinRequest, p.req);
                }
                break;
            }
            case MsgType.SpinResult: {
                const r = unpackPayload<SpinResult>(f.payload);
                const p = this.pending.get(r.req_id);
                if (p) {
                    this.pending.delete(r.req_id);
                    p.resolve(r);
                }
                break;
            }
            case MsgType.BalanceUpdate:
                this.onBalance?.(unpackPayload<BalanceUpdate>(f.payload));
                break;
            case MsgType.Kicked: {
                const k = unpackPayload<Kicked>(f.payload);
                this.setState('kicked');
                this.teardown();
                this.failPending(new ApiError('Kicked', k.reason));
                this.onKicked?.(k.reason);
                break;
            }
            case MsgType.Error:
                this.onServerError(unpackPayload<ServerError>(f.payload));
                break;
            default:
                break; // Pong and unknown types only keep the connection alive
        }
    }

    private onServerError(e: ServerError): void {
        if (AUTH_CODES.has(e.code)) {
            // Rejected handshake, or a token revoked since it: the server closes
            // the connection. Refresh once, then reconnect without backoff.
            void this.recoverAuth();
            return;
        }
        if (e.req_id) {
            const p = this.pending.get(e.req_id);
            if (p) {
                this.pending.delete(e.req_id);
                p.reject(new ApiError(e.code, e.message));
            }
        }
    }

    private async recoverAuth(): Promise<void> {
        const ws = this.ws;
        this.ws = null; // ignore the close that follows
        ws?.close();
        this.stopTimers();
        if (this.isFinal()) return;
        if (this.authRetried) {
            this.lostAuth();
            return;
        }
        this.authRetried = true;
        let ok: boolean;
        try {
            ok = await this.opts.session.refresh();
        } catch {
            this.authRetried = false; // refresh never reached auth: the next handshake may refresh again
            if (!this.isFinal()) this.scheduleReconnect(); // auth unreachable: try again later
            return;
        }
        if (this.isFinal()) return; // stopped or kicked while refreshing
        if (ok) {
            this.connect();
        } else {
            this.lostAuth();
        }
    }

    private lostAuth(): void {
        this.setState('stopped');
        this.teardown();
        this.failPending(new ApiError('Unauthorized', 'session ended'));
        this.onAuthLost?.();
    }

    /** Stopped or kicked: nothing may reconnect. A method, so TypeScript does not narrow across awaits. */
    private isFinal(): boolean {
        return this._state === 'stopped' || this._state === 'kicked';
    }

    private onClosed(): void {
        this.stopTimers();
        this.welcomed = false;
        if (this.isFinal()) return;
        this.scheduleReconnect();
    }

    private scheduleReconnect(): void {
        this.setState('reconnecting');
        const delay = Math.min(BACKOFF_MAX_MS, BACKOFF_MIN_MS * 2 ** this.attempt);
        this.attempt++;
        this.reconnectTimer = setTimeout(() => {
            this.reconnectTimer = null;
            this.connect();
        }, delay);
    }

    private startPing(): void {
        this.pingTimer = setInterval(() => this.send(MsgType.Ping, null), PING_INTERVAL_MS);
    }

    private armSilence(): void {
        if (this.silenceTimer) clearTimeout(this.silenceTimer);
        this.silenceTimer = setTimeout(() => {
            const ws = this.ws;
            this.ws = null;
            ws?.close();
            this.onClosed();
        }, SILENCE_TIMEOUT_MS);
    }

    private send(type: number, payload: unknown): void {
        if (this.ws && this.ws.readyState === OPEN) {
            this.ws.send(encodeFrame(type, payload === null ? undefined : packPayload(payload)));
        }
    }

    private stopTimers(): void {
        if (this.pingTimer) clearInterval(this.pingTimer);
        if (this.silenceTimer) clearTimeout(this.silenceTimer);
        if (this.reconnectTimer) clearTimeout(this.reconnectTimer);
        this.pingTimer = this.silenceTimer = this.reconnectTimer = null;
    }

    private teardown(): void {
        this.stopTimers();
        const ws = this.ws;
        this.ws = null;
        this.welcomed = false;
        ws?.close();
    }

    private failPending(err: Error): void {
        const all = Array.from(this.pending.values());
        this.pending.clear();
        for (const p of all) p.reject(err);
    }

    private setState(s: SocketState): void {
        if (this._state !== s) {
            this._state = s;
            this.onState?.(s);
        }
    }
}
