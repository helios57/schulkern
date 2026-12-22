import { GrpcStatus } from 'nggorpc';
import { CoachingRepeat } from '../../../frontend/src/gen/schulkern/epochs/v1/coaching';
import type { Page } from '@playwright/test';
import { expect, test } from '../../fixtures';
import { withRpc } from '../../fixtures/catalog';
import {
  COACHING_DAY,
  coachingSettings,
  coachingWorld,
  deleteAppointment,
  listAppointments,
  noraHandarbeit,
  saveAppointment,
  weekly,
  windowOf,
  withoutLernzeit,
} from '../../fixtures/coaching-appointments';
import { NORA } from '../../fixtures/coach';
import { PETRA, setDeputy, staffId } from '../../fixtures/deputy';
import { gridId, setUpGrids } from '../../fixtures/grids';
import { signIn, signInByLink, simonEmail, useSession } from '../../fixtures/login';
import { rawRpc } from '../../fixtures/rpc';
import { seed } from '../../fixtures/seed';
import { noraAccepts, noraWithHerPlan, plannerWorld } from '../../fixtures/planner';
import { enrolFor, showEpoch2, studentIds, weekCell } from '../../fixtures/week';
import { noticeList } from '../../fixtures/unlock';
import { newestAudit } from '../../fixtures/weekplans';

// UJ-16.S56, E46, E47: the coach enters a coaching appointment for one child (slice 2F.9d, feature epochs, boards CoachPlans, TeacherWeek
// and Notifications; REQ-CUST-ACAD-054, ADR-23, ADR-27). The settings are those of UJ-17.S90: *Standardraster* on with Tue and Thu W3
// marked, at most 2 per week and the parents told; *Mittelstufe Spielhausen* on without marks and with only the child told. Lukas Meier
// (UP-04) coaches Mael (no login, his mother Sandra) and Nora (UP-03, her mother Mirjam, UP-01); the day is 2026-10-06.

const SANDRA = 'sandra@example.ch';
const MIRJAM = 'mirjam@example.ch';

/** The row of a coachee by name. */
const row = (page: Page, name: string) =>
  page.getByTestId('coach.row').filter({ has: page.getByTestId('coach.row.name').getByText(name, { exact: true }) });

/** Lukas Meier's plan of a coachee, opened in *Coachees*. */
async function openPlan(lukas: Page, name: string, epoch?: number): Promise<void> {
  await lukas.goto('/coachees');
  if (epoch) {
    const option = lukas
      .getByTestId('coach.epoch')
      .locator('option')
      .filter({ hasText: `Epoche ${epoch}` })
      .first();
    await lukas.getByTestId('coach.epoch').selectOption({ label: (await option.textContent())! });
  }
  await row(lukas, name).click();
  await expect(lukas.getByTestId('coach.detail')).toBeVisible();
  await expect(lukas.getByTestId('coach.detail.name')).toHaveText(name);
}

/** The eight OS coachees of Lukas Meier (grid *Standardraster*), and Leo and Mael (*Mittelstufe Spielhausen*). */
const OS = seed.roster.students.filter((s) => s.coach === 'Lukas Meier' && s.grade >= 9);
const JONAS = OS.find((s) => s.name === 'Jonas Flury')!;
const TIM = OS.find((s) => s.name === 'Tim Aebi')!;

/** *Auswählen* in *Coachees* with the coachees ticked. */
async function pick(lukas: Page, names: readonly string[]): Promise<void> {
  await lukas.goto('/coachees');
  await lukas.getByTestId('coach.select').click();
  for (const name of names) {
    await lukas
      .getByTestId('coach.select.row')
      .filter({ has: lukas.getByTestId('coach.select.name').getByText(name, { exact: true }) })
      .getByTestId('coach.select.box')
      .check();
  }
}

/** Fills the dialog *Coaching eintragen* with a window of the grid and a first day. */
async function fillWindow(lukas: Page, day: string, window: string, repeat: string, first: string): Promise<void> {
  await lukas.getByTestId('coaching.form.weekday').selectOption({ label: day });
  await lukas.getByTestId('coaching.form.window').selectOption({ label: window });
  await lukas.getByTestId('coaching.form.repeat').selectOption({ label: repeat });
  await lukas.getByTestId('coaching.form.first').fill(first);
}

/** The refusal of a day a change or removal begins, next to its field. */
const FROM_REFUSED = 'Das Datum darf nicht vor dem Montag dieser Woche und nicht nach dem letzten Termin liegen.';

const code = (call: Promise<unknown>) =>
  call.then(
    () => GrpcStatus.OK,
    (error: { code?: GrpcStatus }) => error.code,
  );

test.describe('UJ-16 coaching appointments of the coach', () => {
  test('Lukas enters a weekly coaching for Mael at an own time: the card without WS, on Start, nobody told, one audit row @UJ-16.S56 @phone', async ({
    page,
    newPage,
    server,
    mail,
    shot,
  }) => {
    await server.clock.set(COACHING_DAY);
    await server.quiesce();
    await useSession(page, 'karin');
    await withRpc(page, server, (admin) => coachingWorld(admin, { settings: true }));
    await server.quiesce();
    const recipients = await mail.recipients();
    const auditBefore = await newestAudit(page);
    const lukas = await newPage();
    await useSession(lukas, 'lukas');
    await openPlan(lukas, 'Mael Wyss');
    const ws = await lukas.getByTestId('coach.detail.ws').textContent();
    await lukas.getByTestId('coaching.add').click();
    await expect(lukas.getByTestId('coaching.form')).toBeVisible();
    // Every window of Mael's grid, and an own time.
    await expect(lukas.getByTestId('coaching.form.window').locator('option').last()).toHaveText('Eigene Zeit');
    await lukas.getByTestId('coaching.form.weekday').selectOption({ label: 'Mittwoch' });
    await lukas.getByTestId('coaching.form.window').selectOption({ label: 'Eigene Zeit' });
    await lukas.getByTestId('coaching.form.start').fill('13:30');
    await lukas.getByTestId('coaching.form.end').fill('14:00');
    await lukas.getByTestId('coaching.form.repeat').selectOption({ label: 'wöchentlich' });
    await lukas.getByTestId('coaching.form.first').fill('2026-10-21');
    await lukas.getByTestId('coaching.form.note').fill('Zimmer 4');
    await shot('UJ-16.S56', 'CoachPlans', lukas);
    await lukas.getByTestId('coaching.form.save').click();
    await expect(lukas.getByTestId('coaching.form')).toHaveCount(0);

    await expect(lukas.getByTestId('coaching.item').first()).toContainText('Zimmer 4');
    await expect(lukas.getByTestId('coaching.card').first()).toHaveText(
      'Coaching · Lukas Meier · Mi 13:30–14:00 · Zimmer 4',
    );
    await expect(lukas.getByTestId('coach.detail.ws')).toHaveText(ws!);
    await shot('UJ-16.S56', 'CoachPlans', lukas);

    // Start: Coaching · Mael on Wednesdays 13:30–14:00 from 21.10. on.
    await lukas.goto('/');
    await expect(lukas.getByTestId('coaching.card').first()).toContainText('Coaching · Mael');
    await expect(lukas.getByTestId('coaching.card').first()).toContainText('13:30–14:00');
    await expect(lukas.getByTestId('coaching.card').first()).toContainText('ab 21.10.');
    await shot('UJ-16.S56', 'TeacherWeek', lukas);

    // The switch Eltern benachrichtigen is off in Mael's grid and he has no login: nobody is told.
    await server.quiesce();
    expect(await mail.recipients()).toEqual(recipients);
    const sandra = await newPage();
    await signInByLink(sandra, server, mail, SANDRA);
    expect((await noticeList(sandra)).filter((t) => t.includes('Coaching'))).toEqual([]);
    await shot('UJ-16.S56', 'Notifications', sandra);
    expect(await mail.to(SANDRA)).toHaveLength(1); // the sign-in link only
    expect(await newestAudit(page)).not.toBe(auditBefore);
    expect(await newestAudit(page)).toContain('Coaching');
  });

  test('an appointment over an enrolment: the sheet Überschneidung, saved with a reason, both cards marked; Nora and her mother told @UJ-16.E46', async ({
    page,
    newPage,
    server,
    mail,
    shot,
  }) => {
    await server.clock.set(COACHING_DAY);
    await server.quiesce();
    await useSession(page, 'karin');
    await withRpc(page, server, async (admin) => {
      const world = await coachingWorld(admin, { settings: true });
      await noraHandarbeit(admin, world);
    });
    await server.quiesce();
    const lukas = await newPage();
    await useSession(lukas, 'lukas');
    await openPlan(lukas, NORA.name);
    await lukas.getByTestId('coaching.add').click();
    await lukas.getByTestId('coaching.form.weekday').selectOption({ label: 'Dienstag' });
    await lukas.getByTestId('coaching.form.window').selectOption({ label: '11:00–12:00' });
    await lukas.getByTestId('coaching.form.repeat').selectOption({ label: 'wöchentlich' });
    await lukas.getByTestId('coaching.form.first').fill('2026-10-20');
    await lukas.getByTestId('coaching.form.save').click();
    await expect(lukas.getByTestId('coaching.sheet')).toBeVisible();
    await expect(lukas.getByTestId('coaching.sheet.warning')).toHaveText([`${NORA.name}: Handarbeit (Di 11:00–12:00)`]);
    await shot('UJ-16.E46', 'CoachPlans', lukas);
    // Trotzdem speichern needs a reason.
    await lukas.getByTestId('coaching.sheet.confirm').click();
    await expect(lukas.getByTestId('coaching.sheet.reason.error')).toBeVisible();
    await lukas.getByTestId('coaching.sheet.reason').fill('Mit der Handarbeit abgesprochen');
    await lukas.getByTestId('coaching.sheet.confirm').click();
    await expect(lukas.getByTestId('coaching.sheet')).toHaveCount(0);
    await expect(lukas.getByTestId('coaching.item').first().getByTestId('coaching.item.override')).toBeVisible();
    await expect(lukas.getByTestId('coaching.card').first().getByTestId('coaching.card.overlap')).toBeVisible();
    await expect(lukas.getByTestId('coach.cell.overlap').first()).toBeVisible();
    await shot('UJ-16.E46', 'CoachPlans', lukas);

    // The audit row holds the reason; the enrolment is unchanged; Nora and her mother are told.
    expect(await newestAudit(page)).toContain('Mit der Handarbeit abgesprochen');
    await server.quiesce();
    const nora = await newPage();
    const mirjam = await newPage();
    await noraAccepts(page, nora, server, mail);
    await signInByLink(mirjam, server, mail, MIRJAM);
    const told = 'Neue Coaching-Zeit: Dienstag 11:00–12:00, ab 20.10.2026 (Lukas Meier).';
    expect(await noticeList(nora)).toContain(told);
    expect(await noticeList(mirjam)).toContain(told);
  });

  test('others change nothing: PERMISSION_DENIED for Simon, the secretary, Nora, her mother and a coach for a child that is not hers; teachers read @UJ-16.E47', async ({
    page,
    newPage,
    server,
    mail,
    shot,
  }) => {
    await server.clock.set(COACHING_DAY);
    await server.quiesce();
    await useSession(page, 'karin');
    const ids = await withRpc(page, server, async (admin) => {
      const world = await coachingWorld(admin, { settings: true });
      return {
        world,
        standard: await gridId(admin, seed.grids.defaultName),
        tue3: await windowOf(admin, 2, '11:00'),
      };
    });
    await server.quiesce();
    const lukas = await newPage();
    await useSession(lukas, 'lukas');
    const own = await rawRpc(lukas.request, server.url);
    let appointmentId: string;
    try {
      const saved = await saveAppointment(own, weekly(ids.world.nora, ids.standard, 2, ids.tue3, [2026, 10, 20]));
      appointmentId = saved.appointment!.id;
      // Ben is the coachee of Miriam Hofer.
      expect(await code(saveAppointment(own, weekly(ids.world.ben, ids.standard, 2, ids.tue3, [2026, 10, 20])))).toBe(
        GrpcStatus.PERMISSION_DENIED,
      );
    } finally {
      own.close();
    }
    await server.quiesce();
    const [simon, andrea, nora, mirjam] = await Promise.all([newPage(), newPage(), newPage(), newPage()]);
    await noraAccepts(page, nora, server, mail);
    await Promise.all([
      signIn(simon, server, mail, simonEmail()),
      useSession(andrea, 'andrea'),
      signInByLink(mirjam, server, mail, MIRJAM),
    ]);
    const counts = async () =>
      [await noticeList(nora), await noticeList(mirjam), await noticeList(lukas)].map((l) => l.length);
    const before = await counts();
    const audit = await newestAudit(page);

    // Simon opens Nora's plan: the card, no Coaching eintragen.
    await simon.goto('/');
    await simon.getByTestId('week.find.input').fill('Nora');
    await simon.getByTestId('week.find.hit').filter({ hasText: NORA.name }).click();
    await expect(simon.getByTestId('coaching.card').first()).toContainText('Coaching · Lukas Meier');
    await expect(simon.getByTestId('coaching.add')).toHaveCount(0);
    await shot('UJ-16.E47', 'CoachPlans', simon);

    const denied = async (who: Page, call: (rpc: Awaited<ReturnType<typeof rawRpc>>) => Promise<unknown>) => {
      const rpc = await rawRpc(who.request, server.url);
      try {
        return await code(call(rpc));
      } finally {
        rpc.close();
      }
    };
    const draft = weekly(ids.world.nora, ids.standard, 2, ids.tue3, [2026, 10, 27]);
    expect(await denied(simon, (r) => saveAppointment(r, draft))).toBe(GrpcStatus.PERMISSION_DENIED);
    expect(await denied(andrea, (r) => saveAppointment(r, draft))).toBe(GrpcStatus.PERMISSION_DENIED);
    expect(await denied(nora, (r) => deleteAppointment(r, appointmentId))).toBe(GrpcStatus.PERMISSION_DENIED);
    expect(await denied(mirjam, (r) => deleteAppointment(r, appointmentId))).toBe(GrpcStatus.PERMISSION_DENIED);
    const list = await withRpc(simon, server, (r) => listAppointments(r, ids.world.nora));
    expect(list.appointments).toHaveLength(1);

    // Nothing changed: no audit row, nobody told.
    await server.quiesce();
    expect(await counts()).toEqual(before);
    expect(await newestAudit(page)).toBe(audit);
  });

  test('Lukas selects his eight OS coachees and enters one appointment on Tue W3: the cards, the notices, Nora keeps her 19 WS @UJ-16.S57 @phone', async ({
    page,
    newPage,
    server,
    mail,
    shot,
  }) => {
    await server.clock.set(COACHING_DAY);
    await server.quiesce();
    await useSession(page, 'karin');
    const set = await withRpc(page, server, async (admin) => {
      const world = await plannerWorld(admin);
      await setUpGrids(admin);
      await coachingSettings(admin);
      await withoutLernzeit(admin, world);
      return world;
    });
    const nora = await newPage();
    await noraWithHerPlan(page, nora, server, mail, set);
    await showEpoch2(nora);
    const summary = await nora.getByTestId('week.summary').textContent();
    const lukas = await newPage();
    await useSession(lukas, 'lukas');
    expect(OS).toHaveLength(8);
    await pick(
      lukas,
      OS.map((s) => s.name),
    );
    await lukas.getByTestId('coach.select.coaching').click();
    await expect(lukas.getByTestId('coaching.form.for')).toHaveText('für 8 Coachees');
    // The dialog lists Tue W3 and Thu W3 as the windows of the grid that take coaching.
    await expect(lukas.getByTestId('coaching.form.marked')).toHaveText(
      'Coaching-Fenster: Dienstag 11:00–12:00, Donnerstag 11:00–12:00',
    );
    await fillWindow(lukas, 'Dienstag', '11:00–12:00', 'wöchentlich', '2026-10-20');
    await shot('UJ-16.S57', 'CoachPlans', lukas);
    await lukas.getByTestId('coaching.form.save').click();
    await expect(lukas.getByTestId('coach.coachingMany')).toHaveCount(0);
    await expect(lukas.getByTestId('coach.select.bar').getByTestId('coach.select')).toBeVisible();

    // One appointment with eight students: each plan shows the card, Nora's total stays.
    for (const name of [NORA.name, JONAS.name]) {
      await openPlan(lukas, name);
      await expect(lukas.getByTestId('coaching.card').first()).toHaveText('Coaching · Lukas Meier · Di 11:00–12:00');
    }
    await shot('UJ-16.S57', 'CoachPlans', lukas);
    await nora.goto('/');
    await showEpoch2(nora);
    await expect(weekCell(nora, 2, 3).getByTestId('coaching.card')).toHaveText('Coaching · Lukas Meier');
    await expect(nora.getByTestId('week.summary')).toHaveText(summary!);
    await shot('UJ-16.S57', 'MyWeek', nora);

    // Nora and her mother are told once; Mael's family is not.
    await server.quiesce();
    const told = 'Neue Coaching-Zeit: Dienstag 11:00–12:00, ab 20.10.2026 (Lukas Meier).';
    const mirjam = await newPage();
    const sandra = await newPage();
    await signInByLink(mirjam, server, mail, MIRJAM);
    await signInByLink(sandra, server, mail, SANDRA);
    expect((await noticeList(nora)).filter((t) => t === told)).toHaveLength(1);
    expect((await noticeList(mirjam)).filter((t) => t === told)).toHaveLength(1);
    expect((await noticeList(sandra)).filter((t) => t.includes('Coaching'))).toEqual([]);
    await shot('UJ-16.S57', 'Notifications', mirjam);
  });

  test('a second coaching every two weeks, and a change from a day on: Jonas leaves the group on 03.11. and gets Thursday @UJ-16.S58', async ({
    page,
    newPage,
    server,
    mail,
    shot,
  }) => {
    await server.clock.set(COACHING_DAY);
    await server.quiesce();
    await useSession(page, 'karin');
    const set = await withRpc(page, server, async (admin) => {
      const world = await plannerWorld(admin);
      await setUpGrids(admin);
      await coachingSettings(admin);
      await withoutLernzeit(admin, world);
      const ids = await studentIds(admin);
      await enrolFor(admin, ids.get(TIM.name)!, world.offerings['handarbeit']!);
      return {
        world,
        ids,
        standard: await gridId(admin, seed.grids.defaultName),
        tue3: await windowOf(admin, 2, '11:00'),
      };
    });
    const nora = await newPage();
    await noraWithHerPlan(page, nora, server, mail, set.world);
    const lukas = await newPage();
    await useSession(lukas, 'lukas');
    // After UJ-16.S57: the group appointment of the eight OS coachees on Tue W3 from 2026-10-20, over Tim's Handarbeit (a reason).
    const own = await rawRpc(lukas.request, server.url);
    try {
      await saveAppointment(
        own,
        {
          ...weekly(set.ids.get(NORA.name)!, set.standard, 2, set.tue3, [2026, 10, 20]),
          studentIds: OS.map((s) => set.ids.get(s.name)!),
        },
        { reason: 'Mit Tim abgesprochen' },
      );
    } finally {
      own.close();
    }
    await server.quiesce();

    // Nora alone: Thu W3 every two weeks from 22.10.
    await openPlan(lukas, NORA.name);
    await lukas.getByTestId('coaching.add').click();
    await fillWindow(lukas, 'Donnerstag', '11:00–12:00', 'alle zwei Wochen', '2026-10-22');
    await lukas.getByTestId('coaching.form.save').click();
    await expect(lukas.getByTestId('coaching.form')).toHaveCount(0);
    await expect(lukas.getByTestId('coaching.card')).toHaveText([
      'Coaching · Lukas Meier · Di 11:00–12:00Ausnahme',
      'Coaching · Lukas Meier · Do 11:00–12:00 · alle zwei Wochen',
    ]);
    await shot('UJ-16.S58', 'CoachPlans', lukas);
    // On another weekday it would count anew: the form shows the first day.
    await lukas
      .getByTestId('coaching.item')
      .filter({ hasText: 'Do 11:00–12:00' })
      .getByTestId('coaching.item.edit')
      .click();
    await expect(lukas.getByTestId('coaching.form.next')).toHaveCount(0);
    await lukas.getByTestId('coaching.form.weekday').selectOption({ label: 'Mittwoch' });
    await expect(lukas.getByTestId('coaching.form.next')).toHaveText('Erster Termin: Mittwoch, 21.10.2026.');
    await lukas.getByTestId('coaching.form.cancel').click();
    await nora.goto('/');
    await showEpoch2(nora);
    await expect(nora.getByTestId('coaching.card')).toHaveText([
      'Coaching · Lukas Meier',
      'Coaching · Lukas Meier · alle zwei Wochen',
    ]);
    await shot('UJ-16.S58', 'MyWeek', nora);
    await server.quiesce();
    expect(await noticeList(nora)).toContain(
      'Neue Coaching-Zeit: Donnerstag 11:00–12:00, ab 22.10.2026 (Lukas Meier).',
    );

    // On 2026-11-02 Jonas leaves the group from 03.11. on and gets Thu W3 weekly from 05.11.
    await server.clock.set('2026-11-02T09:00:00+01:00');
    await server.quiesce();
    // Before that Nora's Thursday becomes a weekly one, with Ändern: the old one ends, the new one begins on the day the form named.
    await openPlan(lukas, NORA.name, 2);
    await lukas
      .getByTestId('coaching.item')
      .filter({ hasText: 'Do 11:00–12:00' })
      .getByTestId('coaching.item.edit')
      .click();
    await expect(lukas.getByTestId('coaching.form.from')).toHaveValue('2026-11-02');
    await lukas.getByTestId('coaching.form.repeat').selectOption({ label: 'wöchentlich' });
    await expect(lukas.getByTestId('coaching.form.next')).toHaveText('Erster Termin: Donnerstag, 05.11.2026.');
    await lukas.getByTestId('coaching.form.save').click();
    await expect(lukas.getByTestId('coaching.form')).toHaveCount(0);
    await expect(lukas.getByTestId('coaching.item.text')).toHaveText([
      'Coaching · Lukas Meier · Di 11:00–12:00',
      'Coaching · Lukas Meier · Do 11:00–12:00 · alle zwei Wochen · bis 04.11.',
      'Coaching · Lukas Meier · Do 11:00–12:00 · ab 05.11.',
    ]);
    await openPlan(lukas, JONAS.name, 2);
    await lukas.getByTestId('coaching.item.delete').click();
    await expect(lukas.getByTestId('coaching.delete.group')).toBeVisible();
    // A day before the current week is refused next to the field, and nothing is saved.
    await lukas.getByTestId('coaching.delete.from').fill('2026-10-27');
    await lukas.getByTestId('coaching.delete.one').click();
    await expect(lukas.getByTestId('coaching.delete.from.error')).toHaveText(FROM_REFUSED);
    await expect(lukas.getByTestId('coaching.card')).toHaveText(['Coaching · Lukas Meier · Di 11:00–12:00Ausnahme']);
    await lukas.getByTestId('coaching.delete.from').fill('2026-11-03');
    await expect(lukas.getByTestId('coaching.delete.from.error')).toHaveCount(0);
    await shot('UJ-16.S58', 'CoachPlans', lukas);
    await lukas.getByTestId('coaching.delete.one').click();
    await expect(lukas.getByTestId('coaching.delete')).toHaveCount(0);
    await lukas.getByTestId('coaching.add').click();
    await fillWindow(lukas, 'Donnerstag', '11:00–12:00', 'wöchentlich', '2026-11-05');
    await lukas.getByTestId('coaching.form.save').click();
    await expect(lukas.getByTestId('coaching.form')).toHaveCount(0);
    await expect(lukas.getByTestId('coaching.card')).toHaveText([
      'Coaching · Lukas Meier · Di 11:00–12:00 · bis 02.11.Ausnahme',
      'Coaching · Lukas Meier · Do 11:00–12:00 · ab 05.11.',
    ]);
    await server.quiesce();
    // The sessions are made after the clock moved: Jonas and Tim read their notices.
    const jonas = await newPage();
    await signInByLink(jonas, server, mail, JONAS.email);
    const tim = await newPage();
    await signInByLink(tim, server, mail, TIM.email);
    const jonasNotices = await noticeList(jonas);
    expect(jonasNotices).toContain('Coaching-Termin entfällt: Dienstag 11:00–12:00, ab 03.11.2026 (Lukas Meier).');
    expect(jonasNotices).toContain('Neue Coaching-Zeit: Donnerstag 11:00–12:00, ab 05.11.2026 (Lukas Meier).');
    await shot('UJ-16.S58', 'Notifications', jonas);
    // The seven others of the group are not told, and keep Tuesday without an end.
    expect((await noticeList(tim)).filter((t) => t.includes('entfällt'))).toEqual([]);
    await openPlan(lukas, TIM.name, 2);
    await expect(lukas.getByTestId('coaching.item.text')).toHaveText(['Coaching · Lukas Meier · Di 11:00–12:00']);
    await expect(lukas.getByTestId('coaching.item.override')).toHaveCount(1);
  });

  test('the Coachees list marks who has no coaching yet, with the filter ohne Coaching, live @UJ-16.S59', async ({
    page,
    newPage,
    newTab,
    server,
    mail,
    shot,
  }) => {
    await server.clock.set(COACHING_DAY);
    await server.quiesce();
    await useSession(page, 'karin');
    const mael = await withRpc(page, server, async (admin) => {
      const world = await coachingWorld(admin, { settings: true });
      const [coach, deputy] = [await staffId(admin, 'Lukas Meier'), await staffId(admin, PETRA.name)];
      const [first, last] = [
        { year: 2026, month: 10, day: 6 },
        { year: 2026, month: 10, day: 16 },
      ];
      expect(await setDeputy(admin, { coach, deputy, first, last })).toBe('');
      return world.mael;
    });
    await server.quiesce();
    const lukas = await newPage();
    await useSession(lukas, 'lukas');
    await lukas.goto('/coachees');
    await expect(lukas.getByTestId('coach.row')).toHaveCount(10);
    await expect(lukas.getByTestId('coach.row.nocoaching')).toHaveCount(10);
    await lukas.getByTestId('coach.filter.nocoaching').click();
    await expect(lukas.getByTestId('coach.filter.nocoaching')).toHaveText('ohne Coaching (10)');
    await expect(lukas.getByTestId('coach.row')).toHaveCount(10);
    await shot('UJ-16.S59', 'CoachPlans', lukas);

    // The appointment for Mael, entered in a second tab: the first one follows live.
    const other = await newTab();
    const rpc = await rawRpc(other.request, server.url);
    try {
      const grid = await withRpc(page, server, (admin) => gridId(admin, seed.grids.grids[0]!.name));
      await saveAppointment(rpc, {
        ...weekly(mael, grid, 3, '', [2026, 10, 21]),
        windowId: '',
        startsAt: '13:30',
        endsAt: '14:00',
      });
    } finally {
      rpc.close();
    }
    await expect(lukas.getByTestId('coach.row')).toHaveCount(9);
    await expect(lukas.getByTestId('coach.row.nocoaching')).toHaveCount(9);
    await expect(lukas.getByTestId('coach.filter.nocoaching')).toHaveText('ohne Coaching (9)');
    await expect(row(lukas, 'Mael Wyss')).toHaveCount(0);
    await lukas.getByTestId('coach.filter.nocoaching').click();
    await expect(lukas.getByTestId('coach.row')).toHaveCount(10);
    await expect(row(lukas, 'Mael Wyss').getByTestId('coach.row.nocoaching')).toHaveCount(0);
    // A ticked coachee stays in the filtered list, so nobody is saved unseen.
    await lukas.getByTestId('coach.select').click();
    const picks = lukas.getByTestId('coach.select.row');
    await picks.filter({ hasText: 'Mael Wyss' }).getByTestId('coach.select.box').check();
    await lukas.getByTestId('coach.filter.nocoaching').click();
    await expect(picks).toHaveCount(10);
    await expect(picks.filter({ hasText: 'Mael Wyss' }).getByTestId('coach.select.box')).toBeChecked();
    await lukas.getByTestId('coach.select.cancel').click();
    await expect(lukas.getByTestId('coach.row')).toHaveCount(9);
    await expect(row(lukas, 'Mael Wyss')).toHaveCount(0);
    await lukas.getByTestId('coach.filter.nocoaching').click();
    await shot('UJ-16.S59', 'CoachPlans', lukas);

    // His deputy enters one appointment for two of his coachees, not together with one of her own.
    const petra = await newPage();
    await signIn(petra, server, mail, PETRA.email);
    await pick(petra, [NORA.name, JONAS.name, 'Noah Stucki']);
    await expect(petra.getByTestId('coach.select.coaches')).toHaveText(
      'Die ausgewählten Coachees haben verschiedene Coaches.',
    );
    await expect(petra.getByTestId('coach.select.coaching')).toHaveCount(0);
    await petra
      .getByTestId('coach.select.row')
      .filter({ hasText: 'Noah Stucki' })
      .getByTestId('coach.select.box')
      .uncheck();
    await petra.getByTestId('coach.select.coaching').click();
    await fillWindow(petra, 'Donnerstag', '11:00–12:00', 'wöchentlich', '2026-10-22');
    await shot('UJ-16.S59', 'CoachPlans', petra);
    await petra.getByTestId('coaching.form.save').click();
    await expect(petra.getByTestId('coach.coachingMany')).toHaveCount(0);
    await expect(lukas.getByTestId('coach.row.nocoaching')).toHaveCount(7);
    await row(lukas, NORA.name).click();
    await expect(lukas.getByTestId('coaching.item.text')).toHaveText(['Coaching · Lukas Meier · Do 11:00–12:00']);
  });

  test('an own time outside the windows, a third weekly one and a mixed selection: warnings with a reason, the school admin saves, no mixed grids @UJ-16.E48', async ({
    page,
    newPage,
    server,
    mail,
    shot,
  }) => {
    await server.clock.set(COACHING_DAY);
    await server.quiesce();
    await useSession(page, 'karin');
    const set = await withRpc(page, server, async (admin) => {
      const world = await coachingWorld(admin, { settings: true });
      return {
        world,
        standard: await gridId(admin, seed.grids.defaultName),
        tue3: await windowOf(admin, 2, '11:00'),
        thu3: await windowOf(admin, 4, '11:00'),
      };
    });
    await server.quiesce();
    const lukas = await newPage();
    await useSession(lukas, 'lukas');
    const own = await rawRpc(lukas.request, server.url);
    const thursday = { ...weekly(set.world.nora, set.standard, 4, set.thu3, [2026, 10, 22]) };
    thursday.repeat = CoachingRepeat.COACHING_REPEAT_BIWEEKLY;
    try {
      // After UJ-16.S58: Nora has Tuesday every week and Thursday every second week from 22.10.
      await saveAppointment(own, weekly(set.world.nora, set.standard, 2, set.tue3, [2026, 10, 20]));
      await saveAppointment(own, thursday);
    } finally {
      own.close();
    }
    const nora = await newPage();
    const mirjam = await newPage();
    await noraAccepts(page, nora, server, mail);
    await signInByLink(mirjam, server, mail, MIRJAM);

    // An own time on Friday outside the windows: the warning, a reason, the badge and the notice.
    await openPlan(lukas, NORA.name);
    await lukas.getByTestId('coaching.add').click();
    await lukas.getByTestId('coaching.form.weekday').selectOption({ label: 'Freitag' });
    await lukas.getByTestId('coaching.form.window').selectOption({ label: 'Eigene Zeit' });
    await lukas.getByTestId('coaching.form.start').fill('14:00');
    await lukas.getByTestId('coaching.form.end').fill('14:30');
    await lukas.getByTestId('coaching.form.repeat').selectOption({ label: 'einmal' });
    await lukas.getByTestId('coaching.form.first').fill('2026-11-13');
    await lukas.getByTestId('coaching.form.save').click();
    await expect(lukas.getByTestId('coaching.sheet.warning')).toHaveText([
      'Nicht in den Coaching-Fenstern dieses Zeitrasters.',
    ]);
    await shot('UJ-16.E48', 'CoachPlans', lukas);
    await lukas.getByTestId('coaching.sheet.reason').fill('Elterngespräch am Freitag');
    await lukas.getByTestId('coaching.sheet.confirm').click();
    await expect(lukas.getByTestId('coaching.sheet')).toHaveCount(0);
    await expect(lukas.getByTestId('coaching.item.override')).toBeVisible();
    expect(await newestAudit(page)).toContain('Elterngespräch am Freitag');
    await server.quiesce();
    const told = 'Neue Coaching-Zeit: Freitag 14:00–14:30, ab 13.11.2026 (Lukas Meier).';
    expect(await noticeList(nora)).toContain(told);
    expect(await noticeList(mirjam)).toContain(told);

    // The one-off changed from a day after its date, then to a date before *Ab*: refused next to the field, nothing is saved.
    const friday = lukas.getByTestId('coaching.item').filter({ hasText: 'Fr 14:00–14:30' });
    await friday.getByTestId('coaching.item.edit').click();
    await lukas.getByTestId('coaching.form.from').fill('2026-11-16');
    await lukas.getByTestId('coaching.form.save').click();
    await expect(lukas.getByTestId('coaching.form.error')).toHaveText(FROM_REFUSED);
    await lukas.getByTestId('coaching.form.from').fill('2026-11-02');
    await expect(lukas.getByTestId('coaching.form.error')).toHaveCount(0);
    await lukas.getByTestId('coaching.form.first').fill('2026-10-30');
    await lukas.getByTestId('coaching.form.save').click();
    await expect(lukas.getByTestId('coaching.form.error')).toHaveText(
      'Der Termin muss auf den gewählten Wochentag fallen und darf nicht vor dem Tag unter «Ab» liegen.',
    );
    await shot('UJ-16.E48', 'CoachPlans', lukas);
    await lukas.getByTestId('coaching.form.cancel').click();
    await expect(friday).toContainText('einmal am 13.11.');

    // A weekly Thursday from 29.10. gives Nora three in the week from 02.11.: the warnings, then Abbrechen saves nothing.
    await openPlan(lukas, NORA.name);
    await lukas.getByTestId('coaching.add').click();
    await fillWindow(lukas, 'Donnerstag', '11:00–12:00', 'wöchentlich', '2026-10-29');
    await lukas.getByTestId('coaching.form.save').click();
    await expect(lukas.getByTestId('coaching.sheet.warning').first()).toHaveText(
      `${NORA.name} hätte in der Woche ab 02.11.2026 3 Coaching-Termine (höchstens 2).`,
    );
    await expect(lukas.getByTestId('coaching.sheet.warning')).toHaveCount(2);
    await shot('UJ-16.E48', 'CoachPlans', lukas);
    await lukas.getByTestId('coaching.sheet.back').click();
    await lukas.getByTestId('coaching.form.cancel').click();
    await expect(lukas.getByTestId('coaching.form')).toHaveCount(0);
    const list = async () => (await withRpc(lukas, server, (r) => listAppointments(r, set.world.nora))).appointments;
    expect(await list()).toHaveLength(3);

    // The same call without a reason is refused with both warnings; the school admin saves it with a reason.
    const weeklyThu = weekly(set.world.nora, set.standard, 4, set.thu3, [2026, 10, 29]);
    const mine = await rawRpc(lukas.request, server.url);
    try {
      expect(await code(saveAppointment(mine, weeklyThu))).toBe(GrpcStatus.FAILED_PRECONDITION);
      const checked = await saveAppointment(mine, weeklyThu, { checkOnly: true });
      expect(checked.warnings.map((w) => w.code)).toEqual(['COACHING_MAX_REACHED', 'COACHING_OVERLAP']);
    } finally {
      mine.close();
    }
    expect(await list()).toHaveLength(3);
    const admin = await rawRpc(page.request, server.url);
    try {
      await saveAppointment(admin, weeklyThu, { reason: 'Zusätzliche Förderung' });
    } finally {
      admin.close();
    }
    expect(await list()).toHaveLength(4);

    // Nora and Mael use different grids: no Coaching eintragen, and a raw call is INVALID_ARGUMENT.
    await pick(lukas, [NORA.name, 'Mael Wyss']);
    await expect(lukas.getByTestId('coach.select.coaching')).toHaveCount(0);
    await expect(lukas.getByTestId('coach.select.mixed')).toHaveText(
      'Die ausgewählten Coachees haben verschiedene Zeitraster.',
    );
    await shot('UJ-16.E48', 'CoachPlans', lukas);
    const both = await rawRpc(lukas.request, server.url);
    try {
      const mixed = {
        ...weekly(set.world.nora, set.standard, 2, set.tue3, [2026, 10, 27]),
        studentIds: [set.world.nora, set.world.mael],
      };
      expect(await code(saveAppointment(both, mixed))).toBe(GrpcStatus.INVALID_ARGUMENT);
    } finally {
      both.close();
    }
  });
});
