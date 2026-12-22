import { fireEvent, screen } from '@testing-library/react';
import { afterEach, describe, expect, it } from 'vitest';
import { ApiError } from '../../src/api/errors';
import { errorText, messages, translator, type Lang, type MessageKey } from '../../src/i18n';
import Login from '../../src/pages/Login';
import { fail, renderWith } from './helpers';

const langs: Lang[] = ['en', 'zh-TW'];

// The codes the admin API answers with (docs/07-protocol.md), and the client's own.
const codes = [
    'InvalidRequest',
    'Unauthorized',
    'TokenExpired',
    'InvalidToken',
    'MfaRequired',
    'StepUpRequired',
    'Forbidden',
    'NotFound',
    'Conflict',
    'Failure',
    'InvalidCredentials',
    'InvalidOTP',
    'InvalidPassword',
    'WeakPassword',
    'AccountLocked',
    'TooManyRequests',
    'NetworkError',
    'BadResponse',
    'ConnectionClosed',
    'Timeout',
    // handed on from platform and payment by admin's upstream
    'RoundClosed',
    'TransactionRolledBack',
    'InsufficientBalance',
    'Maintenance',
    // admin refusals with a reason the admin can act on
    'EmailTaken',
    'LastSuperAdmin',
    'SelfChange',
    'GameExists',
    'MemberNotVerified',
    'BonusOnly',
    'AdjustLimitExceeded',
    'OwnRequest',
    'ApprovalInProgress',
    'RequestClosed',
];

// Keys the pages build at run time, so the compiler cannot check them.
const built = [
    ...['day', 'month', 'year'].flatMap((g) => [`reports.by.${g}`, `revenue.playersHint.${g}`]),
    ...['not_paid_here', 'not_on_statement', 'amount_differs', 'no_deposit', 'no_credited_order', 'credits_differ', 'not_credited'].flatMap((i) => [
        `recon.issue.${i}`,
        `recon.issue.${i}.detail`,
    ]),
];

const placeholders = (s: string) => [...s.matchAll(/\{(\w+)\}/g)].map((m) => m[1]).sort();

afterEach(() => localStorage.clear());

describe('i18n', () => {
    it('has the same placeholders in both languages', () => {
        for (const k of Object.keys(messages.en) as MessageKey[]) {
            expect(placeholders(messages['zh-TW'][k]), k).toEqual(placeholders(messages.en[k]));
        }
    });

    it('has every key the pages build', () => {
        for (const k of built) expect(messages.en, k).toHaveProperty([k]);
    });

    it.each(langs)('has its own text for every error code in %s', (lang) => {
        const t = translator(lang);
        for (const code of codes) {
            expect(errorText(t, new ApiError(code, code)), code).not.toBe(t('err.unknown', { code }));
        }
    });

    it('switches the language, server errors included, and remembers it', async () => {
        renderWith(<Login />, () => fail(401, 'InvalidCredentials'));
        fireEvent.click(screen.getByTestId('lang-switch'));
        expect(localStorage.getItem('slotdemo.admin.lang')).toBe('zh-TW');
        fireEvent.change(screen.getByLabelText(messages['zh-TW']['common.email']), { target: { value: 'root@example.test' } });
        fireEvent.change(screen.getByLabelText(messages['zh-TW']['login.password']), { target: { value: 'Passw0rd123' } });
        // antd puts a space between two CJK characters on a button
        fireEvent.click(screen.getByRole('button', { name: /繼\s?續/ }));
        expect(await screen.findByText(messages['zh-TW']['err.InvalidCredentials'])).toBeTruthy();
        // an error already shown follows a later switch too
        fireEvent.click(screen.getByTestId('lang-switch'));
        expect(await screen.findByText(messages.en['err.InvalidCredentials'])).toBeTruthy();
    });
});
