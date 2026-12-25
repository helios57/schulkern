import type { Page } from '@playwright/test';
import { ModuleKind } from '../../../frontend/src/gen/schulkern/epochs/v1/modules';
import { expect, test } from '../../fixtures';
import { changeWeek } from '../../fixtures/attendance';
import { withRpc } from '../../fixtures/catalog';
import { useSession } from '../../fixtures/login';
import { JOURNEY_DAY } from '../../fixtures/planner';
import { seed } from '../../fixtures/seed';
import { clickIfNarrow } from '../../fixtures/viewport';
import { createModule, epochOf, offer } from '../../fixtures/warnings';
import { studentIds } from '../../fixtures/week';

// UJ-02.S119 (wish #514, features epochs and schedules, board Catalog; REQ-CUST-ACAD-089): who is not at the school in a half-day is not free
// in its windows. Leo Keller and Mael Wyss are not there on Monday afternoon, Leo not on Friday morning; Norah Keller is.

const cell = (page: Page, day: number, window: number) =>
  page.locator(`[data-e2e="timetable.cell"][data-day="${day}"][data-window="${window}"]`);
const row = (page: Page, day: number, window: number) => cell(page, day, window).getByTestId('free.row');

test.describe('UJ-02 who is free, by the half-days', () => {
  test('Leo and Mael are not free on Monday afternoon; with his new week Leo is, live @UJ-02.S119 @phone', async ({
    page,
    server,
    mail,
    newPage,
    shot,
  }) => {
    await server.clock.set(JOURNEY_DAY);
    await server.quiesce();
    const admin = await newPage();
    await useSession(admin, 'karin');
    const leo = await withRpc(admin, server, async (rpc) => {
      // Without an offering the timetable has no week to show; nobody is entered here.
      const choir = await createModule(rpc, 'Chor', '', ModuleKind.MODULE_KIND_GUIDED, 10);
      const place = {
        epochId: (await epochOf(rpc, 2)).id,
        weekday: 3,
        firstWindow: 1,
        lastWindow: 1,
        maxParticipants: 0,
      };
      await offer(rpc, choir, 'Ruth Ammann', place);
      return (await studentIds(rpc)).get('Leo Keller')!;
    });
    await useSession(page, 'lukas');
    await page.goto('/modules/catalog');
    await page.getByTestId('catalog.view.timetable').click();
    await expect(page.getByTestId('timetable.week')).toBeVisible();

    const day = (n: number) => clickIfNarrow(page.getByTestId('timetable.day').nth(n - 1));
    const { students } = seed.roster;
    await day(2);
    await expect(row(page, 2, 2)).toHaveText(`Frei: ${students.length}`);
    await day(5);
    await expect(row(page, 5, 1)).toHaveText(`Frei: ${students.length - 1}`);
    await day(1);
    await expect(row(page, 1, 4)).toHaveText(`Frei: ${students.length - 2}`);

    // The filter by coach and the names follow the same rule.
    const his = students.filter((s) => s.coach === 'Lukas Meier').length;
    await page.getByTestId('free.coach').selectOption({ label: 'Lukas Meier' });
    await expect(row(page, 1, 4)).toHaveText(`Frei: ${his - 2}`);
    await row(page, 1, 4).click();
    const names = page.getByTestId('free.name');
    await expect(names).toHaveCount(his - 2);
    await expect(names.filter({ hasText: 'Norah Keller' })).toHaveCount(1);
    await expect(names.filter({ hasText: /Leo Keller|Mael Wyss/ })).toHaveCount(0);
    await shot('UJ-02.S119', 'Catalog');

    await changeWeek({ guardian: await newPage(), admin }, server, mail, seed.people.mirjam.email, {
      studentId: leo,
      halfDays: '1111011010',
      middays: '00000',
      from: { year: 2026, month: 10, day: 26 },
    });
    await expect(names.filter({ hasText: 'Leo Keller' })).toHaveCount(1);
    await expect(row(page, 1, 4)).toHaveText(`Frei: ${his - 1}`);
  });
});
