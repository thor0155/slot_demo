// Two-step verification with recovery codes: turn it on and save the codes
// (download, print, type one back), sign in with a code and replace the lost
// authenticator, make a new set, and turn it off with a code.
import { readFile } from 'node:fs/promises';
import { expect, test, type Page } from '@playwright/test';
import { signIn, signUp } from './helpers';
import { step, totp } from './totp';

/** Says the codes are saved, then types back the one asked for from the saved copy. */
async function confirmSaved(page: Page, codes: string[]) {
    await page.getByTestId('recovery-codes').getByRole('button', { name: "I've saved them" }).click();
    const confirm = page.getByTestId('recovery-confirm');
    const label = (await confirm.getByText(/^Code \d+$/).textContent())!;
    const n = Number(label.slice('Code '.length));
    await confirm.getByLabel(label).fill(codes[n - 1]);
    await confirm.getByRole('button', { name: 'Confirm' }).click();
    await expect(confirm).toHaveCount(0);
}

test('a player signs in and turns two-step verification off with recovery codes', async ({ page }) => {
    const email = `web-recovery-${Date.now()}@example.test`;
    const password = 'webTest1234';
    await page.goto('/login');
    await signUp(page, email, password);
    await expect(page.getByTestId('balance')).toBeVisible();

    // turn it on: the codes are shown once, to download
    // a time step is refused once used, whichever the authenticator (replay)
    const used = new Set<number>();
    const free = () => {
        const now = step();
        const s = [now, now + 1, now - 1].find((x) => !used.has(x))!;
        used.add(s);
        return s;
    };

    await page.goto('/member/security');
    await page.getByRole('button', { name: 'Set up' }).click();
    const key = (await page.getByTestId('totp-key').textContent())!.replace(/\s/g, '');
    await page.getByLabel('Code').fill(totp(key, free()));
    await page.getByRole('button', { name: 'Turn on' }).click();
    const shown = page.getByTestId('recovery-codes');
    await expect(shown.getByRole('listitem')).toHaveCount(10);
    const codes = await shown.getByRole('listitem').allTextContents();
    const download = page.waitForEvent('download');
    await shown.getByRole('button', { name: 'Download' }).click();
    const file = await readFile(await (await download).path(), 'utf8');
    for (const c of codes) expect(file).toContain(c);
    // printing: the paper starts with the codes and whose they are, nothing else
    const sheet = page.getByTestId('print-sheet');
    await expect(sheet).toBeHidden();
    await page.emulateMedia({ media: 'print' });
    await expect(sheet).toBeVisible();
    await expect(sheet).toContainText(`Slot Demo recovery codes for ${email}`);
    expect(await sheet.getByRole('listitem').allTextContents()).toEqual(codes);
    expect((await sheet.boundingBox())!.y).toBeLessThan(50);
    await expect(page.locator('#root')).toBeHidden();
    await page.emulateMedia({ media: 'screen' });
    await expect(sheet).toBeHidden();
    // the list hides; a wrong code keeps asking
    await shown.getByRole('button', { name: "I've saved them" }).click();
    await expect(shown).toHaveCount(0);
    await page.getByTestId('recovery-confirm').getByRole('textbox').fill('aaaa-bbbb-cccc-dddd');
    await page.getByRole('button', { name: 'Confirm' }).click();
    await expect(page.getByRole('alert')).toContainText('Check your saved copy');
    await page.getByRole('button', { name: 'Show the codes again' }).click();
    await confirmSaved(page, codes);
    await expect(page.getByTestId('codes-left')).toHaveText('Recovery codes left: 10');

    // sign in with a code instead of the app
    await page.getByRole('button', { name: 'Sign out' }).click();
    await signIn(page, email, password);
    await page.getByRole('button', { name: 'Use a recovery code' }).click();
    await page.getByLabel('Recovery code').fill(codes[0].toUpperCase());
    await page.getByRole('button', { name: 'Verify' }).click();

    // straight to the security page: the lost authenticator can be replaced
    await expect(page).toHaveURL(/\/member\/security$/);
    await expect(page.getByTestId('codes-left')).toHaveText('Recovery codes left: 9');
    await page.getByTestId('reenroll').getByRole('button', { name: 'Set up a new authenticator' }).click();
    const newKey = (await page.getByTestId('totp-key').textContent())!.replace(/\s/g, '');
    expect(newKey).not.toBe(key);
    await page.getByLabel('Code').fill(totp(newKey, free()));
    await page.getByRole('button', { name: 'Replace authenticator' }).click();
    await expect(shown.getByRole('listitem')).toHaveCount(10);
    const replaced = await shown.getByRole('listitem').allTextContents();
    expect(replaced).not.toContain(codes[1]);
    await confirmSaved(page, replaced);
    await expect(page.getByTestId('codes-left')).toHaveText('Recovery codes left: 10');
    await expect(page.getByTestId('reenroll')).toHaveCount(0);

    // a new set needs a code from the new app and voids the set before
    const form = page.locator('form', { has: page.getByRole('button', { name: 'New recovery codes' }) });
    await form.getByLabel('Code').fill(totp(newKey, free()));
    await form.getByRole('button', { name: 'New recovery codes' }).click();
    await expect(shown.getByRole('listitem')).toHaveCount(10);
    const fresh = await shown.getByRole('listitem').allTextContents();
    expect(fresh).not.toContain(replaced[0]);
    await confirmSaved(page, fresh);

    // an old code no longer works; a new one turns two-step verification off
    await page.getByRole('button', { name: 'Use a recovery code' }).click();
    await page.getByLabel('Recovery code').fill(replaced[0]);
    await page.getByRole('button', { name: 'Turn off' }).click();
    await expect(page.getByRole('alert')).toHaveText('Wrong code.');
    await page.getByLabel('Recovery code').fill(fresh[0]);
    await page.getByRole('button', { name: 'Turn off' }).click();
    await expect(page.getByText('Two-step verification is off.')).toBeVisible();
});
