import type { Role } from './api/admin';
import { ApiError, ClientCode } from './api/errors';

export function dateTime(iso: string | null | undefined): string {
    if (!iso) return '—';
    return new Date(iso).toLocaleString('en-US', { dateStyle: 'medium', timeStyle: 'short' });
}

export const roleLabel: Record<Role, string> = {
    super_admin: 'Super admin',
    finance: 'Finance',
    operator: 'Operator',
    viewer: 'Viewer',
};

export const roleColor: Record<Role, string> = {
    super_admin: 'volcano',
    finance: 'gold',
    operator: 'geekblue',
    viewer: 'default',
};

/** Cents as credits with two decimals: 150000 → "1,500.00". */
export function credits(cents: number): string {
    return (cents / 100).toLocaleString('en-US', { minimumFractionDigits: 2, maximumFractionDigits: 2 });
}

/** A signed amount of credits: "+1,500.00" or "−20.00". */
export function signedCredits(cents: number): string {
    return (cents > 0 ? '+' : cents < 0 ? '−' : '') + credits(Math.abs(cents));
}

const messages: Record<string, string> = {
    InvalidCredentials: 'Wrong email or password.',
    InvalidOTP: 'That code is wrong or was already used. Wait for the next one.',
    StepUpRequired: 'This change needs a fresh code from your authenticator app.',
    InvalidToken: 'This sign-in has expired. Start again.',
    TooManyRequests: 'Too many attempts. Try again in a few minutes.',
    InvalidPassword: 'The current password is wrong.',
    WeakPassword: 'Use 8 to 128 characters with letters and digits.',
    InsufficientBalance: 'The balance is too low for this debit.',
    [ClientCode.Network]: 'The server cannot be reached.',
};

/** A message for an error: known codes in plain words, else the server's own. */
export function errorText(err: unknown): string {
    if (!(err instanceof ApiError)) return messages[ClientCode.Network];
    return messages[err.code] ?? (err.message || err.code);
}
