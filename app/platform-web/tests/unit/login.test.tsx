import { cleanup, fireEvent, render, screen } from '@testing-library/react';
import { afterEach, describe, expect, it } from 'vitest';
import { MemoryRouter, Route, Routes } from 'react-router';
import { createApi } from '../../src/api';
import { AppProvider } from '../../src/context';
import { I18nProvider } from '../../src/i18n';
import Login from '../../src/pages/Login';
import { MemStore, fakeFetch, pair } from './helpers';

const config = { authUrl: 'http://auth', platformUrl: 'http://platform', paymentUrl: 'http://payment' };

afterEach(cleanup);

function setup(handler: Parameters<typeof fakeFetch>[0]) {
    const f = fakeFetch(handler);
    const api = createApi(config, new MemStore(), f.fn);
    render(
        <AppProvider api={api} config={config}>
            <I18nProvider lang="en">
                <MemoryRouter initialEntries={['/login']}>
                    <Routes>
                        <Route path="/login" element={<Login />} />
                        <Route path="/" element={<p>lobby page</p>} />
                        <Route path="/member/security" element={<p>security page</p>} />
                    </Routes>
                </MemoryRouter>
            </I18nProvider>
        </AppProvider>,
    );
    return { api, calls: f.calls };
}

function fill(label: string, value: string) {
    fireEvent.change(screen.getByLabelText(label), { target: { value } });
}

describe('Login', () => {
    it('asks for the TOTP code, then signs in', async () => {
        const { api, calls } = setup((c) => {
            if (c.url.endsWith('/login')) return { status: 200, body: { data: { mfa_required: true, mfa_token: 'm1' } } };
            return { status: 200, body: { data: pair(1) } };
        });
        fill('Email', ' a@b.c ');
        fill('Password', 'secret123');
        fireEvent.click(screen.getByRole('button', { name: 'Sign in' }));
        await screen.findByLabelText('Code');
        fill('Code', '123456');
        fireEvent.click(screen.getByRole('button', { name: 'Verify' }));
        await screen.findByText('lobby page');
        expect(calls[0].body).toEqual({ email: 'a@b.c', password: 'secret123' });
        expect(calls[1].body).toEqual({ mfa_token: 'm1', code: '123456' });
        expect(api.session.accessToken).toBe('access-1');
    });

    it('signs in with a recovery code in place of the TOTP code', async () => {
        const { api, calls } = setup((c) => {
            if (c.url.endsWith('/login')) return { status: 200, body: { data: { mfa_required: true, mfa_token: 'm1' } } };
            return { status: 200, body: { data: pair(1) } };
        });
        fill('Email', 'a@b.c');
        fill('Password', 'secret123');
        fireEvent.click(screen.getByRole('button', { name: 'Sign in' }));
        fireEvent.click(await screen.findByRole('button', { name: 'Use a recovery code' }));
        fill('Recovery code', ' abcd-efgh-jkmn-pqrs ');
        fireEvent.click(screen.getByRole('button', { name: 'Verify' }));
        // to the security page, to replace the lost authenticator
        await screen.findByText('security page');
        expect(calls[1].body).toEqual({ mfa_token: 'm1', recovery_code: 'abcd-efgh-jkmn-pqrs' });
        expect(api.session.accessToken).toBe('access-1');
    });

    it('shows the error in the user language', async () => {
        setup(() => ({ status: 401, body: { error: { code: 'InvalidCredentials', message: 'raw' } } }));
        fill('Email', 'a@b.c');
        fill('Password', 'wrong');
        fireEvent.click(screen.getByRole('button', { name: 'Sign in' }));
        const alert = await screen.findByRole('alert');
        expect(alert.textContent).not.toBe('raw');
    });

    it('verifies an unverified email on the sign-in page (the password never leaves its state)', async () => {
        const { api, calls } = setup((c) => {
            if (c.url.endsWith('/login')) return { status: 403, body: { error: { code: 'EmailNotVerified', message: 'no' } } };
            if (c.url.endsWith('/register/verify')) return { status: 200, body: { data: pair(1) } };
            return { status: 204 };
        });
        fill('Email', 'a@b.c');
        fill('Password', 'secret123');
        fireEvent.click(screen.getByRole('button', { name: 'Sign in' }));
        await screen.findByText('We sent a 6-digit code to a@b.c.');
        expect(calls[1].url).toBe('http://auth/register/resend');
        fill('Code', '654321');
        fireEvent.click(screen.getByRole('button', { name: 'Verify' }));
        await screen.findByText('lobby page');
        expect(calls[2].body).toEqual({ email: 'a@b.c', password: 'secret123', code: '654321' });
        expect(api.session.accessToken).toBe('access-1');
    });
});
