import { expect, test } from '../../fixtures';
import { notices } from '../../fixtures/decide';
import { bytesOf, downloadOf, pdfLines, pdfPages } from '../../fixtures/exports';
import { signIn, useSession } from '../../fixtures/login';
import { noraAccepts } from '../../fixtures/planner';
import { seed } from '../../fixtures/seed';
import {
  AREAS,
  PICTURE,
  area,
  areaOf,
  asAdmin,
  formOf,
  levelsOn,
  openWeekPlans,
  row,
  taskOf,
  tick,
  writePlan,
} from '../../fixtures/week-tasks';

// UJ-16.S100 to S105, S107 to S109, E102: the coach makes the week plans of her coachees (wish #518, feature weekplans; boards WeekTasks, WeekTaskPlan, WeekTaskForm,
// WeekTaskLevels). Karin Tobler and Lukas Meier use the sessions of the setup project. Today is Monday, 11 January 2027.

const NORAH = 'Norah Keller';
const LEO = 'Leo Keller';
const MAEL = 'Mael Wyss';
const THIS_WEEK = ['2027-01-11', '2027-01-15'] as const;

test.describe('UJ-16 the week plans', () => {
  test('Karin switches the week plan on for a level with its own areas; the coach has it in his menu @UJ-16.S100 @phone', async ({
    page,
    newPage,
    shot,
  }) => {
    const coach = await newPage();
    await useSession(coach, 'lukas');
    await coach.goto('/');
    await expect(coach.getByTestId('shell.nav.dates')).toBeAttached();
    await expect(coach.getByTestId('shell.nav.weekTasks')).toHaveCount(0);

    await useSession(page, 'karin');
    await page.goto('/');
    await openWeekPlans(page);
    await expect(page.getByTestId('weekplans.off')).toContainText('Schalte sie unter «Einstellungen» ein.');
    await shot('UJ-16.S100', 'WeekTasks');
    await page.getByTestId('weekplans.levels').click();
    const level = page.getByTestId('level').filter({ hasText: 'Primarschule' });
    await expect(level.getByTestId('level.state')).toHaveText('ausgeschaltet');
    await level.getByTestId('level.edit').click();
    const names = level.getByTestId('level.area.name');
    await expect(names).toHaveCount(AREAS.length);
    for (const [i, name] of AREAS.entries()) await expect(names.nth(i)).toHaveValue(name);
    await level.getByTestId('level.enabled').check();
    await names.nth(3).fill('Franz');
    await level.getByTestId('level.area.add').click();
    await names.nth(4).fill('Programmieren');
    await shot('UJ-16.S100', 'WeekTaskLevels');
    await level.getByTestId('level.save').click();
    await expect(level.getByTestId('level.state')).toHaveText('eingeschaltet');
    await expect(level.getByTestId('level.areas')).toHaveText('Lesen, Schreiben, Rechnen, Franz, Programmieren');
    const states = ['ausgeschaltet', 'ausgeschaltet', 'eingeschaltet', 'ausgeschaltet'];
    await expect(page.getByTestId('level.state')).toHaveText(states);

    await coach.reload();
    await openWeekPlans(coach);
    await expect(coach.getByTestId('weekplans.row.name')).toHaveText(['Leo K.', 'Mael W.']);
    await page.goto('/audit');
    const trail =
      'Wochenplan der Stufe Primarschule: eingeschaltet · Lesen, Schreiben, Rechnen, Franz, Programmieren, vorher: ausgeschaltet';
    await expect(page.getByText(trail)).toBeVisible();
  });

  test('Lukas sees whose plan is missing this week, and his choice stays @UJ-16.S101 @phone', async ({
    page,
    server,
    newPage,
    shot,
  }) => {
    const office = await newPage();
    await useSession(office, 'karin');
    await asAdmin(office, server, async (rpc) => {
      await levelsOn(rpc);
      await writePlan(rpc, NORAH, THIS_WEEK, [area('Lesen', 'Buch', 'Heft')]);
      await writePlan(rpc, MAEL, THIS_WEEK, [area('Lesen', 'Buch')], true);
      await writePlan(rpc, LEO, ['2027-01-04', '2027-01-08'], [area('Lesen', 'Buch')]);
    });
    await useSession(page, 'lukas');
    await page.goto('/');
    await openWeekPlans(page);
    await expect(page.getByTestId('weekplans.week')).toHaveText('Woche vom 11.01.2027 bis 17.01.2027');
    await expect(page.getByTestId('weekplans.row')).toHaveCount(10);
    await expect(row(page, 'Norah K.').getByTestId('weekplans.row.state')).toHaveText('freigegeben');
    await expect(row(page, 'Norah K.').getByTestId('weekplans.row.days')).toContainText('0 von 2 erledigt');
    await expect(row(page, 'Mael W.').getByTestId('weekplans.row.state')).toHaveText('Entwurf');
    await expect(row(page, 'Leo K.').getByTestId('weekplans.row.state')).toHaveText('Plan fehlt noch');
    await expect(row(page, 'Leo K.').getByTestId('weekplans.row.days')).toHaveText('Letzter Plan bis 08.01.2027');
    await expect(page.getByTestId('weekplans.missing')).toHaveText('Für 8 Kinder fehlt der Plan dieser Woche noch.');
    await shot('UJ-16.S101', 'WeekTasks');

    await page.getByTestId('weekplans.coach').selectOption({ label: 'Alle Coaches' });
    await expect(row(page, 'Nina S.').getByTestId('weekplans.row.state')).toHaveText('kein Plan');
    await expect(row(page, 'Nina S.').getByTestId('weekplans.row.new')).toHaveCount(0);
    await expect(page.locator('sk-week-plans-page')).toHaveAttribute('data-kept', 'true');
    await page.reload();
    await expect(row(page, 'Nina S.')).toBeVisible();
    await expect(page.getByTestId('weekplans.coach')).toHaveValue('');
    await page.getByTestId('weekplans.before').click();
    await expect(page.getByTestId('weekplans.week')).toHaveText('Woche vom 04.01.2027 bis 10.01.2027');
    await expect(row(page, 'Leo K.').getByTestId('weekplans.row.state')).toHaveText('freigegeben');
    await row(page, 'Mael W.').getByTestId('weekplans.row.new').click();
    await expect(page.getByTestId('planform.first')).toHaveValue('04.01.2027');
    await expect(page.getByTestId('planform.last')).toHaveValue('08.01.2027');
  });

  test('Lukas takes the last plan over, decides about what is open, and releases it to Nora @UJ-16.S102 @phone', async ({
    page,
    server,
    mail,
    newPage,
    shot,
  }) => {
    const child = await newPage();
    await useSession(page, 'karin');
    await asAdmin(page, server, async (rpc) => {
      await levelsOn(rpc);
      const areas = [
        area('Lesen', 'Buch weiterlesen ab Seite 31'),
        area('Schreiben'),
        area('Rechnen', { text: 'Einmaleins 6er-Reihe', steps: ['üben', 'abfragen'] }),
      ];
      const plan = await writePlan(rpc, NORAH, ['2027-01-05', '2027-01-12'], areas);
      await tick(rpc, plan, 'Buch weiterlesen ab Seite 31', 'üben');
    });
    await noraAccepts(page, child, server, mail);
    await child.reload();
    await openWeekPlans(child);
    await areaOf(child, 'Schreiben').getByTestId('weekplan.own.add').click();
    await child.getByTestId('weekplan.own.text').fill('Referat über Pandas vorbereiten');
    await child.getByTestId('weekplan.own.save').click();
    await expect(taskOf(child, 'Referat')).toBeVisible();
    const before = (await notices(mail, seed.people.nora.email)).length;

    await useSession(page, 'lukas');
    await page.goto('/week-plans?week=2027-01-04');
    await row(page, 'Norah K.').getByTestId('weekplans.row.open').click();
    await page.getByTestId('weekplan.new').click();
    await page.getByTestId('planform.start.previous').click();
    await expect(page.getByTestId('planform.first')).toHaveValue('12.01.2027');
    await expect(page.getByTestId('planform.last')).toHaveValue('19.01.2027');
    await expect.poll(() => formOf(page)).toEqual(['Lesen: Buch weiterlesen ab Seite 31', 'Schreiben: ', 'Rechnen: ']);
    const open = page.getByTestId('planform.open.task');
    await expect(open).toHaveCount(2);
    await expect(open.filter({ hasText: 'Einmaleins' })).toContainText('Rechnen · 05.01.2027 bis 12.01.2027');
    await expect(page.getByTestId('planform.undecided')).toBeVisible();
    await open.filter({ hasText: 'Einmaleins' }).getByTestId('planform.open.take').click();
    await open.filter({ hasText: 'Referat' }).getByTestId('planform.open.leave').click();
    await expect(open).toHaveCount(0);
    await expect(page.getByTestId('planform.undecided')).toHaveCount(0);
    await page.getByTestId('planform.task.text').first().fill('Buch weiterlesen ab Seite 56');
    const writing = page.getByTestId('planform.area').nth(1);
    await writing.getByTestId('planform.task.add').click();
    await writing.getByTestId('planform.task.text').fill('Geschichte fertig schreiben');
    await writing.getByTestId('planform.task.details').click();
    await writing.getByTestId('planform.task.important').check();
    for (const [i, step] of ['Schluss schreiben', 'Laut vorlesen', 'Fehler verbessern'].entries()) {
      await writing.getByTestId('planform.step.add').click();
      await writing.getByTestId('planform.step.text').nth(i).fill(step);
    }
    await writing.getByTestId('planform.task.goal').fill('Ich gliedere eine Geschichte.');
    await writing.getByTestId('planform.task.link').fill('https://lernen.example.ch/geschichte');
    await shot('UJ-16.S102', 'WeekTaskForm');
    await page.getByTestId('planform.draft').click();
    await expect(page.getByTestId('weekplan.draft')).toBeVisible();
    await expect(taskOf(page, 'Einmaleins').getByTestId('weekplan.step').first()).toBeChecked();
    await expect(taskOf(page, 'Einmaleins').getByTestId('weekplan.step').nth(1)).not.toBeChecked();
    await expect(taskOf(page, 'Referat')).toHaveCount(0);
    await shot('UJ-16.S102', 'WeekTaskPlan');
    // Nora loads her page again, and it says nothing of a draft.
    await child.reload();
    await expect(child.getByTestId('weekplan.days')).toHaveText('05.01.2027 bis 12.01.2027');
    await expect(child.getByTestId('weekplan.newer')).toBeDisabled();

    await page.getByTestId('weekplan.release').click();
    const released = 'Freigegeben. Kind, Eltern und Team sehen den Plan jetzt.';
    await expect(page.getByTestId('weekplan.note')).toHaveText(released);
    await expect(child.getByTestId('weekplan.newer')).toBeEnabled();
    await child.getByTestId('weekplan.newer').click();
    const story = taskOf(child, 'Geschichte fertig schreiben');
    await expect(story.getByTestId('weekplan.important')).toHaveText('Wichtig');
    await expect(story.getByTestId('weekplan.link')).toHaveAttribute('rel', 'noopener noreferrer');
    await expect(story.getByTestId('weekplan.more')).toContainText('Ich gliedere eine Geschichte.');
    await server.quiesce();
    expect((await notices(mail, seed.people.nora.email)).length).toBe(before);
  });

  test('Lukas hides a look back that is too personal: it is gone from the mother’s page, and nothing says so @UJ-16.S103 @phone', async ({
    page,
    server,
    mail,
    newPage,
    shot,
  }) => {
    const mother = await newPage();
    const child = await newPage();
    await useSession(page, 'karin');
    await asAdmin(page, server, async (rpc) => {
      await levelsOn(rpc, ['Orientierungsschule']);
      await writePlan(rpc, NORAH, THIS_WEEK, [area('Lesen', 'Buch')]);
    });
    await noraAccepts(page, child, server, mail);
    await child.reload();
    await openWeekPlans(child);
    await child.getByTestId('weekplan.reflection.edit').click();
    await child.getByTestId('weekplan.reflection.challenges').fill('Ich war oft traurig.');
    await child.getByTestId('weekplan.reflection.save').click();
    await signIn(mother, server, mail, seed.people.mirjam.email);
    await openWeekPlans(mother);
    await expect(mother.getByTestId('weekplan.reflection.text.challenges')).toHaveText('Ich war oft traurig.');

    await useSession(page, 'lukas');
    await page.goto('/week-plans');
    await row(page, 'Norah K.').getByTestId('weekplans.row.open').click();
    await page.getByTestId('weekplan.reflection.hide').check();
    const why = 'Diesen Rückblick sehen nur Kind, Coach und Schulleitung.';
    await expect(page.getByTestId('weekplan.reflection.hidden')).toContainText(why);
    await expect(page.getByTestId('weekplan.reflection.text.challenges')).toHaveText('Ich war oft traurig.');
    await shot('UJ-16.S103', 'WeekTaskPlan');
    await expect(child.getByTestId('weekplan.reflection.hidden')).toContainText(why);
    await expect(mother.getByTestId('weekplan.reflection')).toHaveCount(0);
    await expect(mother.getByTestId('weekplan.task')).toHaveCount(1);
    await expect(mother.locator('main')).not.toContainText('Rückblick');
    await shot('UJ-16.S103', 'WeekTaskPlan', mother);
    await page.getByTestId('weekplan.reflection.hide').uncheck();
    await expect(mother.getByTestId('weekplan.reflection.text.challenges')).toHaveText('Ich war oft traurig.');
  });

  test('Lukas gives one task to Leo and Mael @UJ-16.S104 @phone', async ({ page, server, newPage, shot }) => {
    const office = await newPage();
    await useSession(office, 'karin');
    await asAdmin(office, server, async (rpc) => {
      await levelsOn(rpc, ['Primarschule']);
      await writePlan(rpc, LEO, THIS_WEEK, [area('Lesen', 'Buch'), area('Rechnen')]);
      await writePlan(rpc, MAEL, THIS_WEEK, [area('Rechnen', 'Einmaleins')]);
    });
    await useSession(page, 'lukas');
    await page.goto('/week-plans');
    await expect(page.getByTestId('weekplans.many.open')).toBeDisabled();
    for (const child of ['Leo K.', 'Mael W.']) await row(page, child).getByTestId('weekplans.row.pick').check();
    // Whom the search hides stays ticked and is not counted.
    await page.getByTestId('search').fill('mael');
    await expect(page.getByTestId('weekplans.row')).toHaveCount(1);
    await expect(page.getByTestId('weekplans.many.open')).toContainText('(1)');
    await page.getByTestId('search').fill('');
    await expect(page.getByTestId('weekplans.many.open')).toContainText('(2)');
    await page.getByTestId('weekplans.many.open').click();
    await page.getByTestId('weekplans.many.save').click();
    await expect(page.getByTestId('weekplans.many.form')).toContainText('Gib dem Bereich einen Namen.');
    await expect(page.getByTestId('weekplans.many.form')).toContainText('Schreibe, was zu tun ist.');
    await page.getByTestId('weekplans.many.area').fill('Lesen');
    await page.getByTestId('weekplans.many.text').fill('Gedicht auswendig lernen');
    await shot('UJ-16.S104', 'WeekTasks');
    await page.getByTestId('weekplans.many.save').click();
    await expect(page.getByTestId('weekplans.added')).toContainText('Bei 2 Kindern hinzugefügt');
    for (const child of ['Leo K.', 'Mael W.'])
      await expect(row(page, child).getByTestId('weekplans.row.days')).toContainText('0 von 2 erledigt');
    await row(page, 'Mael W.').getByTestId('weekplans.row.open').click();
    await expect(page.getByTestId('weekplan.area.name')).toHaveText(['Rechnen', 'Lesen']);
    await expect(areaOf(page, 'Lesen').getByTestId('weekplan.task.text')).toHaveText('Gedicht auswendig lernen');
  });

  test('Lukas ticks off and writes the look back with Leo, who has no login; his mother sees it live @UJ-16.S105 @phone', async ({
    page,
    server,
    mail,
    newPage,
    shot,
  }) => {
    const mother = await newPage();
    await useSession(page, 'karin');
    await asAdmin(page, server, async (rpc) => {
      await levelsOn(rpc, ['Primarschule']);
      await writePlan(rpc, LEO, THIS_WEEK, [area('Rechnen', 'Einmaleins 6er-Reihe')]);
    });
    await signIn(mother, server, mail, seed.people.mirjam.email);
    await openWeekPlans(mother);
    await expect(taskOf(mother, 'Einmaleins').getByTestId('weekplan.tick')).not.toBeChecked();

    await useSession(page, 'lukas');
    await page.goto('/week-plans');
    await row(page, 'Leo K.').getByTestId('weekplans.row.open').click();
    await taskOf(page, 'Einmaleins').getByTestId('weekplan.tick').check();
    await page.getByTestId('weekplan.reflection.edit').click();
    await page.getByTestId('weekplan.reflection.challenges').fill('Gut, aber etwas viel aufs Mal');
    await page.getByTestId('weekplan.reflection.save').click();
    await expect(page.getByTestId('weekplan.reflection.text.challenges')).toBeVisible();
    await shot('UJ-16.S105', 'WeekTaskPlan');
    const box = taskOf(mother, 'Einmaleins').getByTestId('weekplan.tick');
    await expect(box).toBeChecked();
    await expect(box).toBeDisabled();
    await expect(mother.getByTestId('weekplan.reflection.text.challenges')).toHaveText('Gut, aber etwas viel aufs Mal');
    for (const action of ['own.add', 'reflection.edit', 'reflection.hide', 'edit', 'new'])
      await expect(mother.getByTestId(`weekplan.${action}`)).toHaveCount(0);
  });

  test('Lukas prints two weeks to a page for two coachees, and an empty form @UJ-16.S107 @phone', async ({
    page,
    server,
    newPage,
    shot,
  }) => {
    const office = await newPage();
    await useSession(office, 'karin');
    await asAdmin(office, server, async (rpc) => {
      await levelsOn(rpc);
      await writePlan(rpc, NORAH, THIS_WEEK, [area('Lesen', 'Buch weiterlesen ab Seite 56')]);
      await writePlan(rpc, LEO, THIS_WEEK, [area('Rechnen', 'Einmaleins 6er-Reihe')]);
    });
    await useSession(page, 'lukas');
    await page.goto('/week-plans');
    for (const name of ['Norah K.', 'Leo K.']) await row(page, name).getByTestId('weekplans.row.pick').check();
    await page.getByTestId('weekplans.many.print').click();
    await page.getByTestId('weekprint.compact').check();
    await page.getByTestId('weekprint.reflection').check();
    await expect(page.getByTestId('weekprint.hidden')).toHaveText('Ausgeblendete Rückblicke werden nie gedruckt.');
    await shot('UJ-16.S107', 'WeekTasks');
    const go = () => page.getByTestId('weekprint.go').click();
    const file = await downloadOf(page, go);
    expect(file.suggestedFilename()).toBe('wochenplan-2027-01-11.pdf');
    const two = await bytesOf(file);
    const lines = pdfLines(two);
    expect(pdfPages(two)).toBe(2);
    for (const text of [
      'Wochenplan von Leo K., 3./4. Klasse',
      'Einmaleins 6er-Reihe',
      'Wochenplan von Norah K., OS 7/8',
      'Herausforderungen',
    ])
      expect(lines).toContain(text);
    expect(lines.filter((l) => l === '11.01.2027 bis 15.01.2027')).toHaveLength(2);
    expect(lines.filter((l) => l.startsWith('vom ____'))).toHaveLength(2);

    await row(page, 'Leo K.').getByTestId('weekplans.row.open').click();
    await page.getByTestId('weekplan.print').click();
    await page.getByTestId('weekprint.empty').check();
    await shot('UJ-16.S107', 'WeekTaskPlan');
    const empty = await bytesOf(await downloadOf(page, go));
    expect(pdfPages(empty)).toBe(1);
    expect(pdfLines(empty)).toContain('Rechnen');
    expect(pdfLines(empty)).not.toContain('Einmaleins 6er-Reihe');
  });

  test('a picture of the school, one of his own and a table in a plan @UJ-16.S108 @phone', async ({
    page,
    server,
    newPage,
    shot,
  }) => {
    const office = await newPage();
    await useSession(office, 'karin');
    await asAdmin(office, server, (rpc) => levelsOn(rpc));
    await office.goto('/week-plans/levels');
    await expect(office.getByTestId('weekplans.pictures.rule')).toHaveText(
      'Bitte nur Bilder verwenden, die wir verwenden dürfen, und keine Fotos von Kindern.',
    );
    await office.getByTestId('weekplans.pictures.name').fill('Buch');
    await office.getByTestId('weekplans.pictures.add').setInputFiles(PICTURE);
    await expect(office.getByTestId('weekplans.pictures.item')).toContainText('Buch');
    await expect(office.getByTestId('weekplan.picture')).toBeVisible();
    await shot('UJ-16.S108', 'WeekTaskLevels', office);
    await office.goto('/audit');
    await expect(office.getByText('Bild der Schule für die Wochenpläne hinzugefügt: Buch')).toBeVisible();

    await useSession(page, 'lukas');
    await page.goto('/week-plans');
    await row(page, 'Leo K.').getByTestId('weekplans.row.new').click();
    const reading = page.getByTestId('planform.area').first();
    await reading.getByTestId('planform.task.add').click();
    await reading.getByTestId('planform.task.text').fill('Lesetagebuch führen');
    await reading.getByTestId('planform.task.details').click();
    await expect(page.getByTestId('planform.picture.rule')).toContainText('keine Fotos von Kindern');
    await page.getByTestId('planform.picture.upload').setInputFiles({
      name: 'notizen.txt',
      mimeType: 'text/plain',
      buffer: Buffer.from('kein Bild'),
    });
    await expect(page.getByTestId('planform.picture.failed')).toContainText('Dieses Bild kann Schulkern nicht lesen.');
    await page.getByTestId('planform.picture.pick').selectOption({ label: 'Buch' });
    await expect(page.getByTestId('weekplan.picture')).toBeVisible();
    await page.getByTestId('planform.table.add').click();
    await page.getByTestId('planform.table.column').nth(0).fill('gelesen');
    await page.getByTestId('planform.table.column').nth(1).fill('Titel');
    await page.getByTestId('planform.table.rows').selectOption('2');
    await shot('UJ-16.S108', 'WeekTaskForm');
    await reading.getByTestId('planform.task.details').click();
    await reading.getByTestId('planform.task.add').click();
    await reading.getByTestId('planform.task.text').nth(1).fill('Buch weiterlesen');
    await reading.getByTestId('planform.task.details').nth(1).click();
    await page.getByTestId('planform.picture.upload').setInputFiles(PICTURE);
    await expect(page.getByTestId('weekplan.picture')).toBeVisible();
    await page.getByTestId('planform.release').click();

    await expect(page.getByTestId('weekplan.picture')).toHaveCount(2);
    const diary = taskOf(page, 'Lesetagebuch führen');
    await expect(diary.getByRole('columnheader')).toHaveText(['gelesen', 'Titel']);
    const cells = diary.getByTestId('weekplan.cell');
    await expect(cells).toHaveCount(4);
    await cells.first().fill('Seiten 1 bis 9');
    await cells.nth(1).focus();
    await expect(diary.getByTestId('weekplan.cell.failed')).toHaveCount(0);
    await page.getByTestId('weekplan.edit').click();
    await page.getByTestId('planform.task.details').first().click();
    await expect(page.getByTestId('weekplan.picture')).toBeVisible();
    await page.getByTestId('planform.table.remove').click();
    await page.getByTestId('planform.save').click();
    await expect(page.getByTestId('planform.refused')).toContainText('In einer Tabelle steht schon etwas');
  });

  test('how long the plans stay is a setting, and Mirjam has them as a file without the hidden look back @UJ-16.S109 @phone', async ({
    page,
    server,
    mail,
    newPage,
    shot,
  }) => {
    await useSession(page, 'karin');
    await asAdmin(page, server, async (rpc) => {
      await levelsOn(rpc);
      await writePlan(rpc, LEO, ['2027-01-04', '2027-01-08'], [area('Lesen', 'Buch weiterlesen ab Seite 31')]);
      await writePlan(rpc, LEO, THIS_WEEK, [area('Rechnen', 'Einmaleins 6er-Reihe')]);
      await writePlan(rpc, LEO, ['2027-01-18', '2027-01-22'], [area('Rechnen', 'Noch geheim')], true);
    });
    await page.goto('/week-plans/levels');
    await expect(page.getByTestId('weekplans.keep.years')).toHaveValue('1');
    await page.getByTestId('weekplans.keep.years').selectOption('2');
    await page.getByTestId('weekplans.keep.save').click();
    await expect(page.getByTestId('weekplans.keep.saved')).toHaveText('Gespeichert');
    await shot('UJ-16.S109', 'WeekTaskLevels');
    await page.goto('/audit');
    await expect(page.getByText('Wochenpläne nach dem Austritt behalten: 2 Jahre, vorher: 1')).toBeVisible();
    await page.goto('/week-plans');
    await row(page, 'Leo K.').getByTestId('weekplans.row.open').click();
    await page.getByTestId('weekplan.reflection.edit').click();
    await page.getByTestId('weekplan.reflection.challenges').fill('Sehr persönlich');
    await page.getByTestId('weekplan.reflection.save').click();
    await page.getByTestId('weekplan.reflection.hide').check();
    await expect(page.getByTestId('weekplan.reflection.hidden')).toBeVisible();

    const mother = await newPage();
    await signIn(mother, server, mail, seed.people.mirjam.email);
    await openWeekPlans(mother);
    await expect(mother.getByTestId('weekplan.title')).toHaveText('Wochenplan von Leo K.');
    await shot('UJ-16.S109', 'WeekTaskPlan', mother);
    const file = await downloadOf(mother, () => mother.getByTestId('weekplan.all').click());
    expect(file.suggestedFilename()).toBe('wochenplaene-2027-01-11.pdf');
    const lines = pdfLines(await bytesOf(file));
    const at = ['Buch weiterlesen ab Seite 31', 'Einmaleins 6er-Reihe'].map((text) => lines.indexOf(text));
    expect(at[0]).toBeGreaterThan(-1);
    expect(at[1]).toBeGreaterThan(at[0]!);
    for (const text of ['Noch geheim', 'Sehr persönlich', 'Rückblick']) expect(lines).not.toContain(text);
  });

  test('Karin saved the plan meanwhile: Lukas’s words stay until he loads the new state; a wrong link and a taken day are refused @UJ-16.E102', async ({
    page,
    server,
    newPage,
    shot,
  }) => {
    const office = await newPage();
    await useSession(office, 'karin');
    await asAdmin(office, server, async (rpc) => {
      await levelsOn(rpc, ['Primarschule']);
      await writePlan(rpc, LEO, ['2027-01-04', '2027-01-08'], [area('Lesen')]);
      await writePlan(rpc, LEO, THIS_WEEK, [area('Lesen', 'Buch')]);
    });
    await useSession(page, 'lukas');
    for (const p of [page, office]) {
      await p.goto('/week-plans');
      await row(p, 'Leo K.').getByTestId('weekplans.row.open').click();
      await p.getByTestId('weekplan.edit').click();
    }
    const text = page.getByTestId('planform.task.text');
    await text.fill('Buch bis Seite 80');
    await office.getByTestId('planform.task.text').fill('Buch bis Seite 70');
    await office.getByTestId('planform.save').click();
    await expect(taskOf(office, 'Buch bis Seite 70')).toBeVisible();
    await page.getByTestId('planform.save').click();
    await expect(page.getByTestId('planform.refused')).toContainText('Inzwischen hat jemand anderes hier gespeichert');
    await expect(text).toHaveValue('Buch bis Seite 80');
    await shot('UJ-16.E102', 'WeekTaskForm');
    await page.getByTestId('planform.refused.reload').click();
    await expect(text).toHaveValue('Buch bis Seite 70');

    await page.getByTestId('planform.task.details').click();
    await page.getByTestId('planform.task.link').fill('javascript:alert(1)');
    await page.getByTestId('planform.save').click();
    const wrong = 'Der Link muss mit https:// oder http:// beginnen.';
    await expect(page.getByTestId('planform.task.wrong')).toHaveText(wrong);
    await page.getByTestId('planform.task.link').fill('');
    await page.getByTestId('planform.first').fill('04.01.2027');
    await page.getByTestId('planform.save').click();
    await expect(page.getByTestId('planform.refused')).toContainText('An diesem Tag beginnt schon ein anderer Plan');
    await expect(office.getByTestId('weekplan.days')).toHaveText('11.01.2027 bis 15.01.2027');
  });
});
