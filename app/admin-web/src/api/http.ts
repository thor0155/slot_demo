// fetch wrapper for the admin API (docs/07-protocol.md): unwraps the
// {data} / {error} envelope and adds the bearer token. The access token lives
// in memory only; the refresh token is an HttpOnly cookie the browser sends
// to /auth alone (docs/06-admin-web.md#security). A request whose access
// token has expired refreshes once and is retried. A sensitive action
// refused for want of a fresh TOTP code (StepUpRequired) asks the admin for
// one once and is retried with the grant (X-Step-Up).
import { ApiError, ClientCode } from './errors';

export interface PageInfo {
    page: number;
    size: number;
    total: number;
}

export interface ListResult<T> {
    items: T[];
    page: PageInfo;
}

export type Query = Record<string, string | number | boolean | undefined | null>;

/** A file answer: its contents and the name the server gave it. */
export interface Download {
    blob: Blob;
    filename: string;
}

export type FetchFn = (input: string, init?: RequestInit) => Promise<Response>;

/** The tokens the client needs: the access token, and how to get a new one. */
export interface TokenSource {
    readonly accessToken: string;
    /** Resolves false when the session has ended (the refresh was refused). */
    refresh(): Promise<boolean>;
    /** The open grant of a fresh TOTP code, sent as X-Step-Up; "" for none. */
    readonly stepUpToken?: string;
    /**
     * Gets a new grant after one was refused (refused: the token the request
     * carried): asks the admin for a code. Resolves false if they cancel.
     */
    stepUp?(refused: string): Promise<boolean>;
}

export const STEP_UP_HEADER = 'X-Step-Up';

/** Refresh and logout need it: a cross-site form cannot send it (CSRF). */
export const CSRF_HEADER = { 'X-Requested-With': 'XMLHttpRequest' };

export class HttpClient {
    constructor(
        readonly baseUrl: string,
        private readonly tokens: TokenSource | null,
        private readonly fetchFn: FetchFn = (input, init) => fetch(input, init),
    ) {}

    get<T>(path: string, query?: Query): Promise<T> {
        return this.send<T>('GET', path, undefined, query).then((r) => r.data);
    }

    list<T>(path: string, query?: Query): Promise<ListResult<T>> {
        return this.send<T[]>('GET', path, undefined, query).then((r) => ({
            items: r.data ?? [],
            page: r.page ?? { page: 1, size: 0, total: 0 },
        }));
    }

    post<T>(path: string, body?: unknown): Promise<T> {
        return this.send<T>('POST', path, body).then((r) => r.data);
    }

    put<T>(path: string, body?: unknown): Promise<T> {
        return this.send<T>('PUT', path, body).then((r) => r.data);
    }

    delete<T>(path: string, body?: unknown): Promise<T> {
        return this.send<T>('DELETE', path, body).then((r) => r.data);
    }

    /** A file (a CSV export), refreshing an expired token once as send does. */
    async download(path: string, query?: Query): Promise<Download> {
        try {
            return await this.file(path, query);
        } catch (err) {
            if (this.tokens && err instanceof ApiError && err.code === 'TokenExpired' && (await this.tokens.refresh())) {
                return this.file(path, query);
            }
            throw err;
        }
    }

    private async file(path: string, query?: Query): Promise<Download> {
        const headers: Record<string, string> = {};
        if (this.tokens?.accessToken) headers.Authorization = `Bearer ${this.tokens.accessToken}`;
        let res: Response;
        try {
            res = await this.fetchFn(this.baseUrl + path + queryString(query), { method: 'GET', headers, credentials: 'same-origin' });
        } catch (err) {
            throw new ApiError(ClientCode.Network, String(err));
        }
        if (!res.ok) {
            let e: { code?: string; message?: string; request_id?: string } | undefined;
            try {
                e = (await res.json()).error;
            } catch {
                // not the envelope
            }
            throw new ApiError(e?.code ?? ClientCode.BadResponse, e?.message ?? `HTTP ${res.status}`, res.status, e?.request_id);
        }
        const name = /filename="([^"]+)"/.exec(res.headers.get('Content-Disposition') ?? '')?.[1] ?? 'export.csv';
        return { blob: await res.blob(), filename: name };
    }

    /** A request, retried once after a refresh and once after a step-up. */
    private async send<T>(method: string, path: string, body?: unknown, query?: Query): Promise<{ data: T; page?: PageInfo }> {
        let refreshed = false;
        let steppedUp = false;
        for (;;) {
            const grant = this.tokens?.stepUpToken ?? '';
            try {
                return await this.raw<T>(method, path, { body, query, bearer: true });
            } catch (err) {
                if (!this.tokens || !(err instanceof ApiError)) throw err;
                if (err.code === 'TokenExpired' && !refreshed) {
                    refreshed = true;
                    if (await this.tokens.refresh()) continue;
                } else if (err.code === 'StepUpRequired' && !steppedUp && this.tokens.stepUp) {
                    steppedUp = true;
                    if (await this.tokens.stepUp(grant)) continue;
                }
                throw err;
            }
        }
    }

    /**
     * One request, no retry. headers are added; bearer sends the access token.
     * body goes as JSON, or a Blob (a file) as it is, with its own type.
     */
    async raw<T>(
        method: string,
        path: string,
        opts: { body?: unknown; query?: Query; bearer?: boolean; headers?: Record<string, string> } = {},
    ): Promise<{ data: T; page?: PageInfo }> {
        const headers: Record<string, string> = { Accept: 'application/json', ...opts.headers };
        const blob = opts.body instanceof Blob ? opts.body : null;
        if (blob) headers['Content-Type'] = blob.type || 'application/octet-stream';
        else if (opts.body !== undefined) headers['Content-Type'] = 'application/json';
        if (opts.bearer && this.tokens?.accessToken) headers.Authorization = `Bearer ${this.tokens.accessToken}`;
        if (opts.bearer && this.tokens?.stepUpToken) headers[STEP_UP_HEADER] = this.tokens.stepUpToken;
        let res: Response;
        try {
            res = await this.fetchFn(this.baseUrl + path + queryString(opts.query), {
                method,
                headers,
                body: blob ?? (opts.body === undefined ? undefined : JSON.stringify(opts.body)),
                credentials: 'same-origin',
            });
        } catch (err) {
            throw new ApiError(ClientCode.Network, String(err));
        }
        if (res.status === 204) return { data: undefined as T };
        let env: { data?: T; page?: PageInfo; error?: { code: string; message: string; request_id?: string } };
        try {
            env = await res.json();
        } catch {
            throw new ApiError(ClientCode.BadResponse, `HTTP ${res.status}`, res.status);
        }
        if (!res.ok || env.error) {
            const e = env.error;
            throw new ApiError(e?.code ?? ClientCode.BadResponse, e?.message ?? `HTTP ${res.status}`, res.status, e?.request_id);
        }
        return { data: env.data as T, page: env.page };
    }
}

function queryString(q?: Query): string {
    if (!q) return '';
    const parts: string[] = [];
    for (const [k, v] of Object.entries(q)) {
        if (v !== undefined && v !== null && v !== '') parts.push(`${encodeURIComponent(k)}=${encodeURIComponent(String(v))}`);
    }
    return parts.length ? `?${parts.join('&')}` : '';
}
