import type { Page } from '@playwright/test';
import { expect } from '@playwright/test';
import { firstValueFrom } from 'rxjs';
import { CoachServiceDefinition } from '../../frontend/src/gen/schulkern/epochs/v1/coach';
import { ModuleKind, ModuleServiceDefinition } from '../../frontend/src/gen/schulkern/epochs/v1/modules';
import { OverviewSettings, ReportServiceDefinition } from '../../frontend/src/gen/schulkern/epochs/v1/reports';
import { withRpc } from './catalog';
import { type CoachWorld, coachWorld } from './coach';
import { ATTENDED, DONE, WORK_MISSING, closingWeek, entry, record, recordAllBut } from './completions';
import { answerOf, onTheDay, signedIn } from './evaluation';
import { bytesOf, downloadOf } from './exports';
import type { Server } from './harness';
import type { Mail } from './mail';
import type { RawRpc } from './rpc';
import { seed } from './seed';
import { decideSelf, proposeSelf } from './self';
import { createModule, epochOf, moduleId, offer, studentId } from './warnings';
import { enrolFor } from './week';

/**
 * The preconditions of the reports (milestone 2G) as a test writes them through the domain services: Nora's Epoch 2 of UJ-02 with every
 * completion of UJ-02.S7 recorded (20.5 WS enrolled, 19 WS completed, 13 of 14 modules), on 2026-12-19, the day after the epoch.
 */
const reports = ReportServiceDefinition;
const modules = ModuleServiceDefinition;

export const REPORT_DAY = '2026-12-19T09:00:00+01:00';

/** `before` runs on the day of the journey, while the enrolment window is open; `running` after the draw, before the closing week. */
export async function reportWorld(
  server: Server,
  mail: Mail,
  newPage: () => Promise<Page>,
  { before, running }: { before?: (w: CoachWorld) => Promise<void>; running?: (w: CoachWorld) => Promise<void> } = {},
): Promise<CoachWorld> {
  const w = await coachWorld(server, mail, newPage);
  const self = await proposeSelf(w.nora, server, { title: 'Solar-Wetterstation', tenths: 15 });
  await decideSelf(w.lukas, server, self, true);
  await before?.(w);
  await closingWeek(server, w.office, running && (() => running(w)));
  await recordAllBut(w, server, 'holz', self);
  await record(w.office, server, w.world.offerings['holz']!, [
    entry(w.studentIds.nora, DONE, {
      testsPercent: 85,
      assignmentsPercent: 90,
      comment: 'Sorgfältig gearbeitet, die Zinken sitzen sauber.',
    }),
  ]);
  await onTheDay(server, REPORT_DAY);
  return w;
}

/** Nora, signed in on the day of the clock (her session of October is over). */
export async function noraNow(newPage: () => Promise<Page>, server: Server, mail: Mail): Promise<Page> {
  // The mails of her notices go out first, so that the sign-in link is the one new mail.
  await server.quiesce();
  return signedIn(newPage, server, mail, seed.people.nora.email);
}

/** GetEpochReport as the person of the page: `<code>:<message>` of a refusal, undefined when it went through. */
export const readReport = (page: Page, server: Server, studentId: string, epochId = '') =>
  answerOf(page, server, (rpc) =>
    firstValueFrom(rpc.transport.request(reports, reports.methods.getEpochReport, { studentId, epochId })),
  );

/** The row of a module in the report. */
export const reportRow = (page: Page, title: string) =>
  page.getByTestId('rp.row').filter({ has: page.getByTestId('rp.row.title').getByText(title, { exact: true }) });

/** The value of a tile with its unit: "20,5 WS". */
export const tileOf = (page: Page, key: string) => page.getByTestId(`rp.tile.${key}`);

/** GetEpochReportPdf as the person of the page (slice 2G.2), answered as readReport. */
export const readPdf = (page: Page, server: Server, studentId: string, epochId: string) =>
  answerOf(page, server, (rpc) =>
    firstValueFrom(rpc.transport.request(reports, reports.methods.getEpochReportPdf, { studentId, epochId })),
  );

/** The PDF of the report on the screen, by its button. */
export async function reportPdf(page: Page): Promise<Buffer> {
  const download = await downloadOf(page, () => page.getByTestId('rp.pdf').click());
  expect(download.suggestedFilename()).toMatch(/\.pdf$/);
  const file = await bytesOf(download);
  // A4 portrait.
  expect(file.toString('latin1')).toContain('/MediaBox [0 0 595.28 841.89]');
  return file;
}

/** SetCoachRemark as the person of the page, for a remark nobody has written yet (slice 2G.3), answered as readReport. */
export const setRemark = (page: Page, server: Server, studentId: string, epochId: string, text: string) =>
  answerOf(page, server, (rpc) =>
    firstValueFrom(
      rpc.transport.request(CoachServiceDefinition, CoachServiceDefinition.methods.setCoachRemark, {
        idempotencyKey: crypto.randomUUID(),
        studentId,
        epochId,
        text,
        version: 0n,
      }),
    ),
  );

/** The person of the page (the author or the school admin) marks a module *Zählt nicht in der Auswertung* (slice 2G.6). */
export async function excludeModule(page: Page, server: Server, title: string): Promise<void> {
  await withRpc(page, server, async (rpc) => {
    await exclude(rpc, await moduleId(rpc, title));
  });
  await server.quiesce();
}

/** The same through an open raw client. */
export async function exclude(rpc: RawRpc, id: string): Promise<void> {
  const { module } = await firstValueFrom(rpc.transport.request(modules, modules.methods.getModule, { moduleId: id }));
  const m = module!;
  await firstValueFrom(
    rpc.transport.request(modules, modules.methods.updateModule, {
      idempotencyKey: crypto.randomUUID(),
      moduleId: id,
      overrideReason: '',
      fields: {
        title: m.title,
        subjectId: m.subjectId,
        kind: m.kind,
        workloadTenths: m.workloadTenths,
        description: m.description,
        completionCriteria: m.completionCriteria,
        learningGoals: m.learningGoals,
        additionalInfo: m.additionalInfo,
        code: m.code,
        typeLabel: m.typeLabel,
        typeBuiltin: m.typeBuiltin,
        excludedFromEvaluation: true,
      },
    }),
  );
}

/** Mael Wyss' Epoch 2 of UJ-15.S69: five modules without weekly hours, four of them completed. */
export const MAELS_MODULES = [
  ['Kochen', DONE],
  ['Tanzen', DONE],
  ['Wald', DONE],
  ['Malen', ATTENDED],
  ['Werken', WORK_MISSING],
] as const;
export const MAELS_COMMENT = 'Das Vogelhaus ist noch nicht fertig.';

/** Offers Mael's modules and enrols him, while the window is open; returns him and the offerings. */
export async function enrolMael(admin: RawRpc): Promise<{ mael: string; offerings: string[] }> {
  const epochId = (await epochOf(admin, 2)).id;
  const mael = await studentId(admin, 'Mael Wyss');
  const offerings: string[] = [];
  for (const [i, [title]] of MAELS_MODULES.entries()) {
    const module = await createModule(admin, title, '', ModuleKind.MODULE_KIND_OFFER, 0);
    // Lukas Meier is free in the first window of every day: a clash would hold the release back.
    const id = await offer(admin, module, 'Lukas Meier', { epochId, weekday: i + 1, firstWindow: 1, lastWindow: 1 });
    await enrolFor(admin, mael, id);
    offerings.push(id);
  }
  return { mael, offerings };
}

/** The school admin records the completions of Mael's modules. */
export async function recordMael(
  office: Page,
  server: Server,
  mael: string,
  offerings: readonly string[],
): Promise<void> {
  for (const [i, [, status]] of MAELS_MODULES.entries()) {
    await record(office, server, offerings[i]!, [
      entry(mael, status, status === WORK_MISSING ? { comment: MAELS_COMMENT } : {}),
    ]);
  }
}

/** The school admin saves the explanation of the module overview and the percentage (slice 9B.52); what is left out stays. */
export async function saveOverview(admin: RawRpc, change: Partial<OverviewSettings>): Promise<void> {
  const { settings } = await firstValueFrom(admin.transport.request(reports, reports.methods.getOverviewSettings, {}));
  await firstValueFrom(
    admin.transport.request(reports, reports.methods.saveOverviewSettings, {
      idempotencyKey: crypto.randomUUID(),
      settings: { ...settings!, ...change },
    }),
  );
}
