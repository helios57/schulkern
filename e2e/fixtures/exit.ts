import { type Page, expect } from '@playwright/test';
import { firstValueFrom } from 'rxjs';
import { MasterDataServiceDefinition, PersonKind, PersonStatus } from '../../frontend/src/gen/schulkern/core/v1/people';
import { StaffServiceDefinition } from '../../frontend/src/gen/schulkern/core/v1/staff';
import type { Server } from './harness';
import { type RawRpc, rawRpc } from './rpc';
import { seed } from './seed';

/** What the journeys about a staff member's exit and her two roles share (UJ-11.S4, S5, S41, S49, E4, E40, E49). */
const people = MasterDataServiceDefinition;

export const PETRA = seed.roster.staff.find((s) => s.name === 'Petra Lang')!;

/**
 * Lukas Meier's daughter Mia joins the Kindergarten (class teacher and coach Miriam Hofer): the office enters her with
 * his address, so his one account is a teacher's and a father's (the precondition of UJ-11). `office` is signed in.
 */
export async function lukasHasMia(office: Page, server: Server): Promise<void> {
  const { lukas } = seed.people;
  const rpc = await rawRpc(office.request, server.url);
  try {
    const list = await firstValueFrom(rpc.transport.request(people, people.methods.listClasses, {}));
    await firstValueFrom(
      rpc.transport.request(people, people.methods.createStudent, {
        idempotencyKey: crypto.randomUUID(),
        firstName: 'Mia',
        lastName: 'Meier',
        birthDate: undefined,
        enteredOn: undefined,
        locale: 'de-CH',
        email: '',
        grade: 1,
        classId: list.classes.find((c) => c.name === 'Basisstufe')!.id,
        coachUserId: '',
        guardians: [{ firstName: lukas.firstName, lastName: lukas.lastName, email: lukas.email, trialAddress: false }],
      }),
    );
  } finally {
    rpc.close();
  }
}

/** Opens a staff member's page from the people list. */
export async function openStaffPage(page: Page, name: string): Promise<void> {
  await page.goto('/people?kind=staff');
  await page.getByTestId('people.list.search').fill(name);
  await expect(page.getByTestId('people.list.row')).toHaveCount(1);
  await page.getByTestId('people.list.name').click();
  await expect(page.getByTestId('people.person.name')).toHaveText(name);
}

/** Fills in the exit form that is open: the last day (DD.MM.YYYY) and the successor. */
export async function fillExit(page: Page, day: string, successor: string): Promise<void> {
  await page.getByTestId('people.exit.lastDay').fill(day);
  const option = page.getByTestId('people.exit.successor').locator('option').filter({ hasText: successor });
  await page.getByTestId('people.exit.successor').selectOption((await option.getAttribute('value'))!);
}

/** Plans somebody's exit with a successor over the raw RPC of a school admin; the answer finds staff members by name. */
export async function planExit(
  rpc: RawRpc,
  leaver: string,
  successor: string,
  lastDay: { year: number; month: number; day: number },
): Promise<{ id: (name: string) => string }> {
  const { rows } = await firstValueFrom(
    rpc.transport.request(people, people.methods.listPeople, {
      kind: PersonKind.PERSON_KIND_STAFF,
      query: '',
      classId: '',
      status: PersonStatus.PERSON_STATUS_UNSPECIFIED,
      limit: 500,
      siteId: '',
    }),
  );
  const id = (name: string) => rows.find((r) => `${r.firstName} ${r.lastName}` === name)!.id;
  const { exit, warnings } = await firstValueFrom(
    rpc.transport.request(StaffServiceDefinition, StaffServiceDefinition.methods.planStaffExit, {
      idempotencyKey: crypto.randomUUID(),
      userId: id(leaver),
      successorUserId: id(successor),
      lastDay,
      message: '',
      overrideReason: '',
      version: 0n,
      replacementUserId: '',
    }),
  );
  expect(warnings).toEqual([]);
  expect(exit?.successorName).toBe(successor);
  return { id };
}
