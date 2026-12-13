// Signing in to the back office: the password step, then a TOTP code.
import { expect, type Page } from '@playwright/test';
import { readFileSync } from 'node:fs';
import { step, totp } from './totp';

export const email = process.env.ADMIN_BOOTSTRAP_EMAIL ?? 'admin@slotdemo.local';
export const password = process.env.ADMIN_BOOTSTRAP_PASSWORD ?? 'admin_dev_pw1';
export const secret = readFileSync(process.env.ADMIN_BOOTSTRAP_TOTP_FILE ?? '../../.secrets/admin-bootstrap.totp', 'utf8').trim();

export async function passwordStep(page: Page, mail: string, pw: string) {
    await page.getByLabel('Email').fill(mail);
    await page.getByLabel('Password').fill(pw);
    await page.getByRole('button', { name: 'Continue' }).click();
}

/** Enters codes for this step and the next: another run may have used one. */
export async function code(page: Page, key: string, button: string) {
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

export async function signOut(page: Page) {
    await page.getByTestId('account-menu').click();
    await page.getByRole('menuitem', { name: 'Sign out' }).click();
    await expect(page.getByRole('button', { name: 'Continue' })).toBeVisible();
}

/** Signs the first super admin in, landing on path. */
export async function signInSuper(page: Page, path = '/') {
    await page.goto(path);
    await passwordStep(page, email, password);
    await code(page, secret, 'Sign in');
}
