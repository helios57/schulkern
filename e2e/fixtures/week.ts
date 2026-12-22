import type { Page } from '@playwright/test';
import { expect } from '@playwright/test';
import { firstValueFrom } from 'rxjs';
import { MasterDataServiceDefinition, PersonKind, PersonStatus } from '../../frontend/src/gen/schulkern/core/v1/people';
import { PlanServiceDefinition } from '../../frontend/src/gen/schulkern/epochs/v1/plans';
import { inviteLinkIn, newestInvitation, sendInvitation } from './invite';
import type { Server } from './harness';
import type { Mail } from './mail';
import type { RawRpc } from './rpc';

/**
 * The preconditions and helpers of the journeys that look at *Meine Woche* (slice 2C.4, board MyWeek),
 * written through the domain services as the school admin (AGENTS.md §6.8).
 */
const plans = PlanServiceDefinition;

/** A cell of *Meine Woche* by weekday (1 Monday) and window. */
export const weekCell = (page: Page, weekday: number, position: number) =>
  page.locator(`[data-e2e="week.cell"][data-day="${weekday}"][data-window="${position}"]`);

/** Shows Epoch 2 in *Meine Woche* (the running Epoch 1 is the first look): the switcher's second button. */
export async function showEpoch2(page: Page): Promise<void> {
  await page.getByTestId('week.epoch.2').click();
  await expect(page.getByTestId('week.over')).toContainText('Epoche 2');
}

/** The IDs of every student of the school, by "First Last", as the people list gives them. */
export async function studentIds(admin: RawRpc): Promise<Map<string, string>> {
  const people = MasterDataServiceDefinition;
  const list = await firstValueFrom(
    admin.transport.request(people, people.methods.listPeople, {
      kind: PersonKind.PERSON_KIND_STUDENT,
      query: '',
      classId: '',
      status: PersonStatus.PERSON_STATUS_UNSPECIFIED,
      limit: 100,
      siteId: '',
    }),
  );
  return new Map(list.rows.map((r) => [`${r.firstName} ${r.lastName}`, r.id]));
}

/** The school admin enrols a student on her behalf (the entry is accepted at once); returns the enrolment's status. */
export async function enrolFor(admin: RawRpc, studentId: string, offeringId: string): Promise<number> {
  const answer = await firstValueFrom(
    admin.transport.request(plans, plans.methods.enrol, {
      idempotencyKey: crypto.randomUUID(),
      studentId,
      offeringId,
      replaceEnrolmentId: '',
      studentNote: '',
      alternativeOfferingId: '',
      trial: false,
    }),
  );
  return answer.enrolment!.status;
}

/** Enrols students one batch of four at a time (a socket carries eight streams). */
export async function enrolAllFor(admin: RawRpc, pairs: readonly (readonly [string, string])[]): Promise<void> {
  for (let i = 0; i < pairs.length; i += 4) {
    await Promise.all(pairs.slice(i, i + 4).map(([student, offering]) => enrolFor(admin, student, offering)));
  }
}

/** The office invites a guardian (of the status given) from the people list; she accepts the invitation on `page` and has an active account. */
export async function guardianAccepts(
  office: Page,
  page: Page,
  server: Server,
  mail: Mail,
  who: { name: string; email: string },
  status = 'Eingeladen',
): Promise<void> {
  await sendInvitation(office, who.name, status);
  await page.goto(inviteLinkIn(await newestInvitation(server, mail, who.email, 1)));
  await page.getByTestId('auth.invite.accept').click();
  await page.getByTestId('auth.invite.finish').click();
  await expect(page).toHaveURL('/');
}
