import type { Page } from '@playwright/test';
import {
  ConferenceNoteKind,
  ConferenceNoteServiceDefinition,
  type ConferenceEntry,
} from '../../frontend/src/gen/schulkern/comm/v1/conference_notes';
import { ConferenceServiceDefinition } from '../../frontend/src/gen/schulkern/comm/v1/conferences';
import { expect } from '../fixtures';
import { at, call, day, key, offerSlots } from './comm';
import type { Server } from './harness';
import { seed } from './seed';

// The notes of the conferences and the short talks (UJ-04.S95 to S97, E94, E95): the conferences of Lukas on Tuesday 12 January 2027 from 16:00.

export const notes = ConferenceNoteServiceDefinition;
export const HELD = '12.01.2027';
const { CONFERENCE_NOTE_KIND_INTERNAL: INTERNAL, CONFERENCE_NOTE_KIND_PARENTS: PARENTS } = ConferenceNoteKind;

/** Lukas offers the slots; the page is his. */
export const offerNear = (coach: Page, server: Server) => offerSlots(coach, server, { day: day(2027, 1, 12) });

/** A guardian books a slot for her child. */
export async function takes(guardian: Page, server: Server, first: string, start: string): Promise<void> {
  const service = ConferenceServiceDefinition;
  const { conferences } = await call(guardian, server, service, 'listFamilyConferences', {});
  const offer = conferences.find((c) => c.studentName === first)!;
  await call(guardian, server, service, 'bookConference', {
    idempotencyKey: key(),
    slotId: offer.slots.find((s) => s.startsAt === start)!.slotId,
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

export const NOTICE = (child: string) =>
  `Gespräch zu ${child} vom ${HELD}, 16:00: Die Schule hat Notizen mit Ihnen geteilt.`;
export const { lukas, mirjam, claudia } = seed.people;
