import { QueryClient, QueryClientProvider } from '@tanstack/react-query';
import { render } from '@testing-library/react';
import { App as AntApp } from 'antd';
import type { ReactNode } from 'react';
import { MemoryRouter } from 'react-router';
import type { Admin, Session } from '../../src/api/admin';
import { createServices, ServicesProvider } from '../../src/context';
import { I18nProvider } from '../../src/i18n';
import type { SocketFactory, SocketLike } from '../../src/live/client';
import { decodeFrame, encodeFrame } from '../../src/live/protocol';
import { SessionManager, type LockFn } from '../../src/session';

export interface Call {
    url: string;
    method: string;
    headers: Record<string, string>;
    body: unknown;
}

/** body goes as JSON; text (a file) as it is, with headers. */
export type Answer = { status: number; body?: unknown; text?: string; headers?: Record<string, string> };
export type Handler = (c: Call) => Answer | Promise<Answer>;

/** A fetch that answers with handler and records every call. */
export function fakeFetch(handler: Handler) {
    const calls: Call[] = [];
    const fn = async (url: string, init?: RequestInit): Promise<Response> => {
        const c: Call = {
            url,
            method: init?.method ?? 'GET',
            headers: (init?.headers ?? {}) as Record<string, string>,
            // a Blob (an upload) stays as it is
            body: init?.body instanceof Blob ? init.body : init?.body ? JSON.parse(String(init.body)) : undefined,
        };
        calls.push(c);
        const r = await handler(c);
        if (r.text !== undefined) return new Response(r.text, { status: r.status, headers: r.headers });
        return new Response(r.body === undefined ? null : JSON.stringify(r.body), { status: r.status });
    };
    return { fn, calls };
}

export const noLock: LockFn = (fn) => fn();

export function admin(over: Partial<Admin> = {}): Admin {
    return {
        id: '1',
        email: 'root@example.test',
        name: 'Root',
        role: 'super_admin',
        status: 'active',
        totp_enabled: true,
        permissions: ['admins.manage', 'audit.view', 'catalog.manage', 'members.view', 'members.status', 'members.kick', 'wallet.adjust', 'wallet.adjust.unlimited'],
        last_login_at: null,
        created_at: '2026-12-01T00:00:00Z',
        ...over,
    };
}

export function session(n: number, a: Admin = admin()): Session {
    return { access_token: `access-${n}`, token_type: 'Bearer', expires_in: 900, admin: a };
}

export const ok = (data: unknown) => ({ status: 200, body: { data } });
export const fail = (status: number, code: string) => ({ status, body: { error: { code, message: code } } });

/** A WebSocket the test drives: it records what the page sends and plays the server. */
export class FakeSocket implements SocketLike {
    binaryType: BinaryType = 'blob';
    onopen: ((e: Event) => void) | null = null;
    onmessage: ((e: MessageEvent) => void) | null = null;
    onclose: ((e: CloseEvent) => void) | null = null;
    sent: { type: number; payload: unknown }[] = [];
    closed = false;

    constructor(readonly url: string) {}

    send(data: Uint8Array<ArrayBuffer>): void {
        const f = decodeFrame(data.slice().buffer);
        if (f) this.sent.push(f);
    }

    close(): void {
        this.closed = true;
    }

    /** The server accepts the connection. */
    open(): void {
        this.onopen?.(new Event('open'));
    }

    /** The server sends a message. */
    push(type: number, payload?: unknown): void {
        this.onmessage?.(new MessageEvent('message', { data: encodeFrame(type, payload).buffer }));
    }

    /** The connection ends. */
    drop(): void {
        this.closed = true;
        this.onclose?.(new CloseEvent('close'));
    }
}

/** A socket factory that keeps every socket it opened. */
export function fakeSockets() {
    const sockets: FakeSocket[] = [];
    const open: SocketFactory = (url) => {
        const s = new FakeSocket(url);
        sockets.push(s);
        return s;
    };
    return { open, sockets };
}

/** Renders ui with the app's providers around a fake API (and fake WebSockets). */
export function renderWith(ui: ReactNode, handler: Handler, path = '/', socket: SocketFactory = fakeSockets().open) {
    const f = fakeFetch(handler);
    const services = createServices(f.fn, new SessionManager(noLock, null), socket);
    const view = render(
        <I18nProvider lang="en">
            <AntApp>
                <ServicesProvider services={services}>
                    <QueryClientProvider client={new QueryClient({ defaultOptions: { queries: { retry: false } } })}>
                        <MemoryRouter initialEntries={[path]}>{ui}</MemoryRouter>
                    </QueryClientProvider>
                </ServicesProvider>
            </AntApp>
        </I18nProvider>,
    );
    return { ...view, ...services, calls: f.calls };
}
