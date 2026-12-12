// Game launch from the platform site (docs/11-platform-web.md): the site
// opens the client with ?launch=<one-time token>&lang=<en|zh-TW>, and the
// client trades the token for a game session (POST /api/game/v1/sessions).

export interface LaunchParams {
    token: string;
    lang: 'en' | 'zh-TW' | null;
}

/** Reads the launch token and language from a URL query string, or null without a token. */
export function readLaunch(search: string): LaunchParams | null {
    const q = new URLSearchParams(search);
    const token = q.get('launch');
    if (!token) return null;
    const lang = q.get('lang');
    return { token, lang: lang === 'en' || lang === 'zh-TW' ? lang : null };
}

/**
 * The URL without the launch token and language, so a reload or a copied
 * link does not carry the used token.
 */
export function stripLaunch(href: string): string {
    const u = new URL(href);
    u.searchParams.delete('launch');
    u.searchParams.delete('lang');
    return u.toString();
}
