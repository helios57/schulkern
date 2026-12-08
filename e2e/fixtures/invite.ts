import type { Page } from '@playwright/test';
import { expect } from '@playwright/test';
import type { Message } from './mail';

// The invitation as the office sends it and the invited person receives it (UJ-01, UJ-11): shared by
// the journeys that start with an invitation.

/** The invitation link of a mail: the app's invitation page with the token as the fragment. */
export function inviteLinkIn(message: Message): string {
  const link = /https?:\/\/[^\s/]+\/invite#[\w-]{43}(?=\s|$)/.exec(message.text);
  expect(link, `the mail holds an invitation link:\n${message.text}`).not.toBeNull();
  return link![0];
}

/** The office sends one guardian her invitation from the people list: search, choose, send. */
export async function sendInvitation(page: Page, name: string, status: string): Promise<void> {
  await page.goto('/people?kind=guardians');
  await page.getByTestId('people.list.search').fill(name);
  const row = page.getByTestId('people.list.row');
  await expect(row).toHaveCount(1);
  await expect(row.getByTestId('people.list.status.chip')).toHaveText(status);
  await row.getByTestId('people.list.select').check();
  await expect(page.getByTestId('people.list.selection.count')).toHaveText('1 ausgewählt');
  await expect(page.getByTestId('people.list.invite')).toHaveText('Einladung senden (1)');
  await page.getByTestId('people.list.invite').click();
  await expect(page.getByTestId('people.list.sent')).toHaveText('1 Einladung gesendet');
  await expect(page.getByTestId('people.list.selection')).toHaveCount(0);
  await expect(row.getByTestId('people.list.status.chip')).toHaveText('Eingeladen');
}

/** The newest invitation mail of an address after the job ran, with the count it must make. */
export async function newestInvitation(
  server: { quiesce: () => Promise<void> },
  mail: { to: (a: string) => Promise<Message[]> },
  email: string,
  count: number,
): Promise<Message> {
  await server.quiesce();
  const mails = await mail.to(email);
  expect(mails, `${count} invitation mail(s) to ${email}`).toHaveLength(count);
  return mails[0]!;
}
