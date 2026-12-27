import { expect, test } from '../../fixtures';
import { signIn, useSession } from '../../fixtures/login';
import { seed } from '../../fixtures/seed';
import { drawnLine } from '../../fixtures/signature';

// UJ-11.S71 (slice 9B.51, #548; core, board Account; REQ-CUST-COMM-031): a coach keeps the picture of the own signature in the account. That nobody else reads or
// changes it, and who has none (E66): Go tests.

test('Lukas stores, replaces and removes the picture of his signature in his account @UJ-11.S71 @phone', async ({
  page,
  server,
  mail,
  newPage,
  shot,
}) => {
  await useSession(page, 'lukas');
  await page.goto('/account');
  await expect(page.getByTestId('letters.signature.none')).toBeVisible();
  // The function stands in the letters, which only the school leadership signs.
  await expect(page.getByTestId('letters.function')).toHaveCount(0);
  const choose = async () =>
    page
      .getByTestId('letters.signature.file')
      .setInputFiles({ name: 'unterschrift.png', mimeType: 'image/png', buffer: await drawnLine(page) });
  const picture = page.getByTestId('letters.signature');
  const saved = page.getByTestId('letters.signature.saved');
  await choose();
  await expect(picture).toBeVisible();
  await page.getByTestId('letters.signature.save').click();
  await expect(saved).toContainText('Gespeichert.');
  await page.reload();
  await expect(picture).toBeVisible();
  await shot('UJ-11.S71', 'Account');
  await choose();
  await page.getByTestId('letters.signature.save').click();
  await expect(saved).toContainText('Gespeichert.');
  await page.getByTestId('letters.signature.remove').click();
  await expect(saved).toBeEmpty();
  await page.getByTestId('letters.signature.save').click();
  await expect(saved).toContainText('Gespeichert.');
  await page.reload();
  await expect(page.getByTestId('letters.signature.none')).toBeVisible();

  const mirjam = await newPage();
  await signIn(mirjam, server, mail, seed.people.mirjam.email);
  await mirjam.goto('/account');
  await expect(mirjam.getByTestId('account.session').first()).toBeVisible();
  await expect(mirjam.getByTestId('letters.signature.none')).toHaveCount(0);
});
