import type { Role } from './api/admin';
import { ApiError, ClientCode } from './api/errors';

export function dateTime(iso: string | null | undefined): string {
    if (!iso) return '—';
    return new Date(iso).toLocaleString('en-US', { dateStyle: 'medium', timeStyle: 'short' });
}

export const roleLabel: Record<Role, string> = {
    super_admin: 'Super admin',
    operator: 'Operator',
    viewer: 'Viewer',
};

export const roleColor: Record<Role, string> = {
    super_admin: 'volcano',
    operator: 'geekblue',
    viewer: 'default',
};

const messages: Record<string, string> = {
    InvalidCredentials: 'Wrong email or password.',
    InvalidOTP: 'That code is wrong or was already used. Wait for the next one.',
    InvalidToken: 'This sign-in has expired. Start again.',
    TooManyRequests: 'Too many attempts. Try again in a few minutes.',
    InvalidPassword: 'The current password is wrong.',
    WeakPassword: 'Use 8 to 128 characters with letters and digits.',
    [ClientCode.Network]: 'The server cannot be reached.',
};

/** A message for an error: known codes in plain words, else the server's own. */
export function errorText(err: unknown): string {
    if (!(err instanceof ApiError)) return messages[ClientCode.Network];
    return messages[err.code] ?? (err.message || err.code);
}
