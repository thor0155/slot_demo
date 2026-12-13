// The back office end to end: the first super admin signs in with TOTP,
// creates a viewer, finds it in the audit log and signs out; the viewer
// enrolls 2FA on the first sign-in, sees only what a viewer may, and stays
// signed in across a reload (the refresh cookie).
import { expect, test, type Page } from '@playwright/test';
import { readFileSync } from 'node:fs';
import { step, totp } from './totp';

const email = process.env.ADMIN_BOOTSTRAP_EMAIL ?? 'admin@slotdemo.local';
const password = process.env.ADMIN_BOOTSTRAP_PASSWORD ?? 'admin_dev_pw1';
const secret = readFileSync(process.env.ADMIN_BOOTSTRAP_TOTP_FILE ?? '../../.secrets/admin-bootstrap.totp', 'utf8').trim();

async function passwordStep(page: Page, mail: string, pw: string) {
    await page.getByLabel('Email').fill(mail);
    await page.getByLabel('Password').fill(pw);
    await page.getByRole('button', { name: 'Continue' }).click();
}

/** Enters codes for this step and the next: another run may have used one. */
async function code(page: Page, key: string, button: string) {
    for (const s of [step(), step() + 1]) {
        await page.getByLabel('Authentication code').fill(totp(key, s));
        await page.getByRole('button', { name: button }).click();
        const done = await Promise.race([
            page.getByTestId('nav').waitFor().then(() => true),
            page.getByTestId('login-error').waitFor().then(() => false),
        ]);
        if (done) return;
    }
    throw new Error('no TOTP code was accepted');
}

async function signOut(page: Page) {
    await page.getByTestId('account-menu').click();
    await page.getByRole('menuitem', { name: 'Sign out' }).click();
    await expect(page.getByRole('button', { name: 'Continue' })).toBeVisible();
}

test('admins sign in with 2FA, and a super admin manages admins', async ({ page }) => {
    await page.goto('/admins');
    await passwordStep(page, email, password);
    await code(page, secret, 'Sign in');
    await expect(page.getByTestId('admins-table')).toBeVisible(); // back where it was asked for

    // a new viewer
    const viewer = `ui-${Date.now()}@example.test`;
    await page.getByRole('button', { name: 'New admin' }).click();
    const dialog = page.getByRole('dialog');
    await dialog.getByLabel('Email').fill(viewer);
    await dialog.getByLabel('Name').fill('UI Viewer');
    await dialog.getByLabel('Initial password').fill('UiViewer123');
    await dialog.getByRole('button', { name: 'Create' }).click();
    await expect(page.getByText(`${viewer} created`)).toBeVisible();
    const row = page.getByTestId('admins-table').getByRole('row', { name: new RegExp(viewer) });
    await expect(row).toContainText('Viewer');
    await expect(row).toContainText('Not set up');

    // the audit log has it
    await page.getByTestId('nav').getByText('Audit log').click();
    await expect(page.getByTestId('audit-table').getByRole('row').filter({ hasText: 'Admin created' }).first()).toBeVisible();
    await signOut(page);

    // the viewer's first sign-in enrolls 2FA
    await passwordStep(page, viewer, 'UiViewer123');
    await expect(page.getByTestId('totp-qr')).toBeVisible();
    const key = (await page.getByTestId('totp-secret').textContent())!.trim();
    await code(page, key, 'Turn on 2FA and sign in');
    await expect(page.getByRole('heading', { name: 'Welcome, UI Viewer' })).toBeVisible();
    await expect(page.getByTestId('nav')).not.toContainText('Admins');

    // a reload keeps the session; a page the role lacks is refused
    await page.goto('/admins');
    await expect(page.getByText('Not allowed')).toBeVisible();
    await signOut(page);
    await page.reload();
    await expect(page.getByRole('button', { name: 'Continue' })).toBeVisible();
});
