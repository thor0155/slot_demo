import assert from 'node:assert/strict';
import { test } from 'node:test';

import { errorText, setLang, t, type Lang } from '../assets/scripts/core/i18n';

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

test('every error code has its own text in every language', () => {
    for (const lang of ['en', 'zh-TW'] as Lang[]) {
        setLang(lang);
        for (const code of codes) {
            assert.notEqual(errorText(code), t('err.unknown', { code }), `${lang} ${code}`);
        }
    }
    setLang('en');
});
