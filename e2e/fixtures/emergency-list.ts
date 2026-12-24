import { type Page, expect } from '@playwright/test';
import { firstValueFrom, toArray } from 'rxjs';
import { EmergencyListServiceDefinition } from '../../frontend/src/gen/schulkern/health/v1/emergency_list';
import { codeOf } from './health';
import { openEntry } from './nav';
import type { RawRpc } from './rpc';

// The important information of a child and the emergency list (UJ-06.S80 to S84, E80, E81; slice 9B.16, feature health).

const service = EmergencyListServiceDefinition;
const { methods } = service;

export const DIABETES = 'Diabetes – Traubenzucker im Schulsack';
export const EPILEPSY = 'Epilepsie – bei einem Anfall die Zeit stoppen';

/** Writes the first text about a child as somebody of the office. */
export async function writeImportant(rpc: RawRpc, studentId: string, text: string, rowVersion = 0n): Promise<void> {
  const request = { idempotencyKey: crypto.randomUUID(), studentId, rowVersion, text };
  await firstValueFrom(rpc.transport.request(service, methods.saveImportantInfo, request));
}

/** A guardian says whether the text stands on the list on the wall. */
export async function agreeToList(rpc: RawRpc, studentId: string, agree: boolean): Promise<void> {
  const request = { idempotencyKey: crypto.randomUUID(), studentId, agree };
  await firstValueFrom(rpc.transport.request(service, methods.setEmergencyListConsent, request));
}

/** What the server answers to every call about a child and the list: reading, writing, reporting, agreeing, deciding, the tasks, the list, a print, the foot. */
export async function tryEmergencyList(rpc: RawRpc, studentId: string): Promise<(number | 'answered')[]> {
  const call = { idempotencyKey: crypto.randomUUID(), studentId, rowVersion: 99n, reportVersion: 0n, text: 'x' };
  const places = { siteId: '', levelId: '', classId: '', onlyImportant: false, byFirstName: false };
  const { transport } = rpc;
  return [
    await codeOf(firstValueFrom(transport.request(service, methods.getImportantInfo, { studentId }))),
    await codeOf(firstValueFrom(transport.request(service, methods.saveImportantInfo, call))),
    await codeOf(firstValueFrom(transport.request(service, methods.reportImportantInfo, call))),
    await codeOf(
      firstValueFrom(transport.request(service, methods.setEmergencyListConsent, { ...call, agree: false })),
    ),
    await codeOf(
      firstValueFrom(
        transport.request(service, methods.decideImportantInfoReport, { ...call, reportVersion: 99n, confirm: true }),
      ),
    ),
    await codeOf(firstValueFrom(transport.request(service, methods.getEmergencyListTasks, {}))),
    await codeOf(firstValueFrom(transport.request(service, methods.getEmergencyList, {}).pipe(toArray()))),
    await codeOf(firstValueFrom(transport.request(service, methods.printEmergencyList, places).pipe(toArray()))),
    await codeOf(firstValueFrom(transport.request(service, methods.getEmergencyListSettings, {}))),
  ];
}

/** Opens *Notfallliste* from the menu. */
export async function openEmergencyList(page: Page): Promise<void> {
  await page.goto('/');
  const office = page.getByTestId('shell.nav.overview');
  await expect(office.or(page.getByTestId('shell.nav.lists'))).toBeAttached();
  await openEntry(page, (await office.count()) ? 'people' : 'lists');
  await page.getByTestId('people.tab.emergencyList').click();
  await expect(page.getByRole('heading', { level: 1 })).toHaveText('Notfallliste');
  await expect(page.getByTestId('emergencyList.count')).toBeVisible();
}

export const onList = (page: Page, name: string) =>
  page
    .getByTestId('emergencyList.child')
    .filter({ has: page.getByTestId('emergencyList.name').getByText(name, { exact: true }) });
