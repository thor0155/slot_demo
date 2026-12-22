import { cleanup, fireEvent, screen, waitFor, within } from '@testing-library/react';
import { afterEach, describe, expect, it } from 'vitest';
import type { MemberDetail, Permission } from '../../src/api/admin';
import AppRoutes from '../../src/App';
import { messages } from '../../src/i18n';
import { admin, fail, ok, renderWith, session, type Handler } from './helpers';

afterEach(cleanup);

const member: MemberDetail = {
    id: '7',
    email: 'player@example.test',
    nickname: 'Lucky',
    status: 'active',
    totp_enabled: false,
    last_login_at: '2026-12-10T08:00:00Z',
    created_at: '2026-12-01T00:00:00Z',
    last_login_ip: '10.0.0.9',
    failed_login_count: 0,
    recent_logins: [
        { ip: '10.0.0.9', user_agent: 'Firefox', result: 'success', created_at: '2026-12-10T08:00:00Z' },
        { ip: '10.0.0.8', user_agent: 'Firefox', result: 'recovery_code', created_at: '2026-12-09T08:00:00Z' },
        { ip: '10.0.0.6', user_agent: 'Firefox', result: 'totp_reset', created_at: '2026-12-08T09:00:00Z' },
        { ip: '10.0.0.7', user_agent: 'curl', result: 'mfa_failed', created_at: '2026-12-08T08:00:00Z' },
    ],
    wallet: { balance: 100000, updated_at: '2026-12-10T08:00:00Z' },
};

const empty = ok([]);

function open(perms: Permission[], handler: Handler = () => empty, adjustLimit: number | null = 100000, m: MemberDetail = member) {
    const v = renderWith(
        <AppRoutes />,
        (c) => (c.method === 'GET' && c.url.endsWith('/members/7') ? ok(m) : handler(c)),
        '/members/7',
    );
    v.session.started(session(1, admin({ role: 'operator', permissions: perms, adjust_limit: adjustLimit })));
    return v;
}

const operator: Permission[] = ['members.view', 'members.status', 'wallet.adjust'];

// a bonus by default; debit makes it a correction that takes money away
async function fillAdjust(amount: string, debit = false, reason = 'Goodwill') {
    fireEvent.click(await screen.findByRole('button', { name: 'Adjust balance' }));
    const dialog = await screen.findByRole('dialog');
    if (debit) {
        fireEvent.click(within(dialog).getByText('Correction'));
        fireEvent.click(await within(dialog).findByText('Debit (deduct)'));
    }
    fireEvent.change(within(dialog).getByRole('spinbutton'), { target: { value: amount } });
    fireEvent.change(within(dialog).getByRole('textbox'), { target: { value: reason } });
    fireEvent.click(within(dialog).getByRole('button', { name: 'Review' }));
    return dialog;
}

describe('Member detail', () => {
    it('shows the profile, the wallet and the sign-ins', async () => {
        open(['members.view']);
        expect(await screen.findByText('player@example.test')).toBeTruthy();
        expect((await screen.findByTestId('balance')).textContent).toContain('1,000.00');
        expect(screen.getByText('10.0.0.9', { selector: 'td' })).toBeTruthy();
        // a recovery-code sign-in is not shown as a failure
        expect(screen.getByText('Signed in').className).toContain('green');
        expect(screen.getByText('Recovery code').className).toContain('orange');
        expect(screen.getByText('2FA reset came due').className).toContain('orange');
        expect(screen.getByText('Wrong 2FA code').className).toContain('red');
        // a viewer sees no ban or adjust
        expect(screen.queryByRole('button', { name: /Ban/ })).toBeNull();
        expect(screen.queryByRole('button', { name: 'Adjust balance' })).toBeNull();
    });

    it('reviews an adjustment before it is sent, once, in cents', async () => {
        const v = open(operator, (c) =>
            c.method === 'POST'
                ? ok({ id: '99', user_id: '7', type: 'bonus', amount: 50000, balance_after: 150000, ref_type: 'admin', ref_id: 'k', operator: 'admin:1', remark: 'Goodwill', created_at: '2026-12-10T09:00:00Z' })
                : empty,
        );
        const dialog = await fillAdjust('500');
        const review = await within(dialog).findByTestId('adjust-review');
        expect(review.textContent).toContain('Bonus');
        expect(review.textContent).toContain('+500.00 credits');
        expect(review.textContent).toContain('1,000.00 → 1,500.00');
        expect(v.calls.some((c) => c.method === 'POST')).toBe(false);

        fireEvent.click(within(dialog).getByRole('button', { name: 'Confirm adjustment' }));
        await waitFor(() => expect(v.calls.filter((c) => c.method === 'POST')).toHaveLength(1));
        const post = v.calls.find((c) => c.method === 'POST')!;
        expect(post.url).toContain('/members/7/wallet/adjust');
        const body = post.body as { kind: string; amount: number; reason: string; idempotency_key: string };
        expect(body.kind).toBe('bonus');
        expect(body.amount).toBe(50000);
        expect(body.reason).toBe('Goodwill');
        expect(body.idempotency_key).toMatch(/^[0-9a-f]{32}$/);
    });

    it('works without crypto.randomUUID (plain HTTP to another host)', async () => {
        const saved = crypto.randomUUID;
        Object.defineProperty(crypto, 'randomUUID', { value: undefined, configurable: true });
        try {
            open(operator);
            const dialog = await fillAdjust('5');
            expect((await within(dialog).findByTestId('adjust-review')).textContent).toContain('+5.00 credits');
        } finally {
            Object.defineProperty(crypto, 'randomUUID', { value: saved, configurable: true });
        }
    });

    it('keeps the key when an adjustment is retried after an error', async () => {
        let n = 0;
        const v = open(operator, (c) => (c.method === 'POST' ? (n++ === 0 ? fail(500, 'Failure') : ok({ id: '1', amount: -2000, balance_after: 98000 })) : empty));
        const dialog = await fillAdjust('20', true);
        expect((await within(dialog).findByTestId('adjust-review')).textContent).toContain('−20.00 credits');
        fireEvent.click(within(dialog).getByRole('button', { name: 'Confirm adjustment' }));
        expect(await within(dialog).findByText(messages.en['err.Failure'])).toBeTruthy();
        // the outcome is unknown: the retry carries the same key
        fireEvent.click(within(dialog).getByRole('button', { name: 'Confirm adjustment' }));
        await waitFor(() => expect(v.calls.filter((c) => c.method === 'POST')).toHaveLength(2));
        const [a, b] = v.calls.filter((c) => c.method === 'POST').map((c) => c.body as { kind: string; amount: number; idempotency_key: string });
        expect(a.kind).toBe('correction');
        expect(a.amount).toBe(-2000);
        expect(b.idempotency_key).toBe(a.idempotency_key);
    });

    it('holds an operator to the adjust limit, and a debit to the balance', async () => {
        open(operator);
        let dialog = await fillAdjust('100001');
        expect(await within(dialog).findByText('At most 100,000 credits')).toBeTruthy();
        fireEvent.click(within(dialog).getByRole('button', { name: 'Cancel' }));
        await waitFor(() => expect(screen.queryByRole('dialog')).toBeNull());

        dialog = await fillAdjust('1001', true);
        expect(await within(dialog).findByText('The balance is 1,000.00')).toBeTruthy();
    });

    it('takes the limit from the backend', async () => {
        open(operator, () => empty, 500000);
        const dialog = await fillAdjust('200000');
        expect(await within(dialog).findByTestId('adjust-review')).toBeTruthy();
        cleanup();
        open([...operator, 'wallet.adjust.unlimited'], () => empty, null);
        const d2 = await fillAdjust('900000');
        expect(await within(d2).findByTestId('adjust-review')).toBeTruthy();
    });

    it('sends an adjustment over the threshold for approval', async () => {
        const v = renderWith(
            <AppRoutes />,
            (c) =>
                c.method === 'GET' && c.url.endsWith('/members/7')
                    ? ok(member)
                    : c.method === 'POST'
                      ? { status: 202, body: { data: { id: '5', member_id: '7', kind: 'bonus', amount: 2000000, status: 'pending' } } }
                      : empty,
            '/members/7',
        );
        v.session.started(session(1, admin({ role: 'operator', permissions: operator, adjust_limit: 100000, approval_threshold: 10000 })));
        let dialog = await fillAdjust('10000');
        expect(await within(dialog).findByTestId('adjust-review')).toBeTruthy();
        expect(within(dialog).queryByTestId('adjust-approval')).toBeNull();
        fireEvent.click(within(dialog).getByRole('button', { name: 'Back' }));
        fireEvent.click(within(dialog).getByRole('button', { name: 'Cancel' }));
        await waitFor(() => expect(screen.queryByRole('dialog')).toBeNull());

        dialog = await fillAdjust('20000');
        expect((await within(dialog).findByTestId('adjust-approval')).textContent).toContain('Over 10,000 credits');
        fireEvent.click(within(dialog).getByRole('button', { name: 'Send for approval' }));
        expect(await screen.findByText('Sent for approval: +20,000.00 credits wait for another admin')).toBeTruthy();
        await waitFor(() => expect(screen.queryByRole('dialog')).toBeNull());
    });

    it('cannot be closed while the adjustment is on its way, and reports it after', async () => {
        let answer: (a: { status: number; body?: unknown }) => void = () => {};
        const v = open(operator, (c) =>
            c.method === 'POST' ? new Promise((resolve) => (answer = resolve)) : empty,
        );
        const dialog = await fillAdjust('500');
        await within(dialog).findByTestId('adjust-review');
        expect(screen.getByRole('button', { name: 'Close' })).toBeTruthy(); // the X, until it is sent
        fireEvent.click(within(dialog).getByRole('button', { name: 'Confirm adjustment' }));
        await waitFor(() => expect(v.calls.some((c) => c.method === 'POST')).toBe(true));

        const back = within(dialog).getByRole('button', { name: 'Back' }) as HTMLButtonElement;
        expect(back.disabled).toBe(true);
        fireEvent.click(back);
        fireEvent.keyDown(dialog, { key: 'Escape' });
        expect(screen.queryByRole('button', { name: 'Close' })).toBeNull();
        expect(within(dialog).getByTestId('adjust-review')).toBeTruthy();

        answer(ok({ id: '9', amount: 50000, balance_after: 150000 }));
        expect(await screen.findByText('+500.00 credits: balance 1,500.00')).toBeTruthy();
        await waitFor(() => expect(screen.queryByRole('dialog')).toBeNull());
        // the member is read again for the new balance
        await waitFor(() => expect(v.calls.filter((c) => c.method === 'GET' && c.url.endsWith('/members/7')).length).toBeGreaterThan(1));
    });

    it('asks for a reason to ban', async () => {
        const v = open(operator, (c) => (c.method === 'PUT' ? ok({ ...member, status: 'banned' }) : empty));
        fireEvent.click(await screen.findByRole('button', { name: /Ban/ }));
        const dialog = await screen.findByRole('dialog');
        fireEvent.click(within(dialog).getByRole('button', { name: /Ban/ }));
        expect(await within(dialog).findByText('Give a reason: it goes to the audit log')).toBeTruthy();
        fireEvent.change(within(dialog).getByRole('textbox'), { target: { value: 'Chargeback' } });
        fireEvent.click(within(dialog).getByRole('button', { name: /Ban/ }));
        await waitFor(() => expect(v.calls.find((c) => c.method === 'PUT')?.body).toEqual({ status: 'banned', reason: 'Chargeback' }));
    });
});

describe('2FA reset', () => {
    it('is offered with members.totp_reset while 2FA is on, asks for a reason, and turns it off', async () => {
        const on = { ...member, totp_enabled: true };
        const v = renderWith(
            <AppRoutes />,
            (c) => {
                if (c.method === 'GET' && c.url.endsWith('/members/7')) return ok(on);
                if (c.method === 'POST') return ok({ ...on, totp_enabled: false });
                return empty;
            },
            '/members/7',
        );
        v.session.started(session(1, admin({ role: 'operator', permissions: [...operator, 'members.totp_reset'] })));
        fireEvent.click(await screen.findByRole('button', { name: 'Reset 2FA' }));
        const dialog = await screen.findByRole('dialog');
        expect(dialog.textContent).toContain('lost the authenticator app and every recovery code');
        fireEvent.click(within(dialog).getByRole('button', { name: 'Turn 2FA off' }));
        expect(await within(dialog).findByText('Give a reason: it goes to the audit log')).toBeTruthy();
        fireEvent.change(within(dialog).getByRole('textbox'), { target: { value: 'ID checked by mail' } });
        fireEvent.click(within(dialog).getByRole('button', { name: 'Turn 2FA off' }));
        await waitFor(() => expect(v.calls.find((c) => c.method === 'POST')).toBeTruthy());
        const post = v.calls.find((c) => c.method === 'POST')!;
        expect(post.url).toContain('/members/7/totp/reset');
        const body = post.body as { reason: string; idempotency_key: string };
        expect(body.reason).toBe('ID checked by mail');
        expect(body.idempotency_key).toMatch(/^[0-9a-f]{32}$/);
    });

    it('keeps the key when the reset is retried after an error', async () => {
        const on = { ...member, totp_enabled: true };
        let posts = 0;
        const v = renderWith(
            <AppRoutes />,
            (c) => {
                if (c.method === 'GET' && c.url.endsWith('/members/7')) return ok(on);
                if (c.method === 'POST') return ++posts === 1 ? fail(500, 'Internal') : ok({ ...on, totp_enabled: false });
                return empty;
            },
            '/members/7',
        );
        v.session.started(session(1, admin({ role: 'operator', permissions: [...operator, 'members.totp_reset'] })));
        fireEvent.click(await screen.findByRole('button', { name: 'Reset 2FA' }));
        const dialog = await screen.findByRole('dialog');
        fireEvent.change(within(dialog).getByRole('textbox'), { target: { value: 'ID checked by mail' } });
        fireEvent.click(within(dialog).getByRole('button', { name: 'Turn 2FA off' }));
        expect(await within(dialog).findByRole('alert')).toBeTruthy();
        fireEvent.click(within(dialog).getByRole('button', { name: 'Turn 2FA off' }));
        await waitFor(() => expect(v.calls.filter((c) => c.method === 'POST')).toHaveLength(2));
        const [first, second] = v.calls.filter((c) => c.method === 'POST').map((c) => (c.body as { idempotency_key: string }).idempotency_key);
        expect(second).toBe(first);
    });

    it('is not offered without the permission, or while 2FA is off', async () => {
        open(operator, undefined, 100000, { ...member, totp_enabled: true });
        expect(await screen.findByText('On')).toBeTruthy();
        expect(await screen.findByText('player@example.test')).toBeTruthy();
        expect(screen.queryByRole('button', { name: 'Reset 2FA' })).toBeNull();
        cleanup();
        open([...operator, 'members.totp_reset']);
        expect(await screen.findByText('player@example.test')).toBeTruthy();
        expect(screen.queryByRole('button', { name: 'Reset 2FA' })).toBeNull();
    });
});

describe('Step-up', () => {
    const until = () => new Date(Date.now() + 5 * 60_000).toISOString();

    async function ban() {
        fireEvent.click(await screen.findByRole('button', { name: /Ban/ }));
        const dialog = await screen.findByRole('dialog');
        fireEvent.change(within(dialog).getByRole('textbox'), { target: { value: 'Chargeback' } });
        fireEvent.click(within(dialog).getByRole('button', { name: /Ban/ }));
        return dialog;
    }

    it('asks for a fresh code when the change needs one, then sends the change again', async () => {
        const v = open(operator, (c) => {
            if (c.url.endsWith('/me/step-up')) {
                return (c.body as { code: string }).code === '123456' ? ok({ step_up_token: 'g1', until: until() }) : fail(400, 'InvalidOTP');
            }
            if (c.method === 'PUT') return c.headers['X-Step-Up'] === 'g1' ? ok({ ...member, status: 'banned' }) : fail(403, 'StepUpRequired');
            return empty;
        });
        await ban();
        const step = await screen.findByTestId('step-up');
        expect(step.textContent).toContain('This change needs a fresh code');
        fireEvent.change(within(step).getByLabelText('Authentication code'), { target: { value: '000000' } });
        fireEvent.click(within(step).getByRole('button', { name: 'Confirm' }));
        expect(await within(step).findByText('That code is wrong or was already used. Wait for the next one.')).toBeTruthy();
        fireEvent.change(within(step).getByLabelText('Authentication code'), { target: { value: '123456' } });
        fireEvent.click(within(step).getByRole('button', { name: 'Confirm' }));
        await waitFor(() => expect(v.calls.filter((c) => c.method === 'PUT')).toHaveLength(2));
        const puts = v.calls.filter((c) => c.method === 'PUT');
        expect(puts[1].headers['X-Step-Up']).toBe('g1');
        expect(puts[1].body).toEqual({ status: 'banned', reason: 'Chargeback' });
    });

    it('reports the change refused when the code is cancelled', async () => {
        const v = open(operator, (c) => (c.method === 'PUT' ? fail(403, 'StepUpRequired') : empty));
        const dialog = await ban();
        const step = await screen.findByTestId('step-up');
        fireEvent.click(within(step).getByRole('button', { name: 'Cancel' }));
        expect(await within(dialog).findByText('This change needs a fresh code from your authenticator app.')).toBeTruthy();
        expect(v.calls.filter((c) => c.method === 'PUT')).toHaveLength(1);
        expect(v.calls.some((c) => c.url.endsWith('/me/step-up'))).toBe(false);
    });
});

describe('Kick', () => {
    it('is offered with members.kick, asks for a reason, and says how many sessions ended', async () => {
        const v = open([...operator, 'members.kick'], (c) => (c.method === 'POST' && c.url.endsWith('/members/7/kick') ? ok({ sessions: 2 }) : empty));
        fireEvent.click(await screen.findByRole('button', { name: /Kick/ }));
        const dialog = await screen.findByRole('dialog');
        fireEvent.click(within(dialog).getByRole('button', { name: 'Kick' }));
        expect(await within(dialog).findByText('Give a reason: it goes to the audit log')).toBeTruthy();
        fireEvent.change(within(dialog).getByRole('textbox'), { target: { value: ' Abuse ' } });
        fireEvent.click(within(dialog).getByRole('button', { name: 'Kick' }));
        await waitFor(() => expect(v.calls.find((c) => c.method === 'POST')?.body).toEqual({ reason: 'Abuse' }));
        expect(await screen.findByText('player@example.test disconnected, sessions ended: 2')).toBeTruthy();
        await waitFor(() => expect(screen.queryByRole('dialog')).toBeNull());
    });

    it('is not offered without members.kick', async () => {
        open(operator);
        await screen.findByText('player@example.test');
        expect(screen.queryByRole('button', { name: /Kick/ })).toBeNull();
    });
});

describe('compactJson', () => {
    it('keeps arrays of numbers on one line', async () => {
        const { compactJson } = await import('../../src/pages/records');
        expect(compactJson({ grid: [1, 2, -3.5], lines: [{ id: 1 }] })).toBe('{\n  "grid": [1, 2, -3.5],\n  "lines": [\n    {\n      "id": 1\n    }\n  ]\n}');
    });
});
