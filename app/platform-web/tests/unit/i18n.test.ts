import { describe, expect, it } from 'vitest';
import { ApiError } from '../../src/api/errors';
import { errorText, messages, translator } from '../../src/i18n';

describe('i18n', () => {
    it('has the same keys and placeholders in every language', () => {
        const en = messages.en;
        for (const [lang, dict] of Object.entries(messages)) {
            expect(Object.keys(dict).sort(), lang).toEqual(Object.keys(en).sort());
            for (const k of Object.keys(en) as (keyof typeof en)[]) {
                const vars = (s: string) => (s.match(/\{\w+\}/g) ?? []).sort();
                expect(vars(dict[k]), `${lang} ${k}`).toEqual(vars(en[k]));
                expect(dict[k], `${lang} ${k}`).not.toBe('');
            }
        }
    });

    it('fills placeholders', () => {
        expect(translator('en')('register.verifyHint', { email: 'x@y.z' })).toContain('x@y.z');
    });

    // Every code a service can answer a player with (docs/07-protocol.md#common-error-codes),
    // and the client's own. The server's message is English for developers; the
    // player reads the client's text for the code, in the chosen language.
    const codes = [
        'InvalidRequest', 'Unauthorized', 'TokenExpired', 'InvalidToken', 'MfaRequired', 'Forbidden',
        'NotFound', 'Conflict', 'Failure', 'InvalidCredentials', 'InvalidOTP', 'InvalidPassword',
        'WeakPassword', 'EmailNotVerified', 'AccountBanned', 'AccountLocked', 'TooManyRequests',
        'Maintenance', 'InsufficientBalance', 'WalletUnavailable', 'SpinCancelled',
        'DepositLimitExceeded', 'ProviderUnavailable',
        'NetworkError', 'BadResponse', 'ConnectionClosed', 'Timeout',
    ];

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
