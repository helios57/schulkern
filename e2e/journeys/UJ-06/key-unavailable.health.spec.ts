import { expect, test } from '../../fixtures';
import { FLAG, HEALTH, PEANUTS, openHealth } from '../../fixtures/health';
import { signIn, useSession } from '../../fixtures/login';
import { seed } from '../../fixtures/seed';

// UJ-06.E7: SCHULKERN_FIELD_KEYS lost the key of Leo's entries (slice 6A.3, feature health, board HealthProfile). Nothing is shown as empty, nothing can
// be written over it, and what does not need the key is still there. The rotation of the keys is UJ-12.S5 (Go).

const { mirjam, marc } = seed.people;

test.describe('a field key is missing', () => {
  test.use({ lostFieldKey: true });

  test('Mirjam reads that the entries cannot be read and are not deleted; the operator and Marc get one email @UJ-06.E7', async ({
    page,
    server,
    mail,
    newPage,
    shot,
  }) => {
    await signIn(page, server, mail, mirjam.email);
    await openHealth(page, 'Leo');
    const broken = page.getByTestId('health.broken');
    await expect(broken).toContainText('Die Angaben von Leo lassen sich gerade nicht lesen.');
    await expect(broken).toContainText('Es ist nichts gelöscht.');
    await expect(page.getByTestId('health.data.hint')).toContainText('Nicht lesbar');
    await expect(page.getByTestId('health.data.note')).toContainText('Nicht lesbar');
    await expect(page.getByTestId('health.data.edit')).toHaveCount(0);
    // The allergy and the contacts need no key.
    await expect(page.getByTestId('health.data.allergy')).toHaveText(PEANUTS);
    await expect(page.getByTestId('health.contact.name')).toHaveText(['Mirjam Keller']);
    await shot('UJ-06.E7', 'HealthProfile');
    await page.getByTestId('health.broken.retry').click();
    await expect(broken).toBeVisible();

    // The card says what to do: call the parents. The allergy still stands on it.
    const teacher = await newPage();
    await useSession(teacher, 'lukas');
    await teacher.goto('/health/cards');
    await teacher.getByTestId('cards.row').filter({ hasText: 'Leo Keller' }).click();
    await expect(teacher.getByTestId('card.unreadable')).toHaveText(
      'Der Notfallhinweis lässt sich gerade nicht lesen. Ruf die Eltern an.',
    );
    await expect(teacher.getByTestId('card.allergy')).toHaveText(PEANUTS);
    await expect(teacher.getByTestId('card.flag')).toHaveCount(0);
    await expect(teacher.getByTestId('shell.main')).not.toContainText(FLAG);

    // Three looks, one alarm a day.
    await server.quiesce();
    const operator = (await mail.to(HEALTH.operator)).filter((m) => m.subject.startsWith('Schulkern alert: '));
    expect(operator.map((m) => m.subject)).toEqual(['Schulkern alert: CiphertextKeyUnavailable']);
    const dpo = (await mail.to(marc.email)).filter((m) => m.subject === 'Schulkern: Alarm des Zugriffsprotokolls');
    expect(dpo).toHaveLength(1);
    expect(dpo[0].text).toContain('Der Schlüssel einer gespeicherten Angabe fehlt auf dem Server.');
    for (const { text } of [...operator, ...dpo])
      for (const word of ['Leo', 'Keller', 'Erdn']) expect(text).not.toContain(word);
  });
});
