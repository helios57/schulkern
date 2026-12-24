import type { Page } from '@playwright/test';
import { expect, test } from '../../fixtures';
import { withRpc } from '../../fixtures/catalog';
import { NORA } from '../../fixtures/coach';
import { bytesOf, downloadOf, pdfLines } from '../../fixtures/exports';
import { setUpLevels, setUpSites } from '../../fixtures/grids';
import { useSession } from '../../fixtures/login';
import { reportWorld } from '../../fixtures/reports';
import { seed } from '../../fixtures/seed';
import { slowAnswers } from '../../fixtures/slow-answers';

// UJ-17.S151 (slice 2G.7, wish #470, feature epochs, boards CoachReports and StatisticsPdf; REQ-CUST-ACAD-026): the evaluations by site,
// level and coach, as the lists have them.

const LERNWIL = seed.grids.sites[0]!.name;
const SPIELHAUSEN = seed.grids.sites[1]!.name;
const upper = seed.roster.students.filter((s) => s.grade >= 9);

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

  await expect(karin.getByTestId('cr.filter')).toHaveAttribute('data-kept', /Lukas|-/);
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
});
