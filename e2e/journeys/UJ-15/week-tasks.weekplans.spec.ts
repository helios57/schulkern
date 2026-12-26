import { expect, test } from '../../fixtures';
import { signIn, useSession } from '../../fixtures/login';
import { noraAccepts } from '../../fixtures/planner';
import { seed } from '../../fixtures/seed';
import {
  area,
  areaOf,
  asAdmin,
  levelsOn,
  openWeekPlans,
  row,
  taskOf,
  tick,
  writePlan,
} from '../../fixtures/week-tasks';

// UJ-15.S90 to S92: the child works with her week plan, fills in its table and looks back on her week (wish #518, feature weekplans; board WeekTaskPlan). Today is Monday,
// 11 January 2027.

const NORAH = 'Norah Keller';

test.describe('UJ-15 the week plan of a child', () => {
  test('Nora ticks off, adds a task of her own and leafs back; her coach sees it live @UJ-15.S90 @phone', async ({
    page,
    server,
    mail,
    newPage,
    shot,
  }) => {
    const coach = await newPage();
    await useSession(coach, 'karin');
    await asAdmin(coach, server, async (rpc) => {
      await levelsOn(rpc);
      const old = await writePlan(rpc, NORAH, ['2027-01-04', '2027-01-08'], [area('Lesen', 'Buch bis Seite 55')]);
      await tick(rpc, old, 'Buch bis Seite 55');
      const story = { text: 'Geschichte fertig schreiben', steps: ['Schluss schreiben', 'Laut vorlesen'] };
      const areas = [area('Lesen', 'Buch weiterlesen ab Seite 56'), area('Schreiben', story)];
      await writePlan(rpc, NORAH, ['2027-01-11', '2027-01-15'], areas);
    });
    await noraAccepts(coach, page, server, mail);
    await page.reload();
    await openWeekPlans(page);
    await expect(page.getByTestId('weekplan.title')).toHaveText('Wochenplan von Norah K.');
    await expect(page.getByTestId('weekplan.head')).toHaveText('Klasse: OS 7/8 · Coach: Lukas Meier');
    await expect(page.getByTestId('weekplan.days')).toHaveText('11.01.2027 bis 15.01.2027');
    await useSession(coach, 'lukas');
    await coach.goto('/');
    await openWeekPlans(coach);
    await row(coach, 'Norah K.').getByTestId('weekplans.row.open').click();
    await expect(taskOf(coach, 'Buch weiterlesen').getByTestId('weekplan.tick')).not.toBeChecked();

    await taskOf(page, 'Buch weiterlesen').getByTestId('weekplan.tick').check();
    await expect(page.getByTestId('weekplan.progress')).toHaveText('1 von 2 erledigt');
    await taskOf(page, 'Geschichte').getByTestId('weekplan.step').first().check();
    await expect(taskOf(coach, 'Buch weiterlesen').getByTestId('weekplan.tick')).toBeChecked();
    await expect(taskOf(coach, 'Geschichte').getByTestId('weekplan.step').first()).toBeChecked();
    await expect(taskOf(coach, 'Geschichte').getByTestId('weekplan.step').nth(1)).not.toBeChecked();

    await areaOf(page, 'Schreiben').getByTestId('weekplan.own.add').click();
    await page.getByTestId('weekplan.own.text').fill('Referat über Pandas vorbereiten');
    await page.getByTestId('weekplan.own.save').click();
    await expect(page.getByTestId('weekplan.progress')).toHaveText('1 von 3 erledigt');
    const own = taskOf(page, 'Referat');
    await expect(own.getByTestId('weekplan.own')).toHaveText('von mir');
    await expect(taskOf(page, 'Geschichte').getByTestId('weekplan.own.edit')).toHaveCount(0);
    await own.getByTestId('weekplan.own.edit').click();
    await page.getByTestId('weekplan.own.text').fill('Referat über Pandas üben');
    await page.getByTestId('weekplan.own.save').click();
    await expect(taskOf(page, 'Referat')).toContainText('Referat über Pandas üben');
    await expect(taskOf(coach, 'Referat über Pandas üben').getByTestId('weekplan.own')).toHaveText('vom Kind');
    await expect(coach.getByTestId('weekplan.own.edit')).toHaveCount(0);
    await shot('UJ-15.S90', 'WeekTaskPlan');

    await page.getByTestId('weekplan.older').click();
    await expect(page.getByTestId('weekplan.days')).toHaveText('04.01.2027 bis 08.01.2027');
    await expect(taskOf(page, 'Buch bis Seite 55').getByTestId('weekplan.tick')).toBeChecked();
    await expect(page.getByTestId('weekplan.older')).toBeDisabled();
    await page.getByTestId('weekplan.newer').click();
    await expect(page.getByTestId('weekplan.progress')).toHaveText('1 von 3 erledigt');
  });

  test('Nora looks back on her week, and her mother reads it without a button to change it @UJ-15.S91 @phone', async ({
    page,
    server,
    mail,
    newPage,
    shot,
  }) => {
    const office = await newPage();
    await useSession(office, 'karin');
    await asAdmin(office, server, async (rpc) => {
      await levelsOn(rpc);
      for (const child of ['Leo Keller', NORAH])
        await writePlan(rpc, child, ['2027-01-11', '2027-01-15'], [area('Lesen', 'Buch')]);
    });
    await noraAccepts(office, page, server, mail);
    await page.reload();
    await openWeekPlans(page);
    await expect(page.getByTestId('weekplan.reflection')).toContainText('Noch nichts geschrieben.');
    await page.getByTestId('weekplan.reflection.edit').click();
    await page.getByTestId('weekplan.reflection.progress').fill('Ich lese schneller.');
    await page.goBack();
    await page.getByTestId('shell.leave.stay').click();
    await page.getByTestId('weekplan.reflection.challenges').fill('Gut, aber etwas viel aufs Mal');
    await page.getByTestId('weekplan.reflection.save').click();
    await expect(page.getByTestId('weekplan.reflection.text.progress')).toHaveText('Ich lese schneller.');
    await expect(page.getByTestId('weekplan.reflection.text.challenges')).toHaveText('Gut, aber etwas viel aufs Mal');
    await expect(page.getByTestId('weekplan.reflection.text.insights')).toHaveCount(0);
    await expect(page.getByTestId('weekplan.reflection.hide')).toHaveCount(0);
    await shot('UJ-15.S91', 'WeekTaskPlan');

    const mother = await newPage();
    await signIn(mother, server, mail, seed.people.mirjam.email);
    await openWeekPlans(mother);
    await expect(mother.getByTestId('weekplan.child')).toHaveText(['Leo', 'Norah']);
    await expect(mother.getByTestId('weekplan.title')).toHaveText('Wochenplan von Leo K.');
    await expect(mother.getByTestId('weekplan.reflection')).toHaveCount(0);
    await mother.getByTestId('weekplan.child').nth(1).click();
    await expect(mother.getByTestId('weekplan.title')).toHaveText('Wochenplan von Norah K.');
    await expect(mother.getByTestId('weekplan.reflection.text.progress')).toHaveText('Ich lese schneller.');
    await expect(mother.getByTestId('weekplan.reflection.edit')).toHaveCount(0);
    await expect(mother.getByTestId('weekplan.reflection.hide')).toHaveCount(0);
    await expect(mother.getByTestId('weekplan.tick')).toBeDisabled();
    await expect(mother.getByTestId('weekplan.own.add')).toHaveCount(0);
    await shot('UJ-15.S91', 'WeekTaskPlan', mother);
  });

  test('Nora fills in a table; her coach sees it live, her mother reads it @UJ-15.S92 @phone', async ({
    page,
    server,
    mail,
    newPage,
    shot,
  }) => {
    const coach = await newPage();
    await useSession(coach, 'karin');
    await asAdmin(coach, server, async (rpc) => {
      await levelsOn(rpc);
      const table = { columns: ['gelesen', 'Titel'], rows: 2, cells: [] };
      await writePlan(
        rpc,
        NORAH,
        ['2027-01-11', '2027-01-15'],
        [area('Lesen', { text: 'Lesetagebuch führen', table })],
      );
    });
    await noraAccepts(coach, page, server, mail);
    await useSession(coach, 'lukas');
    await coach.goto('/week-plans');
    await row(coach, 'Norah K.').getByTestId('weekplans.row.open').click();
    await page.reload();
    await openWeekPlans(page);
    const cells = page.getByTestId('weekplan.cell');
    await cells.nth(0).fill('Seiten 1 bis 9');
    await cells.nth(1).fill('Das Dorf am See');
    await cells.nth(2).focus();
    await shot('UJ-15.S92', 'WeekTaskPlan');
    await expect(coach.getByTestId('weekplan.cell').nth(1)).toHaveValue('Das Dorf am See');
    await page.reload();
    await expect(cells.nth(0)).toHaveValue('Seiten 1 bis 9');

    const mother = await newPage();
    await signIn(mother, server, mail, seed.people.mirjam.email);
    await openWeekPlans(mother);
    await mother.getByTestId('weekplan.child').nth(1).click();
    await expect(mother.getByTestId('weekplan.cell').nth(1)).toHaveText('Das Dorf am See');
    await expect(mother.locator('input[data-e2e="weekplan.cell"]')).toHaveCount(0);

    // Both write into the same cell: Nora is first, and her coach decides over the word he sees.
    const his = coach.getByTestId('weekplan.cell');
    await his.nth(1).fill('Momo');
    await cells.nth(1).fill('Heidi');
    await cells.nth(2).focus();
    await expect(mother.getByTestId('weekplan.cell').nth(1)).toHaveText('Heidi'); // it is saved
    await expect(coach.getByTestId('weekplan.cell.conflict')).toHaveCount(0);
    await his.nth(2).focus();
    await expect(coach.getByTestId('weekplan.cell.other')).toHaveText('Jetzt steht hier: «Heidi»');
    await expect(coach.getByTestId('weekplan.cell.mine')).toHaveText('Dein Text: «Momo»');
    await expect(cells.nth(1)).toHaveValue('Heidi');
    await shot('UJ-15.S92', 'WeekTaskPlan', coach);
    await coach.getByTestId('weekplan.cell.keep').click();
    await expect(coach.getByTestId('weekplan.cell.conflict')).toHaveCount(0);
    await expect(cells.nth(1)).toHaveValue('Momo');
    await expect(mother.getByTestId('weekplan.cell').nth(1)).toHaveText('Momo');
  });
});
