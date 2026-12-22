import { QueryClient, QueryClientProvider } from '@tanstack/react-query';
import { cleanup, fireEvent, render, screen, waitFor } from '@testing-library/react';
import type { ReactNode } from 'react';
import { MemoryRouter } from 'react-router';
import { afterEach, describe, expect, it } from 'vitest';
import { createApi, type Api } from '../../src/api';
import { LangSwitch } from '../../src/App';
import { AppProvider } from '../../src/context';
import { I18nProvider } from '../../src/i18n';
import Register from '../../src/pages/Register';
import { MemStore, fakeFetch, pair, user } from './helpers';

const config = { authUrl: 'http://auth', platformUrl: 'http://platform/api/platform/v1', paymentUrl: 'http://payment' };

function show(api: Api, page: ReactNode) {
    render(
        <AppProvider api={api} config={config}>
            <I18nProvider lang="en">
                <QueryClientProvider client={new QueryClient()}>
                    <MemoryRouter>{page}</MemoryRouter>
                </QueryClientProvider>
            </I18nProvider>
        </AppProvider>,
    );
}

afterEach(() => {
    cleanup();
    localStorage.clear();
});

// The player's mails are in their account's language (docs/01-auth-service.md#email).
describe('the language of the mails', () => {
    it('follows a signed-in player who switches', async () => {
        const f = fakeFetch(() => ({ status: 200, body: { data: { ...user, lang: 'zh-TW' } } }));
        const api = createApi(config, new MemStore(), f.fn);
        api.session.set(pair(1));
        show(api, <LangSwitch />);
        fireEvent.click(screen.getByRole('button', { name: '中文' }));
        await waitFor(() => expect(f.calls.find((c) => c.method === 'PATCH')).toBeDefined());
        const patch = f.calls.find((c) => c.method === 'PATCH')!;
        expect(patch.url.endsWith('/me')).toBe(true);
        expect(patch.body).toEqual({ lang: 'zh-TW' });
    });

    it('is not saved for a visitor who is not signed in', () => {
        const f = fakeFetch(() => ({ status: 200 }));
        show(createApi(config, new MemStore(), f.fn), <LangSwitch />);
        fireEvent.click(screen.getByRole('button', { name: '中文' }));
        expect(f.calls).toHaveLength(0);
    });

    it('is the one a player registers in', async () => {
        const f = fakeFetch(() => ({ status: 202, body: { data: {} } }));
        show(createApi(config, new MemStore(), f.fn), <Register />);
        fireEvent.change(screen.getByLabelText('Email'), { target: { value: 'a@b.c' } });
        fireEvent.change(screen.getByLabelText('Password'), { target: { value: 'Passw0rd!' } });
        fireEvent.change(screen.getByLabelText('Nickname'), { target: { value: 'A' } });
        fireEvent.click(screen.getByRole('button', { name: 'Create account' }));
        await waitFor(() => expect(f.calls).toHaveLength(1));
        expect(f.calls[0].body).toMatchObject({ email: 'a@b.c', nickname: 'A', lang: 'en' });
    });
});
