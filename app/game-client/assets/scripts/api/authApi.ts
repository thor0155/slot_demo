// auth service, /api/auth/v1 (docs/01-auth-service.md).
import { HttpClient } from '../net/http';
import { TokenPair, UserInfo } from '../net/session';

export interface LoginResult {
    mfa_required: boolean;
    mfa_token?: string;
    tokens?: TokenPair;
}

export interface TotpSetup {
    secret: string;
    otpauth_uri: string;
}

export class AuthApi {
    constructor(private readonly http: HttpClient) {}

    register(email: string, password: string, nickname: string): Promise<void> {
        return this.http.post('/register', { email, password, nickname }, false);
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

    loginMfa(mfaToken: string, code: string): Promise<TokenPair> {
        return this.http.post('/login/mfa', { mfa_token: mfaToken, code }, false);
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

    /** Signs out every other session; answers a new token pair for this one. */
    changePassword(oldPassword: string, newPassword: string): Promise<TokenPair> {
        return this.http.post('/me/password', { old_password: oldPassword, new_password: newPassword });
    }

    totpSetup(): Promise<TotpSetup> {
        return this.http.post('/me/totp/setup');
    }

    totpEnable(code: string): Promise<UserInfo> {
        return this.http.post('/me/totp/enable', { code });
    }

    totpDisable(code: string): Promise<UserInfo> {
        return this.http.post('/me/totp/disable', { code });
    }
}
