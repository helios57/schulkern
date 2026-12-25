import { expect, test } from '../../fixtures';
import { child, group, inPreparation, openChild, schoolClass } from '../../fixtures/school-year';

// UJ-07: the school admin starts again (slice 11A.2b, REQ-CUST-ACAD-080; board Rollover): before the click she reads what goes and what stays.

test.describe('UJ-07 the preparation is reset', () => {
  test('what stands by hand goes, a new child stays, and the year cannot be removed then @UJ-07.E27', async ({
    page,
    server,
    mail,
    shot,
  }) => {
    await inPreparation(page, server, mail, '2027-06-15');
    await page.goto('/school-year/children');
    await openChild(page, 'Ida Kälin');
    await page.getByTestId('schoolyear.child.goes').check();
    await page.getByTestId('schoolyear.child.save').click();
    await page.getByTestId('schoolyear.children.add').click();
    await page.getByTestId('schoolyear.new.first').fill('Noa');
    await page.getByTestId('schoolyear.new.last').fill('Zimmerli');
    await page.getByTestId('schoolyear.new.grade').selectOption('1');
    await page.getByTestId('schoolyear.new.save').click();
    await expect(child(page, 'Noa Zimmerli')).toBeVisible();
    await page.getByTestId('schoolyear.tab.overview').click();
    await group(page, 'OS 7/8', 'OS 9').getByTestId('schoolyear.group.to').selectOption('OS 7/8');
    await expect(schoolClass(page, 'OS 7/8')).toContainText('18 Kinder');

    await page.getByTestId('schoolyear.reset').click();
    await expect(page.getByTestId('schoolyear.reset.goes').locator('li')).toHaveText([
      'was bei Kindern von Hand gesetzt ist (1)',
      'wohin Gruppen geschickt wurden (1)',
    ]);
    await expect(page.getByTestId('schoolyear.reset.stays').locator('li')).toHaveText([
      'Ferien, Epochen und Angebote 2027/28',
      'Kinder, die neu kommen (1)',
    ]);
    await expect(page.getByTestId('schoolyear.remove')).toHaveCount(0);
    await expect(page.getByTestId('schoolyear.remove.not')).toContainText('weil es Epochen oder ein neues Kind hat');
    await shot('UJ-07.E27', 'Rollover');
    await page.getByTestId('schoolyear.reset.confirm').click();

    await expect(page).toHaveURL('/school-year');
    await expect(group(page, 'OS 7/8', 'OS 9').locator('option:checked')).toHaveText('OS 8/9');
    await page.getByTestId('schoolyear.tab.children').click();
    await expect(child(page, 'Ida Kälin').getByTestId('schoolyear.child.meta')).toContainText('2. Klasse');
    await expect(child(page, 'Noa Zimmerli').getByTestId('schoolyear.child.mark').first()).toHaveText('Neu');
  });
});
