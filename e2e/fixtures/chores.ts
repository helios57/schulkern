import type { Page } from '@playwright/test';
import { firstValueFrom } from 'rxjs';
import {
  type Chore,
  ChoreChecking,
  ChorePeriod,
  type ChoreRules,
  ChoreServiceDefinition,
} from '../../frontend/src/gen/schulkern/core/v1/chores';
import { expect } from '.';
import type { Server } from './harness';
import { openEntry } from './nav';
import { type RawRpc, rawRpc } from './rpc';
import { seed } from './seed';

/** The chore lists of UJ-19 (issue 520): the rules of a level and its chores, entered over the raw RPC client where a step does not show the forms. */
const service = ChoreServiceDefinition;
type Methods = typeof service.methods;

export function chores<M extends keyof Methods>(
  rpc: RawRpc,
  method: M,
  request: Parameters<Methods[M]['requestType']['fromPartial']>[0],
): Promise<ReturnType<Methods[M]['responseType']['fromPartial']>> {
  const m = service.methods[method];
  return firstValueFrom(
    rpc.transport.request(service, m, (m.requestType.fromPartial as (o: typeof request) => object)(request) as never),
  ) as never;
}

export const PETRA = seed.roster.staff.find((s) => s.name === 'Petra Lang')!;
export const FINN = seed.roster.students.find((s) => s.name === 'Finn Gerber')!;
/** Finn's father. */
export const MARTIN = seed.roster.guardians.find((g) => g.name === 'Martin Gerber')!;

/** One list for the level at a site, each day anew, with counting and making up; the parents see nothing. */
export const EACH_DAY: Partial<ChoreRules> = {
  byLevel: true,
  period: ChorePeriod.CHORE_PERIOD_DAY,
  checking: ChoreChecking.CHORE_CHECKING_DAILY,
  again: true,
};

/** The school admin sets the rules of a level and enters its chores. */
export async function choreList(
  karin: Page,
  server: Server,
  level: string,
  rules: Partial<ChoreRules>,
  list: readonly Partial<Chore>[],
): Promise<void> {
  const rpc = await rawRpc(karin.request, server.url);
  try {
    const now = (await chores(rpc, 'listChoreRules', {})).rules.find((r) => r.levelName === level)!;
    await chores(rpc, 'saveChoreRules', {
      idempotencyKey: crypto.randomUUID(),
      rules: { ...rules, levelId: now.levelId, version: now.version },
    });
    for (const c of list) {
      await chores(rpc, 'addChore', {
        idempotencyKey: crypto.randomUUID(),
        levelId: now.levelId,
        weekdays: [1, 2, 3, 4, 5],
        ...c,
      });
    }
  } finally {
    rpc.close();
  }
}

/** Opens the chores through the menu; with the epochs alone they are a tab beside the day sheet, whose entry it is. */
export async function openChores(page: Page, entry = 'daily'): Promise<void> {
  await openEntry(page, entry);
  await page.getByTestId('daily.tab-chores').click();
  await expect(page).toHaveURL(/\/chores/);
}

/** The card of a chore on the page of a day. */
export const duty = (page: Page, name: string) =>
  page.getByTestId('chores.duty').filter({ has: page.getByRole('heading', { name, exact: true }) });
