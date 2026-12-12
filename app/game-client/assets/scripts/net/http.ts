// fetch wrapper for game's REST API (docs/07-protocol.md): unwraps the
// {data} / {error} envelope and adds the game session token. A game session
// cannot be refreshed: a token the server refuses ends it.
import { ApiError, ClientCode } from './errors';
import { Session } from './session';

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

interface Options {
    query?: Query;
    body?: unknown;
    /** Sends the access token (default true). */
    auth?: boolean;
}

/** Codes that mean the session token is no longer good. */
const AUTH_ENDED = new Set(['TokenExpired', 'InvalidToken']);

export type FetchFn = (input: string, init?: RequestInit) => Promise<Response>;

export class HttpClient {
    constructor(
        readonly baseUrl: string,
        private readonly session: Session | null,
        private readonly fetchFn: FetchFn = (input, init) => fetch(input, init),
    ) {}

    get<T>(path: string, query?: Query): Promise<T> {
        return this.send<T>('GET', path, { query }).then((r) => r.data);
    }

    list<T>(path: string, query?: Query): Promise<ListResult<T>> {
        return this.send<T[]>('GET', path, { query }).then((r) => ({
            items: r.data ?? [],
            page: r.page ?? { page: 1, size: 0, total: 0 },
        }));
    }

    post<T>(path: string, body?: unknown, auth = true): Promise<T> {
        return this.send<T>('POST', path, { body, auth }).then((r) => r.data);
    }

    private async send<T>(method: string, path: string, opts: Options): Promise<{ data: T; page?: PageInfo }> {
        const auth = opts.auth !== false && this.session !== null;
        try {
            return await this.once<T>(method, path, opts, auth);
        } catch (err) {
            if (auth && err instanceof ApiError && AUTH_ENDED.has(err.code)) {
                this.session!.clear();
            }
            throw err;
        }
    }

    private async once<T>(method: string, path: string, opts: Options, auth: boolean): Promise<{ data: T; page?: PageInfo }> {
        const headers: Record<string, string> = { Accept: 'application/json' };
        if (opts.body !== undefined) {
            headers['Content-Type'] = 'application/json';
        }
        if (auth && this.session!.accessToken) {
            headers.Authorization = `Bearer ${this.session!.accessToken}`;
        }
        let res: Response;
        try {
            res = await this.fetchFn(this.baseUrl + path + queryString(opts.query), {
                method,
                headers,
                body: opts.body === undefined ? undefined : JSON.stringify(opts.body),
            });
        } catch (err) {
            throw new ApiError(ClientCode.Network, String(err));
        }
        if (res.status === 204) {
            return { data: undefined as T };
        }
        let body: { data?: T; page?: PageInfo; error?: { code: string; message: string; request_id?: string } };
        try {
            body = await res.json();
        } catch {
            throw new ApiError(ClientCode.BadResponse, `HTTP ${res.status}`, res.status);
        }
        if (!res.ok || body.error) {
            const e = body.error;
            throw new ApiError(e?.code ?? ClientCode.BadResponse, e?.message ?? `HTTP ${res.status}`, res.status, e?.request_id);
        }
        return { data: body.data as T, page: body.page };
    }
}

function queryString(q?: Query): string {
    if (!q) {
        return '';
    }
    const parts: string[] = [];
    for (const [k, v] of Object.entries(q)) {
        if (v !== undefined && v !== null && v !== '') {
            parts.push(`${encodeURIComponent(k)}=${encodeURIComponent(String(v))}`);
        }
    }
    return parts.length ? `?${parts.join('&')}` : '';
}
