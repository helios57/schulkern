import type { Page } from '@playwright/test';
import { expect } from '@playwright/test';
import {
  GuardianFlags,
  MasterDataServiceDefinition,
  PersonKind,
} from '../../frontend/src/gen/schulkern/core/v1/people';
import { PickupServiceDefinition } from '../../frontend/src/gen/schulkern/core/v1/pickup';
import { call, key, personId } from './comm';
import type { Server } from './harness';
import { seed } from './seed';

// The families of UJ-10 (slice 9B.2): a pickup restriction, the page of a child, and Lina Graf with her parents.

/** The page of a child in the office's view. */
export async function openChild(office: Page, server: Server, name: string): Promise<string> {
  const id = await personId(office, server, PersonKind.PERSON_KIND_STUDENT, name);
  await office.goto(`/people/${id}`);
  await expect(office.getByTestId('people.person.name')).toHaveText(name);
  return id;
}

/** The school admin records that a guardian may not collect the child, from today on. */
export async function restrict(admin: Page, server: Server, child: string, guardian: string): Promise<string> {
  const saved = await call(admin, server, PickupServiceDefinition, 'savePickupRestriction', {
    idempotencyKey: key(),
    studentId: await personId(admin, server, PersonKind.PERSON_KIND_STUDENT, child),
    guardianId: await personId(admin, server, PersonKind.PERSON_KIND_GUARDIAN, guardian),
    reference: 'KESB 2027-014',
  });
  return saved.restrictionId;
}

/** The office adds Lina Graf with her mother Anna and her father Daniel, who is only informed (PROFILES, UP-14); returns Lina's ID. */
export async function addLina(admin: Page, server: Server): Promise<string> {
  const { lina, anna, daniel } = seed.roster.additions;
  const people = MasterDataServiceDefinition;
  const { classes } = await call(admin, server, people, 'listClasses', {});
  const { id } = await call(admin, server, people, 'createStudent', {
    idempotencyKey: key(),
    firstName: lina.firstName,
    lastName: lina.lastName,
    locale: 'de-CH',
    grade: lina.grade!,
    classId: classes.find((c) => c.name === lina.class)!.id,
    guardians: [anna, daniel].map((g) => ({ firstName: g.firstName, lastName: g.lastName, email: g.email! })),
  });
  const { person } = await call(admin, server, people, 'getPerson', { id });
  const link = person!.guardians.find((g) => g.name === daniel.name)!;
  await call(admin, server, people, 'setGuardianFlags', {
    idempotencyKey: key(),
    reason: 'Entscheid vom Januar',
    studentId: id,
    guardianId: link.guardianId,
    rowVersion: link.rowVersion,
    flags: GuardianFlags.fromPartial({ infoOnly: true }),
  });
  return id;
}

/** Invites the guardians of a child whose accounts wait for it. */
export async function inviteGuardians(admin: Page, server: Server, child: string, names: string[]): Promise<void> {
  const { person } = await call(admin, server, MasterDataServiceDefinition, 'getPerson', { id: child });
  const ids = person!.guardians.filter((g) => names.includes(g.name)).map((g) => g.guardianId);
  await call(admin, server, MasterDataServiceDefinition, 'invitePeople', { idempotencyKey: key(), ids });
}

/** Everything the page shows, for the words a person must not find on it. */
export const textOf = (page: Page): Promise<string> => page.locator('body').innerText();

/** What nobody finds who is named by a restriction. */
export const SECRET = /Abholverbot|KESB|Verbot|gesperrt/i;
