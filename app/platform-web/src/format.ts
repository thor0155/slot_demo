// Money is int64 cents on the wire (docs/07-protocol.md); shown as credits.
export function credits(cents: number): string {
    return (cents / 100).toLocaleString('en-US', { minimumFractionDigits: 2, maximumFractionDigits: 2 });
}

export function signedCredits(cents: number): string {
    return (cents > 0 ? '+' : '') + credits(cents);
}

export function dateTime(iso: string | undefined, lang: string): string {
    if (!iso) return '—';
    return new Date(iso).toLocaleString(lang, { dateStyle: 'medium', timeStyle: 'short' });
}
