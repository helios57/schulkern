import { ModuleKind } from '../../../frontend/src/gen/schulkern/epochs/v1/modules';
import { expect, test } from '../../fixtures';
import { withRpc } from '../../fixtures/catalog';
import {
  FAILED_PRECONDITION,
  JULIA,
  KATRIN,
  PERMISSION_DENIED,
  RUTH,
  RYSER,
  THEATER,
  onTheDay,
  saveFeedback,
  saveSummary,
  schoolYearOf,
  signedIn,
  theaterWorld,
  type TheaterWorld,
} from '../../fixtures/evaluation';
import type { Server } from '../../fixtures/harness';
import { useSession } from '../../fixtures/login';
import type { Mail } from '../../fixtures/mail';
import { noticeList } from '../../fixtures/unlock';
import { createModule, epochOf, offer } from '../../fixtures/warnings';
import { enrolFor } from '../../fixtures/week';
import { PETRA } from '../../fixtures/weekplans';
import type { Page } from '@playwright/test';

// UJ-16.S54, E44 (slice 2F.13, feature epochs, boards TeacherModule, CoachPlans and Notifications; REQ-CUST-ACAD-052): in the school
// year's last epoch Ruth Ammann summarises her feedback for Julia Widmer, and Julia's coach Daniel Ryser adapts the text.

const IN_2 = 'Julia hat sich getraut, eine Hauptrolle zu übernehmen.';
const IN_4 = 'Julia hat eine zweite Rolle übernommen.';
const TEXT = 'Julia hat im Theater viel Mut gezeigt und ihre Rollen sicher gespielt.';
const CHANGED = TEXT.replace('viel Mut', 'grossen Mut');
const LAST_EPOCH = '2027-06-28T09:00:00+02:00';

interface YearWorld extends TheaterWorld {
  /** Ruth Ammann's offering of the module in Epoch 4 and her *Waldmorgen* with Ben Aeschlimann in Epoch 2. */
  fourth: string;
  waldModule: string;
  year: string;
}

/** Julia attends the module in Epochs 2 and 4, and Ruth Ammann wrote a feedback for her in both. */
async function yearWorld(server: Server, office: Page, mail: Mail, newPage: () => Promise<Page>): Promise<YearWorld> {
  let fourth = '';
  let waldModule = '';
  let year = '';
  const w = await theaterWorld(server, office, async (admin, t) => {
    const epoch4 = (await epochOf(admin, 4)).id;
    fourth = await offer(admin, t.module, 'Ruth Ammann', {
      epochId: epoch4,
      weekday: 4,
      firstWindow: 4,
      lastWindow: 5,
    });
    waldModule = await createModule(admin, 'Waldmorgen', '', ModuleKind.MODULE_KIND_GUIDED, 10);
    const wald = await offer(admin, waldModule, 'Ruth Ammann', {
      epochId: t.epoch,
      weekday: 1,
      firstWindow: 1,
      lastWindow: 1,
    });
    await enrolFor(admin, t.ids.get('Ben Aeschlimann')!, wald);
    year = await schoolYearOf(admin);
  });
  // The window of Epoch 4 is open in February; the school admin enrols Julia then.
  await onTheDay(server, '2027-02-01T09:00:00+01:00');
  const admin = await newPage();
  await useSession(admin, 'karin');
  await withRpc(admin, server, (rpc) => enrolFor(rpc, w.ids.get(JULIA.name)!, fourth));
  await onTheDay(server, '2027-04-20T09:00:00+02:00');
  const ruth = await signedIn(newPage, server, mail, RUTH);
  const studentId = w.ids.get(JULIA.name)!;
  expect(await saveFeedback(ruth, server, w.offering, undefined, [{ studentId, text: IN_2 }])).toBeUndefined();
  expect(await saveFeedback(ruth, server, fourth, undefined, [{ studentId, text: IN_4 }])).toBeUndefined();
  await onTheDay(server, LAST_EPOCH);
  return { ...w, fourth, waldModule, year };
}

test.describe('UJ-16 the year summary of an offering', () => {
  test('Ruth Ammann writes it beside her two epoch feedbacks, Daniel Ryser adapts it in Coachees: she sees it live and gets one notice, Julia’s mother none @UJ-16.S54 @phone', async ({
    server,
    mail,
    page,
    newPage,
    shot,
  }) => {
    const w = await yearWorld(server, page, mail, newPage);
    const julia = w.ids.get(JULIA.name)!;
    const [ruth, ryser, katrin] = await Promise.all([
      signedIn(newPage, server, mail, RUTH),
      signedIn(newPage, server, mail, RYSER),
      signedIn(newPage, server, mail, KATRIN.email),
    ]);
    const mothers = await noticeList(katrin);
    await ruth.goto(`/modules/offering/${w.fourth}?tab=feedback`);
    await ruth.getByTestId('fb.row').filter({ hasText: JULIA.name }).getByTestId('fb.summary').click();
    await expect(ruth.getByTestId('ys.epoch')).toHaveText([
      new RegExp(`Epoche 2 · ${THEATER}\\s*${IN_2}`),
      new RegExp(`Epoche 4 · ${THEATER}\\s*${IN_4}`),
    ]);
    await ruth.getByTestId('ys.text').fill(TEXT);
    await expect(ruth.getByTestId('ys.status')).toHaveText('Gespeichert');
    await expect(ruth.getByTestId('ys.by')).toHaveText('geschrieben von Ruth Ammann');
    await shot('UJ-16.S54', 'TeacherModule', ruth);

    await ryser.goto(`/coachees?student=${julia}&epoch=${w.epoch}`);
    const card = ryser.getByTestId('coach.summary');
    await expect(card.getByTestId('coach.summary.title')).toHaveText(THEATER);
    await expect(card.getByTestId('coach.summary.text')).toHaveText(TEXT);
    await card.getByTestId('coach.summary.edit').click();
    await expect(card.getByTestId('coach.summary.tells')).toContainText('Ruth Ammann wird informiert');
    await card.getByTestId('coach.summary.input').fill(CHANGED);
    await shot('UJ-16.S54', 'CoachPlans', ryser);
    await card.getByTestId('coach.summary.save').click();
    await expect(card.getByTestId('coach.summary.text')).toHaveText(CHANGED);

    // Live in Ruth's open editor, and one notice for her.
    await expect(ruth.getByTestId('ys.text')).toHaveValue(CHANGED);
    await expect(ruth.getByTestId('ys.by')).toHaveText('geändert von Daniel Ryser');
    await server.quiesce();
    const told = `Daniel Ryser hat deine Jahreszusammenfassung für ${JULIA.name} (${THEATER}) geändert.`;
    expect((await noticeList(ruth)).filter((t) => t.includes('Jahreszusammenfassung'))).toEqual([told]);
    await shot('UJ-16.S54', 'Notifications', ruth);
    expect(await noticeList(katrin)).toEqual(mothers);
  });

  test('1001 characters stay unsaved, Ben has no summary, Petra Lang and the mother are refused, and after the school year it is read-only @UJ-16.E44', async ({
    server,
    mail,
    page,
    newPage,
    shot,
  }) => {
    const w = await yearWorld(server, page, mail, newPage);
    const julia = w.ids.get(JULIA.name)!;
    const [ruth, petra, katrin] = await Promise.all([
      signedIn(newPage, server, mail, RUTH),
      signedIn(newPage, server, mail, PETRA.email),
      signedIn(newPage, server, mail, KATRIN.email),
    ]);
    const summary = (page: Page, studentId: string, moduleId: string, text: string) =>
      saveSummary(page, server, { studentId, moduleId, academicYearId: w.year, text });
    expect(await summary(ruth, julia, w.module, TEXT)).toBeUndefined();
    await ruth.goto(`/modules/offering/${w.fourth}?tab=feedback`);
    await ruth.getByTestId('fb.row').filter({ hasText: JULIA.name }).getByTestId('fb.summary').click();
    await ruth.getByTestId('ys.text').fill('a'.repeat(1001));
    await expect(ruth.getByText('Höchstens 1000 Zeichen.', { exact: true })).toHaveCount(1);
    await shot('UJ-16.E44', 'TeacherModule', ruth);
    expect(await summary(ruth, w.ids.get('Ben Aeschlimann')!, w.waldModule, 'x')).toBe(
      `${FAILED_PRECONDITION}:no_year_summary`,
    );
    expect(await summary(petra, julia, w.module, 'x')).toBe(`${PERMISSION_DENIED}:summary`);
    expect(await summary(katrin, julia, w.module, 'x')).toContain(`${PERMISSION_DENIED}:`);

    // After the school year the text of the last day stays, read-only.
    await onTheDay(server, '2027-08-02T09:00:00+02:00');
    const later = await signedIn(newPage, server, mail, RUTH);
    await later.goto(`/modules/offering/${w.fourth}?tab=feedback`);
    await later.getByTestId('fb.row').filter({ hasText: JULIA.name }).getByTestId('fb.summary').click();
    await expect(later.getByTestId('ys.read')).toHaveText(TEXT);
    await expect(later.getByTestId('ys.text')).toHaveCount(0);
    await expect(later.getByTestId('ys.time')).toContainText('bis 02.07.2027');
    expect(await summary(later, julia, w.module, 'x')).toBe(`${FAILED_PRECONDITION}:summary_closed`);
  });
});
