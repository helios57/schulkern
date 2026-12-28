import type { Page } from '@playwright/test';
import { ModuleKind } from '../../../frontend/src/gen/schulkern/epochs/v1/modules';
import { expect, test } from '../../fixtures';
import { withRpc } from '../../fixtures/catalog';
import {
  COACHING_DAY,
  coachingWorld,
  deleteAppointment,
  saveAppointment,
  weekly,
} from '../../fixtures/coaching-appointments';
import { PETRA } from '../../fixtures/deputy';
import { extraCell } from '../../fixtures/extra-windows';
import { gridId } from '../../fixtures/grids';
import type { Server } from '../../fixtures/harness';
import { signIn, useSession } from '../../fixtures/login';
import { rawRpc } from '../../fixtures/rpc';
import { seed } from '../../fixtures/seed';
import { isNarrow } from '../../fixtures/viewport';
import { createModule, epochIdOf, offer } from '../../fixtures/warnings';

// UJ-16.S72, S92, E72 (#355, #483, feature epochs, boards TeacherWeek, TeacherModule and CoachPlans; REQ-CUST-ACAD-053, REQ-CUST-ACAD-064): the
// cards of the teacher's own week open the offering, a coaching card the appointment in Coachees.

/** Lukas' offerings without a window and his coaching with Mael (Wed 13:30–14:00); returns the ID of the appointment. */
async function world(office: Page, lukas: Page, server: Server): Promise<{ appointment: string; mael: string }> {
  await server.clock.set(COACHING_DAY);
  await server.quiesce();
  await useSession(office, 'karin');
  const epochId = await epochIdOf(office, server, 2);
  const set = await withRpc(office, server, async (admin) => {
    const made = await coachingWorld(admin, { settings: true });
    const diary = await createModule(admin, 'Lesetagebuch II', '', ModuleKind.MODULE_KIND_TASKS, 10);
    await offer(admin, diary, 'Lukas Meier', { epochId, noFixedTime: true });
    const run = await createModule(admin, 'Lauftreff', '', ModuleKind.MODULE_KIND_GUIDED, 5);
    await offer(admin, run, 'Lukas Meier', { epochId, weekday: 4, ownStart: '16:00', ownEnd: '16:45' });
    return { mael: made.mael, grid: await gridId(admin, seed.grids.grids[0]!.name) };
  });
  await useSession(lukas, 'lukas');
  const rpc = await rawRpc(lukas.request, server.url);
  try {
    const saved = await saveAppointment(rpc, {
      ...weekly(set.mael, set.grid, 3, '', [2026, 10, 21]),
      startsAt: '13:30',
      endsAt: '14:00',
    });
    return { appointment: saved.appointment!.id, mael: set.mael };
  } finally {
    rpc.close();
  }
}

test.describe('UJ-16 links of the teacher’s week', () => {
  test('a card of the timetable and of Ohne feste Zeit opens the offering, the coaching card the appointment in Coachees @UJ-16.S72 @phone', async ({
    page: lukas,
    newPage,
    server,
    shot,
  }) => {
    await world(await newPage(), lukas, server);
    await lukas.goto('/');
    const block = lukas.getByTestId('week.nofixed.item');
    await expect(block.getByTestId('week.nofixed.title')).toHaveText(['Lesetagebuch II']);
    await expect(block.getByTestId('week.nofixed.meta')).toHaveText('1 WS · Standardraster · 0 Teilnehmende');
    const extra = extraCell(lukas, 'week.cell', 4);
    await expect(extra.locator('.sk-pl-time')).toContainText('16:00–16:45');
    await expect(extra.getByTestId('week.cell.title')).toHaveText('Lauftreff');
    if (isNarrow(lukas)) {
      await expect(lukas.getByTestId('week.mine')).toBeVisible();
      await expect(lukas.getByTestId('week.row').filter({ hasText: 'Lesetagebuch II' })).toHaveCount(1);
      await expect(lukas.getByTestId('week.row').filter({ hasText: 'Lauftreff' })).toHaveCount(1);
    } else await expect(lukas.getByTestId('week.mine')).toBeHidden();
    await shot('UJ-16.S72', 'TeacherWeek');

    await lukas.getByTestId('week.cell.slot').filter({ hasText: 'Holzwerkstatt II' }).first().click();
    await expect(lukas.getByTestId('tm.title')).toHaveText('Holzwerkstatt II');
    await shot('UJ-16.S72', 'TeacherModule');
    await lukas.goBack();
    await block.click();
    await expect(lukas.getByTestId('tm.title')).toHaveText('Lesetagebuch II');

    // The coaching card opens Mael's plan of Epoch 2 with the form of this appointment.
    await lukas.goBack();
    await lukas.getByTestId('coaching.card').click();
    await expect(lukas.getByTestId('coach.detail.name')).toHaveText('Mael Wyss');
    await expect(lukas.getByTestId('coaching.form')).toHaveCount(1);
    await expect(lukas.getByTestId('coaching.form.weekday')).toHaveValue('3');
    await expect(lukas.getByTestId('coaching.form.start')).toHaveValue('13:30');
    await expect(lukas.getByTestId('coaching.form.end')).toHaveValue('14:00');
    await shot('UJ-16.S72', 'CoachPlans');

    // It opens once: closed, it stays closed with another load of the page.
    await expect(lukas).not.toHaveURL(/appointment=/);
    await lukas.reload();
    await expect(lukas.getByTestId('coaching.item')).toHaveCount(1);
    await expect(lukas.getByTestId('coaching.form')).toHaveCount(0);
  });

  test('from the timetable the coach changes a coaching and is back at the timetable at the same place, also when he cancels @UJ-16.S92 @phone', async ({
    page: lukas,
    newPage,
    server,
    shot,
  }) => {
    await world(await newPage(), lukas, server);
    await lukas.goto('/');
    const card = lukas.getByTestId('coaching.card');
    await expect(card).toContainText('13:30–14:00');
    const place = () => lukas.locator('main').evaluate((m) => Math.round(m.scrollTop));
    // The card is well down the page: there he clicks.
    await card.evaluate((c) => c.scrollIntoView({ block: 'center' }));
    const before = await place();
    expect(before).toBeGreaterThan(0);
    await card.click();
    await expect(lukas.getByTestId('coaching.form')).toBeVisible();
    await lukas.getByTestId('coaching.form.end').fill('14:15');
    await lukas.getByTestId('coaching.form.save').click();
    await expect(lukas).toHaveURL(/\/$/);
    await expect(card).toContainText('13:30–14:15');
    await expect(card).toBeInViewport();
    await expect.poll(place).toBe(before);
    await shot('UJ-16.S92', 'TeacherWeek');

    await card.click();
    await lukas.getByTestId('coaching.form.cancel').click();
    await expect(lukas).toHaveURL(/\/$/);
    await expect(card).toBeInViewport();
    // In Coachees itself the window closes back to the child.
    await lukas.goto('/coachees');
    await lukas.getByTestId('coach.row').filter({ hasText: 'Mael Wyss' }).click();
    await lukas.getByTestId('coaching.item.edit').click();
    await lukas.getByTestId('coaching.form.cancel').click();
    await expect(lukas.getByTestId('coach.detail.name')).toHaveText('Mael Wyss');
    await expect(lukas).toHaveURL(/coachees/);
    await shot('UJ-16.S92', 'CoachPlans');
  });

  test('a removed appointment leaves the week live, its old link opens the plan without a form; Petra gets no form @UJ-16.E72', async ({
    page: lukas,
    newPage,
    server,
    mail,
    shot,
  }) => {
    // Before any offering of the epoch exists Petra teaches nothing: her week says so, also without the list.
    await server.clock.set(COACHING_DAY);
    await server.quiesce();
    const petra = await newPage();
    await signIn(petra, server, mail, PETRA.email);
    await expect(petra.getByTestId('week.none')).toBeVisible();
    await expect(petra.getByTestId('week.nofixed')).toHaveCount(0);

    const w = await world(await newPage(), lukas, server);
    await expect(petra.getByTestId('week.none')).toHaveCount(0);
    await lukas.goto('/');
    const card = lukas.getByTestId('coaching.card');
    await expect(card).toHaveCount(1);
    const link = (await card.getAttribute('href'))!;
    expect(link).toContain(w.appointment);
    await petra.goto(link);
    await expect(petra.getByTestId('coaching.item')).toHaveCount(1);
    await expect(petra.getByTestId('coaching.item.edit')).toHaveCount(0);
    await expect(petra.getByTestId('coaching.form')).toHaveCount(0);
    await shot('UJ-16.E72', 'CoachPlans', petra);

    const rpc = await rawRpc(lukas.request, server.url);
    try {
      await deleteAppointment(rpc, w.appointment);
    } finally {
      rpc.close();
    }
    await expect(card).toHaveCount(0);
    await expect(lukas.locator('[data-e2e="week.cell"][data-day="3"][data-window="extra"]')).toHaveCount(0);
    await shot('UJ-16.E72', 'TeacherWeek');
    await lukas.goto(link);
    await expect(lukas.getByTestId('coach.detail.name')).toHaveText('Mael Wyss');
    await expect(lukas.getByTestId('coaching.none')).toBeVisible();
    await expect(lukas.getByTestId('coaching.form')).toHaveCount(0);
  });
});
