import { QueryClient, QueryClientProvider } from '@tanstack/react-query';
import { cleanup, fireEvent, render, screen } from '@testing-library/react';
import { MemoryRouter } from 'react-router';
import { afterEach, describe, expect, it } from 'vitest';
import { createApi } from '../../src/api';
import { AppProvider } from '../../src/context';
import { I18nProvider } from '../../src/i18n';
import Lobby, { GameIcon } from '../../src/pages/Lobby';
import { MemStore, fakeFetch, pair } from './helpers';

const config = { authUrl: 'http://auth', platformUrl: 'http://platform/api/platform/v1', paymentUrl: 'http://payment' };
const lobby = {
    games: [
        { code: 'cosmic-cascade', name: 'Cosmic Cascade', status: 'active', icon_url: '/api/platform/v1/games/cosmic-cascade/icon?v=ab12' },
        { code: 'other', name: 'Other', status: 'maintenance', icon_url: null },
    ],
    announcements: [{ id: '1', text: 'Hello' }],
    balance: 100,
};

afterEach(cleanup);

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
        expect(screen.getByText('維護中')).toBeTruthy();
        expect(screen.getByText('Hello')).toBeTruthy();
        // the provider's icon, from platform's origin; the initial without one
        const icons = document.querySelectorAll('img.game-icon');
        expect(icons).toHaveLength(1);
        expect(icons[0].getAttribute('src')).toBe('http://platform/api/platform/v1/games/cosmic-cascade/icon?v=ab12');
        expect(document.querySelector('.game-icon.placeholder')?.textContent).toBe('O');
        // nothing is launched before Play
        expect(f.calls.some((c) => c.url.endsWith('/launch'))).toBe(false);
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
