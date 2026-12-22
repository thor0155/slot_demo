// auth service, /api/auth/v1 (docs/01-auth-service.md).
import type { HttpClient } from './http';
import type { TokenPair, UserInfo } from './session';

export interface LoginResult {
    mfa_required: boolean;
    mfa_token?: string;
    tokens?: TokenPair;
    /** With mfa_required: a request to turn two-step verification off is pending until then. */
    totp_reset_due_at?: string;
    /** That request came due and turned two-step verification off at this sign-in. */
    totp_reset?: boolean;
}

/** A pending request to turn two-step verification off. */
export interface TotpResetPending {
    due_at: string;
}

/** The second step: a code from the authenticator app or a recovery code. */
export type SecondFactor = { code: string } | { recovery_code: string };

/** The profile with a new set of recovery codes, answered only this once. */
export interface TotpRecovery extends UserInfo {
    recovery_codes: string[];
}

/** The profile without the codes, to keep or cache. */
export function withoutCodes({ recovery_codes: _, ...user }: TotpRecovery): UserInfo {
    return user;
}

export interface TotpSetup {
    secret: string;
    otpauth_uri: string;
}

export class AuthApi {
    constructor(private readonly http: HttpClient) {}

    /** lang is the language the player's mails are written in. */
    register(email: string, password: string, nickname: string, lang: string): Promise<void> {
        return this.http.post('/register', { email, password, nickname, lang }, false);
    }

    verify(email: string, password: string, code: string): Promise<TokenPair> {
        return this.http.post('/register/verify', { email, password, code }, false);
    }

    resend(email: string): Promise<void> {
        return this.http.post('/register/resend', { email }, false);
    }

    login(email: string, password: string): Promise<LoginResult> {
        return this.http.post('/login', { email, password }, false);
    }

    loginMfa(mfaToken: string, factor: SecondFactor): Promise<TokenPair> {
        return this.http.post('/login/mfa', { mfa_token: mfaToken, ...factor }, false);
    }

    /** At the second step, with no app and no recovery code: turn two-step verification off after the wait. */
    requestTotpReset(mfaToken: string): Promise<TotpResetPending> {
        return this.http.post('/login/totp-reset', { mfa_token: mfaToken }, false);
    }

    refresh(refreshToken: string): Promise<TokenPair> {
        return this.http.post('/token/refresh', { refresh_token: refreshToken }, false);
    }

    logout(refreshToken: string): Promise<void> {
        return this.http.post('/logout', { refresh_token: refreshToken }, false);
    }

    forgotPassword(email: string): Promise<void> {
        return this.http.post('/password/forgot', { email }, false);
    }

    resetPassword(email: string, code: string, newPassword: string): Promise<void> {
        return this.http.post('/password/reset', { email, code, new_password: newPassword }, false);
    }

    me(): Promise<UserInfo> {
        return this.http.get('/me');
    }

    updateNickname(nickname: string): Promise<UserInfo> {
        return this.http.patch('/me', { nickname });
    }

    /** Writes the player's mails in lang from now on. */
    updateLang(lang: string): Promise<UserInfo> {
        return this.http.patch('/me', { lang });
    }

    /** Signs out every other session; answers a new token pair for this one. */
    changePassword(oldPassword: string, newPassword: string): Promise<TokenPair> {
        return this.http.post('/me/password', { old_password: oldPassword, new_password: newPassword });
    }

    /** reenroll: the token of a recovery-code sign-in, to replace the authenticator while TOTP is on. */
    totpSetup(reenroll?: string): Promise<TotpSetup> {
        return this.http.post('/me/totp/setup', reenroll ? { reenroll_token: reenroll } : undefined);
    }

    /** Turns two-step verification on (or replaces the authenticator); answers the recovery codes. */
    totpEnable(code: string, reenroll?: string): Promise<TotpRecovery> {
        return this.http.post('/me/totp/enable', reenroll ? { code, reenroll_token: reenroll } : { code });
    }

    /** Cancels a pending request to turn two-step verification off. */
    cancelTotpReset(): Promise<UserInfo> {
        return this.http.delete('/me/totp/reset');
    }

    totpDisable(factor: SecondFactor): Promise<UserInfo> {
        return this.http.post('/me/totp/disable', factor);
    }

    /** A new set of recovery codes (the old set stops working); needs an app code. */
    newRecoveryCodes(code: string): Promise<TotpRecovery> {
        return this.http.post('/me/totp/recovery-codes', { code });
    }
}
