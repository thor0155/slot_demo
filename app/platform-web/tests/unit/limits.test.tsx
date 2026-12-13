import { QueryClient, QueryClientProvider } from '@tanstack/react-query';
import { cleanup, fireEvent, render, screen, waitFor } from '@testing-library/react';
import { MemoryRouter } from 'react-router';
import { afterEach, describe, expect, it } from 'vitest';
import { createApi } from '../../src/api';
import { AppProvider } from '../../src/context';
import { I18nProvider } from '../../src/i18n';
import Limits from '../../src/pages/member/Limits';
import { MemStore, fakeFetch, pair } from './helpers';

const config = { authUrl: 'http://auth', platformUrl: 'http://platform', paymentUrl: 'http://payment' };
const limits = {
    increase_delay: 86400,
    limits: [
        { period: 'daily', platform_limit: 10000, own_limit: 500, limit: 500, used: 100, remaining: 400, pending: null },
        {
            period: 'weekly',
            platform_limit: 30000,
            own_limit: null,
            limit: 30000,
            used: 100,
            remaining: 29900,
            pending: { own_limit: 20000, effective_at: '2026-12-14T08:00:00Z' },
        },
        { period: 'monthly', platform_limit: 60000, own_limit: null, limit: 60000, used: 100, remaining: 59900, pending: null },
    ],
};

afterEach(cleanup);

describe('Limits', () => {
    it('shows each limit and sends only the changed ones, an empty field as none', async () => {
        const f = fakeFetch(() => ({ status: 200, body: { data: limits } }));
        const api = createApi(config, new MemStore(), f.fn);
        api.session.set(pair(1));
        render(
            <AppProvider api={api} config={config}>
                <I18nProvider lang="en">
                    <QueryClientProvider client={new QueryClient({ defaultOptions: { queries: { retry: false } } })}>
                        <MemoryRouter>
                            <Limits />
                        </MemoryRouter>
                    </QueryClientProvider>
                </I18nProvider>
            </AppProvider>,
        );
        const daily = await screen.findByTestId('limit-daily');
        expect(daily.textContent).toContain('NT$ 500');
        expect(daily.textContent).toContain('NT$ 400');
        expect(screen.getByTestId('limit-weekly').textContent).toContain('Changes to NT$ 20,000');
        expect(screen.getByText(/only after 24 hours/)).toBeTruthy();

        const field = screen.getByLabelText('24 hours (at most NT$ 10,000)') as HTMLInputElement;
        expect(field.value).toBe('500');
        // a pending raise shows as its value, and is not sent unless changed
        const weekly = screen.getByLabelText('7 days (at most NT$ 30,000)') as HTMLInputElement;
        expect(weekly.value).toBe('20000');
        fireEvent.change(field, { target: { value: '300' } });
        fireEvent.change(screen.getByLabelText('30 days (at most NT$ 60,000)'), { target: { value: '5000' } });
        fireEvent.click(screen.getByRole('button', { name: 'Save' }));
        await screen.findByText('Saved.');
        const patch = f.calls.find((c) => c.method === 'PATCH');
        expect(patch?.url).toBe('http://payment/limits');
        expect(patch?.body).toEqual({ daily: 300, monthly: 5000 });
        await waitFor(() => expect(f.calls.filter((c) => c.method === 'GET')).toHaveLength(1));
    });
});
