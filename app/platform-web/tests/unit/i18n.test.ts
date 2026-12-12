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

    it('gives every error a readable text', () => {
        const t = translator('zh-TW');
        expect(errorText(t, new ApiError('SomethingNew', 'raw'))).not.toBe('');
        expect(errorText(t, new TypeError('boom'))).not.toBe('');
    });
});
