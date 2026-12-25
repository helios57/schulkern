import { type Page, expect } from '@playwright/test';
import { firstValueFrom, toArray } from 'rxjs';
import { DiagnosisServiceDefinition } from '../../frontend/src/gen/schulkern/health/v1/diagnoses';
import { codeOf } from './health';
import { openEntry } from './nav';
import type { RawRpc } from './rpc';

// The diagnoses of the children and the documents about them (UJ-06.S85 to S88, E83; slice 9B.17, feature health).

const service = DiagnosisServiceDefinition;
const { methods } = service;

export const DYSLEXIA = 'Legasthenie, Abklärung im Mai';
export const ADHD = 'ADHS, kurze Pausen helfen';

/** An invented report as a guardian has it on her phone. */
export const REPORT = {
  name: 'Abklärung Legasthenie.pdf',
  mimeType: 'application/pdf',
  buffer: Buffer.from('%PDF-1.4\nAbklärung von Leo\n%%EOF\n'),
};

/** Writes the first text about a child as somebody of the office. */
export async function writeDiagnosis(
  rpc: RawRpc,
  studentId: string,
  text: string,
  documentsHandedIn = false,
): Promise<void> {
  const request = { idempotencyKey: crypto.randomUUID(), studentId, rowVersion: 0n, text, documentsHandedIn };
  await firstValueFrom(rpc.transport.request(service, methods.saveDiagnosis, request));
}

/** A guardian says whether the team of the level reads the text. */
export async function agreeToTeam(rpc: RawRpc, studentId: string, agree: boolean): Promise<void> {
  const request = { idempotencyKey: crypto.randomUUID(), studentId, agree };
  await firstValueFrom(rpc.transport.request(service, methods.setDiagnosisConsent, request));
}

/** What the server answers to every call about a child: reading, writing, agreeing, checking, deleting, opening, the list, a print, the settings. */
export async function tryDiagnoses(
  rpc: RawRpc,
  studentId: string,
  documentId: string,
): Promise<(number | 'answered')[]> {
  const call = { idempotencyKey: crypto.randomUUID(), studentId, documentId };
  const { transport } = rpc;
  return [
    await codeOf(firstValueFrom(transport.request(service, methods.getDiagnosis, { studentId }))),
    await codeOf(
      firstValueFrom(
        transport.request(service, methods.saveDiagnosis, {
          ...call,
          rowVersion: 99n,
          text: 'x',
          documentsHandedIn: true,
        }),
      ),
    ),
    await codeOf(firstValueFrom(transport.request(service, methods.setDiagnosisConsent, { ...call, agree: false }))),
    await codeOf(firstValueFrom(transport.request(service, methods.checkDiagnosisDocument, call))),
    await codeOf(firstValueFrom(transport.request(service, methods.deleteDiagnosisDocument, call))),
    await codeOf(
      firstValueFrom(
        transport.request(service, methods.openDiagnosisDocument, { studentId, documentId }).pipe(toArray()),
      ),
    ),
    await codeOf(firstValueFrom(transport.request(service, methods.listDiagnoses, {}).pipe(toArray()))),
    await codeOf(
      firstValueFrom(
        transport
          .request(service, methods.printDiagnoses, {
            siteId: '',
            levelId: '',
            studentIds: [studentId],
            search: undefined,
          })
          .pipe(toArray()),
      ),
    ),
    await codeOf(firstValueFrom(transport.request(service, methods.getDiagnosisSettings, {}))),
  ];
}

/** Opens *Diagnosen* from the menu. */
export async function openDiagnoses(page: Page): Promise<void> {
  await page.goto('/');
  const office = page.getByTestId('shell.nav.overview');
  await expect(office.or(page.getByTestId('shell.nav.lists'))).toBeAttached();
  await openEntry(page, (await office.count()) ? 'people' : 'lists');
  await page.getByTestId('people.tab.diagnoses').click();
  await expect(page.getByRole('heading', { level: 1 })).toHaveText('Diagnosen');
}
