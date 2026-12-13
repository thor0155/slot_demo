import { cleanup, fireEvent, screen, waitFor } from '@testing-library/react';
import { afterEach, describe, expect, it } from 'vitest';
import Login from '../../src/pages/Login';
import { fail, ok, renderWith, session } from './helpers';

afterEach(cleanup);

async function password(email = 'root@example.test') {
    fireEvent.change(screen.getByLabelText('Email'), { target: { value: email } });
    fireEvent.change(screen.getByLabelText('Password'), { target: { value: 'Passw0rd123' } });
    fireEvent.click(screen.getByRole('button', { name: 'Continue' }));
}

describe('Login', () => {
    it('asks for the TOTP code after the password', async () => {
        const v = renderWith(<Login />, (c) =>
            c.url.endsWith('/auth/login') ? ok({ mfa_required: true, mfa_token: 'm1' }) : ok(session(1)),
        );
        await password();
        fireEvent.change(await screen.findByLabelText('Authentication code'), { target: { value: '123456' } });
        fireEvent.click(screen.getByRole('button', { name: 'Sign in' }));
        await waitFor(() => expect(v.session.store.getState().status).toBe('signedIn'));
        expect(v.calls[1].url).toBe('/api/admin/v1/auth/login/mfa');
        expect(v.calls[1].body).toEqual({ mfa_token: 'm1', code: '123456' });
        expect(v.session.accessToken).toBe('access-1');
    });

    it('enrolls TOTP on a first login, with a QR code and the key', async () => {
        const v = renderWith(<Login />, (c) =>
            c.url.endsWith('/auth/login')
                ? ok({ enroll_required: true, enroll_token: 'e1', secret: 'JBSWY3DPEHPK3PXP', otpauth_uri: 'otpauth://totp/x?secret=JBSWY3DPEHPK3PXP' })
                : ok(session(1)),
        );
        await password();
        expect(await screen.findByTestId('totp-qr')).toBeTruthy();
        expect(screen.getByTestId('totp-secret').textContent).toContain('JBSWY3DPEHPK3PXP');
        fireEvent.change(screen.getByLabelText('Authentication code'), { target: { value: '654321' } });
        fireEvent.click(screen.getByRole('button', { name: 'Turn on 2FA and sign in' }));
        await waitFor(() => expect(v.session.store.getState().status).toBe('signedIn'));
        expect(v.calls[1].url).toBe('/api/admin/v1/auth/totp/enable');
        expect(v.calls[1].body).toEqual({ enroll_token: 'e1', code: '654321' });
    });

    it('explains a refused password', async () => {
        renderWith(<Login />, () => fail(401, 'InvalidCredentials'));
        await password();
        expect((await screen.findByTestId('login-error')).textContent).toContain('Wrong email or password.');
    });
});
