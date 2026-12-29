import { type Page, expect } from '@playwright/test';
import { firstValueFrom } from 'rxjs';
import { SettingsServiceDefinition } from '../../frontend/src/gen/schulkern/core/v1/settings';
import { ModuleKind } from '../../frontend/src/gen/schulkern/epochs/v1/modules';
import { PlanServiceDefinition } from '../../frontend/src/gen/schulkern/epochs/v1/plans';
import type { Mail } from './mail';
import type { Server } from './harness';
import { type RawRpc, rawRpc } from './rpc';
import { seed } from './seed';
import { createModule, epochOf, offer, setRules } from './warnings';

/**
 * The preconditions of UJ-16's decisions (milestone 2C.2) as a test writes them through the domain services:
 * the offerings whose rules a student does not meet (so her enrolment waits), the students and guardians of
 * the roster, and the neutral emails. The day is the journey's, 2026-10-06 (the Epoch 2 window is open).
 */
const plans = PlanServiceDefinition;

const student = (name: string) => seed.roster.students.find((s) => s.name === name)!;
const guardian = (name: string) => seed.roster.guardians.find((g) => g.name === name)!;

export const TIM = student('Tim Aebi');
export const ELIN = student('Elin Bucher');
/** A student who meets the rule *Ab OS 8* of Robotik-Labor (HarmoS 10 and up), with a login of her own and no plan in the coach's world (not Jonas Flury). */
export const OS8 = seed.roster.students.find(
  (s) => s.grade >= 10 && s.email && !s.persona && s.status === 'ACTIVE' && s.name !== 'Jonas Flury',
)!;
export const URSULA = guardian('Ursula Aebi');

/** The ID of a room by its name. */
async function roomId(admin: RawRpc, name: string): Promise<string> {
  const settings = SettingsServiceDefinition;
  const rooms = (await firstValueFrom(admin.transport.request(settings, settings.methods.getSchoolSettings, {})))
    .settings!.rooms;
  return rooms.find((r) => r.name === name)!.id;
}

/** *Werken* (UJ-16.S8): Lukas Meier, Thu W4, Werkraum, grades 1–6; returns the offering's ID. */
export async function werken(admin: RawRpc): Promise<string> {
  const epoch = (await epochOf(admin, 2)).id;
  const module = await createModule(admin, 'Werken', 'Werken', ModuleKind.MODULE_KIND_GUIDED, 10);
  await setRules(admin, module, [{ grade: [1, 6] }]);
  return offer(admin, module, 'Lukas Meier', {
    epochId: epoch,
    weekday: 4,
    firstWindow: 4,
    lastWindow: 4,
    roomId: await roomId(admin, 'Werkraum'),
  });
}

/** *Robotik-Labor* (UJ-16.S7, E3): Simon Hunziker, Tue W4, rule *Ab OS 8*, at most `max` places. */
export async function robotik(admin: RawRpc, max: number): Promise<string> {
  const epoch = (await epochOf(admin, 2)).id;
  const module = await createModule(admin, 'Robotik-Labor', 'Technik', ModuleKind.MODULE_KIND_GUIDED, 10);
  await setRules(admin, module, [{ grade: [10, 12] }]);
  return offer(admin, module, 'Simon Hunziker', {
    epochId: epoch,
    weekday: 2,
    firstWindow: 4,
    lastWindow: 4,
    maxParticipants: max,
  });
}

/** The person of the page enrols with a note ('' for none). */
export async function enrolWithNote(page: Page, server: Server, offeringId: string, note: string): Promise<void> {
  const rpc = await rawRpc(page.request, server.url);
  try {
    await firstValueFrom(
      rpc.transport.request(plans, plans.methods.enrol, {
        idempotencyKey: crypto.randomUUID(),
        studentId: '',
        offeringId,
        replaceEnrolmentId: '',
        studentNote: note,
        alternativeOfferingId: '',
        trial: false,
      }),
    );
  } finally {
    rpc.close();
  }
}

/** The person of the page tries an offering (*Schnuppern*); returns the ID of the trial enrolment. */
export async function tryOut(page: Page, server: Server, offeringId: string): Promise<string> {
  const rpc = await rawRpc(page.request, server.url);
  try {
    const got = await firstValueFrom(
      rpc.transport.request(plans, plans.methods.enrol, {
        idempotencyKey: crypto.randomUUID(),
        studentId: '',
        offeringId,
        replaceEnrolmentId: '',
        studentNote: '',
        alternativeOfferingId: '',
        trial: true,
      }),
    );
    expect(got.enrolment!.trial).toBe(true);
    return got.enrolment!.id;
  } finally {
    rpc.close();
  }
}

/** The enrolments waiting for the decision of the person of the page. */
export async function waiting(page: Page, server: Server) {
  const rpc = await rawRpc(page.request, server.url);
  try {
    return (
      await firstValueFrom(
        rpc.transport.request(plans, plans.methods.listPendingEnrolments, {
          epochId: '',
          offeringId: '',
          studentId: '',
        }),
      )
    ).items;
  } finally {
    rpc.close();
  }
}

/** The neutral emails a person got about a change (no child, no module). */
export const notices = async (mail: Mail, email: string) =>
  (await mail.to(email)).filter((m) => m.subject === `Neue Mitteilung von ${seed.school.name}`);

/** Opens the notification list of the person of the page and waits until it is read: only then does "no such notice" say something. */
export async function openNotices(page: Page): Promise<void> {
  await page.goto('/notifications');
  await expect(page.getByTestId('notifications.list').or(page.getByTestId('notifications.empty'))).toBeVisible();
}

/** The notice texts of the notification list of the person of the page. */
export async function noticeTexts(page: Page): Promise<string[]> {
  await page.goto('/notifications');
  await expect(page.getByTestId('notifications.entry').first()).toBeVisible();
  return page.getByTestId('notifications.entry.what').allTextContents();
}

/** The card of a student's decision on a page. */
export const card = (page: Page, name: string) =>
  page.getByTestId('decide.card').filter({ has: page.getByTestId('decide.student').getByText(name, { exact: true }) });
