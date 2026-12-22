// The back office's texts in English and Traditional Chinese, on i18next
// (docs/07-protocol.md#texts-and-translations). The texts are in
// src/locales/<lang>.json, one flat key per text, English the source. The
// language follows the browser, can be switched in the header (and on the
// sign-in page), and is remembered in localStorage. Errors are shown by their
// code (docs/07-protocol.md#common-error-codes): the server's message is
// English, for developers.
import i18next from 'i18next';
import LanguageDetector from 'i18next-browser-languagedetector';
import { useMemo, type ReactNode } from 'react';
import { initReactI18next, useTranslation } from 'react-i18next';
import { ApiError, ClientCode } from './api/errors';
import en from './locales/en.json';
import zh from './locales/zh-TW.json';

// A text that changes with a number has one key per plural form of its
// language ("x_one", "x_other"; Chinese has only "x_other") and is asked
// for by its base key with count: t('x', { count }).
type PluralForm = 'zero' | 'one' | 'two' | 'few' | 'many' | 'other';
type Base<K> = K extends `${infer B}_${PluralForm}` ? B : K;

export type MessageKey = Base<keyof typeof en>;
export type Lang = 'en' | 'zh-TW';
export const langs: Lang[] = ['en', 'zh-TW'];
/** Each language's texts by their keys, plural forms included. */
export const messages: Record<Lang, Record<string, string>> = { en, 'zh-TW': zh };

const STORAGE_KEY = 'slotdemo.admin.lang';

/** Any Chinese the browser asks for is shown in Traditional Chinese, anything else in English. */
const supported = (lng: string): Lang => (lng.toLowerCase().startsWith('zh') ? 'zh-TW' : 'en');

const i18n = i18next.createInstance();
void i18n
    .use(LanguageDetector)
    .use(initReactI18next)
    .init({
        resources: { en: { translation: en }, 'zh-TW': { translation: zh } },
        supportedLngs: langs,
        fallbackLng: 'en',
        // Keys are flat ("nav.members"), not paths into nested objects.
        keySeparator: false,
        nsSeparator: false,
        interpolation: { escapeValue: false }, // React escapes
        detection: {
            order: ['localStorage', 'navigator'],
            lookupLocalStorage: STORAGE_KEY,
            // Only a choice is remembered (setLang): a language detected from
            // the browser follows the browser when it changes.
            caches: [],
            convertDetectedLanguage: supported,
        },
        initAsync: false, // the texts are bundled: ready before the first render
    });

const current = (): Lang => supported(i18n.language ?? 'en');

/** The locale dates and numbers are written in. */
export function locale(): string {
    return current() === 'zh-TW' ? 'zh-TW' : 'en-US';
}

export type Translate = (key: MessageKey, vars?: Record<string, string | number>) => string;

/** The texts of one language, whichever is shown. */
export function translator(lang: Lang): Translate {
    const t = i18n.getFixedT(lang);
    return (key, vars) => t(key, vars ?? {});
}

/** The text for an error: its code's, or the generic one naming the code. */
export function errorText(t: Translate, err: unknown): string {
    const code = err instanceof ApiError ? err.code : ClientCode.Network;
    const key = `err.${code}` as MessageKey;
    return key in en ? t(key) : t('err.unknown', { code });
}

interface I18n {
    lang: Lang;
    t: Translate;
    setLang: (l: Lang) => void;
}

/** Gives the pages their texts. lang, for tests, starts in that language rather than the one detected. */
export function I18nProvider({ children, lang }: { children: ReactNode; lang?: Lang }) {
    if (lang && i18n.language !== lang) void i18n.changeLanguage(lang);
    return children;
}

export function useI18n(): I18n {
    const { t } = useTranslation(undefined, { i18n });
    const lang = current();
    // t changes with the language: pages may keep it in a hook's dependencies.
    return useMemo(
        () => ({
            lang,
            t: (key, vars) => t(key, vars ?? {}),
            setLang: (l) => {
                globalThis.localStorage?.setItem(STORAGE_KEY, l);
                void i18n.changeLanguage(l);
            },
        }),
        [lang, t],
    );
}
