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
