import { QueryClient, QueryClientProvider } from '@tanstack/react-query';
import { cleanup, fireEvent, render, screen } from '@testing-library/react';
import { afterEach, describe, expect, it, vi } from 'vitest';
import { createApi } from '../../src/api';
import { AppProvider } from '../../src/context';
import { I18nProvider } from '../../src/i18n';
import Lobby from '../../src/pages/Lobby';
import { MemStore, fakeFetch, pair } from './helpers';

const config = { authUrl: 'http://auth', platformUrl: 'http://platform', paymentUrl: 'http://payment' };
const lobby = { games: [{ code: 'cosmic-cascade', name: 'Cosmic Cascade', status: 'active' }], announcements: [], balance: 100 };

afterEach(() => {
    cleanup();
    vi.restoreAllMocks();
});

function setup(launch: { status: number; body: unknown }) {
    const f = fakeFetch((c) => (c.url.endsWith('/lobby') ? { status: 200, body: { data: lobby } } : launch));
    const api = createApi(config, new MemStore(), f.fn);
    api.session.set(pair(1));
    const tab = { opener: {} as unknown, location: { href: 'about:blank' }, close: vi.fn() };
    const open = vi.spyOn(window, 'open').mockReturnValue(tab as unknown as Window);
    render(
        <AppProvider api={api} config={config}>
            <I18nProvider lang="zh-TW">
                <QueryClientProvider client={new QueryClient({ defaultOptions: { queries: { retry: false } } })}>
                    <Lobby />
                </QueryClientProvider>
            </I18nProvider>
        </AppProvider>,
    );
    return { calls: f.calls, tab, open };
}

describe('Lobby', () => {
    it('opens the launch URL from platform in a new tab', async () => {
        const url = 'http://localhost:5173/?launch=t1&lang=zh-TW';
        const { calls, tab, open } = setup({ status: 200, body: { data: { url, expires_in: 60 } } });
        fireEvent.click(await screen.findByRole('button', { name: '開始遊戲' }));
        expect(open).toHaveBeenCalledWith('about:blank', '_blank');
        await vi.waitFor(() => expect(tab.location.href).toBe(url));
        expect(tab.opener).toBeNull();
        const launch = calls.find((c) => c.url.endsWith('/launch'))!;
        expect(launch.url).toBe('http://platform/games/cosmic-cascade/launch');
        expect(launch.body).toEqual({ lang: 'zh-TW' });
    });

    it('closes the tab and shows why when the launch is refused', async () => {
        const { tab } = setup({ status: 503, body: { error: { code: 'Maintenance', message: 'raw' } } });
        fireEvent.click(await screen.findByRole('button', { name: '開始遊戲' }));
        expect((await screen.findByRole('alert')).textContent).toBe('維護中，請稍後再試。');
        expect(tab.close).toHaveBeenCalled();
    });
});
