import { type Page, expect } from '@playwright/test';
import { firstValueFrom } from 'rxjs';
import { MasterDataServiceDefinition as people } from '../../frontend/src/gen/schulkern/core/v1/people';
import type { Server } from './harness';
import type { Mail } from './mail';
import type { RawRpc } from './rpc';

/** The office invites the people with these IDs. */
export async function invite(rpc: RawRpc, ids: string[]): Promise<void> {
  const sent = await firstValueFrom(
    rpc.transport.request(people, people.methods.invitePeople, { idempotencyKey: crypto.randomUUID(), ids }),
  );
  expect(sent.sent).toBe(ids.length);
}

/** Opens the newest invitation of the address and accepts it: the page is signed in then. */
export async function acceptInvitation(page: Page, server: Server, mail: Mail, email: string): Promise<void> {
  await server.quiesce();
  const [message] = await mail.to(email);
  const link = /https?:\/\/[^\s/]+\/invite#[\w-]{43}(?=\s|$)/.exec(message!.text);
  expect(link, `the invitation of ${email}`).not.toBeNull();
  await page.goto(link![0]);
  await page.getByTestId('auth.invite.accept').click();
  await page.getByTestId('auth.invite.finish').click();
  await expect(page).toHaveURL('/');
}
