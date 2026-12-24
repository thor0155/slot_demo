import { QueryClient, QueryClientProvider } from '@tanstack/react-query';
import { act, cleanup, render, screen } from '@testing-library/react';
import { Link, MemoryRouter, Route, Routes } from 'react-router';
import { afterEach, describe, expect, it } from 'vitest';
import { createApi } from '../../src/api';
import { AppProvider } from '../../src/context';
import { I18nProvider } from '../../src/i18n';
import Play, { isCloseMessage } from '../../src/pages/Play';
import { MemStore, fakeFetch, pair } from './helpers';

const config = { authUrl: 'http://auth', platformUrl: 'http://platform', paymentUrl: 'http://payment' };
const lobby = { games: [{ code: 'cosmic-cascade', name: 'Cosmic Cascade', status: 'active' }], announcements: [], balance: 100 };
const gameUrl = 'http://localhost:5173/?launch=t1&lang=zh-TW';

afterEach(cleanup);

function setup(launch: { status: number; body: unknown }) {
    const f = fakeFetch((c) => {
        if (c.url.endsWith('/launch')) return launch;
        if (c.url.endsWith('/wallet')) return { status: 200, body: { data: { balance: 5 } } };
        return { status: 200, body: { data: lobby } };
    });
    const api = createApi(config, new MemStore(), f.fn);
    api.session.set(pair(1));
    const queries = new QueryClient({ defaultOptions: { queries: { retry: false } } });
    render(
        <AppProvider api={api} config={config}>
            <I18nProvider lang="zh-TW">
                <QueryClientProvider client={queries}>
                    <MemoryRouter initialEntries={['/play/cosmic-cascade']}>
                        <Link to="/topup">header link</Link>
                        <Routes>
                            <Route path="/topup" element={<p>topup page</p>} />
                            <Route path="/" element={<p>lobby page</p>} />
                            <Route path="/play/:code" element={<Play />} />
                        </Routes>
                    </MemoryRouter>
                </QueryClientProvider>
            </I18nProvider>
        </AppProvider>,
    );
    return { calls: f.calls, queries };
}

function post(source: MessageEventSource | null, origin: string, data: unknown) {
    act(() => {
        window.dispatchEvent(new MessageEvent('message', { source, origin, data }));
    });
}

describe('Play', () => {
    it('launches once and shows the game in a sandboxed iframe', async () => {
        const { calls } = setup({ status: 200, body: { data: { url: gameUrl, expires_in: 60 } } });
        const frame = (await screen.findByTitle('Cosmic Cascade')) as HTMLIFrameElement;
        expect(frame.getAttribute('src')).toBe(gameUrl);
        expect(frame.getAttribute('sandbox')).toBe('allow-scripts allow-same-origin');
        const launches = calls.filter((c) => c.url.endsWith('/launch'));
        expect(launches).toHaveLength(1);
        expect(launches[0].url).toBe('http://platform/games/cosmic-cascade/launch');
        expect(launches[0].body).toEqual({ lang: 'zh-TW' });
    });

    it('closes on the game frame\'s close message and refreshes the balance', async () => {
        const { queries } = setup({ status: 200, body: { data: { url: gameUrl, expires_in: 60 } } });
        const frame = (await screen.findByTitle('Cosmic Cascade')) as HTMLIFrameElement;
        queries.setQueryData(['wallet'], { balance: 1 });

        // not from the game frame, or not from the game's origin, or not close: ignored
        post(window, 'http://localhost:5173', { type: 'close' });
        post(frame.contentWindow, 'http://evil.test', { type: 'close' });
        post(frame.contentWindow, 'http://localhost:5173', { type: 'other' });
        expect(screen.queryByTitle('Cosmic Cascade')).not.toBeNull();

        post(frame.contentWindow, 'http://localhost:5173', { type: 'close' });
        expect(await screen.findByText('lobby page')).toBeTruthy();
        expect(queries.getQueryState(['wallet'])?.isInvalidated).toBe(true);
    });

    it('refreshes the balance when the player leaves another way', async () => {
        const { queries } = setup({ status: 200, body: { data: { url: gameUrl, expires_in: 60 } } });
        await screen.findByTitle('Cosmic Cascade');
        queries.setQueryData(['wallet'], { balance: 1 });
        expect(queries.getQueryState(['wallet'])?.isInvalidated).toBe(false);

        act(() => screen.getByText('header link').click());
        expect(await screen.findByText('topup page')).toBeTruthy();
        expect(queries.getQueryState(['wallet'])?.isInvalidated).toBe(true);
    });

    it('shows why when the launch is refused', async () => {
        setup({ status: 503, body: { error: { code: 'Maintenance', message: 'raw' } } });
        expect((await screen.findByRole('alert')).textContent).toBe('維護中，請稍後再試。');
        expect(screen.queryByTitle('Cosmic Cascade')).toBeNull();
    });

    it('recognises the close message', () => {
        expect(isCloseMessage({ type: 'close' })).toBe(true);
        expect(isCloseMessage('close')).toBe(false);
        expect(isCloseMessage(null)).toBe(false);
    });
});

describe('Play demo', () => {
    it('a visitor plays a demo: a demo launch with no sign-in, the game from the showcase', async () => {
        const showcase = { games: lobby.games, announcements: [] };
        const f = fakeFetch((c) => {
            if (c.url.endsWith('/demo')) return { status: 200, body: { data: { url: gameUrl, expires_in: 60 } } };
            return { status: 200, body: { data: showcase } };
        });
        const api = createApi(config, new MemStore(), f.fn); // no session: a visitor
        render(
            <AppProvider api={api} config={config}>
                <I18nProvider lang="zh-TW">
                    <QueryClientProvider client={new QueryClient({ defaultOptions: { queries: { retry: false } } })}>
                        <MemoryRouter initialEntries={['/demo/cosmic-cascade']}>
                            <Routes>
                                <Route path="/demo/:code" element={<Play demo />} />
                            </Routes>
                        </MemoryRouter>
                    </QueryClientProvider>
                </I18nProvider>
            </AppProvider>,
        );
        const frame = (await screen.findByTitle('Cosmic Cascade')) as HTMLIFrameElement;
        expect(frame.getAttribute('src')).toBe(gameUrl);
        expect(screen.getByText('試玩・虛擬幣')).toBeTruthy();
        const demos = f.calls.filter((c) => c.url.endsWith('/demo'));
        expect(demos).toHaveLength(1);
        expect(demos[0].url).toBe('http://platform/games/cosmic-cascade/demo');
        expect(demos[0].auth).toBeNull();
        expect(f.calls.some((c) => c.url.endsWith('/launch') || c.url.endsWith('/lobby'))).toBe(false);
        expect(f.calls.some((c) => c.url === 'http://platform/games')).toBe(true);
    });
});
