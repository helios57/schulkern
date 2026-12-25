import { type Page, expect } from '@playwright/test';
import { firstValueFrom } from 'rxjs';
import { MasterDataServiceDefinition, PersonKind } from '../../frontend/src/gen/schulkern/core/v1/people';
import { HealthServiceDefinition } from '../../frontend/src/gen/schulkern/health/v1/health';
import type { Server } from './harness';
import { type StoredSession, factorOf, storedFactor } from './login';
import { type RawRpc, rawRpc } from './rpc';
import { seed } from './seed';
import { totpCode, totpStep } from './totp';

// The pages of the health data (UJ-06, milestone 6A, feature health). The server starts with seed.WriteHealth: Mirjam's
// number, Nora's note with consent, and nothing about Leo.

export const PEANUTS = 'Erdnüsse (Anaphylaxie)';
export const FLAG = 'Sicherheitskritische Allergie: Eltern kontaktieren';
export const HEALTH = seed.health;

/** A Swiss number as the pages show it: +41790001122 is +41 79 000 11 22. */
const shown = (e164: string) => e164.replace(/^(\+41)(\d{2})(\d{3})(\d{2})(\d{2})$/, '$1 $2 $3 $4 $5');
export const MIRJAM_PHONE = shown(HEALTH.mirjamPhone);
export const RUTH_PHONE = shown(HEALTH.ruthE164);

/** The server's status of a refused raw call, 'answered' when it was not refused. */
export function codeOf(call: Promise<unknown>): Promise<number | 'answered'> {
  return call.then(
    () => 'answered' as const,
    (error: { code: number }) => error.code,
  );
}

/** Runs a raw client of the person the page's cookies belong to. */
export async function withRpc<T>(page: Page, server: Server, run: (rpc: RawRpc) => Promise<T>): Promise<T> {
  const rpc = await rawRpc(page.request, server.url);
  try {
    return await run(rpc);
  } finally {
    rpc.close();
  }
}

/** The ID of a student, asked by somebody of the office. */
export async function studentId(rpc: RawRpc, name: string): Promise<string> {
  const { listPeople } = MasterDataServiceDefinition.methods;
  const { rows } = await firstValueFrom(
    rpc.transport.request(
      MasterDataServiceDefinition,
      listPeople,
      listPeople.requestType.fromPartial({ kind: PersonKind.PERSON_KIND_STUDENT, query: name, limit: 5 }),
    ),
  );
  const row = rows.find((r) => `${r.firstName} ${r.lastName}` === name);
  expect(row, `${name} is in the people list`).toBeDefined();
  return row!.id;
}

/** Leo with what Mirjam enters in S1, written through her own calls: the start of the later steps; with another allergy of his where a step needs one. */
export async function fillLeo(mirjam: Page, server: Server, leo: string, also: readonly number[] = []): Promise<void> {
  const service = HealthServiceDefinition;
  await withRpc(mirjam, server, async (rpc) => {
    await firstValueFrom(
      rpc.transport.request(service, service.methods.giveHealthConsent, {
        idempotencyKey: crypto.randomUUID(),
        studentId: leo,
      }),
    );
    await firstValueFrom(
      rpc.transport.request(service, service.methods.saveHealthData, {
        idempotencyKey: crypto.randomUUID(),
        studentId: leo,
        rowVersion: 0n,
        allergies: [
          { allergen: 5, lifeThreatening: true },
          ...also.map((allergen) => ({ allergen, lifeThreatening: false })),
        ],
        emergencyHint: HEALTH.hint,
        parentsNote: HEALTH.note,
      }),
    );
  });
}

/** Opens *Gesundheit und Notfall* of a child from her card on *Start*. */
export async function openHealth(page: Page, child: string): Promise<void> {
  await page.goto('/');
  await page
    .getByTestId('shell.child')
    .filter({ has: page.getByTestId('shell.child.name').getByText(child) })
    .getByTestId('shell.child.health')
    .click();
  await expect(page).toHaveURL(/\/health\?student=/);
  await expect(page.getByTestId('health.child.line')).toContainText(child);
}

/**
 * Enters the code of the second factor in the open step-up prompt; the clock moves on by 30 s when the last code was of
 * this step. `stored` names the stored session of a person who did not sign in inside the test.
 */
export async function confirmFactor(page: Page, server: Server, email: string, stored?: StoredSession): Promise<void> {
  await expect(page.getByTestId('shell.stepUp.title')).toHaveText('Bestätige, dass du es bist');
  const factor = factorOf(server, email) ?? storedFactor(server, stored!, email);
  let now = await server.clock.now();
  if (totpStep(now) <= factor.lastStep) now = await server.clock.advance('30s');
  await page.getByTestId('shell.stepUp.code').fill(totpCode(factor.secret, now));
  await page.getByTestId('shell.stepUp.submit').click();
  factor.lastStep = totpStep(now);
  await expect(page.getByTestId('shell.stepUp')).toHaveCount(0);
}

/** The rows of *Zugriffe*: "Lukas Meier | Gelesen | Leo Keller | Notfallkarte, Notfallhinweis | Notfallkarte". */
export async function accessRows(page: Page): Promise<string[]> {
  const out: string[] = [];
  for (const row of await page.getByTestId('access.row').all()) {
    const cells = ['who', 'action', 'child', 'what', 'why'].map((c) => row.getByTestId(`access.row.${c}`).innerText());
    out.push((await Promise.all(cells)).map((t) => t.trim()).join(' | '));
  }
  return out;
}

/** Filters *Zugriffe* on a child and waits for the answer: the list holds only her. */
export async function filterChild(page: Page, name: string): Promise<void> {
  await page.getByTestId('access.child').fill(name);
  await page.getByTestId('access.child').press('Enter');
  await expect(page.getByTestId('access.row').first()).toContainText(name);
  await expect(page.getByTestId('access.row').filter({ hasNotText: name })).toHaveCount(0);
}
