import type { Locator, Page } from '@playwright/test';
import { expect } from '../fixtures';

// The documents the school needs of a child (slice 9B.47; UJ-17.S200 to S203) and of the team (slice 9B.48; UJ-17.S204 to S207).

/** An invented certificate as a guardian has it on her phone. */
export const CERTIFICATE = {
  name: 'Zahnkontrolle.pdf',
  mimeType: 'application/pdf',
  buffer: Buffer.from('%PDF-1.4\nZahnkontrolle bestanden\n%%EOF\n'),
};

/** Opens the documents of the family from the card of a child on *Start*. */
export async function openPapers(page: Page, child: string): Promise<void> {
  await page.goto('/');
  await page
    .getByTestId('shell.child')
    .filter({ has: page.getByTestId('shell.child.name').getByText(child) })
    .getByTestId('shell.child.papers')
    .click();
  await expect(page.getByTestId('documents.child.name').first()).toBeVisible();
}

/** One kind on the page of a child, or below a child's name on the page of the family. */
export const kindOf = (place: Page | Locator, name: string): Locator =>
  place.getByTestId('documents.kind').filter({ hasText: name });

/** A child on the page of the family. */
export const childOf = (page: Page, name: string): Locator =>
  page.getByTestId('documents.child').filter({ has: page.getByTestId('documents.child.name').getByText(name) });

/** The office files a document itself; it counts at once. */
export async function fileIt(page: Page, kind: string, day = ''): Promise<void> {
  const card = kindOf(page, kind);
  await card.getByTestId('documents.send').click();
  if (day) await card.getByTestId('documents.day').fill(day);
  await card.getByTestId('documents.upload').setInputFiles(CERTIFICATE);
  await expect(card.getByTestId('documents.done')).toHaveText('Abgelegt.');
}

/** A member of the team opens her own documents from the menu of her account. */
export async function openOwn(page: Page): Promise<Locator> {
  await page.getByTestId('shell.account.open').click();
  await page.getByTestId('shell.account.papers').click();
  const own = page.getByTestId('documents.own');
  await expect(own.getByTestId('documents.child.name')).toHaveText('Meine Dokumente');
  return own;
}
