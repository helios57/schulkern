import { ChoreChecking, ChorePeriod } from '../../../frontend/src/gen/schulkern/core/v1/chores';
import { expect, test } from '../../fixtures';
import { reportAbsent } from '../../fixtures/absences';
import { choreList, duty, openChores } from '../../fixtures/chores';
import { signIn, useSession } from '../../fixtures/login';
import { seed } from '../../fixtures/seed';

// UJ-19.S61: somebody is missing and another child stands in (issue 520; REQ-CUST-OPS-041; board ChoreList). It needs the epochs and the absences.

test.describe('UJ-19 standing in', () => {
  test('Leo is ill: Anna is proposed, taken over, and Rafael takes the place instead @UJ-19.S61 @phone', async ({
    page,
    newPage,
    server,
    mail,
    shot,
  }) => {
    const [karin, mirjam] = [await newPage(), await newPage()];
    await useSession(karin, 'karin');
    const rules = {
      byLevel: true,
      period: ChorePeriod.CHORE_PERIOD_EPOCH,
      checking: ChoreChecking.CHORE_CHECKING_NONE,
    };
    await choreList(karin, server, 'Primarschule', rules, [
      { name: 'Garderobe', seats: 1 },
      { name: 'Springer:in', standsIn: true },
    ]);
    await useSession(page, 'lukas');
    await openChores(page);
    await page.getByTestId('chores.level').selectOption({ label: 'Primarschule' });
    await page.getByTestId('chores.view.people').click();
    for (const [child, chore, open] of [
      ['Leo Keller', 'Garderobe', 23],
      ['Anna Nussbaum', 'Springer:in', 22],
    ] as const) {
      await page.getByLabel(child, { exact: true }).selectOption({ label: chore });
      await expect(page.getByTestId('chores.open')).toHaveText(`Noch offen: ${open}`);
    }
    await page.getByTestId('chores.view.day').click();
    const garderobe = duty(page, 'Garderobe').getByTestId('chores.doer');
    await expect(garderobe).toHaveText(['Leo K.']);

    // The family reports him ill: the open page shows it, with a proposal.
    await signIn(mirjam, server, mail, seed.people.mirjam.email);
    const today = { year: 2027, month: 1, day: 11 };
    await reportAbsent(mirjam, server, { firstName: 'Leo', first: today, last: today, note: '' });
    await expect(garderobe).toHaveCount(2);
    await expect(garderobe.nth(0)).toContainText('nicht da');
    await expect(garderobe.nth(1)).toContainText('Anna N.');
    await expect(garderobe.nth(1)).toContainText('Vorschlag');
    await shot('UJ-19.S61', 'ChoreList');
    await garderobe.nth(1).getByTestId('chores.confirm').click();
    await expect(garderobe.nth(1)).toContainText('springt ein');

    // Another child instead.
    await garderobe.nth(1).getByTestId('chores.remove').click();
    await expect(garderobe.nth(1)).toContainText('Vorschlag');
    await duty(page, 'Garderobe')
      .getByTestId('chores.give')
      .selectOption({ label: 'Rafael Oberli noch nicht abgehakt' });
    await expect(garderobe.nth(1)).toContainText('Rafael O.');
    await expect(garderobe.nth(1)).toContainText('springt ein');
    await expect(garderobe).toHaveCount(2);
    await shot('UJ-19.S61', 'ChoreList');
  });
});
