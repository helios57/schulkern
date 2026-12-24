import type { Page } from '@playwright/test';
import { firstValueFrom } from 'rxjs';
import { CompletionServiceDefinition } from '../../../frontend/src/gen/schulkern/epochs/v1/completions';
import { PlanServiceDefinition } from '../../../frontend/src/gen/schulkern/epochs/v1/plans';
import { expect, test } from '../../fixtures';
import { idOf, offerAll } from '../../fixtures/behalf';
import { withRpc } from '../../fixtures/catalog';
import { NORA } from '../../fixtures/coach';
import { noticeTexts } from '../../fixtures/decide';
import {
  EVALUATIONS,
  FAILED_PRECONDITION,
  MIRIAM,
  PERMISSION_DENIED,
  answerOf,
  setEvaluations,
  signedIn,
} from '../../fixtures/evaluation';
import { setUpLevels } from '../../fixtures/grids';
import { makeInformedOnly } from '../../fixtures/guardians';
import type { Server } from '../../fixtures/harness';
import { signInByLink, useSession } from '../../fixtures/login';
import { JOURNEY_DAY, noraAccepts } from '../../fixtures/planner';
import { noraNow, readReport, reportWorld, tileOf } from '../../fixtures/reports';
import { seed } from '../../fixtures/seed';
import { enrolFor, showEpoch2, weekCell } from '../../fixtures/week';

// UJ-15.S17, S68, E6 (slice 2G.1, feature epochs, boards MyWeek, Completions and Reports; REQ-CUST-ACAD-019, -051, REQ-CUST-GOV-010): a
// guardian switches between her children on every page of *Start*; a child on a feedback level has no report and the page does not say
// that a feedback exists; an information-only father has none of these pages.

const plans = PlanServiceDefinition;
const completions = CompletionServiceDefinition;
const { lina, daniel } = seed.roster.additions;
const [nora, leo] = [NORA.name.split(' ')[0]!, 'Leo'];

/** *Werken* of Lukas Meier on Thu W4, which he enters for Leo; returns the offering. */
async function leosWerken(lukas: Page, office: Page, server: Server): Promise<string> {
  const [werken, leoId] = await withRpc(office, server, async (admin) => {
    const made = await offerAll(admin, [
      { title: 'Werken', teacher: 'Lukas Meier', weekday: 4, window: 4, tenths: 10, grade: [1, 6] },
    ]);
    return [made['Werken']!, await idOf(admin, 'Leo Keller')] as const;
  });
  await withRpc(lukas, server, (own) => enrolFor(own, leoId, werken));
  return werken;
}

test.describe('UJ-15 the report of a guardian’s children', () => {
  test('Mirjam switches from Nora to Leo in the week, the completions and the report; Nora has no switcher @UJ-15.S17 @phone', async ({
    server,
    mail,
    newPage,
    shot,
  }) => {
    await server.clock.set(JOURNEY_DAY);
    await server.quiesce();
    const [office, lukas, mirjam, noraPage] = await Promise.all([newPage(), newPage(), newPage(), newPage()]);
    await Promise.all([useSession(office, 'karin'), useSession(lukas, 'lukas')]);
    await noraAccepts(office, noraPage, server, mail);
    await signInByLink(mirjam, server, mail, seed.people.mirjam.email);
    await leosWerken(lukas, office, server);

    await mirjam.goto('/');
    const kids = mirjam.getByTestId('week.child');
    await expect(kids).toHaveCount(2);
    await kids.filter({ hasText: nora }).click();
    await expect(mirjam.getByTestId('week.title')).toHaveText(`Woche von ${nora}`);
    await showEpoch2(mirjam);
    await expect(weekCell(mirjam, 4, 4).getByTestId('week.cell.free')).toBeVisible();
    await kids.filter({ hasText: leo }).click();
    await expect(mirjam.getByTestId('week.title')).toHaveText(`Woche von ${leo}`);
    await showEpoch2(mirjam);
    await expect(weekCell(mirjam, 4, 4).getByTestId('week.cell.title')).toHaveText('Werken');
    await shot('UJ-15.S17', 'MyWeek', mirjam);

    // The same switcher on *Abschlüsse* and *Auswertung*, which keep the child.
    await mirjam.getByTestId('week.tab.completions').click();
    await expect(mirjam.getByTestId('cp.title')).toHaveText(`Modulabschlüsse von ${leo}`);
    await mirjam.getByTestId('cp.child').filter({ hasText: nora }).click();
    await expect(mirjam.getByTestId('cp.title')).toHaveText(`Modulabschlüsse von ${nora}`);
    await shot('UJ-15.S17', 'Completions', mirjam);
    await mirjam.getByTestId('cp.tab.report').click();
    await expect(mirjam.getByTestId('rp.title')).toHaveText(`Auswertung von ${nora}`);
    await mirjam.getByTestId('rp.child').filter({ hasText: leo }).click();
    await expect(mirjam.getByTestId('rp.title')).toHaveText(`Auswertung von ${leo}`);
    await expect(mirjam.getByTestId('rp.over')).toContainText('Leo Keller · 3./4. Klasse · Coach Lukas Meier');
    await mirjam.getByTestId('rp.epoch.2').click();
    await expect(mirjam.getByTestId('rp.row.title')).toHaveText(['Werken']);
    await expect(mirjam.getByTestId('rp.row.status')).toHaveText(['Geplant']);
    await shot('UJ-15.S17', 'Reports', mirjam);

    // Her mother reads who enrolled Leo; Nora herself has no switcher.
    expect(await noticeTexts(mirjam)).toContain('Lukas Meier hat Leo in «Werken» eingeschrieben.');
    for (const [path, title, child] of [
      ['/', 'week.title', 'week.child'],
      ['/plan/completions', 'cp.title', 'cp.child'],
      ['/plan/report', 'rp.title', 'rp.child'],
    ] as const) {
      await noraPage.goto(path);
      await expect(noraPage.getByTestId(title)).toBeVisible();
      await expect(noraPage.getByTestId(child)).toHaveCount(0);
    }
  });

  test('Leo’s level has feedback: no report for him, no word of a feedback, and no tabs in his week @UJ-15.S68 @phone', async ({
    server,
    mail,
    newPage,
    shot,
  }) => {
    let leoId = '';
    const w = await reportWorld(server, mail, newPage, {
      before: (world) =>
        withRpc(world.office, server, async (admin) => {
          await setUpLevels(admin);
          await setEvaluations(admin, EVALUATIONS);
          leoId = await idOf(admin, 'Leo Keller');
        }),
    });
    const mirjam = await signedIn(newPage, server, mail, seed.people.mirjam.email);
    await mirjam.goto(`/plan/report?student=${w.studentIds.nora}`);
    await expect(mirjam.getByTestId('rp.title')).toHaveText(`Auswertung von ${nora}`);
    await expect(tileOf(mirjam, 'completed').getByTestId('rp.tile.value')).toHaveText('19');
    // A guardian reads no target (UJ-02.S118).
    await expect(tileOf(mirjam, 'target')).toHaveCount(0);

    await mirjam.getByTestId('rp.child').filter({ hasText: leo }).click();
    await expect(mirjam.getByTestId('rp.none.title')).toHaveText('Für Leo gibt es keine Auswertung.');
    await expect(mirjam.getByTestId('rp.none.text')).toHaveText(
      'Auf der Stufe von Leo gibt es keine Abschlüsse und keine Epochenauswertung. Wie es Leo geht, besprecht ihr mit dem Coach.',
    );
    for (const gone of ['rp.tiles', 'rp.table', 'rp.tabs', 'rp.epochs']) {
      await expect(mirjam.getByTestId(gone)).toHaveCount(0);
    }
    expect(await mirjam.locator('main').innerText()).not.toContain('Rückmeldung');
    await shot('UJ-15.S68', 'Reports', mirjam);

    // In his week *Abschlüsse* and *Auswertung* are gone; for Nora they are there.
    await mirjam.getByTestId('rp.none.week').click();
    await expect(mirjam.getByTestId('week.title')).toHaveText(`Woche von ${leo}`);
    await expect(mirjam.getByTestId('week.tab.reflections')).toBeVisible();
    await expect(mirjam.getByTestId('week.tab.completions')).toHaveCount(0);
    await expect(mirjam.getByTestId('week.tab.report')).toHaveCount(0);
    await shot('UJ-15.S68', 'MyWeek', mirjam);
    await mirjam.getByTestId('week.child').filter({ hasText: nora }).click();
    await expect(mirjam.getByTestId('week.tab.completions')).toBeVisible();
    await expect(mirjam.getByTestId('week.tab.report')).toBeVisible();
    // A teacher reads that there is no report for him, by his name, and goes back to him.
    await w.lukas.goto(`/reports/${leoId}`);
    await expect(w.lukas.getByTestId('rp.title')).toHaveText(`Auswertung von ${leo}`);
    await expect(w.lukas.getByTestId('rp.none.title')).toHaveText('Für Leo Keller gibt es keine Auswertung.');
    await expect(w.lukas.getByTestId('rp.none.text')).toContainText('die Lehrpersonen schreiben Rückmeldungen');
    await shot('UJ-15.S68', 'Reports', w.lukas);
    await w.lukas.getByTestId('rp.back').click();
    await expect(w.lukas).toHaveURL(new RegExp(`/student/${leoId}$`));
    for (const page of [mirjam, w.lukas]) {
      expect(await readReport(page, server, leoId, w.world.epoch)).toBe(`${FAILED_PRECONDITION}:feedback_level`);
    }
    // Nora reads her own; the evaluation of another level does not touch it.
    expect(await readReport(await noraNow(newPage, server, mail), server, '', w.world.epoch)).toBeUndefined();
  });

  test('Lina’s father is informed only: her week without actions, no completions, no report, and no notice of her enrolment @UJ-15.E6', async ({
    server,
    mail,
    newPage,
    shot,
  }) => {
    const {
      linaId,
      singen,
      anna: annaPage,
      daniel: danielPage,
    } = await makeInformedOnly(server, mail, newPage, { enrolled: false });
    const before = (await mail.to(daniel.email!)).length;

    // Her coach enrols Lina: her mother is told, her father is not.
    const miriam = await signedIn(newPage, server, mail, MIRIAM);
    await withRpc(miriam, server, (rpc) => enrolFor(rpc, linaId, singen));
    await server.quiesce();
    expect(await noticeTexts(annaPage)).toEqual([`Miriam Hofer hat ${lina.firstName} in «Singen» eingeschrieben.`]);
    await danielPage.goto('/notifications');
    await expect(danielPage.getByTestId('notifications.empty')).toBeVisible();
    expect(await mail.to(daniel.email!)).toHaveLength(before);

    // He reads her timetable, without the tabs and without a way to change it.
    await danielPage.goto('/');
    await expect(danielPage.getByTestId('week.title')).toHaveText(`Woche von ${lina.firstName}`);
    await showEpoch2(danielPage);
    await expect(weekCell(danielPage, 2, 1).getByTestId('week.cell.title')).toHaveText('Singen');
    for (const gone of ['week.tabs', 'week.tab.completions', 'week.tab.report', 'week.goal']) {
      await expect(danielPage.getByTestId(gone)).toHaveCount(0);
    }
    await shot('UJ-15.E6', 'MyWeek', danielPage);
    const refused = `${PERMISSION_DENIED}:student`;
    const enrol = await answerOf(danielPage, server, (rpc) =>
      firstValueFrom(
        rpc.transport.request(plans, plans.methods.enrol, {
          idempotencyKey: crypto.randomUUID(),
          studentId: linaId,
          offeringId: singen,
          replaceEnrolmentId: '',
          studentNote: '',
          alternativeOfferingId: '',
          trial: false,
        }),
      ),
    );
    expect(enrol).toBe(refused);
    const sheets = await answerOf(danielPage, server, (rpc) =>
      firstValueFrom(
        rpc.transport.request(completions, completions.methods.getMyCompletions, { studentId: linaId, epochId: '' }),
      ),
    );
    expect(sheets).toBe(refused);
    expect(await readReport(danielPage, server, linaId)).toBe(refused);
    expect(await readReport(annaPage, server, linaId)).toBeUndefined();
  });
});
