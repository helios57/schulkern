import type { Locator, Page } from '@playwright/test';
import { firstValueFrom } from 'rxjs';
import {
  CompletionServiceDefinition,
  CompletionStatus,
  type CompletionEntry,
} from '../../frontend/src/gen/schulkern/epochs/v1/completions';
import type { CoachWorld } from './coach';
import type { Server } from './harness';
import { AFTER_DRAW } from './exports';
import { NORA_PICKS } from './planner';
import { type RawRpc, rawRpc } from './rpc';
import { moveWindow } from './warnings';

/**
 * The preconditions of the student side of the completions (slice 2F.3; UJ-15.S20, S27, UJ-02.S7) as a test writes them through the
 * domain services: Nora's plan of UJ-02 (13 modules, 19 WS) after the draw, the day in the closing week of Epoch 2, and the completions
 * that the teachers and the coach recorded.
 */
const completions = CompletionServiceDefinition;

/** *Status wählen*: a sheet is taken back. */
export const OPEN = CompletionStatus.COMPLETION_STATUS_UNSPECIFIED;
export const DONE = CompletionStatus.COMPLETION_STATUS_COMPLETED;
export const NOT_DONE = CompletionStatus.COMPLETION_STATUS_NOT_COMPLETED;
export const UPGRADED = CompletionStatus.COMPLETION_STATUS_COMPLETED_UPGRADE;
export const ATTENDED = CompletionStatus.COMPLETION_STATUS_ATTENDED;
export const WORK_MISSING = CompletionStatus.COMPLETION_STATUS_WORK_MISSING;
export const REMOVAL_REQUESTED = CompletionStatus.COMPLETION_STATUS_REMOVAL_REQUESTED;

/** Chooses a status in the row of a participant of *Abschluss*; the sheet saves it as chosen. */
export async function chooseStatus(row: Locator, status: CompletionStatus): Promise<void> {
  await row.getByTestId('cmp.select').selectOption(String(status));
}

/** Enters a value in a field of the sheet and leaves the field, which saves it (no save button). */
export async function enter(field: Locator, value: string): Promise<void> {
  await field.fill(value);
  await field.blur();
}
/** The closing week of Epoch 2 starts on Monday 2026-12-14. */
export const CLOSING_DAY = '2026-12-14T09:00:00+01:00';

/** One completion entry; what is not named stays empty. */
export function entry(
  studentId: string,
  status: CompletionStatus,
  extra: Partial<CompletionEntry> = {},
): CompletionEntry {
  return {
    studentId,
    status,
    comment: '',
    testsPercent: undefined,
    assignmentsPercent: undefined,
    assessedOn: undefined,
    requiredPercent: undefined,
    goalLevels: [],
    upgrades: [],
    clear: false,
    ...extra,
  };
}

/** Records the entries of an offering through an open raw client. */
export async function recordWith(rpc: RawRpc, offeringId: string, entries: CompletionEntry[]): Promise<void> {
  const answer = await firstValueFrom(
    rpc.transport.request(completions, completions.methods.recordCompletions, {
      idempotencyKey: crypto.randomUUID(),
      offeringId,
      entries,
    }),
  );
  if (answer.errors.length > 0) throw new Error(`recording: ${JSON.stringify(answer.errors)}`);
}

/** The person of the page (the school admin records for any offering) records the entries of an offering. */
export async function record(
  page: Page,
  server: Server,
  offeringId: string,
  entries: CompletionEntry[],
): Promise<void> {
  const rpc = await rawRpc(page.request, server.url);
  try {
    await recordWith(rpc, offeringId, entries);
  } finally {
    rpc.close();
  }
}

/** The coach (or the school admin) records the completion of a self module. */
export async function recordSelf(
  page: Page,
  server: Server,
  selfModuleId: string,
  status: CompletionStatus,
  comment: string,
): Promise<void> {
  const rpc = await rawRpc(page.request, server.url);
  try {
    await firstValueFrom(
      rpc.transport.request(completions, completions.methods.recordSelfModuleCompletion, {
        idempotencyKey: crypto.randomUUID(),
        selfModuleId,
        status,
        comment,
      }),
    );
  } finally {
    rpc.close();
  }
}

/** The ID of the enrolment in the module of this title, in the completions of the person of the page (the student's own). */
export async function enrolmentOf(page: Page, server: Server, title: string, studentId = ''): Promise<string> {
  const rpc = await rawRpc(page.request, server.url);
  try {
    const mine = await firstValueFrom(
      rpc.transport.request(completions, completions.methods.getMyCompletions, { studentId, epochId: '' }),
    );
    for (const e of mine.epochs) for (const r of e.rows) if (r.title === title) return r.enrolmentId;
    throw new Error(`no enrolment in ${title}`);
  } finally {
    rpc.close();
  }
}

/** From the day of the journey: saving the window queues the draw for its close, the window closes and the draw confirms the picks. */
export async function drawn(server: Server, office: Page): Promise<void> {
  const admin = await rawRpc(office.request, server.url);
  try {
    await moveWindow(admin, 2, '2026-09-28', '2026-10-09');
  } finally {
    admin.close();
  }
  await server.clock.set('2026-10-09T18:00:00+02:00');
  await server.quiesce();
  await server.clock.set(AFTER_DRAW);
  await server.quiesce();
}

/**
 * The picks are drawn, and it is the first day of the closing week of Epoch 2. `between` runs after the draw and may set the clock to a
 * day of the running epoch.
 */
export async function closingWeek(server: Server, office: Page, between?: () => Promise<void>): Promise<void> {
  await drawn(server, office);
  await between?.();
  await server.clock.set(CLOSING_DAY);
  await server.quiesce();
}

/**
 * Everything of Nora's Epoch 2 is recorded except one module: the school admin enters the other twelve (Deutsch: Rechtschreibung as
 * *Nicht abgeschlossen*), the coach the self module. With the missing one completed the tile reads 19 of 20.5 WS and 13 of 14 modules.
 */
export async function recordAllBut(
  w: CoachWorld,
  server: Server,
  missing: string,
  selfModuleId: string,
): Promise<void> {
  // One client for the twelve entries, four at a time: a socket per entry costs seconds.
  const rpc = await rawRpc(w.office.request, server.url);
  try {
    const keys = NORA_PICKS.filter((key) => key !== missing);
    for (let i = 0; i < keys.length; i += 4) {
      await Promise.all(
        keys.slice(i, i + 4).map((key) => {
          const not = key === 'recht';
          return recordWith(rpc, w.world.offerings[key]!, [
            entry(w.studentIds.nora, not ? NOT_DONE : DONE, {
              comment: not ? 'Drei Aufträge fehlen, der Abschlusstest liegt unter dem Ziel.' : '',
              testsPercent: not ? 45 : undefined,
              assignmentsPercent: not ? 60 : undefined,
            }),
          ]);
        }),
      );
    }
  } finally {
    rpc.close();
  }
  await recordSelf(w.lukas, server, selfModuleId, DONE, 'Die Station läuft, die Messreihe ist vollständig.');
}
