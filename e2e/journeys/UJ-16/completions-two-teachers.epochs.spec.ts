import { expect, test } from '../../fixtures';
import { chooseStatus } from '../../fixtures/completions';
import { FINN, finnsWorld, onTheDay } from '../../fixtures/evaluation';
import { useSession } from '../../fixtures/login';
import { CompletionStatus } from '../../../frontend/src/gen/schulkern/epochs/v1/completions';

// UJ-16.E62 (slice 2F.10, feature epochs, board TeacherModule; REQ-CUST-ACAD-018): two people fill in one sheet at once.

test.describe('UJ-16 one sheet, two people', () => {
  test('Lukas and Karin choose a status for Finn at once: Lukas’s save overwrites nothing, he sees who changed it and keeps his own @UJ-16.E62', async ({
    server,
    page: karin,
    newPage,
    shot,
  }) => {
    const w = await finnsWorld(server, karin);
    await onTheDay(server, '2026-12-15T09:00:00+01:00');
    const lukas = await newPage();
    await useSession(lukas, 'lukas');
    const rowOf = (page: typeof karin) => page.getByTestId('cmp.row').filter({ hasText: FINN.name });
    for (const page of [karin, lukas]) {
      await page.goto(`/modules/offering/${w.holz}?tab=completion`);
      await expect(rowOf(page)).toBeVisible();
    }
    await chooseStatus(rowOf(lukas), CompletionStatus.COMPLETION_STATUS_REMOVAL_REQUESTED);
    await chooseStatus(rowOf(karin), CompletionStatus.COMPLETION_STATUS_COMPLETED);
    for (const page of [karin, lukas]) await expect(rowOf(page).getByTestId('cmp.state')).toHaveText('Abgeschlossen');

    await chooseStatus(rowOf(lukas), CompletionStatus.COMPLETION_STATUS_NOT_COMPLETED);
    const stale = rowOf(lukas).getByTestId('cmp.stale');
    await expect(stale).toContainText('Inzwischen hat Karin Tobler dieses Blatt geändert.');
    await expect(rowOf(lukas).getByTestId('cmp.state')).toHaveText('Abgeschlossen');
    await shot('UJ-16.E62', 'TeacherModule', lukas);
    await stale.getByTestId('cmp.stale.keep').click();
    await expect(stale).toHaveCount(0);
    for (const page of [karin, lukas])
      await expect(rowOf(page).getByTestId('cmp.state')).toHaveText('Nicht abgeschlossen');
  });
});
