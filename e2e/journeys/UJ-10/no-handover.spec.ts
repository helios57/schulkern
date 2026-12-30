import { expect, test } from '../../fixtures';
import { MAEL, RETO } from '../../fixtures/comm';
import { openChild } from '../../fixtures/family';
import { signIn, useSession } from '../../fixtures/login';
import { seed } from '../../fixtures/seed';
import { guardianAccepts } from '../../fixtures/week';

// UJ-10.S50 (boards PersonDetail and Guardians; REQ-CUST-SAFE-012): the office notes whom a child is not handed over to; it is a hint in red.

test.describe('UJ-10 not handed over to', () => {
  test('noted for a parent and for somebody else, and removed @UJ-10.S50 @phone', async ({
    page,
    server,
    mail,
    newPage,
    shot,
  }) => {
    await useSession(page, 'karin');
    const father = await newPage();
    await guardianAccepts(page, father, server, mail, RETO);
    const claudia = await newPage();
    await signIn(claudia, server, mail, seed.people.claudia.email);
    await claudia.getByTestId('pickup.search').fill(MAEL.name);
    const allowed = claudia.getByTestId('pickup.person.name');
    await expect(allowed.filter({ hasText: RETO.name })).toHaveCount(1);
    await expect(claudia.getByTestId('pickup.notTo')).toHaveCount(0);

    await openChild(page, server, MAEL.name);
    const card = page.getByTestId('noHandover');
    await card.getByTestId('noHandover.guardian').selectOption({ label: RETO.name });
    await card.getByTestId('noHandover.add').click();
    await expect(card.getByTestId('noHandover.name')).toHaveText(['Nicht an Reto Wyss übergeben']);
    await card.getByTestId('noHandover.person').fill('Peter Muster');
    await card.getByTestId('noHandover.add').click();
    await expect(card.getByTestId('noHandover.name')).toHaveText([
      'Nicht an Peter Muster übergeben',
      'Nicht an Reto Wyss übergeben',
    ]);
    await shot('UJ-10.S50', 'PersonDetail');

    // Whoever hands Mael over sees it at once, without a reason.
    await expect(claudia.getByTestId('pickup.notTo')).toHaveText([
      'Nicht an Peter Muster übergeben',
      'Nicht an Reto Wyss übergeben',
    ]);
    await expect(allowed.filter({ hasText: RETO.name })).toHaveCount(0);
    await shot('UJ-10.S50', 'Guardians', claudia);

    // It is a hint: Reto still has his child, and nobody told him.
    await father.goto('/');
    await expect(father.getByTestId('shell.child.name')).toHaveText([MAEL.name]);
    await expect(father.getByTestId('shell.bell.count')).toHaveCount(0);

    await card.getByRole('button', { name: 'Hinweis zu Reto Wyss entfernen' }).click();
    await expect(card.getByTestId('noHandover.name')).toHaveText(['Nicht an Peter Muster übergeben']);
    await expect(claudia.getByTestId('pickup.notTo')).toHaveText(['Nicht an Peter Muster übergeben']);
    await expect(allowed.filter({ hasText: RETO.name })).toHaveCount(1);
  });
});
