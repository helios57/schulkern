import type { Page } from '@playwright/test';
import { firstValueFrom } from 'rxjs';
import { ReportServiceDefinition } from '../../../frontend/src/gen/schulkern/epochs/v1/reports';
import { expect, test } from '../../fixtures';
import { withRpc } from '../../fixtures/catalog';
import { NORA } from '../../fixtures/coach';
import { bytesOf, downloadOf, pdfLines } from '../../fixtures/exports';
import { RYSER, signedIn } from '../../fixtures/evaluation';
import { setUpLevels, setUpSites } from '../../fixtures/grids';
import type { Server } from '../../fixtures/harness';
import { simonEmail, useSession } from '../../fixtures/login';
import { coachOf } from '../../fixtures/plan-overview';
import { reportWorld } from '../../fixtures/reports';
import { seed } from '../../fixtures/seed';
import { slowAnswers } from '../../fixtures/slow-answers';
import { studentIds } from '../../fixtures/week';

// UJ-17.S151 (slice 2G.7, wish #470, feature epochs, boards CoachReports and StatisticsPdf; REQ-CUST-ACAD-026): the evaluations by site,
// level and coach, as the lists have them.

const LERNWIL = seed.grids.sites[0]!.name;
const SPIELHAUSEN = seed.grids.sites[1]!.name;
const upper = seed.roster.students.filter((s) => s.grade >= 9);

/** The choice the server has kept for the person of the page, by names. */
const stored = (page: Page, server: Server) =>
  withRpc(page, server, async (rpc) => {
    const { getSchoolStatistics } = ReportServiceDefinition.methods;
    const answer = await firstValueFrom(
      rpc.transport.request(ReportServiceDefinition, getSchoolStatistics, {
        epochId: '',
        wholeYear: false,
        yearId: '',
        grades: [],
        choice: undefined,
      }),
    );
    const { asked, sites, levels, coaches } = answer.statistics!.filter!;
    const name = (list: { id: string; name: string }[], id: string) =>
      id ? (list.find((o) => o.id === id)?.name ?? 'not there') : '';
    return [name(sites, asked!.siteId), name(levels, asked!.levelId), name(coaches, asked!.coachUserId)];
  });

const filter = (page: Page, part: 'site' | 'level') => page.getByTestId(`lists.filter.${part}`);

test('Lernwil, Oberstufe, Lukas Meier: the list and the PDF hold the same children with their figures, and the choice stays @UJ-17.S151 @phone', async ({
  server,
  mail,
  newPage,
  shot,
}) => {
  await reportWorld(server, mail, newPage, {
    before: (w) =>
      withRpc(w.office, server, async (admin) => {
        await setUpSites(admin);
        await setUpLevels(admin);
        // Simon Hunziker coaches nobody.
        const ids = await studentIds(admin);
        for (const s of seed.roster.students.filter((x) => x.coach === 'Simon Hunziker'))
          await coachOf(admin, ids.get(s.name)!, 'Petra Lang');
      }),
  });
  const karin = await newPage();
  await useSession(karin, 'karin');
  const net = await slowAnswers(karin);
  const people = karin.getByTestId('cr.person');
  const school = async () => {
    await karin.goto('/coachees/reports');
    await karin.getByTestId('cr.scope.school').click();
  };
  await school();
  await expect(people).toHaveCount(seed.roster.students.length);
  // Two choices in a row, the second before the answer to the first: both hold.
  net.hold();
  await filter(karin, 'site').selectOption({ label: LERNWIL });
  await filter(karin, 'level').selectOption({ label: 'Oberstufe' });
  net.release();
  await expect(people).toHaveCount(upper.length);
  await karin.getByTestId('cr.filter.coach').selectOption({ label: 'Lukas Meier' });
  const his = upper.filter((s) => s.coach === 'Lukas Meier');
  await expect(people).toHaveCount(his.length);
  // An evaluation of the Oberstufe with its figures.
  await expect(people.filter({ hasText: NORA.name }).getByTestId('cr.person.completed')).toHaveText('19');
  await expect(karin.getByTestId('cr.school.count')).toContainText(`${his.length} Schülerinnen und Schüler`);
  await shot('UJ-17.S151', 'CoachReports', karin);
  const file = await bytesOf(await downloadOf(karin, () => karin.getByTestId('cr.school.pdf').click()));
  const pdf = pdfLines(file).join(' ');
  for (const part of [LERNWIL, 'Oberstufe', 'Lukas Meier', NORA.name]) expect(pdf).toContain(part);
  expect(pdf).not.toContain('Leo Keller');

  await expect.poll(() => stored(karin, server)).toEqual([LERNWIL, 'Oberstufe', 'Lukas Meier']);
  await school();
  await expect(people).toHaveCount(his.length);
  await expect(filter(karin, 'site').locator('option:checked')).toHaveText(LERNWIL);
  await expect(filter(karin, 'level').locator('option:checked')).toHaveText('Oberstufe');
  await expect(karin.getByTestId('cr.filter.coach').locator('option:checked')).toHaveText('Lukas Meier');

  // Nobody of the Oberstufe is in Spielhausen: the level counts as all, and of his coachees Leo and Mael are there.
  await filter(karin, 'site').selectOption({ label: SPIELHAUSEN });
  await expect(people).toHaveCount(2);
  await expect(filter(karin, 'level').locator('option:checked')).toHaveText('Alle Stufen');
  await shot('UJ-17.S151', 'CoachReports', karin);

  // A teacher whose coachees are all in Lernwil, and one who coaches nobody: *Ganze Schule* keeps another site, also after a look at the own
  // coachees, which it does not fit.
  for (const email of [RYSER, simonEmail()]) {
    const teacher = await signedIn(newPage, server, mail, email);
    await teacher.goto('/coachees/reports');
    await teacher.getByTestId('cr.scope.school').click();
    const all = teacher.getByTestId('cr.person');
    await expect(all).toHaveCount(seed.roster.students.length);
    await filter(teacher, 'site').selectOption({ label: SPIELHAUSEN });
    await teacher.getByTestId('cr.filter.coach').selectOption({ label: 'Lukas Meier' });
    await expect(all).toHaveCount(2);
    const chosen = [SPIELHAUSEN, '', 'Lukas Meier'];
    await expect.poll(() => stored(teacher, server)).toEqual(chosen);
    await teacher.getByTestId('cr.scope.group').click();
    const own = seed.roster.students.filter((s) => s.coach === 'Daniel Ryser').length;
    await expect(teacher.getByTestId('cr.row')).toHaveCount(email === RYSER ? own : 0);
    await expect(all).toHaveCount(0);
    await shot('UJ-17.S151', 'CoachReports', teacher);
    await teacher.getByTestId('cr.scope.school').click();
    await expect(all).toHaveCount(2);
    await expect(filter(teacher, 'site').locator('option:checked')).toHaveText(SPIELHAUSEN);
    await expect(teacher.getByTestId('cr.filter.coach').locator('option:checked')).toHaveText('Lukas Meier');
    expect(await stored(teacher, server)).toEqual(chosen);
  }

  // A remark that is being typed is asked for before the list loses her row.
  const lukas = await newPage();
  await useSession(lukas, 'lukas');
  await lukas.goto('/coachees/reports');
  const rows = lukas.getByTestId('cr.row');
  const mine = seed.roster.students.filter((s) => s.coach === 'Lukas Meier').length;
  await expect(rows).toHaveCount(mine);
  await rows.filter({ hasText: NORA.name }).getByTestId('cr.row.name').click();
  await lukas.getByTestId('cr.remark').fill('Noch ein Satz');
  await filter(lukas, 'site').selectOption({ label: SPIELHAUSEN });
  await expect(lukas.getByTestId('cr.ask')).toContainText('ist noch nicht gespeichert');
  await shot('UJ-17.S151', 'CoachReports', lukas);
  await lukas.getByTestId('cr.ask.stay').click();
  await expect(lukas.getByTestId('cr.remark')).toHaveValue('Noch ein Satz');
  await expect(filter(lukas, 'site').locator('option:checked')).toHaveText('Alle Standorte');
  await expect(rows).toHaveCount(mine);
  await filter(lukas, 'site').selectOption({ label: SPIELHAUSEN });
  await lukas.getByTestId('cr.ask.leave').click();
  await expect(rows).toHaveCount(2);
});
