import { type Page, expect } from '@playwright/test';
import { firstValueFrom } from 'rxjs';
import type { LocalDate } from '../../frontend/src/gen/schulkern/common/v1/types';
import { MasterDataServiceDefinition, PersonKind, PersonStatus } from '../../frontend/src/gen/schulkern/core/v1/people';
import { CoachServiceDefinition } from '../../frontend/src/gen/schulkern/epochs/v1/coach';
import { PlanServiceDefinition } from '../../frontend/src/gen/schulkern/epochs/v1/plans';
import type { RawRpc } from './rpc';
import { seed } from './seed';

/**
 * A coach's deputy (slice 2D.19; REQ-CUST-GOV-030; UJ-17.S81, E59, E60, E61, UJ-16.S35, E29): Petra Lang stands in for
 * Lukas Meier from 02.11. to 13.11.2026. The office appoints her on 2026-10-30; in the period the clock stands on
 * 2026-11-05, after it on Monday 2026-11-16.
 */
export const APPOINT_DAY = '2026-10-30T09:00:00+01:00';
export const IN_PERIOD = '2026-11-05T09:00:00+01:00';
export const SHORTENED_OVER = '2026-11-09T08:00:00+01:00';
export const AFTER_PERIOD = '2026-11-16T08:00:00+01:00';

export const PETRA = seed.roster.staff.find((s) => s.name === 'Petra Lang')!;
export const SIMON = seed.roster.staff.find((s) => s.name === 'Simon Hunziker')!;

/** The days of the appointment of UJ-17.S81. */
export const FIRST = { year: 2026, month: 11, day: 2 };
export const LAST = { year: 2026, month: 11, day: 13 };

/** The notices of UJ-17.S81: to the deputy and the coach, and to each family with the child's first name. */
export const appointed = 'Petra Lang vertritt Lukas Meier im Coaching vom 02.11. bis 13.11.2026.';
export const appointedFor = (child: string) =>
  `Vom 02.11. bis 13.11.2026 vertritt Petra Lang Lukas Meier als Coach von ${child}.`;

const people = MasterDataServiceDefinition;

/** The user ID of a teacher by name, from *Klassen und Coaches* (the office's call). */
export async function staffId(rpc: RawRpc, name: string): Promise<string> {
  const list = await firstValueFrom(rpc.transport.request(people, people.methods.getCoaching, { siteId: '' }));
  const found = list.coaches.find((c) => c.name === name);
  if (found) return found.userId;
  throw new Error(`no coach ${name}`);
}

/** The account of a staff member who coaches nobody (the secretary), by first and last name. */
export async function staffAccount(rpc: RawRpc, first: string, last: string): Promise<string> {
  const list = await firstValueFrom(
    rpc.transport.request(people, people.methods.listPeople, {
      kind: PersonKind.PERSON_KIND_STAFF,
      query: last,
      classId: '',
      status: PersonStatus.PERSON_STATUS_UNSPECIFIED,
      limit: 20,
      siteId: '',
    }),
  );
  const found = list.rows.find((r) => r.firstName === first && r.lastName === last);
  if (found) return found.id;
  throw new Error(`no staff member ${first} ${last}`);
}

/** The deputies of a coach as *Klassen und Coaches* lists them. */
export async function deputiesOf(rpc: RawRpc, coach: string) {
  const list = await firstValueFrom(rpc.transport.request(people, people.methods.getCoaching, { siteId: '' }));
  return list.coaches.find((c) => c.name === coach)?.deputies ?? [];
}

/** A raw SetCoachDeputy: '' when saved, else `<code>:<message>`. */
export async function setDeputy(
  rpc: RawRpc,
  request: { coach: string; deputy: string; first: LocalDate; last: LocalDate; id?: string },
): Promise<string> {
  try {
    await firstValueFrom(
      rpc.transport.request(people, people.methods.setCoachDeputy, {
        idempotencyKey: crypto.randomUUID(),
        deputyId: request.id ?? '',
        coachUserId: request.coach,
        deputyUserId: request.deputy,
        firstDay: request.first,
        lastDay: request.last,
        studentIds: [],
        tellFamilies: true,
      }),
    );
    return '';
  } catch (error) {
    const failure = error as { code?: number; message?: string };
    return `${failure.code}:${failure.message}`;
  }
}

/** The status code of a raw call ('ok' when it succeeded). */
async function codeOf(call: () => Promise<unknown>): Promise<string> {
  try {
    await call();
    return 'ok';
  } catch (error) {
    return String((error as { code?: number }).code);
  }
}

/** PERMISSION_DENIED as the raw client reports it. */
export const DENIED = '7';

/** A raw ConfirmPlan of the student's plan of the epoch (the coach's right). */
export function confirmPlan(rpc: RawRpc, studentId: string, epochId = ''): Promise<string> {
  const coach = CoachServiceDefinition;
  return codeOf(() =>
    firstValueFrom(
      rpc.transport.request(coach, coach.methods.confirmPlan, {
        idempotencyKey: crypto.randomUUID(),
        studentId,
        epochId,
        overrideReason: '',
        note: '',
      }),
    ),
  );
}

/** A raw Enrol on the student's behalf. */
export function enrolFor(rpc: RawRpc, studentId: string, offeringId: string): Promise<string> {
  const plans = PlanServiceDefinition;
  return codeOf(() =>
    firstValueFrom(
      rpc.transport.request(plans, plans.methods.enrol, {
        idempotencyKey: crypto.randomUUID(),
        studentId,
        offeringId,
        replaceEnrolmentId: '',
        studentNote: '',
        alternativeOfferingId: '',
        trial: false,
      }),
    ),
  );
}

/** The office appoints Petra Lang for Lukas Meier from 02.11. to 13.11.2026 (UJ-17.S81, as the setup of a later step). */
export async function appointPetra(office: RawRpc): Promise<void> {
  const answer = await setDeputy(office, {
    coach: await staffId(office, 'Lukas Meier'),
    deputy: await staffId(office, 'Petra Lang'),
    first: FIRST,
    last: LAST,
  });
  expect(answer).toBe('');
}

/** The texts of the notification list of the page's person. */
export async function noticeWhat(page: Page): Promise<string[]> {
  await page.goto('/notifications');
  await expect(page.getByTestId('notifications.list').or(page.getByTestId('notifications.empty'))).toBeVisible();
  return page.getByTestId('notifications.entry.what').allTextContents();
}

/** The notice with the text on the page's notification list (open it with noticeWhat first) names who made the change. */
export async function toldBy(page: Page, text: string, by: string): Promise<void> {
  await expect(
    page
      .getByTestId('notifications.entry')
      .filter({ has: page.getByTestId('notifications.entry.what').getByText(text, { exact: true }) })
      .first()
      .getByTestId('notifications.entry.by'),
  ).toContainText(by);
}

/** Lukas Meier's row in the coach list of *Klassen und Coaches*, chosen. */
export async function pickLukas(page: Page): Promise<void> {
  await page.goto('/people/classes');
  await page.getByTestId('people.classes.coach').filter({ hasText: 'Lukas Meier' }).click();
  await expect(page.getByTestId('people.classes.coachees.title')).toHaveText('Coachees von Lukas Meier');
}

/** Moves students to another coach by raw RPC, as the office's page does (UJ-17.S18). */
export async function moveCoach(rpc: RawRpc, studentIds: string[], coachName: string, message = ''): Promise<void> {
  const coaching = await firstValueFrom(rpc.transport.request(people, people.methods.getCoaching, { siteId: '' }));
  const coach = coaching.coaches.find((c) => c.name === coachName)!;
  await firstValueFrom(
    rpc.transport.request(people, people.methods.moveCoachees, {
      idempotencyKey: crypto.randomUUID(),
      studentIds,
      coachUserId: coach.userId,
      message,
      undoable: false,
    }),
  );
}
