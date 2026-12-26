import type { Page } from '@playwright/test';
import { expect, test } from '../../fixtures';
import { drawn } from '../../fixtures/completions';
import { noticeTexts } from '../../fixtures/decide';
import { signIn } from '../../fixtures/login';
import { NORA_PICKS, enrolAll } from '../../fixtures/planner';
import {
  LEVELS,
  SCALE,
  STATEMENTS,
  moduleRow,
  noraWorld,
  numbered,
  pick,
  reflectionsOf,
} from '../../fixtures/reflections';
import { seed } from '../../fixtures/seed';
import { epochIdOf } from '../../fixtures/warnings';

// UJ-15.S32 (slices 2F.4 and 2F.11, feature epochs, boards SelfReflection and CoachPlans; REQ-CUST-ACAD-024): Nora says how satisfied she
// is with her work in two modules and answers two of the school's 16 statements for a school week, an earlier empty week is filled in
// later; her coach sees the entries read-only and live in her plan under *Coachees* with "1 von 8 Wochen"; her mother reads them
// read-only; nobody gets a notice; after the epoch the week is read-only for her.

const WEEK = '2026-11-09';
const EARLIER = '2026-10-26';

test.describe('UJ-15 the weekly reflection', () => {
  test('Nora rates two modules and answers two statements, Lukas sees "1 von 8 Wochen" live, Mirjam reads, nobody is told, and after the epoch it is read-only @UJ-15.S32 @phone', async ({
    server,
    mail,
    newPage,
    shot,
  }) => {
    const w = await noraWorld(server, mail, newPage);
    await enrolAll(w.nora, server, [w.world.offerings['lernzeit']!]);
    await drawn(server, w.office);
    // The clock jumps by weeks: a person signs in again after each jump.
    const back = async (email: string) => {
      const page = await newPage();
      await signIn(page, server, mail, email);
      return page;
    };
    const noticesBefore = await noticeTexts(w.lukas);

    // Friday 2026-11-13: Lukas has Nora's plan open before she answers.
    await server.clock.set('2026-11-13T09:00:00+01:00');
    await server.quiesce();
    await w.lukas.goto(`/coachees?student=${w.studentIds.nora}&epoch=${await epochIdOf(w.office, server, 2)}`);
    await expect(w.lukas.getByTestId('coach.notes.weeks')).toHaveText('0 von 8 Wochen');

    let nora = await back(seed.people.nora.email);
    const week = nora.getByTestId('nt.week.card');

    // *Selbstreflexion* opens on the week that holds today: the eight weeks are listed, each *leer*.
    await nora.goto('/plan/reflections');
    await expect(nora.getByTestId('nt.title')).toHaveText('Selbstreflexion');
    await expect(nora.getByTestId('nt.week')).toHaveCount(8);
    await expect(nora.getByTestId('nt.week.state')).toHaveText(Array(8).fill('leer'));
    await expect(week).toContainText('09.–13.11.');
    await expect(nora.getByTestId('nt.status')).toHaveText('Jede Änderung wird sofort gespeichert.');

    // Part 1: her 13 modules and *Lernzeit* under *2. Epoche*, with subject, the four levels, the filled WS and the total.
    await expect(nora.getByTestId('rw.part1')).toContainText('Mit meiner Arbeit in diesem Modul bin ich …');
    await expect(nora.getByTestId('rw.epoch')).toHaveText('2. Epoche');
    await expect(nora.getByTestId('rw.module')).toHaveCount(NORA_PICKS.length + 1);
    const holz = moduleRow(week, nora, 'Holzwerkstatt II');
    await expect(holz.getByTestId('rw.module.subject')).toHaveText('Werken');
    await expect(holz.getByRole('button')).toHaveText(LEVELS);
    await expect(moduleRow(week, nora, 'Klassenrat').getByTestId('rw.module.subject')).toHaveText('ohne Fach');
    await expect(moduleRow(week, nora, 'Lernzeit').getByTestId('rw.module.ws')).toHaveText('–');
    await expect(nora.getByTestId('rw.module.withdrawn')).toHaveText(Array(NORA_PICKS.length + 1).fill('–'));
    await expect(nora.getByTestId('rw.total')).toHaveText('Module gewählt für total 19 Wochenstunden');

    // Part 2: the 16 statements of the school, each with its four answers.
    await expect(nora.getByTestId('rw.part2')).toContainText('Selbsteinschätzung zum Lernen');
    await expect(nora.getByTestId('rw.statement.text')).toHaveText(numbered(STATEMENTS));
    const statement = (page: Page, n: number) => page.getByTestId('rw.statement').nth(n - 1);
    await expect(statement(nora, 1).getByRole('button')).toHaveText(SCALE);

    // Every answer is saved as she picks it; the rest stays without an answer.
    await pick(holz, 'sehr zufrieden').click();
    await expect(nora.getByTestId('nt.status')).toHaveText('Gespeichert.');
    await pick(moduleRow(week, nora, 'Deutsch: Rechtschreibung'), 'wenig zufrieden').click();
    await pick(statement(nora, 1), 'Immer').click();
    await pick(statement(nora, 9), 'Meistens').click();
    // The same answer clicked again takes it back.
    await pick(statement(nora, 2), 'Nie').click();
    await expect(pick(statement(nora, 2), 'Nie')).toHaveAttribute('aria-pressed', 'true');
    await pick(statement(nora, 2), 'Nie').click();
    await expect(pick(statement(nora, 2), 'Nie')).toHaveAttribute('aria-pressed', 'false');
    await expect(nora.locator(`[data-e2e="nt.week"][data-week="${WEEK}"] [data-e2e="nt.week.state"]`)).toHaveText(
      'ausgefüllt',
    );
    await expect(week.locator('[aria-pressed="true"]')).toHaveCount(4);
    await expect(pick(statement(nora, 9), 'Meistens')).toHaveAttribute('aria-pressed', 'true');
    await expect(nora.getByTestId('nt.status')).toHaveText('Gespeichert.');
    await shot('UJ-15.S32', 'SelfReflection', nora);

    // Lukas sees it live, without a reload, read-only, in her plan: "1 von 8 Wochen".
    await expect(w.lukas.getByTestId('coach.notes.weeks')).toHaveText('1 von 8 Wochen');
    await w.lukas.getByTestId('coach.notes.details').locator('summary').click();
    const read = w.lukas.getByTestId('coach.notes.week');
    await expect(moduleRow(read, w.lukas, 'Holzwerkstatt II').getByTestId('rw.level.shown')).toHaveText(
      'sehr zufrieden',
    );
    await expect(moduleRow(read, w.lukas, 'Deutsch: Rechtschreibung').getByTestId('rw.level.shown')).toHaveText(
      'wenig zufrieden',
    );
    await expect(read.getByTestId('rw.answer.shown').nth(8)).toHaveText('Meistens');
    await expect(read.getByTestId('rw.answer.shown').nth(1)).toHaveText('Keine Antwort.');
    await expect(w.lukas.getByTestId('coach.detail.notes').locator('textarea, input, button')).toHaveCount(0);
    await shot('UJ-15.S32', 'CoachPlans', w.lukas);

    // An earlier empty week can still be filled in.
    await nora.locator(`[data-e2e="nt.week"][data-week="${EARLIER}"]`).click();
    await expect(week).toContainText('26.–30.10.');
    await expect(week.locator('[aria-pressed="true"]')).toHaveCount(0);
    await pick(statement(nora, 10), 'Selten').click();
    await expect(w.lukas.getByTestId('coach.notes.weeks')).toHaveText('2 von 8 Wochen');

    // Her mother reads the week read-only, the school admin too.
    const mirjam = await back(seed.people.mirjam.email);
    await mirjam.goto(`/plan/reflections?student=${w.studentIds.nora}`);
    await expect(mirjam.getByTestId('nt.status')).toHaveText('Nur lesen.');
    await expect(mirjam.getByTestId('rw.answer.shown').nth(0)).toHaveText('Immer');
    await expect(mirjam.getByTestId('nt.week.card').getByRole('button')).toHaveCount(0);
    const seen = await reflectionsOf(w.office, server, w.studentIds.nora);
    expect(seen.canEdit).toBe(false);
    expect(seen.weeks[2]!.statements.slice(0, 9)).toEqual([1, 0, 0, 0, 0, 0, 0, 0, 2]);

    // Nobody was told of the entries: Lukas's list is what it was.
    await server.quiesce();
    expect(await noticeTexts(w.lukas)).toEqual(noticesBefore);

    // Monday 2027-01-04: Epoch 3 runs; Epoch 2 shows the week and it is read-only for her.
    await server.clock.set('2027-01-04T09:00:00+01:00');
    await server.quiesce();
    nora = await back(seed.people.nora.email);
    await nora.goto('/plan/reflections');
    await nora.getByTestId('nt.epoch.2').click();
    await expect(nora.getByTestId('nt.chip')).toHaveText('Die Epoche ist zu Ende');
    await expect(nora.getByTestId('nt.status')).toHaveText('Die Epoche ist zu Ende: nur lesen.');
    await nora.locator(`[data-e2e="nt.week"][data-week="${WEEK}"]`).click();
    await expect(nora.getByTestId('rw.answer.shown').nth(8)).toHaveText('Meistens');
    await expect(nora.getByTestId('nt.week.card').getByRole('button')).toHaveCount(0);

    // The end of the epoch brought the notices of its completions (UJ-16.S52, S55), and none of the reflection.
    const later = await noticeTexts(w.lukas);
    expect(later.slice(-noticesBefore.length)).toEqual(noticesBefore);
    expect(later.slice(0, -noticesBefore.length).filter((text) => !/Abschl[uü]ss/.test(text))).toEqual([]);
  });
});
