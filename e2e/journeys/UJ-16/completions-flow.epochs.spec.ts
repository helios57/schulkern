import { GoalLevel } from '../../../frontend/src/gen/schulkern/epochs/v1/completions';
import { expect, test } from '../../fixtures';
import { NORA, coachWorld } from '../../fixtures/coach';
import {
  ATTENDED,
  OPEN,
  DONE,
  NOT_DONE,
  chooseStatus,
  closingWeek,
  enrolmentOf,
  enter,
  entry,
  record,
} from '../../fixtures/completions';
import { holzWorld } from '../../fixtures/exports';
import { signIn, signInByLink } from '../../fixtures/login';
import { goalsAndPass } from '../../fixtures/sheet';
import { seed } from '../../fixtures/seed';
import { noticeList } from '../../fixtures/unlock';
import { PETRA, noticeCount } from '../../fixtures/weekplans';

// UJ-16.S11, S12: recording the completions of an offering from the to-do on the start page, and *Nicht abgeschlossen* with percents
// and a comment (slices 2F.1 and 2F.2, feature epochs, boards TeacherWeek and TeacherModule; REQ-CUST-ACAD-018). UJ-16.E12 (slice 2F.6,
// boards ModuleEdit, TeacherModule and SelfReflection): a module's goals edited after a sheet was saved change that sheet no more.

const MIRIAM = seed.roster.staff.find((s) => s.name === 'Miriam Hofer')!;

test.describe('UJ-16 completions of an offering', () => {
  test('the to-do Abschlüsse eintragen leads to the tab: 9 of 11 saved, two stay open and the to-do counts down @UJ-16.S11 @phone', async ({
    server,
    mail,
    page,
    newPage,
    shot,
  }) => {
    const w = await holzWorld(server, page, newPage, 11);
    await server.clock.set('2026-12-15T09:00:00+01:00');
    await server.quiesce();
    const miriam = await newPage();
    await signIn(miriam, server, mail, MIRIAM.email);
    const before = await noticeList(miriam);

    // The start page names the offering with its 11 open participants.
    await w.lukas.goto('/');
    const todo = w.lukas.getByTestId('week.todo.completions');
    await expect(todo.getByTestId('week.todo.title')).toHaveText('Abschlüsse eintragen');
    await expect(todo.getByTestId('week.todo.sub')).toHaveText('Holzwerkstatt II: 11 offen');
    await shot('UJ-16.S11', 'TeacherWeek', w.lukas);
    await todo.click();
    const rows = w.lukas.getByTestId('cmp.row');
    await expect(rows).toHaveCount(11);

    // The choice offers the six statuses. Seven Abgeschlossen, one Besucht, one Nicht abgeschlossen with a comment; the last two stay
    // open. Each value is saved as it is entered: the row says *Gespeichert*, and there is no save button.
    await expect(rows.nth(0).getByTestId('cmp.select').locator('option')).toHaveText([
      'Status wählen',
      'Abgeschlossen',
      'Abgeschlossen mit Upgrade',
      'Nicht abgeschlossen',
      'Besucht',
      'LK oder Produkt fehlt',
      'Bitte abmelden',
    ]);
    await expect(w.lukas.getByTestId('cmp.save')).toHaveCount(0);
    for (let i = 0; i < 7; i++) {
      await chooseStatus(rows.nth(i), DONE);
      await expect(rows.nth(i).getByTestId('cmp.row.saved')).toBeVisible();
    }
    await chooseStatus(rows.nth(7), ATTENDED);
    await chooseStatus(rows.nth(8), NOT_DONE);
    await rows.nth(8).getByTestId('cmp.sheet').click();
    await enter(rows.nth(8).getByTestId('cmp.comment'), 'Drei Aufträge fehlen.');
    await expect(rows.nth(8).getByTestId('cmp.row.saved')).toBeVisible();
    await shot('UJ-16.S11', 'TeacherModule', w.lukas);
    await expect(w.lukas.getByTestId('cmp.progress')).toHaveText('9 von 11 eingetragen');
    await expect(w.lukas.getByTestId('cmp.state').filter({ hasText: 'Offen' })).toHaveCount(2);
    await expect(rows.nth(7).getByTestId('cmp.state')).toHaveText('Besucht');
    await expect(rows.nth(8).getByTestId('cmp.state')).toHaveText('Nicht abgeschlossen');
    // Two entries were wrong: she takes them back, and the rows are open again. A sheet that holds more than the status asks first.
    await chooseStatus(rows.nth(7), OPEN);
    await expect(rows.nth(7).getByTestId('cmp.state')).toHaveText('Offen');
    await chooseStatus(rows.nth(8), OPEN);
    await expect(rows.nth(8).getByTestId('cmp.clear')).toBeVisible();
    await expect(rows.nth(8).getByTestId('cmp.state')).toHaveText('Nicht abgeschlossen');
    await rows.nth(8).getByTestId('cmp.clear.yes').click();
    await expect(rows.nth(8).getByTestId('cmp.state')).toHaveText('Offen');
    await expect(w.lukas.getByTestId('cmp.progress')).toHaveText('7 von 11 eingetragen');
    await w.lukas.reload();
    await expect(w.lukas.getByTestId('cmp.progress')).toHaveText('7 von 11 eingetragen');
    await chooseStatus(rows.nth(7), ATTENDED);
    await expect(rows.nth(7).getByTestId('cmp.state')).toHaveText('Besucht');
    await chooseStatus(rows.nth(8), NOT_DONE);
    await expect(w.lukas.getByTestId('cmp.progress')).toHaveText('9 von 11 eingetragen');
    // No single entry sends a notice of its own. Miriam Hofer coaches children who attend only this offering, so their entry completes
    // their epoch and she gets the one notice of the epoch for each (UJ-15.S46).
    await server.quiesce();
    expect((await noticeList(miriam)).filter((t) => t !== 'Die Abschlüsse der Epoche 2 sind eingetragen.')).toEqual(
      before,
    );

    // The to-do counts down to the two that are open, and is gone when all are recorded.
    await w.lukas.goto('/');
    await expect(w.lukas.getByTestId('week.todo.completions').getByTestId('week.todo.sub')).toHaveText(
      'Holzwerkstatt II: 2 offen',
    );
    await w.lukas.getByTestId('week.todo.completions').click();
    const open = rows.filter({ has: w.lukas.getByTestId('cmp.state').filter({ hasText: 'Offen' }) });
    await expect(open).toHaveCount(2);
    for (const i of [1, 0]) await chooseStatus(open.nth(i), DONE);
    await expect(w.lukas.getByTestId('cmp.progress')).toHaveText('11 von 11 eingetragen');
    await w.lukas.goto('/');
    await expect(w.lukas.getByTestId('week.todos')).toBeVisible();
    await expect(w.lukas.getByTestId('week.todo.completions')).toHaveCount(0);
  });

  test('Nicht abgeschlossen with 45 % tests, 60 % assignments and a comment: the sheet keeps them and nobody is told @UJ-16.S12', async ({
    server,
    mail,
    newPage,
    shot,
  }) => {
    const w = await coachWorld(server, mail, newPage, { mirjam: true });
    const petra = await newPage();
    await signIn(petra, server, mail, PETRA.email);
    const before = {
      nora: await noticeCount(w.nora, server),
      mirjam: await noticeCount(w.mirjam!, server),
      lukas: await noticeCount(w.lukas, server),
      petra: await noticeCount(petra, server),
    };

    await petra.goto(`/modules/offering/${w.world.offerings['recht']}?tab=completion`);
    const row = petra.getByTestId('cmp.row').filter({ hasText: NORA.name });
    await chooseStatus(row, NOT_DONE);
    await row.getByTestId('cmp.sheet').click();
    await enter(row.getByTestId('cmp.tests'), '45');
    await enter(row.getByTestId('cmp.tasks'), '60');
    await enter(row.getByTestId('cmp.comment'), 'Drei Aufträge fehlen.');
    await shot('UJ-16.S12', 'TeacherModule', petra);
    await expect(row.getByTestId('cmp.state')).toHaveText('Nicht abgeschlossen');
    await expect(row.getByTestId('cmp.row.saved')).toBeVisible();
    await petra.reload();
    const saved = petra.getByTestId('cmp.row').filter({ hasText: NORA.name });
    await saved.getByTestId('cmp.sheet').click();
    await expect(saved.getByTestId('cmp.tests')).toHaveValue('45');
    await expect(saved.getByTestId('cmp.tasks')).toHaveValue('60');
    await expect(saved.getByTestId('cmp.comment')).toHaveValue('Drei Aufträge fehlen.');

    // Nobody is told for the entry: not Nora, her mother, her coach nor Petra.
    await server.quiesce();
    expect(await noticeCount(w.nora, server)).toBe(before.nora);
    expect(await noticeCount(w.mirjam!, server)).toBe(before.mirjam);
    expect(await noticeCount(w.lukas, server)).toBe(before.lukas);
    expect(await noticeCount(petra, server)).toBe(before.petra);
  });

  test('Lukas rewords the second goal of Holzwerkstatt II and deletes the third: Nora’s saved sheet keeps the three goals with their ratings, Jonas’ open sheet shows the new ones @UJ-16.E12', async ({
    server,
    mail,
    newPage,
    shot,
  }) => {
    const GOALS = [
      'Ich kann eine Holzverbindung herstellen.',
      'Ich kann genau messen und anreissen.',
      'Ich kann sicher sägen und feilen.',
    ];
    const REWORDED = 'Ich kann mit einer Schablone anreissen.';
    const w = await coachWorld(server, mail, newPage);
    const offering = w.world.offerings['holz']!;
    await goalsAndPass(server, w.office, offering, 'Holzwerkstatt II', GOALS, 60);
    await closingWeek(server, w.office);
    // Nora's sheet is saved with all three goals rated.
    await record(w.office, server, offering, [
      entry(w.studentIds.nora, DONE, {
        goalLevels: [GoalLevel.GOAL_LEVEL_VERY_GOOD, GoalLevel.GOAL_LEVEL_GOOD, GoalLevel.GOAL_LEVEL_PRACTISING],
      }),
    ]);

    // Lukas rewords the second goal and deletes the third in the module.
    await w.lukas.getByTestId('shell.nav.modules').click();
    await w.lukas
      .getByTestId('modules.card')
      .filter({ has: w.lukas.getByTestId('modules.card.title').getByText('Holzwerkstatt II', { exact: true }) })
      .getByTestId('modules.card.edit')
      .click();
    await w.lukas.getByTestId('moduleEdit.about').click();
    await w.lukas.getByTestId('moduleEdit.goal.text').nth(1).fill(REWORDED);
    await w.lukas.getByTestId('moduleEdit.goal.remove').nth(2).click();
    await expect(w.lukas.getByTestId('moduleEdit.goal.text')).toHaveCount(2);
    await shot('UJ-16.E12', 'ModuleEdit', w.lukas);
    await w.lukas.getByTestId('moduleEdit.save').click();
    await expect(w.lukas.getByTestId('moduleEdit.status')).toHaveText('Gespeichert.');

    // Nora's saved sheet: the three goals as they were rated. Jonas' sheet, not yet recorded: the two goals of the module now.
    const sheet = async (name: string) => {
      await w.lukas.goto(`/modules/offering/${offering}?tab=completion`);
      const row = w.lukas
        .getByTestId('cmp.row')
        .filter({ has: w.lukas.getByTestId('cmp.name').getByText(name, { exact: true }) });
      await row.getByTestId('cmp.sheet').click();
      return row;
    };
    const nora = await sheet(NORA.name);
    await expect(nora.getByTestId('cmp.goal.text')).toHaveText(GOALS);
    const pressed = (i: number, l: GoalLevel) => nora.getByTestId('cmp.goal').nth(i).getByTestId(`cmp.level.${l}`);
    await expect(pressed(0, GoalLevel.GOAL_LEVEL_VERY_GOOD)).toHaveAttribute('aria-pressed', 'true');
    await expect(pressed(1, GoalLevel.GOAL_LEVEL_GOOD)).toHaveAttribute('aria-pressed', 'true');
    await expect(pressed(2, GoalLevel.GOAL_LEVEL_PRACTISING)).toHaveAttribute('aria-pressed', 'true');
    await shot('UJ-16.E12', 'TeacherModule', w.lukas);
    const jonas = await sheet('Jonas Flury');
    await expect(jonas.getByTestId('cmp.goal.text')).toHaveText([GOALS[0]!, REWORDED]);

    // Nora's own page shows the same three goals with the teacher's ratings.
    await server.quiesce();
    const nora2 = await newPage();
    await signInByLink(nora2, server, mail, seed.people.nora.email);
    const enrolment = await enrolmentOf(nora2, server, 'Holzwerkstatt II');
    await nora2.goto(`/plan/reflection/${enrolment}`);
    await expect(nora2.getByTestId('rf.goal.text')).toHaveText(GOALS.map((t, i) => `${i + 1}. ${t}`));
    await expect(nora2.getByTestId('rf.goal.teacher')).toHaveText(['sehr gut', 'gut', 'noch am Üben']);
    await nora2.goto('/plan/completions');
    await expect(nora2.getByTestId('cp.title')).toBeVisible();
    await shot('UJ-16.E12', 'Completions', nora2);
  });
});
