import type { Page } from '@playwright/test';
import { expect } from '@playwright/test';
import { firstValueFrom } from 'rxjs';
import { AccountServiceDefinition } from '../../frontend/src/gen/schulkern/account/v1/account';
import { DayPart } from '../../frontend/src/gen/schulkern/core/v1/staff_plan';
import { MissingCaseServiceDefinition, MissingOutcome } from '../../frontend/src/gen/schulkern/safety/v1/missing';
import {
  type GetRollCallsResponse,
  type RollCallRule,
  RollCallServiceDefinition,
  type RollCallSettings,
  RollCallState,
} from '../../frontend/src/gen/schulkern/safety/v1/roll_call';
import { EmergencyContactServiceDefinition } from '../../frontend/src/gen/schulkern/core/v1/contacts';
import { withRpc } from './catalog';
import type { Server } from './harness';
import { childId } from './half-days';

/** The check-in of UJ-09 (slices 7A.1 to 7A.3, #521). The day is the fixture instant, Monday 2027-01-11, a school without sites. */
export const rolls = RollCallServiceDefinition;

/** "HH:MM" of that Monday: half a minute past it, because a tap is counted back from when it arrives and the clock of the server stands still. */
export const mondayAt = (time: string) => `2027-01-11T${time}:30+01:00`;

/** The list of a level on *Wer ist da*. */
export const level = (page: Page, name: string) => page.getByTestId('attendance.group').filter({ hasText: name });

/** A child on it, by the name that the list shows ("Leo K."). */
export const row = (page: Page, name: string) => page.getByTestId('attendance.person').filter({ hasText: name });

/** What holds for the whole school from now on, with the rest as it is. */
export async function setRules(
  admin: Page,
  server: Server,
  school: Partial<RollCallRule>,
  rest: Partial<RollCallSettings> = {},
): Promise<void> {
  await withRpc(admin, server, async ({ transport }) => {
    const { settings } = await firstValueFrom(transport.request(rolls, rolls.methods.getRollCallSettings, {}));
    await firstValueFrom(
      transport.request(rolls, rolls.methods.saveRollCallSettings, {
        idempotencyKey: crypto.randomUUID(),
        settings: { ...settings!, ...rest, school: { ...settings!.school!, ...school } },
      }),
    );
  });
}

/** The lists of the morning as somebody reads them. */
export async function readRolls(page: Page, server: Server): Promise<GetRollCallsResponse> {
  const request = { day: undefined, part: DayPart.DAY_PART_MORNING, siteId: '' };
  return withRpc(page, server, ({ transport }) =>
    firstValueFrom(transport.request(rolls, rolls.methods.getRollCalls, request)),
  );
}

/**
 * Finishes the list of a level in the morning by RPC, with these children missing ("Leo K.") and one who came late, where the page is not what the test is
 * about.
 */
export async function finishWithout(
  page: Page,
  server: Server,
  levelName: string,
  missing: readonly string[],
  late?: { name: string; at: string },
): Promise<void> {
  const part = DayPart.DAY_PART_MORNING;
  const answer = await readRolls(page, server);
  const list = answer.lists.find((l) => l.levelName === levelName)!;
  const ids = missing.map((name) => list.entries.find((e) => e.name === name)!.studentId);
  await withRpc(page, server, async ({ transport }) => {
    const marks = list.entries.map((e) => ({
      id: crypto.randomUUID(),
      studentId: e.studentId,
      state: ids.includes(e.studentId) ? RollCallState.ROLL_CALL_STATE_MISSING : RollCallState.ROLL_CALL_STATE_HERE,
      arrived: e.name === late?.name ? late.at : '',
      lastSeen: '',
      replaces: e.marks,
      decides: false,
      agoMs: 0n,
    }));
    if (marks.length > 0)
      await firstValueFrom(transport.request(rolls, rolls.methods.markRollCall, { part, day: answer.day, marks }));
    await firstValueFrom(
      transport.request(rolls, rolls.methods.finishRollCall, {
        idempotencyKey: crypto.randomUUID(),
        part,
        siteId: '',
        levelId: list.levelId,
        missingIds: ids,
      }),
    );
  });
}

/** Closes the one open case that somebody of the school reads, because the child is excused. */
export async function excuse(page: Page, server: Server, note: string): Promise<void> {
  const service = MissingCaseServiceDefinition;
  await withRpc(page, server, async ({ transport }) => {
    const { cases } = await firstValueFrom(transport.request(service, service.methods.listOpenCases, {}));
    expect(cases).toHaveLength(1);
    await firstValueFrom(
      transport.request(service, service.methods.closeMissingCase, {
        idempotencyKey: crypto.randomUUID(),
        caseId: cases[0]!.id,
        outcome: MissingOutcome.MISSING_OUTCOME_EXCUSED,
        note,
      }),
    );
  });
}

/** Goes down an open list and ticks everybody but these children. */
export async function tickOthers(page: Page, levelName: string, names: readonly string[] = []): Promise<void> {
  const not = names.map((name) => `:not([aria-label="${name} ist da"])`).join('');
  const open = level(page, levelName).locator(`[role="checkbox"][aria-checked="false"]${not}`);
  for (let left = await open.count(); left > 0; left--) {
    await open.first().click();
    await expect(open).toHaveCount(left - 1);
  }
}

/** *Fertig* on the page with somebody missing: the names, then the second tap. */
export async function finishOnPage(page: Page, levelName: string, names: readonly string[]): Promise<void> {
  const list = level(page, levelName);
  await list.getByTestId('roll.finish').click();
  await expect(list.getByTestId('roll.ask.names').locator('li')).toHaveText([...names]);
  await list.getByTestId('roll.ask.yes').click();
  await expect(list.getByTestId('roll.status')).toContainText('Fertig um');
}

/** A guardian enters a further person to call in an emergency for her child. */
export async function addContact(
  guardian: Page,
  office: Page,
  server: Server,
  child: string,
  who: { name: string; phone: string },
): Promise<void> {
  const studentId = await withRpc(office, server, (rpc) => childId(rpc, child));
  const service = EmergencyContactServiceDefinition;
  await withRpc(guardian, server, async ({ transport }) => {
    const { list, roles } = await firstValueFrom(
      transport.request(service, service.methods.listEmergencyContacts, { studentId }),
    );
    const save = service.methods.saveEmergencyContact;
    await firstValueFrom(
      transport.request(
        service,
        save,
        save.requestType.fromPartial({
          idempotencyKey: crypto.randomUUID(),
          studentId,
          rowVersion: list!.rowVersion,
          name: who.name,
          roleId: roles.at(-1)!.id,
          phones: [who.phone],
        }),
      ),
    );
  });
}

/** Folds a level open, wherever it is not already. */
export async function openLevel(page: Page, name: string): Promise<void> {
  const list = level(page, name);
  await expect(list).toBeVisible();
  if ((await list.getAttribute('open')) === null) await list.getByTestId('attendance.group.open').click();
  await expect(list).toHaveAttribute('open', '');
}

/** Opens the notices of somebody: a session that the clock of the test has ended meanwhile is renewed by the page, as for everybody who comes back to it. */
export async function visitNotices(page: Page): Promise<void> {
  await page.goto('/notifications');
  await expect(page.getByTestId('notifications.title')).toBeVisible();
}

/** What the notices of somebody say, as the server has them: a page says nothing of what it has not loaded yet. */
export async function noticesOf(page: Page, server: Server): Promise<string> {
  await visitNotices(page);
  const { listNotifications } = AccountServiceDefinition.methods;
  return withRpc(page, server, async ({ transport }) => {
    const list = await firstValueFrom(
      transport.request(AccountServiceDefinition, listNotifications, { limit: 200, locale: '' }),
    );
    return list.notifications.map((n) => n.what).join(' | ');
  });
}
