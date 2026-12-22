import assert from 'node:assert/strict';
import { readFileSync } from 'node:fs';
import { test } from 'node:test';

import { errorText, setLang, t, tables, type Lang } from '../assets/scripts/core/i18n';

// Every code a service can answer a player with, from the backend's catalog
// (docs/07-protocol.md#common-error-codes), and the client's own. The
// server's message is English for developers; the player reads the client's
// text for the code, in the chosen language.
const catalog: Record<string, string[]> = JSON.parse(
    readFileSync(new URL('../../backend/pkg/apierr/codes.json', import.meta.url), 'utf8'),
);
const codes = [
    ...Object.keys(catalog).filter((code) => catalog[code].includes('game-client')),
    'NetworkError', 'BadResponse', 'ConnectionClosed', 'Timeout',
];

test('every error code has its own text in every language', () => {
    for (const lang of ['en', 'zh-TW'] as Lang[]) {
        setLang(lang);
        for (const code of codes) {
            assert.notEqual(errorText(code), t('err.unknown', { code }), `${lang} ${code}`);
        }
    }
    setLang('en');
});

// messages.ts is what `npm run messages` makes of locales/*.json.
test('the compiled texts are the locale files', () => {
    for (const lang of ['en', 'zh-TW'] as Lang[]) {
        const file = JSON.parse(readFileSync(new URL(`../locales/${lang}.json`, import.meta.url), 'utf8'));
        assert.deepEqual(tables[lang], file, `${lang}: run npm run messages`);
    }
});

test('fills placeholders', () => {
    setLang('en');
    assert.equal(t('slot.auto', { n: 5 }), 'Auto 5');
});
