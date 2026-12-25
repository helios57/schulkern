import { firstValueFrom } from 'rxjs';
import { ModuleKind } from '../../../frontend/src/gen/schulkern/epochs/v1/modules';
import { CompletionServiceDefinition } from '../../../frontend/src/gen/schulkern/epochs/v1/completions';
import { expect, test } from '../../fixtures';
import { DONE, entry } from '../../fixtures/completions';
import {
  FAILED_PRECONDITION,
  FIRST_REMINDER,
  JULIA,
  KATRIN,
  MIRIAM,
  PERMISSION_DENIED,
  RUTH,
  RYSER,
  THEATER,
  TIM,
  answerOf,
  onTheDay,
  readFeedback,
  readStudentFeedback,
  saveFeedback,
  signedIn,
  theaterWorld,
} from '../../fixtures/evaluation';
import { useSession } from '../../fixtures/login';
import { noticeList } from '../../fixtures/unlock';
import { createModule, offer } from '../../fixtures/warnings';
import { enrolFor } from '../../fixtures/week';
import { PETRA } from '../../fixtures/weekplans';

// UJ-16.S53, E42, E43 (slice 2F.12, feature epochs, boards TeacherModule, CoachPlans and Notifications; REQ-CUST-ACAD-051): with the levels
// and evaluations of UJ-17.S89 Ruth Ammann writes a feedback for her *Theater Mittelstufe*: a general part and sentences per child.

const GENERAL = 'Wir haben ein kurzes Stück geprobt und vor den Eltern aufgeführt.';
const JULIAS = 'Julia hat sich getraut, eine Hauptrolle zu übernehmen. Sie hat ihren Text sicher gelernt.';
const CLOSING = '2026-12-15T09:00:00+01:00';

test.describe('UJ-16 the feedback of an offering', () => {
  test('Ruth Ammann writes the general part and Julia’s sentences: Daniel Ryser and Lukas read them live, nobody is told, Julia has no Abschlüsse, and Ruth is reminded of the two missing ones @UJ-16.S53 @phone', async ({
    server,
    mail,
    page,
    newPage,
    shot,
  }) => {
    const w = await theaterWorld(server, page);
    const julia = w.ids.get(JULIA.name)!;
    await onTheDay(server, CLOSING);
    const [ruth, ryser, katrin] = await Promise.all([
      signedIn(newPage, server, mail, RUTH),
      signedIn(newPage, server, mail, RYSER),
      signedIn(newPage, server, mail, KATRIN.email),
    ]);
    const before = { ryser: await noticeList(ryser), katrin: await noticeList(katrin) };
    await ryser.goto(`/coachees?student=${julia}&epoch=${w.epoch}`);
    await expect(ryser.getByTestId('coach.detail.notes')).toBeVisible();
    await expect(ryser.getByTestId('coach.done')).toHaveCount(0);

    await ruth.goto(`/modules/offering/${w.offering}`);
    await ruth.getByTestId('tm.tab.feedback').click();
    await expect(ruth.getByTestId('tm.tab.completion')).toHaveCount(0);
    await expect(ruth.getByTestId('fb.progress')).toHaveText('0 von 3 Rückmeldungen geschrieben');
    await expect(ruth.getByTestId('cmp.select')).toHaveCount(0);
    await ruth.getByTestId('fb.general.text').fill(GENERAL);
    await expect(ruth.getByTestId('fb.general.status')).toHaveText('Gespeichert');
    const row = ruth.getByTestId('fb.row').filter({ hasText: JULIA.name });
    await row.getByTestId('fb.row.text').fill(JULIAS);
    await expect(row.getByTestId('fb.row.status')).toHaveText('Gespeichert');
    await expect(ruth.getByTestId('fb.progress')).toHaveText('1 von 3 Rückmeldungen geschrieben');
    await shot('UJ-16.S53', 'TeacherModule', ruth);

    // Live and read-only in the coach's plan of Julia, and for a teacher who is not her coach.
    const lukas = await newPage();
    await useSession(lukas, 'lukas');
    await lukas.goto(`/coachees?student=${julia}&epoch=${w.epoch}`);
    for (const reader of [ryser, lukas]) {
      const card = reader.getByTestId('coach.feedback');
      await expect(card.getByTestId('coach.feedback.title')).toHaveText(`${THEATER} · Ruth Ammann`);
      await expect(card.getByTestId('coach.feedback.general')).toHaveText(GENERAL);
      await expect(card.getByTestId('coach.feedback.text')).toHaveText(JULIAS);
      await expect(card.locator('input, textarea')).toHaveCount(0);
    }
    await shot('UJ-16.S53', 'CoachPlans', ryser);

    // Nobody is told, and Julia's mother finds no *Abschlüsse* in the menu of her week.
    await server.quiesce();
    expect(await noticeList(ryser)).toEqual(before.ryser);
    expect(await noticeList(katrin)).toEqual(before.katrin);
    await katrin.goto('/');
    await expect(katrin.getByTestId('week.tab.reflections')).toBeVisible();
    await expect(katrin.getByTestId('week.tab.completions')).toHaveCount(0);

    await onTheDay(server, FIRST_REMINDER);
    const later = await signedIn(newPage, server, mail, RUTH);
    expect((await noticeList(later)).filter((t) => t.includes('offen:'))).toEqual([
      `2 Rückmeldungen offen: ${THEATER} (Epoche 2)`,
    ]);
    await shot('UJ-16.S53', 'Notifications', later);
    await later.getByTestId('notifications.entry').filter({ hasText: 'Rückmeldungen offen' }).click();
    await later.getByTestId('notice.go').click();
    await expect(later.getByTestId('fb.panel')).toBeVisible();
  });

  test('the mother, Tim and the secretary may not read it, Petra Lang reads but does not write, and Julia gets no completion @UJ-16.E42', async ({
    server,
    mail,
    page,
    newPage,
    shot,
  }) => {
    const w = await theaterWorld(server, page);
    const julia = w.ids.get(JULIA.name)!;
    await onTheDay(server, CLOSING);
    const [ruth, petra, katrin, tim] = await Promise.all([
      signedIn(newPage, server, mail, RUTH),
      signedIn(newPage, server, mail, PETRA.email),
      signedIn(newPage, server, mail, KATRIN.email),
      signedIn(newPage, server, mail, TIM.email),
    ]);
    const andrea = await newPage();
    await useSession(andrea, 'andrea');
    expect(await saveFeedback(ruth, server, w.offering, GENERAL, [{ studentId: julia, text: JULIAS }])).toBeUndefined();
    for (const other of [katrin, tim, andrea]) {
      expect(await readFeedback(other, server, w.offering)).toContain(`${PERMISSION_DENIED}:`);
      expect(await readStudentFeedback(other, server, julia, w.epoch)).toContain(`${PERMISSION_DENIED}:`);
    }
    expect(await saveFeedback(petra, server, w.offering, 'Anders.')).toBe(`${PERMISSION_DENIED}:offering`);
    await petra.goto(`/modules/offering/${w.offering}?tab=feedback`);
    await expect(petra.getByTestId('fb.general.read')).toHaveText(GENERAL);
    await expect(petra.getByTestId('fb.panel').locator('textarea')).toHaveCount(0);
    await shot('UJ-16.E42', 'TeacherModule', petra);
    const svc = CompletionServiceDefinition;
    expect(
      await answerOf(ruth, server, (rpc) =>
        firstValueFrom(
          rpc.transport.request(svc, svc.methods.recordCompletions, {
            idempotencyKey: crypto.randomUUID(),
            offeringId: w.offering,
            entries: [entry(julia, DONE)],
          }),
        ),
      ),
    ).toBe(`${FAILED_PRECONDITION}:feedback_level`);
  });

  test('Ben’s Waldmorgen has the same form, his coach reads it; 1001 and 401 characters are refused next to the fields @UJ-16.E43', async ({
    server,
    mail,
    page,
    newPage,
    shot,
  }) => {
    let wald = '';
    let ben = '';
    const w = await theaterWorld(server, page, async (admin, t) => {
      const made = await createModule(admin, 'Waldmorgen', '', ModuleKind.MODULE_KIND_GUIDED, 10);
      wald = await offer(admin, made, 'Ruth Ammann', { epochId: t.epoch, weekday: 1, firstWindow: 1, lastWindow: 1 });
      ben = t.ids.get('Ben Aeschlimann')!;
      await enrolFor(admin, ben, wald);
    });
    await onTheDay(server, CLOSING);
    const [ruth, miriam] = await Promise.all([
      signedIn(newPage, server, mail, RUTH),
      signedIn(newPage, server, mail, MIRIAM),
    ]);
    await ruth.goto(`/modules/offering/${wald}?tab=feedback`);
    const general = ruth.getByTestId('fb.general.text');
    const row = ruth.getByTestId('fb.row');
    await general.fill('Wir waren jede Woche im Wald.');
    await expect(ruth.getByTestId('fb.general.status')).toHaveText('Gespeichert');
    await row.getByTestId('fb.row.text').fill('Ben kennt fünf Bäume. Er hilft den Kleinen.');
    await expect(row.getByTestId('fb.row.status')).toHaveText('Gespeichert');
    await general.fill('a'.repeat(1001));
    await row.getByTestId('fb.row.text').fill('b'.repeat(401));
    await expect(ruth.getByText('Höchstens 1000 Zeichen.', { exact: true })).toHaveCount(1);
    await expect(ruth.getByText('Höchstens 400 Zeichen.', { exact: true })).toHaveCount(1);
    await expect(ruth.getByTestId('fb.summary')).toHaveCount(0);
    await shot('UJ-16.E43', 'TeacherModule', ruth);

    await miriam.goto(`/coachees?student=${ben}&epoch=${w.epoch}`);
    await expect(miriam.getByTestId('coach.feedback.general')).toHaveText('Wir waren jede Woche im Wald.');
    await expect(miriam.getByTestId('coach.feedback.text')).toHaveText('Ben kennt fünf Bäume. Er hilft den Kleinen.');
    await shot('UJ-16.E43', 'CoachPlans', miriam);
  });

  test('Ruth Ammann and the school admin write the general part at once: nothing is overwritten, Ruth sees the saved text below hers and keeps her own @UJ-16.E60', async ({
    server,
    mail,
    page: karin,
    newPage,
    shot,
  }) => {
    const w = await theaterWorld(server, karin);
    await onTheDay(server, CLOSING);
    const ruth = await signedIn(newPage, server, mail, RUTH);
    const admin = await newPage();
    await useSession(admin, 'karin');
    for (const p of [ruth, admin]) {
      await p.goto(`/modules/offering/${w.offering}?tab=feedback`);
      await expect(p.getByTestId('fb.general.text')).toBeVisible();
    }
    // Ruth's text is too long and therefore not saved when the school admin saves another one.
    await ruth.getByTestId('fb.general.text').fill('a'.repeat(1001));
    await expect(ruth.getByText('Höchstens 1000 Zeichen.', { exact: true })).toHaveCount(1);
    await admin.getByTestId('fb.general.text').fill('Ein Stück über den Winter.');
    await expect(admin.getByTestId('fb.general.status')).toHaveText('Gespeichert');
    await ruth.getByTestId('fb.general.text').fill(GENERAL);
    const conflict = ruth.getByTestId('fb.general').getByTestId('draft.conflict');
    await expect(conflict).toContainText('Inzwischen hat jemand anders diesen Text geändert.');
    await expect(conflict.getByTestId('draft.other')).toHaveText('Ein Stück über den Winter.');
    await expect(ruth.getByTestId('fb.general.text')).toHaveValue(GENERAL);
    await shot('UJ-16.E60', 'TeacherModule', ruth);
    await admin.reload();
    await expect(admin.getByTestId('fb.general.text')).toHaveValue('Ein Stück über den Winter.');

    await conflict.getByTestId('draft.keep').click();
    await expect(conflict).toHaveCount(0);
    await expect(ruth.getByTestId('fb.general.status')).toHaveText('Gespeichert');
    await expect(admin.getByTestId('fb.general.text')).toHaveValue(GENERAL);
  });
});
