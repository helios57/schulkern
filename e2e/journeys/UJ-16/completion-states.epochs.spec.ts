import type { Page } from '@playwright/test';
import { firstValueFrom } from 'rxjs';
import { CoachServiceDefinition } from '../../../frontend/src/gen/schulkern/epochs/v1/coach';
import { CompletionServiceDefinition } from '../../../frontend/src/gen/schulkern/epochs/v1/completions';
import { PlanServiceDefinition } from '../../../frontend/src/gen/schulkern/epochs/v1/plans';
import { expect, test } from '../../fixtures';
import { JONAS, NORA, coachWorld, submit, type CoachWorld } from '../../fixtures/coach';
import {
  DONE,
  REMOVAL_REQUESTED,
  UPGRADED,
  WORK_MISSING,
  chooseStatus,
  closingWeek,
  enter,
} from '../../fixtures/completions';
import { noticeTexts } from '../../fixtures/decide';
import type { Server } from '../../fixtures/harness';
import { signIn, useSession } from '../../fixtures/login';
import type { Mail } from '../../fixtures/mail';
import { type RawRpc, rawRpc } from '../../fixtures/rpc';
import { seed } from '../../fixtures/seed';
import { moveWindow } from '../../fixtures/warnings';
import { PETRA, codeOf, noticeCount } from '../../fixtures/weekplans';

// UJ-16.S50, S51, E40 (slice 2F.9, feature epochs; boards TeacherModule, TeacherWeek, CoachPlans, Completions, Notifications;
// REQ-CUST-ACAD-018): *Bitte abmelden* on the completion sheet is a request to the coach, who takes the child out of the module at once
// (REMOVED, also while the epoch runs); *LK oder Produkt fehlt* turns into *Abgeschlossen mit Upgrade* with two upgrades, and every
// value is saved as it is entered. Lukas Meier (UP-04) coaches Nora and Jonas Flury; Petra Lang teaches Geografie: Alpen · G2
// (Tue W3, 1.5 WS) and Deutsch: Rechtschreibung.

const plans = PlanServiceDefinition;
const coach = CoachServiceDefinition;
const completions = CompletionServiceDefinition;
const PERMISSION_DENIED = 7;
const FAILED_PRECONDITION = 9;
const GEO = 'Geografie: Alpen · G2';
const COMMENT = 'Falsch eingeschrieben, er hatte das Modul schon.';
const CORNELIA = seed.roster.guardians.find((g) => g.name === 'Cornelia Flury')!;

/** Runs a raw client of the page's session. */
async function withPage<T>(page: Page, server: Server, run: (rpc: RawRpc) => Promise<T>): Promise<T> {
  const rpc = await rawRpc(page.request, server.url);
  try {
    return await run(rpc);
  } finally {
    rpc.close();
  }
}

/** The coach confirms a student's plan. */
async function confirm(page: Page, server: Server, studentId: string): Promise<void> {
  await withPage(page, server, (rpc) =>
    firstValueFrom(
      rpc.transport.request(coach, coach.methods.confirmPlan, {
        idempotencyKey: crypto.randomUUID(),
        studentId,
        epochId: '',
        overrideReason: '',
        note: '',
      }),
    ),
  );
}

/**
 * Jonas' plan of Epoch 2 is confirmed at 16 WS and holds Geografie: Alpen · G2 (1.5 WS): on 2026-10-28, in the first week of the epoch,
 * everyone is signed in again. Returns the pages of Jonas, his mother Cornelia and Petra Lang with the notices counted before the request.
 */
async function jonasHoldsGeo2(server: Server, mail: Mail, newPage: () => Promise<Page>) {
  const w = await coachWorld(server, mail, newPage);
  const admin = await rawRpc(w.office.request, server.url);
  try {
    await moveWindow(admin, 2, '2026-09-28', '2026-10-09');
  } finally {
    admin.close();
  }
  await withPage(w.jonas, server, (rpc) =>
    firstValueFrom(
      rpc.transport.request(plans, plans.methods.enrol, {
        idempotencyKey: crypto.randomUUID(),
        studentId: '',
        offeringId: w.world.offerings['geo2']!,
        replaceEnrolmentId: '',
        studentNote: '',
        alternativeOfferingId: '',
        trial: false,
      }),
    ),
  );
  await submit(w.jonas, server);
  await server.clock.set('2026-10-09T18:00:00+02:00');
  await server.quiesce();
  await server.clock.set('2026-10-19T09:00:00+02:00');
  await server.quiesce();
  await confirm(w.lukas, server, w.studentIds.jonas);
  await server.clock.set('2026-10-28T09:00:00+01:00');
  await server.quiesce();
  const [jonas, cornelia, petra, lukas] = await Promise.all([newPage(), newPage(), newPage(), newPage()]);
  await Promise.all([
    signIn(jonas, server, mail, JONAS.email),
    signIn(cornelia, server, mail, CORNELIA.email),
    signIn(petra, server, mail, PETRA.email),
    useSession(lukas, 'lukas'),
  ]);
  w.lukas = lukas;
  return { w, jonas, cornelia, petra };
}

/** Petra Lang's tab *Abschluss* of Geografie: Alpen · G2 and Jonas' row in it. */
async function jonasRow(petra: Page, w: CoachWorld) {
  await petra.goto(`/modules/offering/${w.world.offerings['geo2']}?tab=completion`);
  const row = petra.getByTestId('cmp.row').filter({ hasText: JONAS.name });
  await expect(row).toBeVisible();
  return row;
}

test.describe('UJ-16 completion states', () => {
  test('Bitte abmelden: the teacher asks, the coach takes Jonas out at once, REMOVED although the epoch runs, nobody is told twice @UJ-16.S50 @phone', async ({
    server,
    mail,
    newPage,
    shot,
  }) => {
    const { w, jonas, cornelia, petra } = await jonasHoldsGeo2(server, mail, newPage);
    const before = { jonas: await noticeCount(jonas, server), cornelia: await noticeCount(cornelia, server) };

    // Petra Lang sets Jonas to *Bitte abmelden*: the status waits for the comment and is saved as she leaves the field.
    const row = await jonasRow(petra, w);
    await chooseStatus(row, REMOVAL_REQUESTED);
    await expect(row.getByTestId('cmp.removal.hint')).toContainText('Gespeichert wird');
    await expect(row.getByTestId('cmp.state')).toHaveText('Offen');
    await enter(row.getByTestId('cmp.comment'), COMMENT);
    await expect(row.getByTestId('cmp.row.saved')).toBeVisible();
    await expect(row.getByTestId('cmp.state')).toHaveText('Bitte abmelden');
    await expect(row.getByTestId('cmp.removal.hint')).toHaveText('Abmelden kann der Coach.');
    await shot('UJ-16.S50', 'TeacherModule', petra);

    // The coach has one notice with the comment and the to-do *Abmelden (1)*; Jonas and his mother are not told yet.
    await server.quiesce();
    await w.lukas.goto('/');
    const todo = w.lukas.getByTestId('week.todo.removals');
    await expect(todo.getByTestId('week.todo.title')).toHaveText('Abmelden (1)');
    await shot('UJ-16.S50', 'TeacherWeek', w.lukas);
    expect((await noticeTexts(w.lukas)).filter((t) => t.includes(GEO))).toEqual([
      `Petra Lang bittet, Jonas Flury aus «${GEO}» abzumelden. Kommentar: ${COMMENT}`,
    ]);
    await w.lukas.goto('/');
    expect(await noticeCount(jonas, server)).toBe(before.jonas);
    expect(await noticeCount(cornelia, server)).toBe(before.cornelia);

    // The to-do leads to Jonas' plan: the request with the comment beside the cell, and *Abmelden*.
    await w.lukas.getByTestId('week.todo.removals').click();
    const cell = w.lukas
      .getByTestId('coach.cell.slot')
      .filter({ has: w.lukas.getByTestId('coach.cell.title').getByText(GEO, { exact: true }) });
    await expect(cell.getByTestId('coach.cell.asked')).toHaveText(`Bitte abmelden von Petra Lang: «${COMMENT}»`);
    await expect(cell.getByTestId('coach.cell.remove')).toHaveText('Abmelden');
    await shot('UJ-16.S50', 'CoachPlans', w.lukas);
    await cell.getByTestId('coach.cell.remove').click();
    await w.lukas.getByTestId('coach.remove.confirm').click();

    // At once, without a reason: the cell is gone, the plan stays confirmed, only the hint of the workload is shown (14,5 of 16 WS).
    await expect(cell).toHaveCount(0);
    await expect(w.lukas.getByTestId('coach.low')).toHaveText(
      `${JONAS.firstName} hat danach 14,5 WS, weniger als das Minimum von 16 WS ihrer Stufe.`,
    );
    // Live in Petra's list (one fewer) and gone from the coach's to-do.
    await expect(petra.getByTestId('cmp.row')).toHaveCount(0);
    await w.lukas.goto('/');
    await expect(w.lukas.getByTestId('week.todo.removals')).toHaveCount(0);
    // Jonas, his mother and Petra are told once each, as for any removal from a confirmed plan; the coach is not.
    await server.quiesce();
    expect((await noticeTexts(jonas)).filter((t) => t.includes(GEO))).toEqual([
      `Lukas Meier hat dich aus «${GEO}» abgemeldet.`,
    ]);
    expect((await noticeTexts(cornelia)).filter((t) => t.includes(GEO))).toEqual([
      `Lukas Meier hat Jonas aus «${GEO}» abgemeldet.`,
    ]);
    expect((await noticeTexts(petra)).filter((t) => t.includes(GEO))).toHaveLength(1);
    expect((await noticeTexts(w.lukas)).filter((t) => t.includes('abgemeldet'))).toHaveLength(0);
    await jonas.goto('/plan');
    await expect(jonas.getByText(GEO)).toHaveCount(0);
  });

  test('LK oder Produkt fehlt counts as not completed; with two upgrades and Abgeschlossen mit Upgrade the 1,5 WS count as completed, live, nobody is told @UJ-16.S51 @phone', async ({
    server,
    mail,
    newPage,
    shot,
  }) => {
    const w = await coachWorld(server, mail, newPage, { mirjam: true });
    await closingWeek(server, w.office);
    await server.clock.set('2026-12-16T09:00:00+01:00');
    await server.quiesce();
    const open = async () => {
      const [petra, nora, mirjam] = await Promise.all([newPage(), newPage(), newPage()]);
      await Promise.all([
        signIn(petra, server, mail, PETRA.email),
        signIn(nora, server, mail, seed.people.nora.email),
        signIn(mirjam, server, mail, seed.people.mirjam.email),
      ]);
      await petra.goto(`/modules/offering/${w.world.offerings['recht']}?tab=completion`);
      await nora.goto('/plan/completions');
      await mirjam.goto(`/plan/completions?student=${w.studentIds.nora}`);
      // From January on Epoche 3 is the one on the screen.
      for (const page of [nora, mirjam]) await page.getByTestId('cp.epoch.2').click();
      return { petra, nora, mirjam, row: petra.getByTestId('cmp.row').filter({ hasText: NORA.name }) };
    };
    const state = (page: Page) =>
      page.getByTestId('cp.row').filter({ hasText: 'Deutsch: Rechtschreibung' }).getByTestId('cp.row.state');
    const tile = (page: Page) => page.locator('[data-tile="2"]').getByTestId('cp.tile.ws');

    // In the closing week: *LK oder Produkt fehlt*; its 1,5 WS count as enrolled, not as completed.
    let s = await open();
    await chooseStatus(s.row, WORK_MISSING);
    await expect(s.row.getByTestId('cmp.row.saved')).toBeVisible();
    for (const page of [s.nora, s.mirjam]) {
      await expect(state(page)).toHaveText('LK oder Produkt fehlt');
      await expect(tile(page)).toHaveText('0 von 19 WS abgeschlossen');
    }
    const before = { nora: await noticeCount(s.nora, server), mirjam: await noticeCount(s.mirjam, server) };

    // On 2027-01-08 she adds the first upgrade (a date, no percent) and sets *Abgeschlossen mit Upgrade*.
    await server.clock.set('2027-01-08T09:00:00+01:00');
    await server.quiesce();
    s = await open();
    await s.row.getByTestId('cmp.sheet').click();
    await s.row.getByTestId('cmp.upgrade.add').click();
    await enter(s.row.getByTestId('cmp.upgrade.on'), '2027-01-08');
    await chooseStatus(s.row, UPGRADED);
    await expect(s.row.getByTestId('cmp.row.saved')).toBeVisible();
    for (const page of [s.nora, s.mirjam]) {
      await expect(state(page)).toHaveText('Abgeschlossen mit Upgrade');
      await expect(tile(page)).toHaveText('1,5 von 19 WS abgeschlossen');
    }

    // On 2027-01-15 the second upgrade (80 %, no date); the sheet keeps both in their order.
    await server.clock.set('2027-01-15T09:00:00+01:00');
    await server.quiesce();
    s = await open();
    await s.row.getByTestId('cmp.sheet').click();
    await expect(s.row.getByTestId('cmp.upgrade')).toHaveCount(1);
    await s.row.getByTestId('cmp.upgrade.add').click();
    await enter(s.row.getByTestId('cmp.upgrade').nth(1).getByTestId('cmp.upgrade.pct'), '80');
    await expect(s.row.getByTestId('cmp.row.saved')).toBeVisible();
    await shot('UJ-16.S51', 'TeacherModule', s.petra);
    for (const page of [s.nora, s.mirjam]) {
      await page
        .getByTestId('cp.row')
        .filter({ hasText: 'Deutsch: Rechtschreibung' })
        .getByTestId('cp.row.open')
        .click();
      await expect(page.getByTestId('cp.sheet.upgrade-1')).toHaveText('08.01.2027');
      await expect(page.getByTestId('cp.sheet.upgrade-2')).toHaveText('80 %');
      await expect(page.getByTestId('cp.sheet.upgrade-3')).toHaveCount(0);
    }
    await shot('UJ-16.S51', 'Completions', s.nora);
    // No warning, no reason, no notice for these entries, although the closing week is over.
    await expect(s.petra.getByTestId('cmp.reason')).toHaveCount(0);
    await server.quiesce();
    // Only the notice of Epoche 3's first day reached them meanwhile (UJ-15.E32).
    expect(await noticeCount(s.nora, server)).toBe(before.nora + 1);
    expect(await noticeCount(s.mirjam, server)).toBe(before.mirjam + 1);
    expect((await noticeTexts(s.nora))[0]).toContain('Die Abschlüsse der Epoche 2 sind eingetragen');
  });

  test('after Bitte abmelden neither the teacher nor the child removes the enrolment, a teacher of another module cannot set the status @UJ-16.E40', async ({
    server,
    mail,
    newPage,
    shot,
  }) => {
    const { w, jonas, cornelia, petra } = await jonasHoldsGeo2(server, mail, newPage);
    const row = await jonasRow(petra, w);
    await chooseStatus(row, REMOVAL_REQUESTED);
    await enter(row.getByTestId('cmp.comment'), COMMENT);
    await expect(row.getByTestId('cmp.row.saved')).toBeVisible();
    const before = {
      jonas: await noticeCount(jonas, server),
      cornelia: await noticeCount(cornelia, server),
      petra: await noticeCount(petra, server),
    };

    // Petra's list shows Jonas with *Bitte abmelden* and the hint, and offers no removal.
    await expect(row.getByTestId('cmp.state')).toHaveText('Bitte abmelden');
    await expect(row.getByTestId('cmp.removal.hint')).toHaveText('Abmelden kann der Coach.');
    await expect(row.getByRole('button', { name: /abmelden|ausschreiben|entfernen/i })).toHaveCount(0);
    await shot('UJ-16.E40', 'TeacherModule', petra);

    // The raw calls: Petra's Withdraw and Jonas' own, and Ruth Ammann's record, who teaches none of it.
    const enrolment = await withPage(jonas, server, async (rpc) => {
      const got = await firstValueFrom(
        rpc.transport.request(plans, plans.methods.getPlan, { studentId: '', epochId: w.world.epoch }),
      );
      return got.plan!.enrolments.find((e) => e.offeringId === w.world.offerings['geo2'])!.id;
    });
    const call = (page: Page, studentId: string) =>
      withPage(page, server, (rpc) =>
        codeOf(
          firstValueFrom(
            rpc.transport.request(plans, plans.methods.withdraw, {
              idempotencyKey: crypto.randomUUID(),
              studentId,
              enrolmentId: enrolment,
              sendRequest: false,
              requestReason: '',
              overrideReason: '',
            }),
          ),
        ),
      );
    expect(await call(petra, w.studentIds.jonas)).toBe(PERMISSION_DENIED);
    expect(await call(jonas, '')).toBe(FAILED_PRECONDITION);
    const ruth = await newPage();
    await signIn(ruth, server, mail, seed.roster.staff.find((x) => x.name === 'Ruth Ammann')!.email);
    const record = await withPage(ruth, server, (rpc) =>
      codeOf(
        firstValueFrom(
          rpc.transport.request(completions, completions.methods.recordCompletions, {
            idempotencyKey: crypto.randomUUID(),
            offeringId: w.world.offerings['geo2']!,
            entries: [
              {
                studentId: w.studentIds.jonas,
                status: DONE,
                comment: '',
                testsPercent: undefined,
                assignmentsPercent: undefined,
                assessedOn: undefined,
                requiredPercent: undefined,
                goalLevels: [],
                upgrades: [],
                clear: false,
              },
            ],
          }),
        ),
      ),
    );
    expect(record).toBe(PERMISSION_DENIED);

    // The enrolment stays, the to-do stays with the coach, and nobody else is told.
    await w.lukas.goto('/');
    await expect(w.lukas.getByTestId('week.todo.removals').getByTestId('week.todo.title')).toHaveText('Abmelden (1)');
    await server.quiesce();
    expect(await noticeCount(jonas, server)).toBe(before.jonas);
    expect(await noticeCount(cornelia, server)).toBe(before.cornelia);
    expect(await noticeCount(petra, server)).toBe(before.petra);
    await expect(row.getByTestId('cmp.state')).toHaveText('Bitte abmelden');
  });
});
