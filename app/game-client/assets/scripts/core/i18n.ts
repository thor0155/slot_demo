// UI strings in English and Traditional Chinese. The texts are in
// locales/<lang>.json (docs/07-protocol.md#texts-and-translations), compiled
// to messages.ts. The language follows the browser, can be switched in the
// UI, and is remembered in localStorage.
import { en, zhTW, type MessageKey } from './messages';

export type { MessageKey };

export type Lang = 'en' | 'zh-TW';

export const tables: Record<Lang, Record<MessageKey, string>> = { en, 'zh-TW': zhTW };
const STORAGE_KEY = 'slotdemo.lang';

function detect(): Lang {
    try {
        const saved = globalThis.localStorage?.getItem(STORAGE_KEY);
        if (saved === 'en' || saved === 'zh-TW') return saved;
    } catch {
        // storage unavailable
    }
    const nav = (globalThis as { navigator?: { language?: string } }).navigator?.language ?? '';
    return nav.toLowerCase().startsWith('zh') ? 'zh-TW' : 'en';
}

let lang: Lang = detect();

export function currentLang(): Lang {
    return lang;
}

export function setLang(l: Lang): void {
    lang = l;
    try {
        globalThis.localStorage?.setItem(STORAGE_KEY, l);
    } catch {
        // storage unavailable
    }
}

export function t(key: MessageKey, params?: Record<string, string | number>): string {
    let s = tables[lang][key] ?? en[key] ?? key;
    if (params) {
        for (const [k, v] of Object.entries(params)) {
            s = s.split(`{{${k}}}`).join(String(v));
        }
    }
    return s;
}

/** A user-facing message for an error code, falling back to the code itself. */
export function errorText(code: string): string {
    const key = `err.${code}` as MessageKey;
    return key in en ? t(key) : t('err.unknown', { code });
}
