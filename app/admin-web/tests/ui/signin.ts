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

/** Per secret, the time steps whose code this worker has sent: the server takes each once. */
const sent = new Map<string, Set<number>>();

/**
 * Enters a code the server should still take: the first step not sent yet,
 * from now on. It takes the current step and the next, so a later one is
 * waited for. Specs signing in one after another would otherwise replay a
 * code; a rejected one (another run used it) moves on to the next step.
 */
export async function code(page: Page, key: string, button: string) {
    for (let attempt = 0; attempt < 3; attempt++) {
        await page.getByLabel('Authentication code').fill(await fresh(page, key));
        await page.getByRole('button', { name: button }).click();
        const done = await Promise.race([
            page.getByTestId('nav').waitFor().then(() => true),
            page.getByTestId('login-error').waitFor().then(() => false),
        ]);
        if (done) return;
    }
    throw new Error('no TOTP code was accepted');
}

/** The code of the first time step of key not sent yet, waiting for it if it is ahead. */
async function fresh(page: Page, key: string): Promise<string> {
    const used = sent.get(key) ?? new Set<number>();
    sent.set(key, used);
    let s = step();
    while (used.has(s)) s++;
    const wait = (s - 1) * 30_000 - Date.now(); // until step() is s - 1
    if (wait > 0) await page.waitForTimeout(wait + 500);
    used.add(s);
    return totp(key, s);
}

/**
 * Answers the step-up dialog a sensitive change opens with a fresh code
 * (docs/04-admin-service.md#step-up); a rejected one moves on to the next step.
 */
export async function stepUp(page: Page, key = secret) {
    const dialog = page.getByRole('dialog', { name: 'Confirm with your authenticator' });
    await expect(dialog).toBeVisible();
    for (let attempt = 0; attempt < 3; attempt++) {
        await dialog.getByLabel('Authentication code').fill(await fresh(page, key));
        await dialog.getByRole('button', { name: 'Confirm' }).click();
        const done = await Promise.race([
            dialog.waitFor({ state: 'hidden' }).then(() => true),
            dialog.getByRole('alert').waitFor().then(() => false),
        ]);
        if (done) return;
    }
    throw new Error('no step-up code was accepted');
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
