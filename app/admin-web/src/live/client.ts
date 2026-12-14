// The live dashboard's connection: it opens admin's WebSocket (/ws, proxied
// same-origin), says Hello with the access token, and hands the messages to
// the page. A lost connection is opened again, waiting longer each time; a
// refused token is refreshed first, and a refused refresh ends it.
import type { TokenSource } from '../api/http';
import { decodeFrame, encodeFrame, MessageType, type Dashboard, type ErrorMessage, type Round } from './protocol';

/** The part of WebSocket the client uses. */
export interface SocketLike {
    binaryType: BinaryType;
    onopen: ((e: Event) => void) | null;
    onmessage: ((e: MessageEvent) => void) | null;
    onclose: ((e: CloseEvent) => void) | null;
    send(data: Uint8Array<ArrayBuffer>): void;
    close(): void;
}

export type SocketFactory = (url: string) => SocketLike;

export const browserSocket: SocketFactory = (url) => new WebSocket(url);

/** The WebSocket URL of this page's origin. */
export function liveURL(loc: Location = window.location): string {
    return `${loc.protocol === 'https:' ? 'wss:' : 'ws:'}//${loc.host}/ws`;
}

/** connecting: before the first Welcome; live; reconnecting: lost, trying again; ended: signed out. */
export type LiveStatus = 'connecting' | 'live' | 'reconnecting' | 'ended';

export interface LiveHandlers {
    tick(d: Dashboard): void;
    round(r: Round): void;
    bigWin(r: Round): void;
    status(s: LiveStatus): void;
}

const tokenErrors = new Set(['InvalidToken', 'TokenExpired', 'Unauthorized']);

/** Waits before reconnecting: 1s, 2s, 4s, ... up to 15s. */
export function backoff(attempt: number): number {
    return Math.min(1000 * 2 ** attempt, 15000);
}

export class LiveClient {
    private socket: SocketLike | null = null;
    private stopped = false;
    private attempt = 0;
    private timer: ReturnType<typeof setTimeout> | null = null;
    private tokenRefused = false;

    constructor(
        private readonly url: string,
        private readonly open: SocketFactory,
        private readonly tokens: TokenSource,
        private readonly on: LiveHandlers,
    ) {}

    start(): void {
        this.stopped = false;
        this.on.status('connecting');
        this.connect();
    }

    stop(): void {
        this.stopped = true;
        if (this.timer) clearTimeout(this.timer);
        this.timer = null;
        const s = this.socket;
        this.socket = null;
        if (s) {
            s.onclose = null;
            s.close();
        }
    }

    private connect(): void {
        this.tokenRefused = false;
        const s = this.open(this.url);
        this.socket = s;
        s.binaryType = 'arraybuffer';
        s.onopen = () => s.send(encodeFrame(MessageType.Hello, { token: this.tokens.accessToken }));
        s.onmessage = (e) => this.message(e.data);
        s.onclose = () => {
            if (this.socket === s) this.lost();
        };
    }

    private message(data: unknown): void {
        if (!(data instanceof ArrayBuffer)) return;
        const f = decodeFrame(data);
        if (!f) return;
        switch (f.type) {
            case MessageType.Welcome:
                this.attempt = 0;
                this.on.status('live');
                break;
            case MessageType.DashboardTick:
                this.on.tick(f.payload as Dashboard);
                break;
            case MessageType.RoundFeed:
                this.on.round(f.payload as Round);
                break;
            case MessageType.BigWin:
                this.on.bigWin(f.payload as Round);
                break;
            case MessageType.Error:
                // the server closes the connection after it
                if (tokenErrors.has((f.payload as ErrorMessage).code)) this.tokenRefused = true;
                break;
        }
    }

    private lost(): void {
        this.socket = null;
        if (this.stopped) return;
        this.on.status('reconnecting');
        const wait = backoff(this.attempt++);
        this.timer = setTimeout(() => void this.reconnect(), wait);
    }

    private async reconnect(): Promise<void> {
        this.timer = null;
        if (this.stopped) return;
        if (this.tokenRefused) {
            let ok = false;
            try {
                ok = await this.tokens.refresh();
            } catch {
                ok = true; // the network: try again with the same token, later
            }
            if (!ok) {
                this.stopped = true;
                this.on.status('ended');
                return;
            }
            if (this.stopped) return;
        }
        this.connect();
    }
}
