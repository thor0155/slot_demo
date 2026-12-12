// Pure formatting helpers (no engine imports, unit tested).

/** Formats cents as credits: 1234567 → "12,345.67" (1 credit = 100 cents). */
export function credits(cents: number): string {
    const neg = cents < 0;
    const abs = Math.abs(Math.trunc(cents));
    const whole = Math.floor(abs / 100).toString().replace(/\B(?=(\d{3})+(?!\d))/g, ',');
    const frac = (abs % 100).toString().padStart(2, '0');
    return `${neg ? '-' : ''}${whole}.${frac}`;
}

/** A spin request id: 8–40 characters of [A-Za-z0-9_-] (docs/07-protocol.md). */
export function newReqId(): string {
    const bytes = new Uint8Array(12);
    globalThis.crypto.getRandomValues(bytes);
    return Array.from(bytes, (b) => b.toString(16).padStart(2, '0')).join('');
}

const pad2 = (n: number) => String(n).padStart(2, '0');

/** An API timestamp (RFC 3339) in local time: "2026-12-11 15:04". Empty for a missing or bad value. */
export function dateTime(iso: string | undefined | null): string {
    if (!iso) return '';
    const d = new Date(iso);
    if (Number.isNaN(d.getTime())) return '';
    return `${d.getFullYear()}-${pad2(d.getMonth() + 1)}-${pad2(d.getDate())} ${pad2(d.getHours())}:${pad2(d.getMinutes())}`;
}

/** Pages needed for total items (at least 1). */
export function pageCount(total: number, size: number): number {
    return Math.max(1, Math.ceil(total / Math.max(1, size)));
}
