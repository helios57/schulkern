import type { Locator, Page } from '@playwright/test';
import { firstValueFrom } from 'rxjs';
import { PermissionServiceDefinition } from '../../frontend/src/gen/schulkern/core/v1/permissions';
import { expect } from '../fixtures';
import { FULL, call, key, rights } from './comm';
import type { Server } from './harness';
import { NORAH, childId } from './lists';
import { withRpc } from './health';
import type { Mail } from './mail';
import { acceptInvitation, invite } from './invitation';
import { seed } from './seed';

// What the families allow (slice 9B.20; UJ-17.S194 to S197): what the steps before the one that is tested have written, through the calls of the people.

export const permissions = PermissionServiceDefinition;
export const LEVEL = 'Orientierungsschule';
/** The two questions about photos, as their calls name them, and the first one as the pages do. */
export const SCHOOL = 'Schulintern';
export const PUBLIC = 'Öffentlich';
export const PHOTOS = `Fotos und Videos: ${SCHOOL}`;
export const VILLAGE = {
  name: 'Dorf am Mittag',
  text: 'Darf dein Kind über Mittag ins Dorf gehen?',
  options: ['Nicht erlaubt', 'Nur im Einzelfall', 'Erlaubt'],
};

/** Mirjam may consent for these children; the roster import gives nobody the right. */
export async function mayConsent(admin: Page, server: Server, ...children: string[]): Promise<void> {
  for (const child of children) await rights(admin, server, seed.people.mirjam.name, child, FULL);
}

/** Nora has accepted her invitation, and her page is open. */
export async function noraSignsIn(admin: Page, page: Page, server: Server, mail: Mail): Promise<void> {
  await withRpc(admin, server, async (rpc) => invite(rpc, [await childId(rpc, NORAH.name)]));
  await acceptInvitation(page, server, mail, seed.people.nora.email);
}

/** The school asks on Nora's level alone about the village, and the children there about the photos inside the school too. */
export async function schoolAsks(admin: Page, server: Server): Promise<void> {
  const { topics } = await call(admin, server, permissions, 'getPermissionSettings', {});
  const photos = topics.find((t) => t.photo)!;
  const levels = photos.levels.map((l) => ({ ...l, childAnswers: l.name === LEVEL }));
  const save = { askAgain: false };
  await call(admin, server, permissions, 'savePermissionTopic', {
    ...save,
    idempotencyKey: key(),
    topic: { ...photos, levels },
  });
  const topic = {
    name: VILLAGE.name,
    description: VILLAGE.text,
    options: VILLAGE.options,
    offered: true,
    levels: levels.map((l) => ({ ...l, asked: l.name === LEVEL, childAnswers: false })),
  };
  await call(admin, server, permissions, 'savePermissionTopic', { ...save, idempotencyKey: key(), topic });
}

/** The person of the page answers for a child, or for herself. */
export async function answer(page: Page, server: Server, child: string, topic: string, choice: number): Promise<void> {
  const { children } = await call(page, server, permissions, 'listPermissions', {});
  const of = children.find((c) => c.name === child)!;
  const asked = of.topics.find((t) => t.name === topic)!;
  await call(page, server, permissions, 'answerPermission', {
    idempotencyKey: key(),
    studentId: of.studentId,
    topicId: asked.topicId,
    choice,
    textVersion: asked.textVersion,
  });
}

/** The office takes over everything that waits, over one connection: a session has 30 tickets a minute. */
export async function takeOver(office: Page, server: Server): Promise<void> {
  await withRpc(office, server, async (rpc) => {
    const { listAllowed, takeOverPermissions } = permissions.methods;
    const { requests } = await firstValueFrom(
      rpc.transport.request(permissions, listAllowed, listAllowed.requestType.fromPartial({})),
    );
    const all = { idempotencyKey: key(), requestIds: requests.map((r) => r.id) };
    await firstValueFrom(
      rpc.transport.request(permissions, takeOverPermissions, takeOverPermissions.requestType.fromPartial(all)),
    );
  });
}

/** One topic on the page of the family, by its name; `of` is the card of one child where the page has several. */
export const topic = (page: Page, name: string, of: Page | Locator = page): Locator =>
  of
    .getByTestId('permissions.topic')
    .filter({ has: page.getByTestId('permissions.topic.name').getByText(name, { exact: true }) });

/** The card of a child on the page of her guardian. */
export const childCard = (page: Page, child: string): Locator =>
  page
    .getByTestId('permissions.child')
    .filter({ has: page.getByTestId('permissions.child.name').getByText(child, { exact: true }) });

/** Chooses an answer in a topic and saves it. */
export async function choose(row: Locator, says: string): Promise<void> {
  await row.getByLabel(says, { exact: true }).check();
  await row.getByTestId('permissions.save').click();
}

/** A child of the list. */
export const childRow = (page: Page, name: string): Locator =>
  page
    .getByTestId('allowed.child')
    .filter({ has: page.getByTestId('allowed.child.name').getByText(name, { exact: true }) });

export async function openPermissions(page: Page): Promise<void> {
  await page.goto('/account');
  await page.getByTestId('account.permissions').click();
  await expect(page).toHaveURL('/permissions');
}
