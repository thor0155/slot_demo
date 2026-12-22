import type { Role } from './api/admin';
import { locale, type MessageKey } from './i18n';

export { errorText } from './i18n';

/** A time in the language shown. */
export function dateTime(iso: string | null | undefined): string {
    if (!iso) return '—';
    return new Date(iso).toLocaleString(locale(), { dateStyle: 'medium', timeStyle: 'short' });
}

/** The text of a role: t(roleLabel[role]). */
export const roleLabel: Record<Role, MessageKey> = {
    super_admin: 'role.super_admin',
    finance: 'role.finance',
    operator: 'role.operator',
    viewer: 'role.viewer',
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
