import { cleanup, screen } from '@testing-library/react';
import { afterEach, describe, expect, it } from 'vitest';
import AppRoutes from '../../src/App';
import { admin, ok, renderWith, session } from './helpers';

afterEach(cleanup);

function signedIn(a = admin(), path = '/') {
    const v = renderWith(<AppRoutes />, () => ok({ items: [], page: { page: 1, size: 20, total: 0 } }), path);
    v.session.started(session(1, a));
    return v;
}

describe('Shell', () => {
    it('shows a super admin every page', async () => {
        signedIn();
        const nav = await screen.findByTestId('nav');
        expect(nav.textContent).toContain('Admins');
        expect(nav.textContent).toContain('Audit log');
        expect(nav.textContent).toContain('Members');
        expect(nav.textContent).toContain('Games');
        expect(nav.textContent).toContain('Announcements');
        expect(nav.textContent).toContain('Online players');
        expect(nav.textContent).toContain('Approvals');
    });

    it('hides the pages a viewer may not open, and refuses them by URL', async () => {
        signedIn(admin({ role: 'viewer', permissions: ['members.view'] }), '/admins');
        const nav = await screen.findByTestId('nav');
        expect(nav.textContent).toContain('Members');
        expect(nav.textContent).toContain('Top-up orders');
        expect(nav.textContent).not.toContain('Admins');
        expect(nav.textContent).not.toContain('Audit log');
        expect(nav.textContent).toContain('Online players');
        expect(nav.textContent).not.toContain('Games');
        expect(nav.textContent).not.toContain('Announcements');
        expect(nav.textContent).not.toContain('Approvals');
        expect(await screen.findByText('Not allowed')).toBeTruthy();
    });

    it('refuses the catalog to a viewer by URL', async () => {
        signedIn(admin({ role: 'viewer', permissions: ['members.view'] }), '/games');
        expect(await screen.findByText('Not allowed')).toBeTruthy();
    });
});
