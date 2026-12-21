import { QueryClient, QueryClientProvider } from '@tanstack/react-query';
import { cleanup, fireEvent, render, screen, waitFor, within } from '@testing-library/react';
import { MemoryRouter } from 'react-router';
import { afterEach, describe, expect, it, vi } from 'vitest';
import { createApi } from '../../src/api';
import { AppProvider } from '../../src/context';
import { I18nProvider } from '../../src/i18n';
import { codesFile, normalizeCode } from '../../src/pages/member/RecoveryCodes';
import Security from '../../src/pages/member/Security';
import { MemStore, fakeFetch, pair, user, type Call } from './helpers';

const config = { authUrl: 'http://auth', platformUrl: 'http://platform', paymentUrl: 'http://payment' };
const codes = Array.from({ length: 10 }, (_, i) => `aaaa-bbbb-cccc-000${i}`);
const on = { ...user, totp_enabled: true, recovery_codes_left: 10 };

afterEach(() => {
    cleanup();
    vi.unstubAllGlobals();
});

function setup(me: object, handler: (c: Call) => { status: number; body?: unknown }, reenroll?: { token: string; until: string }) {
    const f = fakeFetch((c) => (c.method === 'GET' && c.url.endsWith('/me') ? { status: 200, body: { data: me } } : handler(c)));
    const api = createApi(config, new MemStore(), f.fn);
    api.session.set({ ...pair(1), reenroll });
    render(
        <AppProvider api={api} config={config}>
            <I18nProvider lang="en">
                <QueryClientProvider client={new QueryClient({ defaultOptions: { queries: { retry: false } } })}>
                    <MemoryRouter>
                        <Security />
                    </MemoryRouter>
                </QueryClientProvider>
            </I18nProvider>
        </AppProvider>,
    );
    return { api, calls: f.calls };
}

function fill(label: string, value: string) {
    fireEvent.change(screen.getByLabelText(label), { target: { value } });
}

const posts = (calls: Call[]) => calls.filter((c) => c.method === 'POST');

/** The number of the code the confirm step asks for, from its field's label. */
function askedFor(): number {
    const label = within(screen.getByTestId('recovery-confirm')).getByText(/^Code \d+$/);
    return Number(label.textContent!.slice('Code '.length));
}

/** Says the codes are saved and types back the one asked for. */
async function confirmSaved(set = codes) {
    fireEvent.click(screen.getByRole('button', { name: "I've saved them" }));
    await screen.findByTestId('recovery-confirm');
    const n = askedFor();
    fill(`Code ${n}`, set[n - 1]);
    fireEvent.click(screen.getByRole('button', { name: 'Confirm' }));
}

describe('Security', () => {
    it('shows the recovery codes once after turning two-step verification on', async () => {
        const writeText = vi.fn(async () => {});
        vi.stubGlobal('navigator', { ...navigator, clipboard: { writeText } });
        const { api, calls } = setup(user, (c) => {
            if (c.url.endsWith('/me/totp/setup')) return { status: 200, body: { data: { secret: 'JBSWY3DPEHPK3PXP', otpauth_uri: 'otpauth://totp/x' } } };
            return { status: 200, body: { data: { ...on, recovery_codes: codes } } };
        });
        fireEvent.click(await screen.findByRole('button', { name: 'Set up' }));
        await screen.findByTestId('totp-key');
        fill('Code', '123456');
        fireEvent.click(screen.getByRole('button', { name: 'Turn on' }));

        const shown = await screen.findByTestId('recovery-codes');
        expect(within(shown).getAllByRole('listitem').map((li) => li.textContent)).toEqual(codes);
        // the codes are not kept: not in the stored session
        expect(api.session.user).not.toHaveProperty('recovery_codes');
        expect(JSON.stringify(api.session.user)).not.toContain(codes[0]);
        expect(api.session.user?.totp_enabled).toBe(true);
        expect(posts(calls)[1].body).toEqual({ code: '123456' });

        fireEvent.click(within(shown).getByRole('button', { name: 'Copy' }));
        await screen.findByText('Copied.');
        expect(writeText).toHaveBeenCalledWith(codes.join('\n'));

        await confirmSaved();
        await waitFor(() => expect(screen.queryByTestId('recovery-confirm')).toBeNull());
        expect(screen.queryByTestId('recovery-codes')).toBeNull();
        expect(screen.getByTestId('codes-left').textContent).toBe('Recovery codes left: 10');
    });

    it('says so when the codes cannot be copied', async () => {
        vi.stubGlobal('navigator', { ...navigator, clipboard: undefined });
        setup(on, () => ({ status: 200, body: { data: { ...on, recovery_codes: codes } } }));
        await screen.findByTestId('codes-left');
        const form = screen.getByRole('button', { name: 'New recovery codes' }).closest('form')!;
        fireEvent.change(within(form).getByLabelText('Code'), { target: { value: '654321' } });
        fireEvent.click(within(form).getByRole('button', { name: 'New recovery codes' }));
        fireEvent.click(await screen.findByRole('button', { name: 'Copy' }));
        expect((await screen.findByRole('alert')).textContent).toBe('Could not copy. Download the codes instead.');
    });

    it('makes a new set with an app code', async () => {
        const { calls } = setup(on, () => ({ status: 200, body: { data: { ...on, recovery_codes: codes } } }));
        await screen.findByTestId('codes-left');
        const form = screen.getByRole('button', { name: 'New recovery codes' }).closest('form')!;
        fireEvent.change(within(form).getByLabelText('Code'), { target: { value: '654321' } });
        fireEvent.click(within(form).getByRole('button', { name: 'New recovery codes' }));
        await screen.findByTestId('recovery-codes');
        expect(posts(calls)[0].url).toBe('http://auth/me/totp/recovery-codes');
        expect(posts(calls)[0].body).toEqual({ code: '654321' });
    });

    it('warns when few codes are left', async () => {
        setup({ ...on, recovery_codes_left: 2 }, () => ({ status: 500 }));
        expect((await screen.findByTestId('codes-left')).textContent).toBe('Recovery codes left: 2');
        expect(screen.getByText('Few recovery codes are left. Make a new set.')).toBeTruthy();
    });

    it('cancels a pending request to turn two-step verification off', async () => {
        const { api, calls } = setup({ ...on, totp_reset_due_at: '2026-12-25T10:00:00Z' }, () => ({ status: 200, body: { data: on } }));
        expect((await screen.findByRole('alert')).textContent).toContain('Someone asked to turn off two-step verification');
        fireEvent.click(screen.getByRole('button', { name: 'Cancel the request' }));
        await screen.findByText('The request was cancelled. Two-step verification stays on.');
        const del = calls.find((c) => c.method === 'DELETE');
        expect(del?.url).toBe('http://auth/me/totp/reset');
        expect(screen.queryByRole('button', { name: 'Cancel the request' })).toBeNull();
        expect(api.session.user?.totp_enabled).toBe(true);
    });

    it('turns two-step verification off with a recovery code', async () => {
        const { api, calls } = setup(on, () => ({ status: 200, body: { data: user } }));
        await screen.findByTestId('codes-left');
        fireEvent.click(screen.getByRole('button', { name: 'Use a recovery code' }));
        fill('Recovery code', 'aaaa-bbbb-cccc-0001');
        fireEvent.click(screen.getByRole('button', { name: 'Turn off' }));
        await screen.findByText('Two-step verification is off.');
        expect(posts(calls)[0].url).toBe('http://auth/me/totp/disable');
        expect(posts(calls)[0].body).toEqual({ recovery_code: 'aaaa-bbbb-cccc-0001' });
        expect(api.session.user?.totp_enabled).toBe(false);
    });

    it('replaces the authenticator after a recovery-code sign-in, with its token', async () => {
        const until = new Date(Date.now() + 30 * 60_000).toISOString();
        const { api, calls } = setup(
            { ...on, recovery_codes_left: 9 },
            (c) => {
                if (c.url.endsWith('/me/totp/setup')) return { status: 200, body: { data: { secret: 'JBSWY3DPEHPK3PXP', otpauth_uri: 'otpauth://totp/x' } } };
                return { status: 200, body: { data: { ...on, recovery_codes: codes } } };
            },
            { token: 'r1', until },
        );
        const box = await screen.findByTestId('reenroll');
        expect(box.textContent).toContain('You signed in with a recovery code.');
        fireEvent.click(within(box).getByRole('button', { name: 'Set up a new authenticator' }));
        await screen.findByTestId('totp-key');
        // only the new authenticator's form while it is set up
        expect(screen.queryByRole('button', { name: 'Turn off' })).toBeNull();
        fill('Code', '123456');
        fireEvent.click(screen.getByRole('button', { name: 'Replace authenticator' }));
        await screen.findByTestId('recovery-codes');
        expect(posts(calls).map((c) => c.url)).toEqual(['http://auth/me/totp/setup', 'http://auth/me/totp/enable']);
        expect(posts(calls).map((c) => c.body)).toEqual([{ reenroll_token: 'r1' }, { code: '123456', reenroll_token: 'r1' }]);
        expect(api.session.reenroll).toBeNull();
        await confirmSaved();
        await screen.findByTestId('codes-left');
        expect(screen.queryByTestId('reenroll')).toBeNull();
    });

    it('offers no replacement without a recovery-code sign-in, or once its window ended', async () => {
        setup(on, () => ({ status: 500 }));
        await screen.findByTestId('codes-left');
        expect(screen.queryByTestId('reenroll')).toBeNull();
        cleanup();
        setup(on, () => ({ status: 500 }), { token: 'r1', until: new Date(Date.now() - 1000).toISOString() });
        await screen.findByTestId('codes-left');
        expect(screen.queryByTestId('reenroll')).toBeNull();
    });

    it('hides the codes and asks for one back before closing them', async () => {
        setup(on, () => ({ status: 200, body: { data: { ...on, recovery_codes: codes } } }));
        await screen.findByTestId('codes-left');
        const form = screen.getByRole('button', { name: 'New recovery codes' }).closest('form')!;
        fireEvent.change(within(form).getByLabelText('Code'), { target: { value: '654321' } });
        fireEvent.click(within(form).getByRole('button', { name: 'New recovery codes' }));
        await screen.findByTestId('recovery-codes');

        fireEvent.click(screen.getByRole('button', { name: "I've saved them" }));
        const confirm = await screen.findByTestId('recovery-confirm');
        // the list is gone: the code has to come from the saved copy
        expect(screen.queryByTestId('recovery-codes')).toBeNull();
        expect(confirm.textContent).not.toContain(codes[0]);
        const n = askedFor();
        expect(n).toBeGreaterThanOrEqual(1);
        expect(n).toBeLessThanOrEqual(codes.length);

        // another code of the set is not the one asked for
        fill(`Code ${n}`, codes[n % codes.length]);
        fireEvent.click(screen.getByRole('button', { name: 'Confirm' }));
        expect((await screen.findByRole('alert')).textContent).toBe(`That is not code ${n}. Check your saved copy, or show the codes again.`);
        expect(screen.getByTestId('recovery-confirm')).toBeTruthy();

        // back to the list, and the same codes
        fireEvent.click(screen.getByRole('button', { name: 'Show the codes again' }));
        const shown = await screen.findByTestId('recovery-codes');
        expect(within(shown).getAllByRole('listitem').map((li) => li.textContent)).toEqual(codes);

        // typed as auth accepts it: case, dashes and spaces ignored, O for 0
        fireEvent.click(screen.getByRole('button', { name: "I've saved them" }));
        await screen.findByTestId('recovery-confirm');
        const m = askedFor();
        fill(`Code ${m}`, ` ${codes[m - 1].toUpperCase().replace(/-/g, ' ').replace(/0/g, 'O')} `);
        fireEvent.click(screen.getByRole('button', { name: 'Confirm' }));
        await waitFor(() => expect(screen.queryByTestId('recovery-confirm')).toBeNull());
        expect(screen.queryByTestId('recovery-codes')).toBeNull();
    });

    it('prints the codes', async () => {
        const print = vi.fn();
        vi.stubGlobal('print', print);
        setup(on, () => ({ status: 200, body: { data: { ...on, recovery_codes: codes } } }));
        await screen.findByTestId('codes-left');
        const form = screen.getByRole('button', { name: 'New recovery codes' }).closest('form')!;
        fireEvent.change(within(form).getByLabelText('Code'), { target: { value: '654321' } });
        fireEvent.click(within(form).getByRole('button', { name: 'New recovery codes' }));
        const shown = await screen.findByTestId('recovery-codes');
        fireEvent.click(within(shown).getByRole('button', { name: 'Print' }));
        expect(print).toHaveBeenCalledOnce();
        // the paper: whose codes these are and the codes, outside the app
        const sheet = screen.getByTestId('print-sheet');
        expect(sheet.parentElement).toBe(document.body);
        expect(sheet.textContent).toContain(`Slot Demo recovery codes for ${on.email}`);
        expect(within(sheet).getAllByRole('listitem').map((li) => li.textContent)).toEqual(codes);
    });

    it('compares codes as auth does', () => {
        expect(normalizeCode(' ABCD-EFGH OILx ')).toBe('abcdefgh011x');
    });

    it('downloads the codes as a text file', () => {
        expect(codesFile('a@b.c', codes.slice(0, 2))).toBe('Slot Demo recovery codes for a@b.c\nEach code works once.\n\naaaa-bbbb-cccc-0000\naaaa-bbbb-cccc-0001\n');
    });
});
