import { type Page, expect } from '@playwright/test';
import type { Server } from './harness';
import type { Mail, Message } from './mail';

/** The sign-in link of a mail: the app's confirm page with the token as the fragment. */
export function linkIn(message: Message): string {
  const link = /https?:\/\/[^\s/]+\/login\/confirm#[\w-]{43}(?=\s|$)/.exec(message.text);
  expect(link, `the mail holds a sign-in link:\n${message.text}`).not.toBeNull();
  return link![0];
}

/**
 * Signs a person in for real, on the page's browser context: the address is typed into the login
 * page, the link is read from Mailpit and confirmed with a click. The page ends on the start page
 * of the signed-in shell.
 */
export async function signIn(page: Page, server: Server, mail: Mail, email: string): Promise<void> {
  const before = (await mail.to(email)).length;
  await page.goto('/login');
  await page.getByTestId('auth.login.email').fill(email);
  await page.getByTestId('auth.login.send').click();
  await expect(page).toHaveURL('/login/sent');
  await server.quiesce();
  const mails = await mail.to(email);
  expect(mails, 'one new sign-in link').toHaveLength(before + 1);
  await page.goto(linkIn(mails[0]!));
  await page.getByTestId('auth.confirm.submit').click();
  await expect(page).toHaveURL('/');
}
