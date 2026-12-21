import { cleanup, fireEvent, screen, waitFor, within } from '@testing-library/react';
import { afterEach, describe, expect, it } from 'vitest';
import type { AdjustRequest, Permission } from '../../src/api/admin';
import AppRoutes from '../../src/App';
import { admin, fail, ok, renderWith, session, type Handler } from './helpers';

afterEach(cleanup);

function request(over: Partial<AdjustRequest> = {}): AdjustRequest {
    return {
        id: '5',
        member_id: '7',
        member_email: 'player@example.test',
        kind: 'correction',
        amount: 2000000,
        reason: 'Refund of a lost round',
        status: 'pending',
        requested_by: '2',
        requested_by_email: 'ops@example.test',
        created_at: '2026-12-20T08:00:00Z',
        expires_at: '2026-12-21T08:00:00Z',
        ...over,
    };
}

const list = (items: AdjustRequest[]) => ({ status: 200, body: { data: items, page: { page: 1, size: 20, total: items.length } } });

function open(handler: Handler, perms: Permission[] = ['members.view', 'wallet.adjust', 'wallet.bonus'], id = '1') {
    const v = renderWith(<AppRoutes />, handler, '/approvals');
    v.session.started(session(1, admin({ id, role: 'operator', permissions: perms })));
    return v;
}

describe('Approvals', () => {
    it('lists the pending requests, and filters by status', async () => {
        const v = open((c) => (c.method === 'GET' && c.url.includes('/approvals') ? list([request()]) : ok([])));
        const row = (await screen.findByText('player@example.test')).closest('tr')!;
        expect(row.textContent).toContain('+20,000.00');
        expect(row.textContent).toContain('ops@example.test');
        expect(within(row).getByText('Pending')).toBeTruthy();
        expect(v.calls.find((c) => c.url.includes('/approvals'))!.url).toContain('status=pending');

        fireEvent.click(screen.getByText('Approved'));
        await waitFor(() => expect(v.calls.some((c) => c.url.includes('status=approved'))).toBe(true));
    });

    it('approves after a look, then reads the list again', async () => {
        let approved = false;
        const v = open((c) => {
            if (c.method === 'POST') {
                approved = true;
                return ok(request({ status: 'approved', decided_by: '1', ledger_id: '99' }));
            }
            return c.url.includes('/approvals') ? list(approved ? [] : [request()]) : ok([]);
        });
        fireEvent.click(await screen.findByRole('button', { name: /Approve/ }));
        const dialog = await screen.findByRole('dialog');
        expect(within(dialog).getByTestId('approve-review').textContent).toContain('Refund of a lost round');
        expect(v.calls.some((c) => c.method === 'POST')).toBe(false);
        fireEvent.click(within(dialog).getByRole('button', { name: 'Approve' }));
        expect(await screen.findByText('Approved: +20,000.00 credits for player@example.test')).toBeTruthy();
        expect(v.calls.find((c) => c.method === 'POST')!.url).toContain('/approvals/5/approve');
        await waitFor(() => expect(screen.queryByText('player@example.test')).toBeNull());
    });

    it('shows why an approval failed, and keeps the dialog', async () => {
        open((c) => (c.method === 'POST' ? fail(409, 'InsufficientBalance') : c.url.includes('/approvals') ? list([request({ amount: -2000000 })]) : ok([])));
        fireEvent.click(await screen.findByRole('button', { name: /Approve/ }));
        const dialog = await screen.findByRole('dialog');
        fireEvent.click(within(dialog).getByRole('button', { name: 'Approve' }));
        expect(await within(dialog).findByText('The balance is too low for this debit.')).toBeTruthy();
    });

    it('rejects with a reason', async () => {
        const v = open((c) => (c.method === 'POST' ? ok(request({ status: 'rejected' })) : c.url.includes('/approvals') ? list([request()]) : ok([])));
        fireEvent.click(await screen.findByRole('button', { name: /Reject/ }));
        const dialog = await screen.findByRole('dialog');
        fireEvent.click(within(dialog).getByRole('button', { name: 'Reject' }));
        expect(await within(dialog).findByText('Give a reason: it goes to the audit log')).toBeTruthy();
        fireEvent.change(within(dialog).getByRole('textbox'), { target: { value: ' No such refund ' } });
        fireEvent.click(within(dialog).getByRole('button', { name: 'Reject' }));
        await waitFor(() => expect(v.calls.some((c) => c.method === 'POST')).toBe(true));
        const post = v.calls.find((c) => c.method === 'POST')!;
        expect(post.url).toContain('/approvals/5/reject');
        expect(post.body).toEqual({ reason: 'No such refund' });
    });

    it('lets whoever asked withdraw, never approve', async () => {
        open((c) => (c.url.includes('/approvals') ? list([request()]) : ok([])), undefined, '2');
        expect(await screen.findByRole('button', { name: /Withdraw/ })).toBeTruthy();
        expect(screen.queryByRole('button', { name: /Approve/ })).toBeNull();
    });

    it('leaves a correction to the roles that make corrections', async () => {
        open((c) => (c.url.includes('/approvals') ? list([request(), request({ id: '6', kind: 'bonus', member_email: 'other@example.test' })]) : ok([])), [
            'members.view',
            'wallet.bonus',
        ]);
        const row = (await screen.findByText('player@example.test')).closest('tr')!;
        expect(within(row).getByText('Corrections only')).toBeTruthy();
        const bonus = screen.getByText('other@example.test').closest('tr')!;
        expect(within(bonus).getByRole('button', { name: /Approve/ })).toBeTruthy();
    });

    it('offers to approve again a request whose approval did not finish, never to reject it', async () => {
        open((c) => (c.url.includes('/approvals') ? list([request({ status: 'approving', decided_by: '3' })]) : ok([])));
        const row = (await screen.findByText('player@example.test')).closest('tr')!;
        expect(within(row).getByText('Approving')).toBeTruthy();
        expect(within(row).getByRole('button', { name: /Approve again/ })).toBeTruthy();
        expect(within(row).queryByRole('button', { name: /Reject/ })).toBeNull();
    });

    it('is refused to a viewer', async () => {
        open(() => ok([]), ['members.view']);
        expect(await screen.findByText('Not allowed')).toBeTruthy();
    });
});
