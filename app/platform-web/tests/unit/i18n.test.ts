import { describe, expect, it } from 'vitest';
import { ApiError } from '../../src/api/errors';
import { errorText, translator } from '../../src/i18n';
import { serverCodes } from './codes';
import { localeProblems } from './locales';

describe('i18n', () => {
    it('has the same texts, plural forms and placeholders in every language', () => {
        expect(localeProblems()).toEqual([]);
    });

    it('picks the plural form of the language', () => {
        expect(translator('en')('security.codesLeft', { count: 1 })).toBe('1 recovery code left');
        expect(translator('en')('security.codesLeft', { count: 9 })).toBe('9 recovery codes left');
        expect(translator('zh-TW')('security.codesLeft', { count: 1 })).toBe('剩餘救援碼：1 組');
    });

    it('fills placeholders', () => {
        expect(translator('en')('register.verifyHint', { email: 'x@y.z' })).toContain('x@y.z');
    });

    // Every code a service can answer a player with, from the backend's catalog
    // (docs/07-protocol.md#common-error-codes), and the client's own. The
    // server's message is English for developers; the player reads the
    // client's text for the code, in the chosen language.
    const codes = [...serverCodes('platform-web'), 'NetworkError', 'BadResponse', 'ConnectionClosed', 'Timeout'];

    it.each(['en', 'zh-TW'] as const)('has its own text for every error code in %s', (lang) => {
        const t = translator(lang);
        for (const code of codes) {
            expect(errorText(t, new ApiError(code, 'raw')), code).not.toBe(t('err.unknown', { code }));
        }
    });

    it('gives every error a readable text', () => {
        const t = translator('zh-TW');
        expect(errorText(t, new ApiError('SomethingNew', 'raw'))).not.toBe('');
        expect(errorText(t, new TypeError('boom'))).not.toBe('');
    });
});
