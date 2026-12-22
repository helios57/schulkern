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

/** The office sends one person her invitation from the people list (guardians unless said): search, choose, send. */
export async function sendInvitation(
  page: Page,
  name: string,
  status: string,
  kind: 'guardians' | 'students' | 'staff' = 'guardians',
): Promise<void> {
  await page.goto(`/people?kind=${kind}`);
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

/**
 * The school admin switches the sign-in with Microsoft and Google on (board SettingsSchool, as in
 * UJ-17.S22): the precondition of UJ-01 (slice 1C.4). The page must hold her session.
 */
export async function switchProvidersOn(page: Page): Promise<void> {
  await page.goto('/settings');
  const card = page.getByTestId('settings.signin');
  await card.getByTestId('settings.signin.edit').click();
  await card.getByTestId('settings.signin.microsoft.switch').click();
  await card.getByTestId('settings.signin.google.switch').click();
  await expect(card.getByTestId('settings.signin.microsoft')).toBeChecked();
  await expect(card.getByTestId('settings.signin.google')).toBeChecked();
  await card.getByTestId('settings.signin.save').click();
  await expect(card.getByTestId('settings.signin.method').getByTestId('settings.signin.method.state')).toHaveText([
    'Aktiv',
    'Aktiv',
    'Aktiv',
  ]);
}
