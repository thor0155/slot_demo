// The admin API (docs/04-admin-service.md).
import { CSRF_HEADER, HttpClient, type ListResult } from './http';

export type Role = 'super_admin' | 'operator' | 'viewer';
export type Permission = 'admins.manage' | 'audit.view';

export interface Admin {
    id: string;
    email: string;
    name: string;
    role: Role;
    status: 'active' | 'disabled';
    totp_enabled: boolean;
    permissions: Permission[];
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
}
