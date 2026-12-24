import type { Page } from '@playwright/test';
import { ModuleKind } from '../../../frontend/src/gen/schulkern/epochs/v1/modules';
import { expect, test } from '../../fixtures';
import { withRpc } from '../../fixtures/catalog';
import { NORA } from '../../fixtures/coach';
import { coachingOf, saveCoaching } from '../../fixtures/coaching';
import {
  COACHING_DAY,
  cancel,
  coachingWorld,
  fillWindow,
  openCoachee,
  pickCoachees,
  saveAppointment,
  weekly,
} from '../../fixtures/coaching-appointments';
import { bytesOf, downloadOf, pdfLines } from '../../fixtures/exports';
import { extraCell } from '../../fixtures/extra-windows';
import { gridId } from '../../fixtures/grids';
import type { Server } from '../../fixtures/harness';
import { useSession } from '../../fixtures/login';
import { noraAccepts } from '../../fixtures/planner';
import { seed } from '../../fixtures/seed';
import { createModule, epochIdOf, moveWindow, offer } from '../../fixtures/warnings';
import { enrolFor, showEpoch2, studentIds } from '../../fixtures/week';

// UJ-16.S85, S86, S87 (slice 2F.30, wishes and reports #465 to #469, feature epochs, boards CoachPlans, MyWeek, TeacherWeek and
// WeekPlanPdf; REQ-CUST-ACAD-054, ADR-23): a coaching in a window the grid has only for it, in the colour of the grid; the coach's week
// with his own module at the same time; an exception only at the child it is about.

/** Lukas Meier coaches the eight students of the *Orientierungsschule*, and Leo and Mael. */
const OS = seed.roster.students.filter((s) => s.coach === 'Lukas Meier' && s.grade >= 9);
const TIM = OS.find((s) => s.name === 'Tim Aebi')!;
const COLOUR = 9;

/** On the day of the coaching journeys: the settings of UJ-17.S90, and with `own` those of UJ-17.S150. */
async function setUp(office: Page, server: Server, own = false) {
  await server.clock.set(COACHING_DAY);
  await server.quiesce();
  await useSession(office, 'karin');
  const world = await withRpc(office, server, async (admin) => {
    const made = await coachingWorld(admin, { settings: true });
    if (own) {
      const standard = await gridId(admin, seed.grids.defaultName);
      await saveCoaching(admin, {
        ...(await coachingOf(admin, standard)),
        ownWindows: [{ weekday: 2, startsAt: '12:15', endsAt: '12:45' }],
        colour: COLOUR,
      });
    }
    return made;
  });
  await server.quiesce();
  return world;
}

test.describe('UJ-16 coaching in own windows and beside a module', () => {
  test('Tuesday 12:15–12:45 for Nora: no warning, the violet card in an extra window of her week and in the PDF, none for Jonas @UJ-16.S85 @phone', async ({
    page,
    newPage,
    server,
    mail,
    shot,
  }) => {
    await setUp(page, server, true);
    const lukas = await newPage();
    await useSession(lukas, 'lukas');
    await openCoachee(lukas, NORA.name, 2);
    await lukas.getByTestId('coaching.add').click();
    await fillWindow(lukas, 'Dienstag', '12:15–12:45 (Coaching-Fenster)', 'wöchentlich', '2026-10-27');
    await lukas.getByTestId('coaching.form.save').click();
    await expect(lukas.getByTestId('coaching.form')).toHaveCount(0);
    await expect(lukas.getByTestId('coaching.sheet')).toHaveCount(0);
    const card = lukas.getByTestId('coaching.card').first();
    await expect(card).toContainText('Coaching · Lukas Meier · Di 12:15–12:45');
    await expect(card).toHaveAttribute('data-colour', String(COLOUR));
    await shot('UJ-16.S85', 'CoachPlans', lukas);
    await openCoachee(lukas, 'Jonas Flury', 2);
    await expect(lukas.getByTestId('coach.detail')).not.toContainText('12:15');

    const nora = await newPage();
    await noraAccepts(page, nora, server, mail);
    await nora.goto('/');
    await showEpoch2(nora);
    const extra = extraCell(nora, 'week.cell', 2);
    await expect(extra).toContainText('12:15–12:45');
    const hers = extra.getByTestId('coaching.card');
    await expect(hers).toHaveAttribute('data-colour', String(COLOUR));
    // The colour is really drawn: the bar of the card has another colour than one without a choice.
    const drawn = await hers.evaluate((e) => {
      const look = () =>
        getComputedStyle(e).cssText + getComputedStyle(e).borderLeftColor + getComputedStyle(e).backgroundColor;
      const with9 = look();
      const colour = e.getAttribute('data-colour')!;
      e.removeAttribute('data-colour');
      const without = look();
      e.setAttribute('data-colour', colour);
      return with9 !== without;
    });
    expect(drawn).toBe(true);
    await shot('UJ-16.S85', 'MyWeek', nora);
    const pdf = pdfLines(await bytesOf(await downloadOf(nora, () => nora.getByTestId('week.pdf').click()))).join(' ');
    expect(pdf).toContain('12:15');
    expect(pdf).toContain('Coaching');
  });

  test('Start shows the module and the coaching of the same time; when the module is in Epoch 3 the card names that epoch @UJ-16.S86 @phone', async ({
    page,
    newPage,
    server,
    shot,
  }) => {
    const w = await setUp(page, server);
    const epoch2 = await epochIdOf(page, server, 2);
    const at = { weekday: 2, firstWindow: 3, lastWindow: 3 };
    const made = await withRpc(page, server, async (admin) => {
      const module = await createModule(admin, 'Lernatelier', '', ModuleKind.MODULE_KIND_GUIDED, 10);
      const grid = await gridId(admin, seed.grids.grids[0]!.name);
      return { module, grid, offering: await offer(admin, module, 'Lukas Meier', { epochId: epoch2, ...at }) };
    });
    const lukas = await newPage();
    await useSession(lukas, 'lukas');
    await withRpc(lukas, server, (rpc) =>
      saveAppointment(rpc, {
        ...weekly(w.mael, made.grid, 2, '', [2026, 10, 27]),
        startsAt: '11:00',
        endsAt: '12:00',
      }),
    );
    await lukas.goto('/');
    const card = lukas.getByTestId('coaching.card');
    await expect(card).toContainText('Coaching · Mael');
    await expect(card.getByTestId('coaching.card.overlap')).toHaveText('Überschneidung');
    const slot = lukas.getByTestId('week.cell.slot').filter({ hasText: 'Lernatelier' }).first();
    await expect(slot).toBeVisible();
    // Beside or below each other, never one over the other.
    const [a, b] = [(await card.boundingBox())!, (await slot.boundingBox())!];
    const apartX = a.x + a.width <= b.x + 1 || b.x + b.width <= a.x + 1;
    const apartY = a.y + a.height <= b.y + 1 || b.y + b.height <= a.y + 1;
    expect(apartX || apartY).toBe(true);
    await shot('UJ-16.S86', 'TeacherWeek', lukas);

    await withRpc(page, server, async (admin) => {
      await cancel(admin, made.offering);
      const epochId = await moveWindow(admin, 3, '2026-11-30', '2026-12-11');
      await offer(admin, made.module, 'Lukas Meier', { epochId, ...at });
    });
    await server.quiesce();
    await lukas.goto('/');
    await expect(card).toContainText('Coaching · Mael');
    const elsewhere = 'Epoche 3: Überschneidung mit Lernatelier';
    await expect(card.getByTestId('coaching.card.elsewhere')).toHaveText(elsewhere);
    await expect(card.getByTestId('coaching.card.overlap')).toHaveCount(0);
    await shot('UJ-16.S86', 'TeacherWeek', lukas);
    await openCoachee(lukas, 'Mael Wyss', 2);
    // It is his own module: nothing of it stands at the child.
    await expect(lukas.getByTestId('coaching.item').first()).toBeVisible();
    await expect(lukas.getByTestId('coach.detail')).not.toContainText('Lernatelier');
    await shot('UJ-16.S86', 'CoachPlans', lukas);
  });

  test('eight coachees at once: only Tim has the exception and its reason, the page is back at the list of all; for Leo and Mael only a hint @UJ-16.S87 @phone', async ({
    page,
    newPage,
    server,
    shot,
  }) => {
    const w = await setUp(page, server);
    const epochId = await epochIdOf(page, server, 2);
    await withRpc(page, server, async (admin) => {
      await enrolFor(admin, (await studentIds(admin)).get(TIM.name)!, w.offerings['handarbeit']!);
      const module = await createModule(admin, 'Lernatelier', '', ModuleKind.MODULE_KIND_GUIDED, 10);
      await offer(admin, module, 'Lukas Meier', { epochId, weekday: 2, firstWindow: 3, lastWindow: 3 });
    });
    const lukas = await newPage();
    await useSession(lukas, 'lukas');
    await lukas.goto('/coachees');
    // The filter is on while he ticks them, as for somebody who looks for those without a coaching.
    await lukas.getByTestId('coach.filter.nocoaching').click();
    await lukas.getByTestId('coach.select').click();
    for (const s of OS) {
      await lukas
        .getByTestId('coach.select.row')
        .filter({ has: lukas.getByTestId('coach.select.name').getByText(s.name, { exact: true }) })
        .getByTestId('coach.select.box')
        .check();
    }
    await lukas.getByTestId('coach.select.coaching').click();
    await fillWindow(lukas, 'Dienstag', '11:00–12:00', 'wöchentlich', '2026-10-27');
    await lukas.getByTestId('coaching.form.save').click();
    await expect(lukas.getByTestId('coaching.sheet.warning')).toHaveText([`${TIM.name}: Handarbeit (Di 11:00–12:00)`]);
    await expect(lukas.getByTestId('coaching.sheet.hint')).toHaveText([
      /Eigenes Modul des Coaches: Lernatelier \(Di 11:00–12:00\)/,
    ]);
    await shot('UJ-16.S87', 'CoachPlans', lukas);
    await lukas.getByTestId('coaching.sheet.reason').fill('Mit Tim abgesprochen');
    await lukas.getByTestId('coaching.sheet.confirm').click();
    await expect(lukas.getByTestId('coach.coachingMany.done')).toHaveText('Coaching für 8 Coachees eingetragen.');
    await expect(lukas.getByTestId('coaching.sheet')).toHaveCount(0);
    await expect(lukas.getByTestId('coach.coachingMany')).toHaveCount(0);
    await expect(lukas.getByTestId('coach.select.box')).toHaveCount(0);
    // All ten are listed again, those with the new coaching too.
    await expect(lukas.getByTestId('coach.row')).toHaveCount(10);
    await shot('UJ-16.S87', 'CoachPlans', lukas);

    await openCoachee(lukas, TIM.name, 2);
    await expect(lukas.getByTestId('coaching.item.override')).toHaveText('Ausnahme: Überschneidung');
    await expect(lukas.getByTestId('coaching.item.reason')).toHaveText('Begründung: Mit Tim abgesprochen');
    await openCoachee(lukas, NORA.name, 2);
    await expect(lukas.getByTestId('coaching.card')).toHaveCount(1);
    for (const id of ['coaching.item.override', 'coaching.item.reason', 'coaching.card.override']) {
      await expect(lukas.getByTestId(id)).toHaveCount(0);
    }

    // For Leo and Mael only his own module overlaps: a hint, no reason.
    await pickCoachees(lukas, ['Leo Keller', 'Mael Wyss']);
    await lukas.getByTestId('coach.select.coaching').click();
    await fillWindow(lukas, 'Dienstag', 'Eigene Zeit', 'wöchentlich', '2026-10-27');
    await lukas.getByTestId('coaching.form.start').fill('11:00');
    await lukas.getByTestId('coaching.form.end').fill('11:30');
    await lukas.getByTestId('coaching.form.save').click();
    await expect(lukas.getByTestId('coaching.sheet.hint').first()).toContainText('Lernatelier');
    await expect(lukas.getByTestId('coaching.sheet.reason')).toHaveCount(0);
    await lukas.getByTestId('coaching.sheet.confirm').click();
    await expect(lukas.getByTestId('coach.coachingMany.done')).toHaveText('Coaching für 2 Coachees eingetragen.');
    await openCoachee(lukas, 'Mael Wyss', 2);
    await expect(lukas.getByTestId('coaching.card').first()).toBeVisible();
    await expect(lukas.getByTestId('coaching.item.override')).toHaveCount(0);
  });
});
