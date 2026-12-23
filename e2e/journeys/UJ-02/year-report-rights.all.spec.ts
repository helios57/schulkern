import type { Page } from '@playwright/test';
import { firstValueFrom } from 'rxjs';
import { expect, test } from '../../fixtures';
import { KATRIN, PERMISSION_DENIED, answerOf } from '../../fixtures/evaluation';
import { modulesWorld } from '../../fixtures/modules-world';
import type { RawRpc } from '../../fixtures/rpc';
import {
  ANDREA,
  CLAUDIA,
  LUKAS,
  MIRIAM,
  RYSER,
  SIMON,
  enter,
  getReport,
  getTemplate,
  namePeople,
  reports,
  templates,
} from '../../fixtures/year-report';
import { withRpc } from '../../fixtures/catalog';

// UJ-02.E82 (slice 6B.7, features learning and epochs, board YearReportTodo; REQ-CUST-ACAD-071, -072): who may not read or write a draft is refused, whatever she
// asks, and a teacher of one module finds only its fields.

const JULIA = 'Julia Widmer';
const DENIED = `${PERMISSION_DENIED}:year_report`;

test('UJ-02 a draft is read and written only by whoever has a part in it @UJ-02.E82', async ({
  page,
  server,
  mail,
  newPage,
  shot,
}) => {
  const karin = await newPage();
  const w = await modulesWorld(
    server,
    karin,
    mail,
    [
      { title: 'Bruchrechnen', subject: 'Mathematik', teacher: 'Simon Hunziker', epochs: [2], students: [JULIA] },
      { title: 'Fotografie', subject: '', teacher: 'Simon Hunziker', epochs: [3], students: [JULIA], other: true },
    ],
    '2027-06-07T14:02:00+02:00',
  );
  const studentId = w.ids.get(JULIA)!;
  const [report, sentence] = await withRpc(karin, server, async (rpc) => {
    await namePeople(rpc, w.template, 'Beobachtungen aus dem Schulalltag', ['Claudia Schmid']);
    const sections = (await getTemplate(rpc, w.template)).sections;
    return [
      await getReport(rpc, studentId),
      sections.flatMap((s) => s.blocks).flatMap((b) => b.sentences)[0]!,
    ] as const;
  });
  const { academicYearId } = report;
  const keyOf = (name: string) => report.sections.flatMap((s) => s.fields).find((f) => f.name === name)!.key;
  const read = (rpc: RawRpc) =>
    firstValueFrom(rpc.transport.request(reports, reports.methods.getYearReport, { studentId, academicYearId }));
  const write = (name: string) => (rpc: RawRpc) =>
    firstValueFrom(
      rpc.transport.request(reports, reports.methods.saveYearReportField, {
        idempotencyKey: crypto.randomUUID(),
        studentId,
        academicYearId,
        key: keyOf(name),
        rowVersion: 0n,
        change: { $case: 'text', text: 'Fremd.' },
      }),
    );
  const preview = (rpc: RawRpc) =>
    firstValueFrom(rpc.transport.request(reports, reports.methods.previewYearReport, { studentId, academicYearId }));
  const as = async (who: Page, ask: (rpc: RawRpc) => Promise<unknown>) => answerOf(who, server, ask);

  // Simon Hunziker: his own two fields, on the page and in the report.
  await enter(page, server, mail, SIMON);
  await page.goto('/year-reports/open');
  await expect(page.getByTestId('yo.group')).toHaveText([/^Mathematik/, /^Module einer anderen Stufe/]);
  await expect(page.getByTestId('yo.coachees')).toHaveCount(0);
  await shot('UJ-02.E82', 'YearReportTodo');
  const his = await withRpc(page, server, (rpc) => getReport(rpc, studentId));
  expect(his.whole).toBe(false);
  expect([...new Set(his.sections.flatMap((s) => s.fields).map((f) => f.name))]).toEqual([
    'Mathematik',
    'Module einer anderen Stufe',
  ]);
  expect(await as(page, write('Planen'))).toBe(DENIED);
  expect(await as(page, preview)).toBe(DENIED);

  const miriam = await enter(await newPage(), server, mail, MIRIAM);
  expect(await as(miriam, read)).toBe(DENIED);
  const claudia = await enter(await newPage(), server, mail, CLAUDIA);
  expect(await as(claudia, write('Mathematik'))).toBe(DENIED);
  const andrea = await enter(await newPage(), server, mail, ANDREA);
  expect(await as(andrea, read)).toBe(DENIED);
  expect(await as(andrea, write('Planen'))).toMatch(new RegExp(`^${PERMISSION_DENIED}:`));
  const katrin = await enter(await newPage(), server, mail, KATRIN.email);
  for (const ask of [read, write('Planen'), preview])
    expect(await as(katrin, ask)).toMatch(new RegExp(`^${PERMISSION_DENIED}:`));
  const lukas = await enter(await newPage(), server, mail, LUKAS);
  expect(await as(lukas, read)).toBe(DENIED);
  // The coach changes texts, never the template.
  const daniel = await enter(await newPage(), server, mail, RYSER);
  expect(
    await as(daniel, (rpc) =>
      firstValueFrom(
        rpc.transport.request(templates, templates.methods.saveYearReportSentence, {
          idempotencyKey: crypto.randomUUID(),
          sentenceId: sentence.sentenceId,
          rowVersion: sentence.rowVersion,
          text: 'war hier.',
        }),
      ),
    ),
  ).toMatch(new RegExp(`^${PERMISSION_DENIED}:`));
});
