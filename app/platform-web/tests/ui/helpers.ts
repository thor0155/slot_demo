// Steps the browser flows share: mail codes through Mailpit, signing up and in.
import { expect, type Page } from '@playwright/test';

const mailpit = process.env.MAILPIT_URL ?? 'http://127.0.0.1:8025';

export async function mailCode(to: string): Promise<string> {
    for (let i = 0; i < 40; i++) {
        const list = await (await fetch(`${mailpit}/api/v1/search?query=${encodeURIComponent(`to:"${to}"`)}`)).json();
        if (list.messages?.length) {
            const msg = await (await fetch(`${mailpit}/api/v1/message/${list.messages[0].ID}`)).json();
            const m = /\b\d{6}\b/.exec(msg.Text ?? '');
            if (m) return m[0];
        }
        await new Promise((r) => setTimeout(r, 300));
    }
    throw new Error(`no verification mail for ${to}`);
}

export async function signIn(page: Page, email: string, password: string) {
    await page.getByLabel('Email').fill(email);
    await page.getByLabel('Password').fill(password);
    await page.getByRole('button', { name: 'Sign in' }).click();
}

/** Signs a new player up from the sign-in page and lands in the lobby. */
export async function signUp(page: Page, email: string, password: string) {
    await page.getByRole('link', { name: 'Create an account' }).click();
    await expect(page.getByRole('heading', { name: 'Create an account' })).toBeVisible();
    await page.getByLabel('Email').fill(email);
    await page.getByLabel('Password').fill(password);
    await page.getByLabel('Nickname').fill('Web Tester');
    await page.getByRole('button', { name: 'Create account' }).click();
    await expect(page.getByText(`We sent a 6-digit code to ${email}.`)).toBeVisible();
    await page.getByLabel('Code').fill(await mailCode(email));
    await page.getByRole('button', { name: 'Verify' }).click();
}
