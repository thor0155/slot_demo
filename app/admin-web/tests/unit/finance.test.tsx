import { cleanup, fireEvent, screen, waitFor, within } from '@testing-library/react';
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest';
import type { MemberDetail, PaymentPeriod, Permission, ReconItem, ReconRun, RevenuePeriod } from '../../src/api/admin';
import AppRoutes from '../../src/App';
import { totals } from '../../src/pages/Revenue';
import { messages } from '../../src/i18n';
import { admin, fail, ok, renderWith, session, type Handler } from './helpers';

vi.mock('../../src/pages/ReportChart', () => ({ default: ({ periods }: { periods: string[] }) => <div data-testid="chart">{periods.join(',')}</div> }));

afterEach(cleanup);

const finance: Permission[] = ['members.view', 'wallet.bonus', 'reports.view', 'recon.manage'];

function open(path: string, handler: Handler, perms: Permission[] = finance) {
    const v = renderWith(<AppRoutes />, handler, path);
    v.session.started(session(1, admin({ role: 'finance', permissions: perms, adjust_limit: 100000 })));
    return v;
}

function period(over: Partial<RevenuePeriod>): RevenuePeriod {
    return {
        period: '2026-12-13',
        bets: 0,
        wins: 0,
        ggr: 0,
        rtp: 0,
        rounds: 0,
        players: 0,
        bonuses: 0,
        ngr: 0,
        adjustments: 0,
        deposits: 0,
        new_wallets: 0,
        closed: true,
        ...over,
    };
}

const days = [
    period({ period: '2026-12-13', bets: 100000, wins: 90000, ggr: 10000, rtp: 0.9, bonuses: 2000, ngr: 8000, players: 3, closed: true }),
    period({ period: '2026-12-14', bets: 50000, wins: 60000, ggr: -10000, rtp: 1.2, bonuses: 0, ngr: -10000, players: 5, closed: false }),
];

describe('Finance menu', () => {
    it('shows finance the finance pages and not the catalog or admins', async () => {
        open('/', () => ok({ items: [], page: { page: 1, size: 20, total: 0 } }));
        const nav = await screen.findByTestId('nav');
        for (const p of ['Revenue', 'Top players', 'Payments', 'Reconciliation', 'Members']) expect(nav.textContent).toContain(p);
        for (const p of ['Admins', 'Games', 'Audit log']) expect(nav.textContent).not.toContain(p);
    });

    it('refuses the reports and reconciliation to a viewer, also by URL', async () => {
        for (const path of ['/revenue', '/reconciliation/1']) {
            open(path, () => ok([]), ['members.view']);
            const nav = await screen.findByTestId('nav');
            expect(nav.textContent).not.toContain('Revenue');
            expect(nav.textContent).not.toContain('Reconciliation');
            expect(await screen.findByText('Not allowed')).toBeTruthy();
            cleanup();
        }
    });
});

describe('Revenue', () => {
    it('sums the periods for the tiles; the best period for active players', () => {
        const t = totals(days);
        expect(t).toMatchObject({ bets: 150000, wins: 150000, ggr: 0, bonuses: 2000, ngr: -2000, players: 5 });
        expect(t.rtp).toBe(1);
        expect(totals([]).rtp).toBe(0);
    });

    it('shows the figures, marks an open day and asks for the range picked', async () => {
        const v = open('/revenue', (c) => (c.url.includes('/reports/revenue') ? ok(days) : ok([])));
        expect((await screen.findByTestId('tile-GGR')).textContent).toContain('0.00');
        expect(screen.getByTestId('tile-NGR').textContent).toContain('−20.00');
        expect(screen.getByTestId('tile-Bets').textContent).toContain('1,500.00');
        const table = screen.getByTestId('revenue-table');
        expect(within(table).getAllByText('still changing')).toHaveLength(1);
        const call = v.calls.find((c) => c.url.includes('/reports/revenue'))!;
        expect(call.url).toMatch(/from=\d{4}-\d{2}-\d{2}&to=\d{4}-\d{2}-\d{2}&group=day/);
    });

    it('asks for whole years, the games with the same grouping', async () => {
        const v = open('/revenue', () => ok([]));
        fireEvent.click(within(await screen.findByTestId('group')).getByText('Year'));
        await waitFor(() => expect(v.calls.some((c) => c.url.includes('/reports/games') && c.url.includes('group=year'))).toBe(true));
        const games = v.calls.find((c) => c.url.includes('/reports/games') && c.url.includes('group=year'))!.url;
        const year = new Date().getFullYear();
        expect(games).toContain(`from=${year - 4}-01-01&to=${year}-12-31`);
        expect(v.calls.some((c) => c.url.includes('/reports/revenue') && c.url.includes('group=year'))).toBe(true);
    });

    it('asks for whole months when grouped by month', async () => {
        const v = open('/revenue', () => ok([]));
        fireEvent.click(within(await screen.findByTestId('group')).getByText('Month'));
        await waitFor(() => expect(v.calls.some((c) => c.url.includes('group=month'))).toBe(true));
        const url = v.calls.find((c) => c.url.includes('group=month'))!.url;
        expect(url).toMatch(/from=\d{4}-\d{2}-01&/);
    });
});

/** Clicks the revenue export once the report is in (the button waits for rows). */
async function clickExport() {
    const button = (await screen.findByTestId('export-revenue')) as HTMLButtonElement;
    await waitFor(() => expect(button.disabled).toBe(false));
    fireEvent.click(button);
}

describe('CSV export', () => {
    beforeEach(() => {
        URL.createObjectURL = vi.fn(() => 'blob:x');
        URL.revokeObjectURL = vi.fn();
    });

    it('downloads the file with the token and saves it under its name', async () => {
        const click = vi.spyOn(HTMLAnchorElement.prototype, 'click').mockImplementation(() => {});
        const v = open('/revenue', (c) =>
            c.url.includes('format=csv')
                ? { status: 200, text: 'period,bets\n', headers: { 'Content-Disposition': 'attachment; filename="revenue_a_b.csv"' } }
                : c.url.includes('/reports/revenue')
                  ? ok(days)
                  : ok([]),
        );
        await clickExport();
        await waitFor(() => expect(click).toHaveBeenCalled());
        const call = v.calls.find((c) => c.url.includes('format=csv'))!;
        expect(call.url).toContain('/reports/revenue?');
        expect(call.headers.Authorization).toBe('Bearer access-1');
        expect((click.mock.instances[0] as unknown as HTMLAnchorElement).download).toBe('revenue_a_b.csv');
        click.mockRestore();
    });

    it('shows a refusal', async () => {
        open('/revenue', (c) => (c.url.includes('format=csv') ? fail(403, 'Forbidden') : c.url.includes('/reports/revenue') ? ok(days) : ok([])));
        await clickExport();
        expect(await screen.findByText(messages.en['err.Forbidden'])).toBeTruthy();
    });
});

function pay(period: string, over: Partial<PaymentPeriod> = {}): PaymentPeriod {
    return { period, created: 0, paid: 0, paid_amount: 0, credited: 0, credited_credits: 0, failed: 0, expired: 0, closed: true, ...over };
}

describe('Payments', () => {
    it('keeps every period in the chart and tiles when the table is by pack', async () => {
        const periods = [pay('2026-12-12'), pay('2026-12-13', { paid: 1, paid_amount: 100 }), pay('2026-12-14')];
        const v = open('/payment-reports', (c) =>
            c.url.includes('by=pack') ? ok([pay('2026-12-13', { pack_code: 'pack_100', paid: 1, paid_amount: 100 })]) : c.url.includes('/reports/payments') ? ok(periods) : ok([]),
        );
        await waitFor(() => expect(screen.getByTestId('chart').textContent).toBe('2026-12-12,2026-12-13,2026-12-14'));
        fireEvent.click(screen.getByTestId('by-pack'));
        expect(await within(screen.getByTestId('payments-report-table')).findByText('pack_100')).toBeTruthy();
        expect(screen.getByTestId('chart').textContent).toBe('2026-12-12,2026-12-13,2026-12-14');
        expect(screen.getByTestId('tile-Cash-in').textContent).toContain('TWD 100');
        expect(v.calls.filter((c) => c.url.includes('by=pack'))).toHaveLength(1);
    });
});

const run: ReconRun = {
    id: '5',
    day: '2026-12-13',
    kind: 'provider',
    status: 'done',
    matched: 7,
    issues: 1,
    cleared: 0,
    started_by: 'schedule',
    started_at: '2026-12-13T17:30:00Z',
    finished_at: '2026-12-13T17:30:02Z',
};

const item: ReconItem = {
    id: '11',
    day: '2026-12-13',
    kind: 'provider',
    issue: 'amount_differs',
    key: 'T123',
    order_id: '42',
    trade_no: 'T123',
    ours: { order_id: '42', user_id: '7', status: 'paid', amount: 100, credits: 100000 },
    theirs: { trade_no: 'T123', order_id: '42', amount: 101, status: 'paid', charged_at: '2026-12-13T10:00:00Z' },
    status: 'open',
    first_run_id: '5',
    last_run_id: '5',
    updated_at: '2026-12-13T17:30:02Z',
};

describe('Reconciliation', () => {
    it('shows a run and its issues side by side, and resolves one with a note', async () => {
        let resolved = false;
        const v = open('/reconciliation/5', (c) => {
            if (c.method === 'POST') {
                resolved = true;
                return ok({ ...item, status: 'resolved', note: 'Refunded', resolved_by: 'admin:1' });
            }
            if (c.url.includes('/items')) return ok(resolved ? [] : [item]);
            return ok(run);
        });
        expect((await screen.findByTestId('run')).textContent).toContain('Done');
        const table = await screen.findByTestId('items-table');
        expect(await within(table).findByText('Amounts differ')).toBeTruthy();
        expect(table.textContent).toContain('TWD 100');
        expect(table.textContent).toContain('TWD 101');
        expect(table.textContent).toContain('1,000.00 credits');
        expect(v.calls.find((c) => c.url.includes('/items'))!.url).toContain('status=open');

        fireEvent.click(within(table).getByTestId('resolve-11'));
        const dialog = await screen.findByRole('dialog');
        fireEvent.click(within(dialog).getByRole('button', { name: 'Resolve' }));
        expect(await within(dialog).findByText('Say what was done')).toBeTruthy();
        fireEvent.change(within(dialog).getByRole('textbox'), { target: { value: ' Refunded ' } });
        fireEvent.click(within(dialog).getByRole('button', { name: 'Resolve' }));
        await waitFor(() => expect(resolved).toBe(true));
        const post = v.calls.find((c) => c.method === 'POST')!;
        expect(post.url).toContain('/reconciliations/items/11/resolve');
        expect(post.body).toEqual({ note: 'Refunded' });
    });

    it('follows a running run until it is done', async () => {
        let polls = 0;
        open('/reconciliation/5', (c) => {
            if (c.url.includes('/items')) return ok([]);
            polls++;
            return ok(polls < 2 ? { ...run, status: 'running', finished_at: null } : run);
        });
        expect(await screen.findByText('The run is under way')).toBeTruthy();
        await waitFor(() => expect(screen.getByTestId('run').textContent).toContain('Done'), { timeout: 3000 });
    });

    it('starts a run and opens it; one under way is a conflict', { timeout: 20000 }, async () => {
        let conflict = false;
        const v = open('/reconciliation', (c) => {
            if (c.method === 'POST') return conflict ? fail(409, 'Conflict') : ok({ ...run, id: '9', status: 'running' });
            if (c.url.includes('/reconciliations/9')) return ok({ ...run, id: '9' });
            return ok([]);
        });
        conflict = true;
        fireEvent.click(await screen.findByTestId('start-run'));
        expect(await screen.findByText(/under way: open it from the list/)).toBeTruthy();
        conflict = false;
        // the button leaves its loading state before it takes a click
        await waitFor(() => expect(screen.getByTestId('start-run').className).not.toContain('ant-btn-loading'));
        fireEvent.click(screen.getByTestId('start-run'));
        expect(await screen.findByText('Provider reconciliation of 2026-12-13')).toBeTruthy();
        const post = v.calls.filter((c) => c.method === 'POST').pop()!;
        expect(post.body).toMatchObject({ kind: 'provider' });
        expect((post.body as { day: string }).day).toMatch(/^\d{4}-\d{2}-\d{2}$/);
    });
});

describe('Bonus for finance', () => {
    const member: MemberDetail = {
        id: '7',
        email: 'player@example.test',
        nickname: 'Lucky',
        status: 'active',
        totp_enabled: false,
        last_login_at: null,
        created_at: '2026-12-01T00:00:00Z',
        last_login_ip: '',
        failed_login_count: 0,
        recent_logins: [],
        wallet: { balance: 100000, updated_at: '2026-12-10T08:00:00Z' },
    };

    it('gives a bonus, never a correction', async () => {
        const v = open('/members/7', (c) =>
            c.method === 'POST'
                ? ok({ id: '99', user_id: '7', type: 'bonus', amount: 1000, balance_after: 101000, ref_type: 'admin', ref_id: 'k', operator: 'admin:1', remark: 'x', created_at: '2026-12-10T09:00:00Z' })
                : c.url.endsWith('/members/7')
                  ? ok(member)
                  : ok([]),
        );
        expect(screen.queryByRole('button', { name: 'Adjust balance' })).toBeNull();
        fireEvent.click(await screen.findByRole('button', { name: 'Give a bonus' }));
        const dialog = await screen.findByRole('dialog');
        expect(within(dialog).queryByText('Correction')).toBeNull();
        fireEvent.change(within(dialog).getByRole('spinbutton'), { target: { value: '10' } });
        fireEvent.change(within(dialog).getByRole('textbox'), { target: { value: 'Loyalty' } });
        fireEvent.click(within(dialog).getByRole('button', { name: 'Review' }));
        fireEvent.click(await within(dialog).findByRole('button', { name: 'Confirm adjustment' }));
        await waitFor(() => expect(v.calls.some((c) => c.method === 'POST')).toBe(true));
        expect(v.calls.find((c) => c.method === 'POST')!.body).toMatchObject({ kind: 'bonus', amount: 1000 });
    });
});
