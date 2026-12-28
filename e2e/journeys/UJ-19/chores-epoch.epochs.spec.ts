import { expect, test } from '../../fixtures';
import { openChores } from '../../fixtures/chores';
import { useSession } from '../../fixtures/login';

// UJ-19.S60: a level gives its chores for a whole epoch (issue 520; REQ-CUST-OPS-040, -041; board ChoreList). The day is Monday 2027-01-11, in epoch 3.

test.describe('UJ-19 the chores of a level for the epoch', () => {
  test('Karin sets the level, Lukas enters the chores and gives them to the children @UJ-19.S60 @phone', async ({
    page,
    newPage,
    shot,
  }) => {
    const karin = await newPage();
    await useSession(karin, 'karin');
    await karin.goto('/settings/chores');
    const level = karin.getByRole('region', { name: 'Primarschule', exact: true });
    await expect(level.getByTestId('chores.rules.line')).toHaveText(
      'Jede Klasse · Schulwochen · einmal pro Woche · Eltern informiert',
    );
    await level.getByTestId('chores.rules.edit').click();
    await karin.getByTestId('chores.rules.group').selectOption('level');
    await karin.getByTestId('chores.rules.period').selectOption({ label: 'eine ganze Epoche' });
    // An epoch is never checked, so the choice is left with none.
    await expect(karin.getByTestId('chores.rules.checking').locator('option')).toHaveText(['keine Kontrolle']);
    await karin.getByTestId('chores.rules.parents').uncheck();
    await shot('UJ-19.S60', 'ChoreList', karin);
    await karin.getByTestId('chores.rules.save').click();
    await expect(level.getByTestId('chores.rules.line')).toHaveText(
      'Die Stufe an einem Standort · eine ganze Epoche · keine Kontrolle · ohne Eltern',
    );

    await useSession(page, 'lukas');
    await openChores(page, 'daysheet');
    await page.getByTestId('chores.level').selectOption({ label: 'Primarschule' });
    await page.getByTestId('chores.view.items').click();
    const add = async (name: string, more: () => Promise<void>) => {
      await page.getByTestId('chores.add').click();
      await page.getByTestId('chores.name').fill(name);
      await more();
      await page.getByTestId('chores.save').click();
      await expect(page.getByTestId('chores.item').filter({ hasText: name })).toBeVisible();
    };
    await add('Garderobe', () => page.getByTestId('chores.seats').fill('2'));
    await add('Abfall', async () => {
      for (const day of [1, 2, 4, 5]) await page.getByTestId(`chores.weekday.${day}`).click();
      await page.getByTestId('chores.seats').fill('1');
      await shot('UJ-19.S60', 'ChoreList');
    });
    await add('Springer:in', () => page.getByTestId('chores.kind.standsIn').check());
    await expect(page.getByTestId('chores.item').filter({ hasText: 'Abfall' })).toContainText('Mi · 1 Kind');

    await page.getByTestId('chores.view.people').click();
    await expect(page.getByTestId('chores.open')).toHaveText('Noch offen: 24');
    const give = async (child: string, chore: string, open: number) => {
      await page.getByLabel(child, { exact: true }).selectOption({ label: chore });
      await expect(page.getByTestId('chores.open')).toHaveText(`Noch offen: ${open}`);
    };
    await give('Leo Keller', 'Garderobe', 23);
    await give('Mael Wyss', 'Garderobe', 22);
    await give('Anna Nussbaum', 'Springer:in', 21);
    await give('Lea Pfister', 'Kein Ämtli', 20);
    const [garderobe, abfall] = ['Garderobe', 'Abfall'].map((t) =>
      page.getByTestId('chores.overview').filter({ hasText: t }),
    );
    await expect(garderobe!).toContainText('Leo Keller');
    await expect(garderobe!).toContainText('Mael Wyss');
    await expect(garderobe!.getByTestId('chores.missing')).toHaveCount(0);
    await expect(abfall!.getByTestId('chores.missing')).toHaveText('1 fehlt');
    await shot('UJ-19.S60', 'ChoreList');

    // The next epoch begins empty, with the same list and what everybody had.
    await page.getByTestId('chores.term').selectOption({ label: 'Epoche 4' });
    await expect(page.getByTestId('chores.open')).toHaveText('Noch offen: 24');
    await expect(page.getByTestId('chores.overview')).toHaveCount(3);
    await expect(page.getByTestId('chores.person').filter({ hasText: 'Leo Keller' })).toContainText(
      'Vorher: Garderobe',
    );
    await page.reload();
    await expect(page.getByTestId('chores.term').locator('option:checked')).toHaveText('Epoche 4');
    await expect(page.getByTestId('chores.level').locator('option:checked')).toHaveText('Primarschule');
    await expect(page.getByTestId('chores.person').filter({ hasText: 'Leo Keller' })).toContainText(
      'Vorher: Garderobe',
    );
  });
});
