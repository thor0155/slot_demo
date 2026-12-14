// Operations end to end: the super admin sees the game catalog with its
// icons (served through admin), adds and deletes an announcement (the Go
// e2e checks the lobby shows it), and opens the online players.
import { expect, test } from '@playwright/test';
import { signInSuper } from './signin';

test('a super admin runs the catalog and an announcement', async ({ page }) => {
    await signInSuper(page, '/games');

    // the stack's own game, with an icon that really loads
    const row = page.getByTestId('games-table').getByRole('row', { name: /cosmic-cascade/ });
    await expect(row).toContainText('Cosmic Cascade');
    const icon = row.locator('img');
    await expect(icon).toHaveAttribute('src', /^\/api\/admin\/v1\/games\/cosmic-cascade\/icon\?v=/);
    await expect.poll(() => icon.evaluate((img: HTMLImageElement) => img.complete && img.naturalWidth > 0)).toBe(true);
    await row.getByRole('button', { name: 'Edit cosmic-cascade' }).click();
    await expect(page.getByRole('dialog').getByLabel('Code')).toBeDisabled();
    await page.getByRole('dialog').getByRole('button', { name: 'Cancel' }).click();

    // an announcement, live at once
    const text = `UI notice ${Date.now()}`;
    await page.getByTestId('nav').getByText('Announcements').click();
    await page.getByRole('button', { name: /New announcement/ }).click();
    await page.getByRole('dialog').getByLabel('Text').fill(text);
    await page.getByRole('dialog').getByRole('button', { name: 'Add' }).click();
    const notice = page.getByTestId('announcements-table').getByRole('row', { name: new RegExp(text) });
    await expect(notice).toContainText('Live');

    await notice.getByRole('button', { name: /Delete announcement/ }).click();
    await page.getByRole('dialog').getByRole('button', { name: 'Delete' }).click();
    await expect(notice).toHaveCount(0);

    // the audit log has the catalog's changes
    await page.getByTestId('nav').getByText('Audit log').click();
    await expect(page.getByRole('row').filter({ hasText: 'Announcement deleted' }).first()).toBeVisible();

    await page.getByTestId('nav').getByText('Online players').click();
    await expect(page.getByTestId('online-count')).toContainText('online');
    await expect(page.getByTestId('online-table')).toBeVisible();
});
