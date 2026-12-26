import type { Page } from '@playwright/test';
import {
  ConferenceRoundServiceDefinition,
  type ConferenceRow,
  type ConferenceSettings,
} from '../../frontend/src/gen/schulkern/comm/v1/conference_rounds';
import { ConferenceServiceDefinition } from '../../frontend/src/gen/schulkern/comm/v1/conferences';
import { Role } from '../../frontend/src/gen/schulkern/core/v1/session';
import { expect } from '../fixtures';
import { call, day, key } from './comm';
import { writeDates } from './dates';
import type { Server } from './harness';
import { seed } from './seed';

// The rounds of conferences (UJ-04.S90 to S94, E92, E93): the round of 10 February 2027 with the deadline of 27 January.

export const rounds = ConferenceRoundServiceDefinition;
export const DATE = 'Elterngespräche';
export const ROUND_DAY = '10.02.2027';
export const DEADLINE = '27.01.2027';
export const ROUND = '1. Elterngespräch';
export const LOWER = 'Primarschule';
export const UPPER = 'Orientierungsschule';
export const NORAH = seed.roster.students.find((s) => s.email === seed.people.nora.email)!;

/** How a list names a child: "Keller Leo". */
export const listed = (child: { firstName: string; lastName: string }) => `${child.lastName} ${child.firstName}`;

const settings = (levelId: string, forAll: boolean): ConferenceSettings => ({
  levelId,
  siteId: '',
  minutes: forAll ? 20 : 35,
  starts: forAll
    ? ['08:00', '08:25', '08:50', '09:15', '09:50', '10:15', '10:40', '11:05', '11:35', '12:00', '12:25', '12:50']
    : ['08:00', '08:40', '09:20', '10:00', '10:40', '11:20', '12:00', '12:40', '13:20', '14:00', '14:40'],
  forAll,
  deadlineDays: 0,
  remind: true,
  remindDays: 3,
  assign: forAll,
  texts: ['', '', '', ''],
});

/** Writes the date of the school year for the round, as the school admin. */
export const writeRoundDate = (admin: Page, server: Server) =>
  writeDates(admin, server, [{ kind: 'Elterngespräche', title: DATE, on: '2027-02-10' }]);

/** Makes the round as the office: for all in the primary school, voluntary above. */
export async function makeRound(admin: Page, server: Server): Promise<string> {
  const [dateId] = await writeRoundDate(admin, server);
  const { levels } = await call(admin, server, rounds, 'listConferencePlans', {});
  const level = (name: string) => levels.find((l) => l.name === name)!.id;
  const group = (levelId: string, forAll: boolean) => ({
    dateId,
    deadline: day(2027, 1, 27),
    settings: settings(levelId, forAll),
  });
  const { roundId } = await call(admin, server, rounds, 'saveConferenceRound', {
    idempotencyKey: key(),
    round: { name: ROUND, groups: [group(level(LOWER), true), group(level(UPPER), false)] },
  });
  await server.quiesce();
  return roundId;
}

export async function openRound(admin: Page, server: Server, roundId: string): Promise<void> {
  const { round } = await readRound(admin, server, roundId);
  await call(admin, server, rounds, 'openConferenceRound', {
    idempotencyKey: key(),
    roundId,
    version: round!.version,
  });
  await server.quiesce();
}

export const readRound = (page: Page, server: Server, roundId: string) =>
  call(page, server, rounds, 'getConferenceRound', { roundId, view: Role.ROLE_UNSPECIFIED });

export async function rowOf(page: Page, server: Server, roundId: string, child: string): Promise<ConferenceRow> {
  const { rows } = await readRound(page, server, roundId);
  const row = rows.find((r) => r.studentName === child);
  expect(row, child).toBeDefined();
  return row!;
}

/** Books a slot of the round for a child as her guardian, without the page. */
export async function bookSlot(guardian: Page, server: Server, first: string, start: string, note = ''): Promise<void> {
  const conferences = ConferenceServiceDefinition;
  const family = await call(guardian, server, conferences, 'listFamilyConferences', {});
  const offer = family.conferences.find((c) => c.studentName === first && c.round)!;
  await call(guardian, server, conferences, 'bookConference', {
    idempotencyKey: key(),
    slotId: offer.slots.find((s) => s.startsAt === start)!.slotId,
    studentId: offer.studentId,
    note,
  });
}

/** The row of a child in the list of a round, and her card on the page of a family. */
export const rowIn = (page: Page, child: string) => page.getByTestId('rounds.row').filter({ hasText: child });
export const offerFor = (page: Page, first: string) =>
  page.getByTestId('conferences.offer').filter({ hasText: `${first} · ` });

/** Checks at 320 px that in no row of a kind a button or a chip lies over the text beside it. */
export async function besideTheText(page: Page, row: string): Promise<void> {
  const before = page.viewportSize()!;
  await page.setViewportSize({ width: 320, height: before.height });
  await expect(page.getByTestId(row).first()).toBeVisible();
  const covered = await page.getByTestId(row).evaluateAll((rows) =>
    rows.flatMap((r) =>
      [...r.children].flatMap((part) => {
        const text = document.createRange();
        text.selectNodeContents(part);
        const lines = [...text.getClientRects()];
        return [...r.children]
          .filter((other) => other !== part)
          .filter((other) => {
            const o = other.getBoundingClientRect();
            return lines.some(
              (l) => l.left < o.right - 1 && o.left < l.right - 1 && l.top < o.bottom - 1 && o.top < l.bottom - 1,
            );
          })
          .map((other) => `"${other.textContent?.trim()}" over "${part.textContent?.trim()}"`);
      }),
    ),
  );
  expect(covered).toEqual([]);
  await page.setViewportSize(before);
}
