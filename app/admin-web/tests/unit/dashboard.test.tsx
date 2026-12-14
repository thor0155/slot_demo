import { act, cleanup, screen, waitFor, within } from '@testing-library/react';
import { afterEach, describe, expect, it, vi } from 'vitest';
import type { TokenSource } from '../../src/api/http';
import { backoff, LiveClient, type LiveStatus } from '../../src/live/client';
import { decodeFrame, encodeFrame, MessageType, type Dashboard as Figures, type Round } from '../../src/live/protocol';
import Dashboard, { addRounds } from '../../src/pages/Dashboard';
import { fakeSockets, ok, renderWith, session } from './helpers';

// ECharts draws on a canvas, which jsdom has not
vi.mock('../../src/pages/TrendChart', () => ({ default: () => <div data-testid="trend" /> }));

afterEach(() => {
    cleanup();
    vi.useRealTimers();
});

function round(over: Partial<Round> = {}): Round {
    return { game_code: 'cosmic-cascade', round_id: 'r1', user_id: '7', nickname: 'Ace', bet: 100, win: 0, multiple: 0, big: false, closed_at: 1000, ...over };
}

function figures(over: Partial<Figures['today']> = {}, online = 3, at = 1): Figures {
    return {
        at,
        online,
        today: { date: '2026-12-14', bet: 150000, win: 140000, ggr: 10000, rtp: 0.9333, rounds: 1200, players: 42, ...over },
        minutes: [{ at: 0, bet: 100, win: 50, rounds: 1 }],
    };
}

describe('frames', () => {
    it('round-trips a message and ignores control frames', () => {
        const f = encodeFrame(MessageType.Hello, { token: 't' });
        expect(Array.from(f.slice(0, 5))).toEqual([0x57, 0x54, 1, MessageType.Hello, 0]);
        expect(decodeFrame(f.buffer)).toEqual({ type: MessageType.Hello, payload: { token: 't' } });
        const control = encodeFrame(1);
        control[4] = 8; // FlagControl
        expect(decodeFrame(control.buffer)).toBeNull();
        expect(decodeFrame(new Uint8Array([1, 2]).buffer)).toBeNull();
    });
});

describe('addRounds', () => {
    it('keeps the newest first, each round once, up to the limit', () => {
        const list = [round({ round_id: 'a', closed_at: 3 }), round({ round_id: 'b', closed_at: 1 })];
        const out = addRounds(list, [round({ round_id: 'c', closed_at: 2 }), round({ round_id: 'a', closed_at: 3 })], 2);
        expect(out.map((r) => r.round_id)).toEqual(['a', 'c']);
        // the same round ID of another game is another round
        expect(addRounds([round()], [round({ game_code: 'other' })], 5)).toHaveLength(2);
    });
});

describe('LiveClient', () => {
    function client(refresh: () => Promise<boolean>) {
        const { open, sockets } = fakeSockets();
        const tokens: TokenSource = { accessToken: 'access-1', refresh: vi.fn(refresh) };
        const statuses: LiveStatus[] = [];
        const ticks: Figures[] = [];
        const c = new LiveClient('ws://x/ws', open, tokens, { tick: (d) => ticks.push(d), round: () => {}, bigWin: () => {}, status: (s) => statuses.push(s) });
        return { c, sockets, tokens, statuses, ticks };
    }

    it('says Hello with the access token, and goes live on Welcome', () => {
        const { c, sockets, statuses, ticks } = client(async () => true);
        c.start();
        sockets[0].open();
        expect(sockets[0].sent).toEqual([{ type: MessageType.Hello, payload: { token: 'access-1' } }]);
        sockets[0].push(MessageType.Welcome, { admin_id: '1', server_time: 1 });
        sockets[0].push(MessageType.DashboardTick, figures());
        expect(statuses).toEqual(['connecting', 'live']);
        expect(ticks).toHaveLength(1);
        c.stop();
        expect(sockets[0].closed).toBe(true);
    });

    it('reconnects after a lost connection, waiting longer each time', async () => {
        vi.useFakeTimers();
        const { c, sockets, statuses } = client(async () => true);
        c.start();
        sockets[0].drop();
        expect(statuses.at(-1)).toBe('reconnecting');
        await vi.advanceTimersByTimeAsync(backoff(0));
        expect(sockets).toHaveLength(2);
        sockets[1].drop();
        await vi.advanceTimersByTimeAsync(backoff(0));
        expect(sockets).toHaveLength(2); // the second wait is longer
        await vi.advanceTimersByTimeAsync(backoff(1));
        expect(sockets).toHaveLength(3);
        c.stop();
    });

    it('refreshes a refused token before reconnecting, and ends when the refresh is refused', async () => {
        vi.useFakeTimers();
        let allowed = true;
        const { c, sockets, tokens, statuses } = client(async () => allowed);
        c.start();
        sockets[0].push(MessageType.Error, { code: 'InvalidToken', message: 'invalid token' });
        sockets[0].drop();
        await vi.advanceTimersByTimeAsync(backoff(0));
        expect(tokens.refresh).toHaveBeenCalledTimes(1);
        expect(sockets).toHaveLength(2);

        allowed = false;
        sockets[1].push(MessageType.Error, { code: 'InvalidToken', message: 'invalid token' });
        sockets[1].drop();
        await vi.advanceTimersByTimeAsync(backoff(1));
        expect(tokens.refresh).toHaveBeenCalledTimes(2);
        expect(sockets).toHaveLength(2);
        expect(statuses.at(-1)).toBe('ended');
    });
});

describe('Dashboard', () => {
    function open() {
        const ws = fakeSockets();
        const v = renderWith(
            <Dashboard />,
            (c) => {
                if (c.url.endsWith('/dashboard/summary')) return ok(figures());
                if (c.url.endsWith('/dashboard/feed')) return ok({ rounds: [round({ nickname: 'Earlier', round_id: 'old' })], big_wins: [] });
                return ok(null);
            },
            '/',
            ws.open,
        );
        v.session.started(session(1));
        return { ...v, ws };
    }

    it('shows the figures and feed it reads, then what the server pushes', async () => {
        const { ws } = open();
        await waitFor(() => expect(screen.getByTestId('stat-bet').textContent).toContain('1,500.00'));
        expect(screen.getByTestId('stat-rtp').textContent).toContain('93.33%');
        expect(screen.getByTestId('stat-online').textContent).toContain('3');
        expect(await within(screen.getByTestId('feed-table')).findByText('Earlier')).toBeTruthy();
        expect(screen.getByTestId('dashboard-status').textContent).toBe('Connecting');

        const s = ws.sockets[0];
        expect(s.url).toMatch(/^ws:\/\/.+\/ws$/);
        act(() => {
            s.open();
            s.push(MessageType.Welcome, { admin_id: '1', server_time: 1 });
            s.push(MessageType.DashboardTick, figures({ bet: 250000 }, -1, 2));
            s.push(MessageType.RoundFeed, round({ round_id: 'new', nickname: 'Lucky', bet: 100, win: 6000, multiple: 60, big: true, closed_at: 2000 }));
            s.push(MessageType.BigWin, round({ round_id: 'new', nickname: 'Lucky', bet: 100, win: 6000, multiple: 60, big: true, closed_at: 2000 }));
        });
        expect(screen.getByTestId('dashboard-status').textContent).toBe('Live');
        expect(screen.getByTestId('stat-bet').textContent).toContain('2,500.00');
        expect(screen.getByTestId('stat-online').textContent).toContain('—'); // game did not say
        const feed = within(screen.getByTestId('feed-table'));
        const rows = feed.getAllByRole('row').slice(1);
        expect(rows[0].textContent).toContain('Lucky'); // newest first
        expect(rows[1].textContent).toContain('Earlier');
        expect(within(screen.getByTestId('bigwins-table')).getByText('60×')).toBeTruthy();
    });

    it('keeps the newer figures when an older read arrives late', async () => {
        const { ws } = open();
        act(() => {
            ws.sockets[0].open();
            ws.sockets[0].push(MessageType.DashboardTick, figures({ bet: 990000 }, 3, 99));
        });
        await screen.findByText('Earlier'); // the read has come
        expect(screen.getByTestId('stat-bet').textContent).toContain('9,900.00');
    });

    it('closes its connection when it is left', () => {
        const { ws, unmount } = open();
        unmount();
        expect(ws.sockets[0].closed).toBe(true);
    });
});
