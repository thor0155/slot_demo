// The admin API (docs/04-admin-service.md).
import type { Dashboard, Feed } from '../live/protocol';
import { CSRF_HEADER, HttpClient, type ListResult } from './http';

export type Role = 'super_admin' | 'operator' | 'viewer';
export type Permission =
    | 'admins.manage'
    | 'audit.view'
    | 'members.view'
    | 'members.status'
    | 'members.kick'
    | 'catalog.manage'
    | 'wallet.adjust'
    | 'wallet.adjust.unlimited';

export interface Admin {
    id: string;
    email: string;
    name: string;
    role: Role;
    status: 'active' | 'disabled';
    totp_enabled: boolean;
    permissions: Permission[];
    /** On the admin's own view: credits per wallet adjustment; null when unlimited or not allowed. */
    adjust_limit?: number | null;
    last_login_at: string | null;
    created_at: string;
}

/** The answer to a password: a TOTP code next, or TOTP enrollment on a first login. */
export interface LoginStep {
    mfa_required?: boolean;
    mfa_token?: string;
    enroll_required?: boolean;
    enroll_token?: string;
    secret?: string;
    otpauth_uri?: string;
}

/** A started session; the refresh token is the HttpOnly cookie, never here. */
export interface Session {
    access_token: string;
    token_type: string;
    expires_in: number;
    admin: Admin;
}

export interface RoleInfo {
    role: Role;
    permissions: Permission[];
}

export interface AuditLog {
    id: string;
    admin_id: string;
    admin_email: string;
    action: string;
    target_type: string;
    target_id: string;
    before: Record<string, unknown> | null;
    after: Record<string, unknown> | null;
    reason: string;
    ip: string;
    created_at: string;
}

export interface AuditQuery {
    page?: number;
    size?: number;
    action?: string;
    target_type?: string;
    target_id?: string;
    admin_id?: string;
}

export interface NewAdmin {
    email: string;
    name: string;
    role: Role;
    password: string;
    reason?: string;
}

export interface AdminChange {
    name?: string;
    role?: Role;
    status?: 'active' | 'disabled';
    reason?: string;
}

export type MemberStatus = 'pending' | 'active' | 'banned';

export interface Member {
    id: string;
    email: string;
    nickname: string;
    status: MemberStatus;
    totp_enabled: boolean;
    last_login_at?: string | null;
    created_at: string;
}

export interface LoginRecord {
    ip: string;
    user_agent: string;
    result: string;
    created_at: string;
}

/** Balances are in cents (1 credit = 100). */
export interface Wallet {
    balance: number;
    updated_at: string;
}

export interface MemberDetail extends Member {
    last_login_ip: string;
    failed_login_count: number;
    locked_until?: string | null;
    recent_logins: LoginRecord[];
    /** None while pending: a wallet opens when the member is verified. */
    wallet: Wallet | null;
}

export interface MemberQuery {
    page?: number;
    size?: number;
    keyword?: string;
    status?: MemberStatus;
}

export type LedgerType = 'signup_bonus' | 'bet' | 'payout' | 'bet_rollback' | 'deposit' | 'bonus' | 'admin_adjust';

export interface LedgerEntry {
    id: string;
    user_id: string;
    type: LedgerType;
    amount: number;
    balance_after: number;
    ref_type: string;
    ref_id: string;
    operator: string;
    remark: string;
    created_at: string;
}

export interface Round {
    id: string;
    user_id: string;
    game_code: string;
    bet: number;
    win: number;
    is_free_spin: boolean;
    balance_after: number;
    created_at: string;
    result?: unknown;
}

export type OrderStatus = 'pending' | 'paid' | 'credited' | 'failed' | 'expired';

export interface PaymentOrder {
    id: string;
    user_id: string;
    pack_code: string;
    /** The price in (simulated) TWD. */
    amount: number;
    credits: number;
    status: OrderStatus;
    provider: string;
    provider_trade_no: string;
    credit_attempts: number;
    credit_error?: string;
    paid_at?: string | null;
    credited_at?: string | null;
    created_at: string;
}

/** Filters of the record queries; from/to are RFC 3339 times, [from, to). */
export interface RecordQuery {
    page?: number;
    size?: number;
    user_id?: string;
    from?: string;
    to?: string;
    type?: LedgerType;
    game_code?: string;
    min_win?: number;
    id?: string;
    status?: OrderStatus;
}

/**
 * A bonus is a gift (a credit, counted against NGR in the reports); a
 * correction fixes a mistake either way.
 */
export type AdjustKind = 'bonus' | 'correction';

export interface Adjustment {
    kind: AdjustKind;
    /** Cents: positive credits the wallet, negative debits it. */
    amount: number;
    reason: string;
    /** One per confirmed adjustment: a retry with it is applied once. */
    idempotency_key: string;
}

export type GameStatus = 'active' | 'maintenance' | 'hidden';

/** A catalog entry; icon_url is admin's own path to the icon, null without one. */
export interface Game {
    code: string;
    provider: string;
    name: string;
    status: GameStatus;
    sort: number;
    launch_url: string;
    icon_url: string | null;
    created_at: string;
    updated_at: string;
}

/** Every field of a game; a game never changes provider. */
export interface GameInput {
    provider: string;
    name: string;
    status: GameStatus;
    sort: number;
    launch_url: string;
    reason?: string;
    /** Adding a new game: a game with the code already is a conflict, not replaced. */
    create?: boolean;
}

export interface Provider {
    code: string;
    name: string;
    status: string;
}

/** A line the lobby shows from starts_at (or at once) until ends_at (or for good). */
export interface Announcement {
    id: string;
    text: string;
    sort: number;
    starts_at: string | null;
    ends_at: string | null;
    operator: string;
    created_at: string;
    updated_at: string;
}

export interface AnnouncementInput {
    text: string;
    sort: number;
    starts_at: string | null;
    ends_at: string | null;
}

export interface NewAnnouncement extends AnnouncementInput {
    /** One per new announcement: a retry with it adds it once. */
    idempotency_key: string;
}

export class AdminApi {
    constructor(readonly http: HttpClient) {}

    login(email: string, password: string): Promise<LoginStep> {
        return this.http.raw<LoginStep>('POST', '/auth/login', { body: { email, password } }).then((r) => r.data);
    }

    loginMfa(mfaToken: string, code: string): Promise<Session> {
        return this.http.raw<Session>('POST', '/auth/login/mfa', { body: { mfa_token: mfaToken, code } }).then((r) => r.data);
    }

    enroll(enrollToken: string, code: string): Promise<Session> {
        return this.http.raw<Session>('POST', '/auth/totp/enable', { body: { enroll_token: enrollToken, code } }).then((r) => r.data);
    }

    /** Rotates the refresh cookie for a new session. */
    refresh(): Promise<Session> {
        return this.http.raw<Session>('POST', '/auth/refresh', { headers: CSRF_HEADER }).then((r) => r.data);
    }

    logout(): Promise<void> {
        return this.http.raw<void>('POST', '/auth/logout', { headers: CSRF_HEADER }).then(() => undefined);
    }

    me(): Promise<Admin> {
        return this.http.get('/me');
    }

    /** Ends every other session; this one goes on with the session returned. */
    changePassword(current: string, next: string): Promise<Session> {
        return this.http.put('/me/password', { current_password: current, new_password: next });
    }

    admins(page: number, size: number): Promise<ListResult<Admin>> {
        return this.http.list('/admins', { page, size });
    }

    createAdmin(a: NewAdmin): Promise<Admin> {
        return this.http.post('/admins', a);
    }

    updateAdmin(id: string, change: AdminChange): Promise<Admin> {
        return this.http.put(`/admins/${encodeURIComponent(id)}`, change);
    }

    resetTotp(id: string, reason: string): Promise<Admin> {
        return this.http.post(`/admins/${encodeURIComponent(id)}/totp/reset`, { reason });
    }

    roles(): Promise<RoleInfo[]> {
        return this.http.get('/roles');
    }

    auditLogs(q: AuditQuery): Promise<ListResult<AuditLog>> {
        return this.http.list('/audit-logs', { ...q });
    }

    members(q: MemberQuery): Promise<ListResult<Member>> {
        return this.http.list('/members', { ...q });
    }

    member(id: string): Promise<MemberDetail> {
        return this.http.get(`/members/${encodeURIComponent(id)}`);
    }

    setMemberStatus(id: string, status: 'active' | 'banned', reason: string): Promise<Member> {
        return this.http.put(`/members/${encodeURIComponent(id)}/status`, { status, reason });
    }

    adjustWallet(id: string, a: Adjustment): Promise<LedgerEntry> {
        return this.http.post(`/members/${encodeURIComponent(id)}/wallet/adjust`, a);
    }

    /** Ends the member's game sessions; the answer is how many there were. */
    kickMember(id: string, reason: string): Promise<{ sessions: number }> {
        return this.http.post(`/members/${encodeURIComponent(id)}/kick`, { reason });
    }

    /** The live dashboard's figures now; the WebSocket keeps them current. */
    dashboard(): Promise<Dashboard> {
        return this.http.get('/dashboard/summary');
    }

    /** The latest rounds and big wins, newest first. */
    dashboardFeed(): Promise<Feed> {
        return this.http.get('/dashboard/feed');
    }

    /** Members with a game session open, newest member first; page.total counts them all. */
    online(page: number, size: number): Promise<ListResult<Member>> {
        return this.http.list('/players/online', { page, size });
    }

    games(): Promise<Game[]> {
        return this.http.get('/games');
    }

    /** Adds the game, or replaces every field of it. */
    putGame(code: string, g: GameInput): Promise<Game> {
        return this.http.put(`/games/${encodeURIComponent(code)}`, g);
    }

    /** A square PNG, JPEG or WebP, 256 to 1024 pixels a side. */
    putGameIcon(code: string, icon: Blob): Promise<Game> {
        return this.http.put(`/games/${encodeURIComponent(code)}/icon`, icon);
    }

    deleteGame(code: string, reason?: string): Promise<void> {
        return this.http.delete(`/games/${encodeURIComponent(code)}`, reason ? { reason } : undefined);
    }

    providers(): Promise<Provider[]> {
        return this.http.get('/providers');
    }

    announcements(): Promise<Announcement[]> {
        return this.http.get('/announcements');
    }

    createAnnouncement(a: NewAnnouncement): Promise<Announcement> {
        return this.http.post('/announcements', a);
    }

    updateAnnouncement(id: string, a: AnnouncementInput): Promise<Announcement> {
        return this.http.put(`/announcements/${encodeURIComponent(id)}`, a);
    }

    deleteAnnouncement(id: string): Promise<void> {
        return this.http.delete(`/announcements/${encodeURIComponent(id)}`);
    }

    ledger(q: RecordQuery): Promise<ListResult<LedgerEntry>> {
        return this.http.list('/ledger', { ...q });
    }

    rounds(q: RecordQuery): Promise<ListResult<Round>> {
        return this.http.list('/rounds', { ...q });
    }

    round(id: string): Promise<Round> {
        return this.http.get(`/rounds/${encodeURIComponent(id)}`);
    }

    payments(q: RecordQuery): Promise<ListResult<PaymentOrder>> {
        return this.http.list('/payments', { ...q });
    }
}
