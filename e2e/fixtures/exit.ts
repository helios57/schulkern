import { type Page, expect } from '@playwright/test';
import { firstValueFrom } from 'rxjs';
import { MasterDataServiceDefinition } from '../../frontend/src/gen/schulkern/core/v1/people';
import type { Server } from './harness';
import { rawRpc } from './rpc';
import { seed } from './seed';

/** What the journeys about a staff member's exit and her two roles share (UJ-11.S4, S5, S41, E4, E40). */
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
        locale: 'de-CH',
        email: '',
        grade: 1,
        classId: list.classes.find((c) => c.name === 'Basisstufe')!.id,
        coachUserId: '',
        guardians: [{ firstName: lukas.firstName, lastName: lukas.lastName, email: lukas.email }],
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
