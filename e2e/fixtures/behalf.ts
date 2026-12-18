import { type Page, expect } from '@playwright/test';
import { firstValueFrom } from 'rxjs';
import { MasterDataServiceDefinition, PersonKind, PersonStatus } from '../../frontend/src/gen/schulkern/core/v1/people';
import { ModuleKind } from '../../frontend/src/gen/schulkern/epochs/v1/modules';
import { PlanServiceDefinition } from '../../frontend/src/gen/schulkern/epochs/v1/plans';
import type { Server } from './harness';
import { inviteLinkIn } from './invite';
import type { Mail } from './mail';
import { type RawRpc, rawRpc } from './rpc';
import { type RosterStudent, seed } from './seed';
import { createModule, epochOf, offer, setRules, studentId } from './warnings';
import { clickIfNarrow } from './viewport';

/**
 * The preconditions of the journeys of enrolling on a student's behalf (milestone 2C.3) as a test writes
 * them through the domain services: students who accept their invitation, offerings in free windows of
 * Epoch 2, and the picks of a page. The day is the journey's, 2026-10-06 (the Epoch 2 window is open).
 */
const plans = PlanServiceDefinition;

export const student = (name: string): RosterStudent => seed.roster.students.find((s) => s.name === name)!;
export const guardian = (name: string) => seed.roster.guardians.find((g) => g.name === name)!;

export const LUCA = student('Luca Bianchi');
export const BEN = student('Ben Kaufmann');
export const NICOLE = guardian('Nicole Kaufmann');
export const STEFAN = guardian('Stefan Bucher');

/** A student who was only invited accepts the invitation on `page`: from then on she has an active account. */
export async function studentAccepts(
  office: Page,
  page: Page,
  server: Server,
  mail: Mail,
  who: RosterStudent,
): Promise<void> {
  const people = MasterDataServiceDefinition;
  const rpc = await rawRpc(office.request, server.url);
  try {
    const list = await firstValueFrom(
      rpc.transport.request(people, people.methods.listPeople, {
        kind: PersonKind.PERSON_KIND_STUDENT,
        query: who.lastName,
        classId: '',
        status: PersonStatus.PERSON_STATUS_UNSPECIFIED,
        limit: 100,
        siteId: '',
      }),
    );
    const id = list.rows.find((r) => r.firstName === who.firstName && r.lastName === who.lastName)!.id;
    await firstValueFrom(
      rpc.transport.request(people, people.methods.invitePeople, { idempotencyKey: crypto.randomUUID(), ids: [id] }),
    );
  } finally {
    rpc.close();
  }
  await server.quiesce();
  const [message] = await mail.to(who.email);
  await page.goto(inviteLinkIn(message!));
  await page.getByTestId('auth.invite.accept').click();
  await page.getByTestId('auth.invite.finish').click();
  await expect(page).toHaveURL('/');
}

/** An offering to write: a new module (weekly hours in tenths) offered by a teacher in one window of a weekday. */
export interface Spec {
  title: string;
  teacher: string;
  weekday: number;
  window: number;
  tenths?: number;
  max?: number;
  /** The grade range of the module's rule (HarmoS numbers). */
  grade?: [number, number];
  subject?: string;
}

/** Creates and releases the offerings of Epoch 2; returns their IDs by title. */
export async function offerAll(admin: RawRpc, specs: readonly Spec[]): Promise<Record<string, string>> {
  const epoch = (await epochOf(admin, 2)).id;
  const out: Record<string, string> = {};
  for (const s of specs) {
    const module = await createModule(admin, s.title, s.subject ?? '', ModuleKind.MODULE_KIND_GUIDED, s.tenths ?? 40);
    if (s.grade) await setRules(admin, module, [{ grade: s.grade }]);
    out[s.title] = await offer(admin, module, s.teacher, {
      epochId: epoch,
      weekday: s.weekday,
      firstWindow: s.window,
      lastWindow: s.window,
      maxParticipants: s.max ?? 0,
    });
  }
  return out;
}

/** The plan of a student as a staff member's page reads it (on behalf). */
export async function planFor(page: Page, server: Server, studentId: string) {
  const rpc = await rawRpc(page.request, server.url);
  try {
    return (await firstValueFrom(rpc.transport.request(plans, plans.methods.getPlan, { studentId, epochId: '' })))
      .plan!;
  } finally {
    rpc.close();
  }
}

/** The ID of a student of the roster as the school admin's picker finds her. */
export const idOf = studentId;

/** A cell of the planner by weekday (1 Monday) and window. */
export const cell = (page: Page, weekday: number, position: number) =>
  page.locator(`[data-e2e="plan.cell"][data-day="${weekday}"][data-window="${position}"]`);

/** The radio of an offering in a planner cell, by its title. */
export const option = (page: Page, weekday: number, position: number, title: string) =>
  cell(page, weekday, position)
    .getByTestId('plan.option')
    .filter({ has: page.getByTestId('plan.option.title').getByText(title, { exact: true }) });

/** Shows a weekday: below 900 px through its tab. */
export async function showDay(page: Page, weekday: number): Promise<void> {
  const tab = page.getByTestId('plan.day').nth(weekday - 1);
  await clickIfNarrow(tab);
}
