import { expect, test } from '../../fixtures';
import { asStaff, nextYear, releaseDates } from '../../fixtures/early-dates';
import { signIn, storedFactor } from '../../fixtures/login';
import { child, createYear, group, inPreparation, openChild, schoolClass } from '../../fixtures/school-year';
import { seed } from '../../fixtures/seed';

// UJ-07: the school admin starts again (slice 11A.2b, REQ-CUST-ACAD-080; board Rollover): before the click she reads what goes and what stays.

test.describe('UJ-07 the preparation is reset', () => {
  test('an empty year is removed; what stands by hand goes, a new child stays, and nobody is told @UJ-07.E27 @phone', async ({
    page,
    newPage,
    server,
    mail,
    shot,
  }) => {
    await inPreparation(page, server, mail, '2027-06-15');
    const andrea = await newPage();
    storedFactor(server, 'andrea', seed.people.andrea.email);
    await signIn(andrea, server, mail, seed.people.andrea.email);
    const lukas = await newPage();
    await asStaff(lukas, server, mail, 'lukas');

    // Nothing is planned in it yet: it goes, and is there again when it is created anew. The team has its dates already and hears that they are gone.
    await page.goto('/school-year/reset');
    await expect(page.getByTestId('schoolyear.remove.text')).toBeVisible();
    await expect(page.getByTestId('schoolyear.remove.team')).toHaveCount(0);
    await releaseDates(page, server, await nextYear(page, server));
    await expect(page.getByTestId('schoolyear.remove.team')).toContainText(
      'Das Team sieht Teile des Schuljahrs 2027/28 schon',
    );
    await expect(page.getByTestId('schoolyear.reset.goes')).toHaveText('nichts, es steht nichts von Hand');
    await expect(page.getByTestId('schoolyear.remove.text')).toContainText('noch nichts geplant');
    await page.getByTestId('schoolyear.remove').click();
    await expect(page).toHaveURL('/settings');
    await page.goto('/school-year');
    await expect(page.getByTestId('schoolyear.none')).toBeVisible();
    await lukas.goto('/notifications');
    await expect(lukas.getByTestId('notifications.entry').first()).toContainText('2027/28');
    await expect(lukas.getByTestId('notifications.entry').first()).toContainText('Du siehst sie im Moment nicht mehr');
    await server.quiesce();
    const told = (await mail.recipients()).length;
    await createYear(page, server, true);
    await page.goto('/school-year/reset');
    await expect(page.getByTestId('schoolyear.remove.text')).toContainText('Ferien und freie Tage eingetragen (1)');

    // Three children, two groups, a class with another name and one that is gone; and a child who enters.
    await page.goto('/school-year/children');
    for (const name of ['Ida Kälin', 'Lia Bachmann', 'Mara Egli']) {
      await openChild(page, name);
      await page.getByTestId('schoolyear.child.goes').check();
      await page.getByTestId('schoolyear.child.save').click();
      await expect(child(page, name).getByTestId('schoolyear.child.mark').first()).toHaveText('Geht');
    }
    await page.getByTestId('schoolyear.children.add').click();
    await page.getByTestId('schoolyear.new.first').fill('Noa');
    await page.getByTestId('schoolyear.new.last').fill('Zimmerli');
    await page.getByTestId('schoolyear.new.grade').selectOption('1');
    await page.getByTestId('schoolyear.new.save').click();
    await expect(child(page, 'Noa Zimmerli')).toBeVisible();
    await page.getByTestId('schoolyear.tab.overview').click();
    for (const from of ['OS 7/8', 'OS 8/9']) {
      const to = group(page, from, 'OS 9').getByTestId('schoolyear.group.to');
      await to.selectOption('OS 7/8');
      await expect(to.locator('option:checked')).toHaveText('OS 7/8');
    }
    await expect(schoolClass(page, 'OS 8/9')).toContainText('0 Kinder');
    await schoolClass(page, 'OS 8/9').getByTestId('schoolyear.class.edit').click();
    await page.getByTestId('schoolyear.class.remove').click();
    await expect(schoolClass(page, 'OS 8/9')).toHaveCount(0);
    await schoolClass(page, '5./6. Klasse').getByTestId('schoolyear.class.edit').click();
    await page.getByTestId('schoolyear.class.name').fill('Mittelstufe');
    await page.getByTestId('schoolyear.class.save').click();
    await expect(schoolClass(page, 'Mittelstufe')).toBeVisible();

    await page.getByTestId('schoolyear.reset').click();
    const goes = page.getByTestId('schoolyear.reset.goes').locator('li');
    await expect(goes).toHaveText([
      'was bei Kindern von Hand gesetzt ist (3)',
      'wohin Gruppen geschickt wurden (2)',
      'die Änderungen an den Klassen (2)',
    ]);
    await expect(page.getByTestId('schoolyear.reset.stays').locator('li')).toHaveText([
      'Ferien, Epochen und Angebote 2027/28',
      'Kinder, die neu kommen (1)',
    ]);
    await expect(page.getByTestId('schoolyear.remove')).toHaveCount(0);
    await expect(page.getByTestId('schoolyear.remove.not')).toContainText('weil darin schon etwas geplant ist');
    await shot('UJ-07.E27', 'Rollover');

    // Andrea changes a fourth child meanwhile: the page shows it before the click.
    await andrea.goto('/school-year/children');
    await openChild(andrea, 'Nils Jost');
    await andrea.getByTestId('schoolyear.child.goes').check();
    await andrea.getByTestId('schoolyear.child.save').click();
    await expect(goes.first()).toHaveText('was bei Kindern von Hand gesetzt ist (4)');
    await page.getByTestId('schoolyear.reset.confirm').click();

    await expect(page).toHaveURL('/school-year');
    await expect(group(page, 'OS 7/8', 'OS 9').locator('option:checked')).toHaveText('OS 8/9');
    await expect(schoolClass(page, '5./6. Klasse')).toBeVisible();
    await expect(schoolClass(page, 'Mittelstufe')).toHaveCount(0);
    await page.getByTestId('schoolyear.tab.children').click();
    await expect(child(page, 'Ida Kälin').getByTestId('schoolyear.child.meta')).toContainText('2. Klasse');
    await expect(child(page, 'Noa Zimmerli').getByTestId('schoolyear.child.mark').first()).toHaveText('Neu');
    await server.quiesce();
    expect(await mail.recipients()).toHaveLength(told);
  });
});
