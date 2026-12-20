// TOTP codes (RFC 6238, SHA-1, 6 digits, 30 s) for the two-step verification flows.
import { createHmac } from 'node:crypto';

function base32(s: string): Buffer {
    const alphabet = 'ABCDEFGHIJKLMNOPQRSTUVWXYZ234567';
    let bits = '';
    for (const c of s.replace(/=+$/, '').toUpperCase()) bits += alphabet.indexOf(c).toString(2).padStart(5, '0');
    const out: number[] = [];
    for (let i = 0; i + 8 <= bits.length; i += 8) out.push(parseInt(bits.slice(i, i + 8), 2));
    return Buffer.from(out);
}

export function step(at = Date.now()): number {
    return Math.floor(at / 1000 / 30);
}

export function totp(secret: string, s: number): string {
    const counter = Buffer.alloc(8);
    counter.writeBigUInt64BE(BigInt(s));
    const h = createHmac('sha1', base32(secret)).update(counter).digest();
    const o = h[h.length - 1] & 0xf;
    const n = ((h[o] & 0x7f) << 24) | (h[o + 1] << 16) | (h[o + 2] << 8) | h[o + 3];
    return String(n % 1_000_000).padStart(6, '0');
}
