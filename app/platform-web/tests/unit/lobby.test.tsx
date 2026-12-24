import { QueryClient, QueryClientProvider } from '@tanstack/react-query';
import { cleanup, fireEvent, render, screen, within } from '@testing-library/react';
import { MemoryRouter } from 'react-router';
import { afterEach, describe, expect, it } from 'vitest';
import { createApi } from '../../src/api';
import { AppProvider } from '../../src/context';
import { I18nProvider } from '../../src/i18n';
import Lobby, { GameIcon, rtpText } from '../../src/pages/Lobby';
import { MemStore, fakeFetch, pair } from './helpers';

const config = { authUrl: 'http://auth', platformUrl: 'http://platform/api/platform/v1', paymentUrl: 'http://payment' };
const lobby = {
    games: [
        {
            code: 'cosmic-cascade', name: 'Cosmic Cascade', status: 'active', icon_url: '/api/platform/v1/games/cosmic-cascade/icon?v=ab12',
            info: { rtp_bp: 9600, volatility: 'high', max_win_x: 5000, description: { en: 'Tumbling crystals.', 'zh-TW': '消除連鎖的水晶。' } },
        },
        { code: 'other', name: 'Other', status: 'maintenance', icon_url: null, info: null },
        {
            code: 'en-only', name: 'English Only', status: 'maintenance', icon_url: null,
            info: { rtp_bp: 9528, volatility: 'very_high', max_win_x: 20000, description: { en: 'Only in English.' } },
        },
    ],
    announcements: [{ id: '1', text: 'Hello' }],
    balance: 100,
};

afterEach(cleanup);

const renderLobby = (lang: 'en' | 'zh-TW') => {
    const f = fakeFetch(() => ({ status: 200, body: { data: lobby } }));
    const api = createApi(config, new MemStore(), f.fn);
    api.session.set(pair(1));
    render(
        <AppProvider api={api} config={config}>
            <I18nProvider lang={lang}>
                <QueryClientProvider client={new QueryClient({ defaultOptions: { queries: { retry: false } } })}>
                    <MemoryRouter>
                        <Lobby />
                    </MemoryRouter>
                </QueryClientProvider>
            </I18nProvider>
        </AppProvider>,
    );
    return f;
};

describe('Lobby game info', () => {
    it('opens the provider\'s info for a game that has it, in the language shown', async () => {
        renderLobby('zh-TW');
        await screen.findByRole('button', { name: '關於 Cosmic Cascade' });
        expect(screen.queryByRole('button', { name: '關於 Other' })).toBeNull(); // no info: no button
        fireEvent.click(screen.getByRole('button', { name: '關於 Cosmic Cascade' }));
        const dialog = await screen.findByRole('dialog');
        const d = within(dialog);
        expect(d.getByText('消除連鎖的水晶。')).toBeTruthy();
        expect(d.getByText('96.00%')).toBeTruthy();
        expect(d.getByText('高')).toBeTruthy();
        expect(d.getByText('總押注的 5,000 倍')).toBeTruthy();
        expect(d.getByRole('link', { name: '開始遊戲' }).getAttribute('href')).toBe('/play/cosmic-cascade');
    });

    it('falls back to English, and a game in maintenance has no Play in it', async () => {
        renderLobby('zh-TW');
        fireEvent.click(await screen.findByRole('button', { name: '關於 English Only' }));
        const d = within(await screen.findByRole('dialog'));
        expect(d.getByText('Only in English.')).toBeTruthy();
        expect(d.getByText('95.28%')).toBeTruthy();
        expect(d.getByText('極高')).toBeTruthy();
        expect(d.getByText('總押注的 20,000 倍')).toBeTruthy();
        expect(d.queryByRole('link', { name: '開始遊戲' })).toBeNull();
    });

    it('writes RTP with two decimals', () => {
        expect(rtpText(9600)).toBe('96.00%');
        expect(rtpText(9628)).toBe('96.28%');
        expect(rtpText(10000)).toBe('100.00%');
    });
});

describe('Lobby', () => {
    it('links Play to the game page; a game in maintenance has no Play', async () => {
        const f = fakeFetch(() => ({ status: 200, body: { data: lobby } }));
        const api = createApi(config, new MemStore(), f.fn);
        api.session.set(pair(1));
        render(
            <AppProvider api={api} config={config}>
                <I18nProvider lang="zh-TW">
                    <QueryClientProvider client={new QueryClient({ defaultOptions: { queries: { retry: false } } })}>
                        <MemoryRouter>
                            <Lobby />
                        </MemoryRouter>
                    </QueryClientProvider>
                </I18nProvider>
            </AppProvider>,
        );
        const play = await screen.findAllByRole('link', { name: '開始遊戲' });
        expect(play).toHaveLength(1);
        expect(play[0].getAttribute('href')).toBe('/play/cosmic-cascade');
        expect(screen.getAllByText('維護中')).toHaveLength(2);
        expect(screen.getByText('Hello')).toBeTruthy();
        // the provider's icon, from platform's origin; the initial without one
        const icons = document.querySelectorAll('img.game-icon');
        expect(icons).toHaveLength(1);
        expect(icons[0].getAttribute('src')).toBe('http://platform/api/platform/v1/games/cosmic-cascade/icon?v=ab12');
        expect(document.querySelector('.game-icon.placeholder')?.textContent).toBe('O');
        // and Demo, for the game that can be played
        const demo = screen.getAllByRole('link', { name: '試玩 Cosmic Cascade' });
        expect(demo).toHaveLength(1);
        expect(demo[0].getAttribute('href')).toBe('/demo/cosmic-cascade');
        // nothing is launched before Play
        expect(f.calls.some((c) => c.url.endsWith('/launch'))).toBe(false);
    });

    it('a visitor sees the showcase: Play leads to signing in, Demo needs none', async () => {
        const { balance: _, ...showcase } = lobby;
        const f = fakeFetch(() => ({ status: 200, body: { data: showcase } }));
        const api = createApi(config, new MemStore(), f.fn); // no session
        render(
            <AppProvider api={api} config={config}>
                <I18nProvider lang="zh-TW">
                    <QueryClientProvider client={new QueryClient({ defaultOptions: { queries: { retry: false } } })}>
                        <MemoryRouter>
                            <Lobby />
                        </MemoryRouter>
                    </QueryClientProvider>
                </I18nProvider>
            </AppProvider>,
        );
        expect(await screen.findByText('歡迎來到 Slot Demo')).toBeTruthy();
        const play = await screen.findAllByRole('link', { name: '開始遊戲' });
        expect(play[0].getAttribute('href')).toBe('/login');
        expect(screen.getByRole('link', { name: '試玩 Cosmic Cascade' }).getAttribute('href')).toBe('/demo/cosmic-cascade');
        expect(screen.getByText('Hello')).toBeTruthy();
        // the public showcase, with no token; never the player's lobby
        expect(f.calls.map((c) => [c.url, c.auth])).toEqual([['http://platform/api/platform/v1/games', null]]);
    });

    it('falls back to the initial when the icon fails, and tries a new icon again', () => {
        const api = createApi(config, new MemStore(), fakeFetch(() => ({ status: 200 })).fn);
        const game = (icon_url: string) => ({ code: 'g', name: 'Galaxy', status: 'active' as const, icon_url });
        const view = (g: ReturnType<typeof game>) => (
            <AppProvider api={api} config={config}>
                <GameIcon game={g} />
            </AppProvider>
        );
        const { container, rerender } = render(view(game('/api/platform/v1/games/g/icon?v=1')));
        fireEvent.error(container.querySelector('img.game-icon')!);
        expect(container.querySelector('img.game-icon')).toBeNull();
        expect(container.querySelector('.game-icon.placeholder')?.textContent).toBe('G');

        rerender(view(game('/api/platform/v1/games/g/icon?v=2')));
        expect(container.querySelector('img.game-icon')?.getAttribute('src')).toBe('http://platform/api/platform/v1/games/g/icon?v=2');
    });
});
