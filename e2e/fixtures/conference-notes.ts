import type { Page } from '@playwright/test';
import {
  ConferenceNoteKind,
  ConferenceNoteServiceDefinition,
  type ConferenceEntry,
} from '../../frontend/src/gen/schulkern/comm/v1/conference_notes';
import { ConferenceServiceDefinition } from '../../frontend/src/gen/schulkern/comm/v1/conferences';
import { PersonKind } from '../../frontend/src/gen/schulkern/core/v1/people';
import { expect } from '../fixtures';
import { LEO, at, call, day, key, offerConference, personId } from './comm';
import { dates } from './dates';
import type { Server } from './harness';
import { seed } from './seed';

// The notes of the conferences and the short talks (UJ-04.S95 to S97, E94 to E97): the conferences of Lukas on Tuesday 12 January 2027 from 16:00.

export const notes = ConferenceNoteServiceDefinition;
export const HELD = '12.01.2027';
const { CONFERENCE_NOTE_KIND_INTERNAL: INTERNAL, CONFERENCE_NOTE_KIND_PARENTS: PARENTS } = ConferenceNoteKind;

/** Lukas offers an appointment for a child; the page is his. */
export const offerNear = (coach: Page, server: Server, child = LEO.name, startsAt = '16:00') =>
  offerConference(coach, server, child, { day: day(2027, 1, 12), startsAt });

/** A guardian books a slot for her child. */
export async function takes(guardian: Page, server: Server, first: string, start: string): Promise<void> {
  const service = ConferenceServiceDefinition;
  const { conferences } = await call(guardian, server, service, 'listFamilyConferences', {});
  const starts = (c: (typeof conferences)[number]) => c.slots.find((s) => s.startsAt === start);
  const offer = conferences.find((c) => c.studentName === first && starts(c))!;
  await call(guardian, server, service, 'bookConference', {
    idempotencyKey: key(),
    slotId: starts(offer)!.slotId,
    studentId: offer.studentId,
  });
}

/** The evening of the conferences: the sessions of the morning before are renewed, as each page does it when it is opened. */
export async function afterwards(server: Server, ...pages: Page[]): Promise<void> {
  await at(server, '2027-01-12T18:30:00+01:00');
  for (const page of pages) {
    await page.goto('/');
    await expect(page.getByTestId('shell.nav.post')).toBeAttached();
  }
}

export const entriesOf = async (staff: Page, server: Server, studentId: string): Promise<ConferenceEntry[]> =>
  (await call(staff, server, notes, 'listConferenceNotes', { studentId })).entries;

/** Writes a note of the newest conference without the page. */
export async function writes(
  staff: Page,
  server: Server,
  studentId: string,
  kind: 'internal' | 'parents',
  text: string,
): Promise<void> {
  const [e] = await entriesOf(staff, server, studentId);
  await call(staff, server, notes, 'saveConferenceNote', {
    idempotencyKey: key(),
    bookingId: e!.bookingId,
    kind: kind === 'internal' ? INTERNAL : PARENTS,
    text,
    rowVersion: (kind === 'internal' ? e!.internal : e!.draft)?.rowVersion ?? 0n,
  });
}

/** The school admin enters at which level somebody works. */
export async function worksAt(admin: Page, server: Server, name: string, level: string): Promise<void> {
  const userId = await personId(admin, server, PersonKind.PERSON_KIND_STAFF, name);
  const { places: opened, levels } = await call(admin, server, dates, 'getStaffPlaces', { userId });
  const places = [{ siteId: '', levelId: levels.find((l) => l.name === level)!.id }];
  await call(admin, server, dates, 'saveStaffPlaces', { idempotencyKey: key(), userId, places, opened });
}

/** The school admin switches in the settings whether the care of a level reads its notes. */
export async function careReads(admin: Page, on: boolean): Promise<void> {
  await admin.goto('/settings');
  await admin.getByTestId('settings.comm.edit').click();
  const box = admin.getByTestId('settings.comm.care');
  await expect(box).toBeChecked({ checked: !on });
  await admin.locator('label', { has: box }).click();
  await admin.getByTestId('settings.comm.save').click();
  await expect(admin.getByTestId('settings.comm.care.value')).toHaveText(on ? 'Ihre Stufe' : 'Nur eigene');
}

export const NOTICE = (child: string) =>
  `Gespräch zu ${child} vom ${HELD}, 16:00: Die Schule hat Notizen mit Ihnen geteilt.`;
export const { lukas, mirjam, claudia } = seed.people;
