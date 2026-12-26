import { expect, test } from '../../fixtures';
import { withRpc } from '../../fixtures/health';
import { changesClass, choose, listStudents, noaEntersIdaGoes } from '../../fixtures/next-year';
import { inPreparation, schoolClass } from '../../fixtures/school-year';

// UJ-07.S24: what is still open before the release, each point with its children (slice 11A.2c; REQ-CUST-ACAD-082; boards Dashboard, Rollover). Every kind
// of point with and without a hit: Go tests of core/schoolyear.

test.describe('UJ-07 what is still open before the release', () => {
  test('a full class and a child whose running year changed, each with its children @UJ-07.S24 @phone', async ({
    page,
    server,
    mail,
    shot,
  }) => {
    await inPreparation(page, server, mail, '2027-06-28');
    await page.goto('/school-year');
    await expect(page.getByTestId('schoolyear.open.none')).toBeVisible();
    await schoolClass(page, 'OS 7/8').getByTestId('schoolyear.class.edit').click();
    await page.getByTestId('schoolyear.class.places').fill('12');
    await page.getByTestId('schoolyear.class.save').click();
    await expect(page.getByTestId('schoolyear.open.point')).toHaveCount(1);
    await withRpc(page, server, async (rpc) => {
      await noaEntersIdaGoes(rpc);
      const { classes } = await listStudents(rpc);
      await choose(rpc, 'Mara Egli', { classId: classes.find((c) => c.name === '3./4. Klasse')!.id });
      await changesClass(rpc, 'Mara Egli', 2, '3./4. Klasse');
    });

    await page.goto('/overview');
    await expect(page.getByTestId('people.dashboard.year.title')).toHaveText('Schuljahr 2027/28 freigeben');
    await expect(page.getByTestId('people.dashboard.year.hint')).toHaveText(
      'In Vorbereitung · 3 Punkte offen · erster Schultag 16.08.2027',
    );
    await shot('UJ-07.S24', 'Dashboard');
    await page.getByTestId('people.dashboard.year').click();
    await expect(page).toHaveURL('/school-year');
    const titles = page.getByTestId('schoolyear.open.point.title');
    await expect(titles).toHaveText([
      'Klasse zu gross: OS 7/8',
      'Laufendes Jahr hat sich geändert',
      'Neue Gruppe: 3./4. Klasse, 1. Klasse',
    ]);
    await expect(page.getByTestId('schoolyear.open.point.text').nth(1)).toHaveText('1 Kind: Mara Egli');
    await expect(page.getByTestId('schoolyear.open')).toContainText('Nichts davon hält die Freigabe auf.');
    await expect(page.getByTestId('schoolyear.number.children')).toContainText('1 neu');
    await expect(page.getByTestId('schoolyear.number.go')).toContainText('9 schliessen ab');
    const release = page.getByTestId('schoolyear.release');
    await expect(release).toContainText('16.08.2027');
    await expect(release).toContainText('Vorher erfahren die Familien nichts.');
    await shot('UJ-07.S24', 'Rollover');

    // Each point opens exactly its children.
    await titles.nth(1).click();
    await expect(page.getByTestId('schoolyear.point')).toContainText('Laufendes Jahr hat sich geändert');
    await expect(page.getByTestId('schoolyear.child.name')).toHaveText(['Mara Egli']);
    await page.goBack();
    await titles.nth(0).click();
    await expect(page.getByTestId('schoolyear.child.name')).toHaveCount(13);
    await page.getByTestId('schoolyear.point.all').click();
    await expect(page.getByTestId('schoolyear.child.name').getByText('Mara Egli')).toBeVisible();
  });
});
