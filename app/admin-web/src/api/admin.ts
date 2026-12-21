// The admin API (docs/04-admin-service.md).
import type { Dashboard, Feed } from '../live/protocol';
import { CSRF_HEADER, HttpClient, type Download, type ListResult, type Query } from './http';

export type Role = 'super_admin' | 'finance' | 'operator' | 'viewer';
export type Permission =
    | 'admins.manage'
    | 'audit.view'
    | 'members.view'
    | 'members.status'
    | 'members.kick'
    | 'members.totp_reset'
    | 'catalog.manage'
    | 'wallet.adjust'
    | 'wallet.bonus'
    | 'wallet.adjust.unlimited'
    | 'reports.view'
    | 'recon.manage';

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
    /** On the admin's own view: an adjustment of more credits waits for a second admin; null when none waits. */
    approval_threshold?: number | null;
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

/** expired: still pending past expires_at; approving: a second admin is moving the money. */
export type RequestStatus = 'pending' | 'approving' | 'approved' | 'rejected' | 'expired';

/** An adjustment over the threshold: it waits for a second admin, and only the approval moves the money. */
export interface AdjustRequest {
    id: string;
    member_id: string;
    member_email: string;
    kind: AdjustKind;
    /** Cents. */
    amount: number;
    reason: string;
    status: RequestStatus;
    requested_by: string;
    requested_by_email: string;
    created_at: string;
    expires_at: string;
    decided_by?: string;
    decided_by_email?: string;
    decided_at?: string;
    decision_reason?: string;
    /** The approval's ledger entry. */
    ledger_id?: string;
}

/** The answer to an adjustment: the ledger entry, or (over the threshold) the request. */
export function isRequest(r: LedgerEntry | AdjustRequest): r is AdjustRequest {
    return 'status' in r;
}

export interface ApprovalQuery {
    status?: RequestStatus | 'all';
    page?: number;
    size?: number;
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

/** Reporting days, YYYY-MM-DD, both included. */
export interface DayRange {
    from: string;
    to: string;
}

export type ReportGroup = 'day' | 'month' | 'year';

/** Gaming figures in cents; rtp is wins / bets. */
export interface Figures {
    bets: number;
    wins: number;
    ggr: number;
    rtp: number;
    rounds: number;
    players: number;
}

/** One period of the revenue report; closed: its figures no longer change. */
export interface RevenuePeriod extends Figures {
    /** 2026-12-14, 2026-12 or 2026. */
    period: string;
    bonuses: number;
    ngr: number;
    adjustments: number;
    deposits: number;
    new_wallets: number;
    closed: boolean;
}

export interface GameFigures extends Figures {
    game_code: string;
    /** Empty for a game no longer in the catalog. */
    provider: string;
}

export type PlayerSort = 'ggr' | 'bets' | 'wins';

export interface TopPlayer {
    rank: number;
    user_id: string;
    email: string;
    nickname: string;
    bets: number;
    wins: number;
    ggr: number;
    rounds: number;
}

/** One row of the cash report: paid_amount in (simulated) TWD, credited_credits in cents. */
export interface PaymentPeriod {
    period: string;
    pack_code?: string;
    created: number;
    paid: number;
    paid_amount: number;
    credited: number;
    credited_credits: number;
    failed: number;
    expired: number;
    closed: boolean;
}

export type ReconKind = 'provider' | 'platform';
export type RunStatus = 'running' | 'done' | 'failed';
export type ItemStatus = 'open' | 'resolved' | 'cleared';

export interface ReconRun {
    id: string;
    day: string;
    kind: ReconKind;
    status: RunStatus;
    matched: number;
    issues: number;
    cleared: number;
    /** "schedule", or "admin:<id>". */
    started_by: string;
    error?: string;
    started_at: string;
    finished_at: string | null;
}

/** An issue of a day and kind: each side's record, null when that side has none. */
export interface ReconItem {
    id: string;
    day: string;
    kind: ReconKind;
    issue: string;
    key: string;
    order_id: string;
    trade_no: string;
    ours: Record<string, unknown> | null;
    theirs: Record<string, unknown> | null;
    status: ItemStatus;
    first_run_id: string;
    last_run_id: string;
    resolved_by?: string;
    resolved_at?: string | null;
    note?: string;
    updated_at: string;
}

export interface RunQuery {
    page?: number;
    size?: number;
    kind?: ReconKind;
    from?: string;
    to?: string;
}

/** The grant of a fresh TOTP code (docs/04-admin-service.md#step-up). */
export interface StepUpGrant {
    step_up_token: string;
    until: string;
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

    /** A fresh TOTP code for the sensitive actions: a grant for a few minutes. */
    stepUp(code: string): Promise<StepUpGrant> {
        return this.http.post('/me/step-up', { code });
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

    adjustWallet(id: string, a: Adjustment): Promise<LedgerEntry | AdjustRequest> {
        return this.http.post(`/members/${encodeURIComponent(id)}/wallet/adjust`, a);
    }

    /** The adjustment requests; by default the pending ones. */
    approvals(q: ApprovalQuery): Promise<ListResult<AdjustRequest>> {
        return this.http.list('/approvals', { ...q });
    }

    /** Moves the money (needs a fresh code: step-up); never by whoever asked. */
    approveRequest(id: string): Promise<AdjustRequest> {
        return this.http.post(`/approvals/${encodeURIComponent(id)}/approve`);
    }

    /** Refuses the request, or withdraws one's own. */
    rejectRequest(id: string, reason: string): Promise<AdjustRequest> {
        return this.http.post(`/approvals/${encodeURIComponent(id)}/reject`, { reason });
    }

    /**
     * Turns the member's 2FA off (needs a fresh code: step-up). The key is
     * one per dialog: a retry finds the reset it made, recorded once.
     */
    resetMemberTotp(id: string, reason: string, key: string): Promise<Member> {
        return this.http.post(`/members/${encodeURIComponent(id)}/totp/reset`, { reason, idempotency_key: key });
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

    revenue(r: DayRange, group: ReportGroup): Promise<RevenuePeriod[]> {
        return this.http.get('/reports/revenue', { ...r, group });
    }

    /** The games of the range; group is the revenue report's, which sets the range's limit. */
    gameReport(r: DayRange, group: ReportGroup): Promise<GameFigures[]> {
        return this.http.get('/reports/games', { ...r, group });
    }

    topPlayers(r: DayRange, sort: PlayerSort, limit: number): Promise<TopPlayer[]> {
        return this.http.get('/reports/players', { ...r, sort, limit });
    }

    paymentReport(r: DayRange, group: ReportGroup, byPack: boolean): Promise<PaymentPeriod[]> {
        return this.http.get('/reports/payments', { ...r, group, by: byPack ? 'pack' : undefined });
    }

    /** A report as a CSV file; the export is written to the audit log. */
    reportCsv(report: 'revenue' | 'games' | 'players' | 'payments', query: Query): Promise<Download> {
        return this.http.download(`/reports/${report}`, { ...query, format: 'csv' });
    }

    reconRuns(q: RunQuery): Promise<ListResult<ReconRun>> {
        return this.http.list('/reconciliations', { ...q });
    }

    reconRun(id: string): Promise<ReconRun> {
        return this.http.get(`/reconciliations/${encodeURIComponent(id)}`);
    }

    /** Starts a run, which goes on in the background: follow it with reconRun. */
    startRecon(day: string, kind: ReconKind): Promise<ReconRun> {
        return this.http.post('/reconciliations', { day, kind });
    }

    /** The issues of the run's day and kind as they stand now. */
    reconItems(runId: string, status?: ItemStatus): Promise<ReconItem[]> {
        return this.http.get(`/reconciliations/${encodeURIComponent(runId)}/items`, { status });
    }

    resolveItem(id: string, note: string): Promise<ReconItem> {
        return this.http.post(`/reconciliations/items/${encodeURIComponent(id)}/resolve`, { note });
    }
}
