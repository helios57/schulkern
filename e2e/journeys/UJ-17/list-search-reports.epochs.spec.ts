import { expect, test } from '../../fixtures';
import { bytesOf, downloadOf, pdfLines } from '../../fixtures/exports';
import { useSession } from '../../fixtures/login';
import { reportWorld } from '../../fixtures/reports';

// UJ-17.S172: the search in the evaluations (slice 9B.41; REQ-CUST-GOV-078, REQ-CUST-ACAD-026, issue 505; boards CoachReports, StatisticsPdf). The sums of
// those who are found: frontend/src/app/features/epochs/reports/statistics.spec.ts and the Go test TestSearched.

test('the figures and the PDF are of those whom the search finds @UJ-17.S172 @phone', async ({
  server,
  mail,
  newPage,
  shot,
}) => {
  await reportWorld(server, mail, newPage);
  const lukas = await newPage();
  await useSession(lukas, 'lukas');
  await lukas.goto('/coachees/reports');
  const rows = lukas.getByTestId('cr.row');
  await expect(rows.nth(1)).toBeVisible();
  const all = await rows.count();
  const name = (await rows.first().getByTestId('cr.row.name').innerText()).trim();
  await lukas.getByTestId('search').fill(name);
  await expect(rows).toHaveCount(1);
  await expect(lukas.getByTestId('search.found')).toContainText('1 von ');
  await expect(lukas.getByTestId('rp.tile.enrolled').getByTestId('rp.tile.value')).toHaveText('1');
  await shot('UJ-17.S172', 'CoachReports', lukas);
  const lines = pdfLines(await bytesOf(await downloadOf(lukas, () => lukas.getByTestId('cr.pdf.group').click()))).join(
    '\n',
  );
  expect(lines).toContain(`Suche: «${name}»`);
  expect(lines).toContain(name);
  await lukas.getByTestId('search').fill('');
  await expect(rows).toHaveCount(all);

  // A remark that is being typed keeps its row, also when the search finds nobody.
  await rows.first().getByTestId('cr.row.name').click();
  await lukas.getByTestId('cr.remark').fill('Gute Epoche.');
  await lukas.getByTestId('search').fill('qqq zzz');
  await expect(lukas.getByTestId('search.none')).toBeVisible();
  await expect(rows).toHaveCount(1);
  await expect(lukas.getByTestId('cr.remark')).toHaveValue('Gute Epoche.');
});
