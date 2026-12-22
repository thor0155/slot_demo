import { cleanup, fireEvent, screen, waitFor, within } from '@testing-library/react';
import { afterEach, describe, expect, it } from 'vitest';
import type { Announcement, Game, Member } from '../../src/api/admin';
import AppRoutes from '../../src/App';
import { phaseOf } from '../../src/pages/Announcements';
import { messages } from '../../src/i18n';
import { admin, fail, ok, renderWith, session, type Handler } from './helpers';

afterEach(cleanup);

const game: Game = {
    code: 'cosmic-cascade',
    provider: 'slotdemo',
    name: 'Cosmic Cascade',
    status: 'active',
    sort: 1,
    launch_url: 'http://localhost:5173/',
    icon_url: '/api/admin/v1/games/cosmic-cascade/icon?v=abc',
    created_at: '2026-12-01T00:00:00Z',
    updated_at: '2026-12-01T00:00:00Z',
};

const notice: Announcement = {
    id: '5',
    text: 'Double wins this weekend',
    sort: 0,
    starts_at: null,
    ends_at: null,
    operator: 'admin:1',
    created_at: '2026-12-01T00:00:00Z',
    updated_at: '2026-12-01T00:00:00Z',
};

function open(path: string, handler: Handler) {
    const v = renderWith(<AppRoutes />, handler, path);
    v.session.started(session(1, admin({ role: 'operator', permissions: ['members.view', 'members.kick', 'catalog.manage'] })));
    return v;
}

const catalog: Handler = (c) => {
    if (c.method === 'GET' && c.url.endsWith('/games')) return ok([game]);
    if (c.method === 'GET' && c.url.endsWith('/providers')) return ok([{ code: 'slotdemo', name: 'Slot Demo', status: 'active' }]);
    return ok({});
};

describe('Games', () => {
    it('lists the catalog with icons from admin', async () => {
        open('/games', catalog);
        const table = await screen.findByTestId('games-table');
        expect(await within(table).findByText('Cosmic Cascade')).toBeTruthy();
        expect(within(table).getByText('Active')).toBeTruthy();
        expect(table.querySelector('img')?.getAttribute('src')).toBe(game.icon_url);
    });

    it('edits a game without changing its code or provider', async () => {
        const v = open('/games', catalog);
        fireEvent.click(await screen.findByRole('button', { name: 'Edit cosmic-cascade' }));
        const dialog = await screen.findByRole('dialog');
        const name = within(dialog).getByDisplayValue('Cosmic Cascade');
        expect((within(dialog).getByDisplayValue('cosmic-cascade') as HTMLInputElement).disabled).toBe(true);
        fireEvent.change(name, { target: { value: ' Cosmic Cascade II ' } });
        fireEvent.click(within(dialog).getByRole('button', { name: 'Save' }));
        await waitFor(() => expect(v.calls.find((c) => c.method === 'PUT')).toBeTruthy());
        const put = v.calls.find((c) => c.method === 'PUT')!;
        expect(put.url).toContain('/games/cosmic-cascade');
        expect(put.body).toEqual({ provider: 'slotdemo', name: 'Cosmic Cascade II', status: 'active', sort: 1, launch_url: 'http://localhost:5173/' });
    });

    it('adds a new game as such, so an existing code is refused', async () => {
        const v = open('/games', (c) => (c.method === 'PUT' ? fail(409, 'GameExists') : catalog(c)));
        fireEvent.click(await screen.findByRole('button', { name: /Add game/ }));
        const dialog = await screen.findByRole('dialog');
        fireEvent.change(within(dialog).getByLabelText('Code'), { target: { value: 'cosmic-cascade' } });
        fireEvent.mouseDown(within(dialog).getByLabelText('Provider'));
        fireEvent.click(await screen.findByTitle('Slot Demo (slotdemo)'));
        fireEvent.change(within(dialog).getByLabelText('Name'), { target: { value: 'Copy' } });
        fireEvent.click(within(dialog).getByRole('button', { name: 'Add' }));
        await waitFor(() => expect(v.calls.find((c) => c.method === 'PUT')).toBeTruthy());
        expect(v.calls.find((c) => c.method === 'PUT')!.body).toMatchObject({ provider: 'slotdemo', name: 'Copy', create: true });
        expect(await within(dialog).findByText(messages.en['err.GameExists'])).toBeTruthy();
    });

    it('checks a new game code', async () => {
        const v = open('/games', catalog);
        fireEvent.click(await screen.findByRole('button', { name: /Add game/ }));
        const dialog = await screen.findByRole('dialog');
        fireEvent.change(within(dialog).getByLabelText('Code'), { target: { value: 'Bad Code' } });
        fireEvent.click(within(dialog).getByRole('button', { name: 'Add' }));
        expect(await within(dialog).findByText('Lower-case letters, digits and dashes, up to 32')).toBeTruthy();
        expect(v.calls.some((c) => c.method === 'PUT')).toBe(false);
    });

    it('uploads an icon as the file itself', async () => {
        const v = open('/games', catalog);
        const button = await screen.findByRole('button', { name: 'Upload icon of cosmic-cascade' });
        const input = button.closest('.ant-upload')!.querySelector('input[type=file]') as HTMLInputElement;
        const file = new File([new Uint8Array([137, 80, 78, 71])], 'icon.png', { type: 'image/png' });
        fireEvent.change(input, { target: { files: [file] } });
        await waitFor(() => expect(v.calls.find((c) => c.method === 'PUT')).toBeTruthy());
        const put = v.calls.find((c) => c.method === 'PUT')!;
        expect(put.url).toContain('/games/cosmic-cascade/icon');
        expect(put.headers['Content-Type']).toBe('image/png');
        expect(put.body).toBeInstanceOf(Blob);
    });

    it('shows why a removal failed and stays open', async () => {
        const v = open('/games', (c) => (c.method === 'DELETE' ? fail(404, 'NotFound') : catalog(c)));
        fireEvent.click(await screen.findByRole('button', { name: 'Remove cosmic-cascade' }));
        const dialog = await screen.findByRole('dialog');
        fireEvent.change(within(dialog).getByRole('textbox'), { target: { value: 'retired' } });
        fireEvent.click(within(dialog).getByRole('button', { name: 'Remove' }));
        expect(await within(dialog).findByText(messages.en['err.NotFound'])).toBeTruthy();
        expect(v.calls.find((c) => c.method === 'DELETE')?.body).toEqual({ reason: 'retired' });
    });
});

describe('Announcements', () => {
    it('tells scheduled, live and ended apart', () => {
        const now = new Date('2026-12-10T00:00:00Z');
        expect(phaseOf({ starts_at: null, ends_at: null }, now)).toBe('live');
        expect(phaseOf({ starts_at: '2026-12-11T00:00:00Z', ends_at: null }, now)).toBe('scheduled');
        expect(phaseOf({ starts_at: null, ends_at: '2026-12-09T00:00:00Z' }, now)).toBe('ended');
    });

    it('adds one with no start or end, with a key a retry keeps', async () => {
        let posts = 0;
        const v = open('/announcements', (c) => {
            if (c.method === 'GET') return ok([notice]);
            return ++posts === 1 ? fail(503, 'Unavailable') : { status: 201, body: { data: notice } };
        });
        expect(await screen.findByText('Double wins this weekend')).toBeTruthy();
        fireEvent.click(screen.getByRole('button', { name: /New announcement/ }));
        const dialog = await screen.findByRole('dialog');
        fireEvent.change(within(dialog).getByLabelText('Text'), { target: { value: ' Maintenance at 3 am ' } });
        fireEvent.click(within(dialog).getByRole('button', { name: 'Add' }));
        expect(await within(dialog).findByText('Something went wrong (Unavailable).')).toBeTruthy();
        fireEvent.click(within(dialog).getByRole('button', { name: 'Add' }));
        await waitFor(() => expect(screen.queryByRole('dialog')).toBeNull());
        const bodies = v.calls.filter((c) => c.method === 'POST').map((c) => c.body as { idempotency_key: string });
        expect(bodies).toHaveLength(2);
        expect(bodies[0]).toMatchObject({ text: 'Maintenance at 3 am', sort: 0, starts_at: null, ends_at: null });
        expect(bodies[0].idempotency_key).toMatch(/^[0-9a-f]{32}$/);
        expect(bodies[1].idempotency_key).toBe(bodies[0].idempotency_key);
    });

    it('deletes one after asking', async () => {
        const v = open('/announcements', (c) => (c.method === 'GET' ? ok([notice]) : ok({})));
        fireEvent.click(await screen.findByRole('button', { name: 'Delete announcement 5' }));
        const dialog = await screen.findByRole('dialog');
        fireEvent.click(within(dialog).getByRole('button', { name: 'Delete' }));
        await waitFor(() => expect(v.calls.find((c) => c.method === 'DELETE')?.url).toContain('/announcements/5'));
    });
});

describe('Online players', () => {
    const player: Member = { id: '7', email: 'player@example.test', nickname: 'Lucky', status: 'active', totp_enabled: false, created_at: '2026-12-01T00:00:00Z' };

    it('lists who is playing with the count, and kicks', async () => {
        const v = open('/online', (c) =>
            c.method === 'GET' ? { status: 200, body: { data: [player], page: { page: 1, size: 20, total: 1 } } } : ok({ sessions: 1 }),
        );
        expect(await screen.findByText('player@example.test')).toBeTruthy();
        expect((await screen.findByTestId('online-count')).textContent).toContain('1');
        fireEvent.click(screen.getByRole('button', { name: 'Kick player@example.test' }));
        const dialog = await screen.findByRole('dialog');
        fireEvent.change(within(dialog).getByRole('textbox'), { target: { value: 'Abuse' } });
        fireEvent.click(within(dialog).getByRole('button', { name: 'Kick' }));
        await waitFor(() => expect(v.calls.find((c) => c.method === 'POST')?.url).toContain('/members/7/kick'));
    });
});
