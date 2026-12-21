// Two-person approval end to end: an adjustment over the threshold (10,000
// credits) is sent for approval and moves no money; the request waits on
// the Approvals page, where whoever asked may withdraw it (approving takes
// another admin: the e2e tests of admin cover that).
import { expect, test } from '@playwright/test';
import { newPlayer } from './players';
import { signInSuper, stepUp } from './signin';

test('an adjustment over the threshold waits for approval', async ({ page, request }) => {
    const player = await newPlayer(request, 'UI Approval');
    await signInSuper(page, `/members/${player.id}`);
    const balance = page.getByTestId('balance');
    await expect(balance).toBeVisible();
    const before = (await balance.locator('.ant-statistic-content-value').textContent())!;

    await page.getByRole('button', { name: 'Adjust balance' }).click();
    const dialog = page.getByRole('dialog');
    await dialog.getByLabel('Credits').fill('20000');
    await dialog.getByLabel('Reason').fill('UI big goodwill');
    await dialog.getByRole('button', { name: 'Review' }).click();
    await expect(dialog.getByTestId('adjust-approval')).toContainText('another admin approves it');
    await dialog.getByRole('button', { name: 'Send for approval' }).click();
    await stepUp(page);
    await expect(page.getByText('Sent for approval: +20,000.00 credits wait for another admin')).toBeVisible();
    await expect(dialog).toBeHidden();
    await expect(balance).toContainText(before);

    await page.getByRole('menuitem', { name: 'Approvals' }).click();
    const row = page.getByRole('row', { name: new RegExp(player.email) });
    await expect(row).toContainText('+20,000.00');
    await expect(row).toContainText('Pending');
    // whoever asked cannot approve it, only withdraw it
    await expect(row.getByRole('button', { name: 'Approve' })).toHaveCount(0);
    await row.getByRole('button', { name: 'Withdraw' }).click();
    await page.getByRole('dialog').getByLabel('Reason').fill('UI asked by mistake');
    await page.getByRole('dialog').getByRole('button', { name: 'Withdraw' }).click();
    await expect(page.getByText('Request withdrawn')).toBeVisible();
    await expect(page.getByRole('row', { name: new RegExp(player.email) })).toHaveCount(0);

    await page.getByText('Rejected', { exact: true }).click();
    await expect(page.getByRole('row', { name: new RegExp(player.email) })).toContainText('Rejected');
});
