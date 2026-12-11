// Pure formatting and validation helpers (no engine imports, unit tested).

/** Formats cents as credits: 1234567 → "12,345.67" (1 credit = 100 cents). */
export function credits(cents: number): string {
    const neg = cents < 0;
    const abs = Math.abs(Math.trunc(cents));
    const whole = Math.floor(abs / 100).toString().replace(/\B(?=(\d{3})+(?!\d))/g, ',');
    const frac = (abs % 100).toString().padStart(2, '0');
    return `${neg ? '-' : ''}${whole}.${frac}`;
}

export function isEmail(s: string): boolean {
    return /^[^\s@]+@[^\s@]+\.[^\s@]+$/.test(s) && s.length <= 254;
}

/** Mirrors frameworks/security.ValidatePasswordPolicy: 8–128 characters with a letter and a digit (Unicode). */
export function isStrongPassword(s: string): boolean {
    // Array.from, not [...s]: Cocos' loose Babel build turns a string spread
    // into [s], whose length is 1.
    const n = Array.from(s).length;
    return n >= 8 && n <= 128 && /\p{L}/u.test(s) && /\p{Nd}/u.test(s);
}

export function isOtp(s: string): boolean {
    return /^\d{6}$/.test(s);
}

/** A spin request id: 8–40 characters of [A-Za-z0-9_-] (docs/07-protocol.md). */
export function newReqId(): string {
    const bytes = new Uint8Array(12);
    globalThis.crypto.getRandomValues(bytes);
    return Array.from(bytes, (b) => b.toString(16).padStart(2, '0')).join('');
}

/** Signed credits for ledger amounts: 150 → "+1.50", -100 → "-1.00". */
export function signedCredits(cents: number): string {
    return cents > 0 ? `+${credits(cents)}` : credits(cents);
}

const pad2 = (n: number) => String(n).padStart(2, '0');

/** An API timestamp (RFC 3339) in local time: "2026-12-11 15:04". Empty for a missing or bad value. */
export function dateTime(iso: string | undefined | null): string {
    if (!iso) return '';
    const d = new Date(iso);
    if (Number.isNaN(d.getTime())) return '';
    return `${d.getFullYear()}-${pad2(d.getMonth() + 1)}-${pad2(d.getDate())} ${pad2(d.getHours())}:${pad2(d.getMinutes())}`;
}

/** A TOTP secret in groups of four for typing into an authenticator app. */
export function groupSecret(secret: string): string {
    return (secret.match(/.{1,4}/g) ?? []).join(' ');
}

/** Pages needed for total items (at least 1). */
export function pageCount(total: number, size: number): number {
    return Math.max(1, Math.ceil(total / Math.max(1, size)));
}
