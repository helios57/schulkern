import type { Page } from '@playwright/test';
import { firstValueFrom } from 'rxjs';
import { Role } from '../../../frontend/src/gen/schulkern/core/v1/session';
import { expect, test } from '../../fixtures';
import { withRpc } from '../../fixtures/catalog';
import {
  KARIN,
  PETRA,
  RYSER,
  WRITING_DAY,
  enter,
  fieldOf,
  getTemplate,
  onDay,
  openBlock,
  openReport,
  reportWorld,
  saveField,
  templates,
} from '../../fixtures/year-report';
import { MasterDataServiceDefinition } from '../../../frontend/src/gen/schulkern/core/v1/people';
import { staffId } from '../../fixtures/deputy';

// UJ-02.E17 and E90 (slice 6B.9, feature learning, boards YearReportTemplate and YearReport; REQ-CUST-ACAD-069, -071): the template changes while reports are
// written, and two people change the same part of it. Nothing anybody wrote is lost.

const PRACTISE = 'Üben';

/** A sentence of the open block by its number; it is opened to be changed. */
async function editSentence(page: Page, i: number) {
  const row = page.getByTestId('yr.sentence').nth(i);
  await row.getByTestId('yr.sentence.open').click();
  return page.getByTestId('yr.sentence.edit');
}

test('UJ-02 a corrected sentence reaches the reports, an edited text stays, and a removed block comes back word for word @UJ-02.E17', async ({
  page,
  server,
  mail,
  newPage,
  shot,
}) => {
  await onDay(server, WRITING_DAY);
  await enter(page, server, mail, KARIN);
  const w = await reportWorld(server, page);
  const daniel = await enter(await newPage(), server, mail, RYSER);
  await withRpc(daniel, server, async (rpc) => {
    await saveField(rpc, w.julia, 'Ziele', 0);
    await saveField(rpc, w.julia, PRACTISE, { $case: 'text', text: 'Julia übte mit Karten.' });
    await saveField(rpc, w.levin, PRACTISE, { $case: 'text', text: 'Levin übte draussen.' });
  });
  const weeks = await withRpc(page, server, async (rpc) =>
    (await getTemplate(rpc, w.template)).sections
      .flatMap((s) => s.blocks)
      .find((b) => b.text.includes('Projektwoche'))!,
  );
  await withRpc(daniel, server, (rpc) =>
    saveField(rpc, w.levin, weeks.name, { $case: 'text', text: 'Levin war im Lager krank.' }),
  );
  // Two texts of the school have the same name: this one is the field of its section.
  const special = daniel
    .getByTestId('yr.chapter')
    .filter({ has: daniel.getByTestId('yr.chapter.title').getByText('Besondere Wochen und Anlässe', { exact: true }) })
    .getByTestId('yr.field');
  await openReport(daniel, w.julia, 'Julia Widmer');
  await expect(await fieldOf(daniel, 'Ziele')).toContainText('setzte sich eigene Ziele');

  // The school admin corrects the sentence and changes the standard text.
  await page.goto(`/year-reports/templates/${w.template}`);
  await withRpc(page, server, async (rpc) => {
    const goals = (await getTemplate(rpc, w.template)).sections
      .flatMap((s) => s.blocks)
      .find((b) => b.name === 'Ziele')!;
    await firstValueFrom(
      rpc.transport.request(templates, templates.methods.saveYearReportSentence, {
        idempotencyKey: crypto.randomUUID(),
        sentenceId: goals.sentences[0]!.sentenceId,
        rowVersion: goals.sentences[0]!.rowVersion,
        text: 'nahm sich eigene Ziele vor und erreichte sie.',
      }),
    );
  });
  await expect(await fieldOf(daniel, 'Ziele')).toContainText('Sie nahm sich eigene Ziele vor und erreichte sie.');
  await openBlock(page, 'Besondere Wochen und Anlässe', weeks.name);
  const text = page.getByTestId('yr.panel.text');
  await text.fill('Im Juni war {Vorname} im Lager.');
  await text.blur();
  await expect(page.getByTestId('yr.panel.text.status')).toContainText('Gespeichert');
  await expect(special).toContainText('Im Juni war Julia im Lager.');

  await openBlock(page, 'Lernen und Arbeiten', PRACTISE);
  await page.getByTestId('yr.panel.remove').click();
  await expect(page.getByTestId('yr.remove.text')).toContainText('In 2 Berichten steht hier schon Text.');
  await shot('UJ-02.E17', 'YearReportTemplate');
  await page.getByTestId('yr.remove.yes').click();
  const gone = page.getByTestId('yr.block.archived').filter({ hasText: PRACTISE });
  await expect(gone).toBeVisible();
  await expect(daniel.locator(`[data-e2e="yr.field"][data-name="${PRACTISE}"]`)).toHaveCount(0);
  await gone.getByTestId('yr.block.restore').click();
  await expect(gone).toHaveCount(0);
  await expect((await fieldOf(daniel, PRACTISE)).getByTestId('yr.field.shown')).toHaveText('Julia übte mit Karten.');
  await openReport(daniel, w.levin, 'Levin Kaufmann');
  await expect((await fieldOf(daniel, PRACTISE)).getByTestId('yr.field.shown')).toHaveText('Levin übte draussen.');
  await expect(special.getByTestId('yr.field.shown')).toHaveText('Levin war im Lager krank.');
  await expect(special.getByTestId('yr.field.state')).toContainText('Angepasst');
  await shot('UJ-02.E17', 'YearReport', daniel);
});

test('UJ-02 two school admins change the same sentence: nothing is overwritten, and another sentence is saved @UJ-02.E90', async ({
  page,
  server,
  mail,
  newPage,
  shot,
}) => {
  await onDay(server, WRITING_DAY);
  await enter(page, server, mail, KARIN);
  const w = await reportWorld(server, page);
  await withRpc(page, server, async (rpc) => {
    const people = MasterDataServiceDefinition;
    const id = await staffId(rpc, 'Petra Lang');
    await firstValueFrom(
      rpc.transport.request(people, people.methods.setRoles, {
        idempotencyKey: crypto.randomUUID(),
        id,
        roles: [Role.ROLE_TEACHER, Role.ROLE_SCHOOL_ADMIN],
        terms: [],
        seen: 'TEACHER',
      }),
    );
  });
  const petra = await enter(await newPage(), server, mail, PETRA);
  await page.goto(`/year-reports/templates/${w.template}`);
  await openBlock(page, 'Lernen und Arbeiten', 'Interesse');
  const mine = await editSentence(page, 0);
  await mine.fill('war neugierig und fragte viel.');

  await withRpc(petra, server, async (rpc) => {
    const s = (await getTemplate(rpc, w.template)).sections
      .flatMap((x) => x.blocks)
      .find((b) => b.name === 'Interesse')!.sentences[0]!;
    await firstValueFrom(
      rpc.transport.request(templates, templates.methods.saveYearReportSentence, {
        idempotencyKey: crypto.randomUUID(),
        sentenceId: s.sentenceId,
        rowVersion: s.rowVersion,
        text: 'war wach und interessiert.',
      }),
    );
  });
  await page.getByTestId('yr.sentence.save').click();
  await expect(page.getByTestId('yr.sentence.edit.conflict')).toContainText('Petra Lang');
  await expect(page.getByTestId('yr.sentence.edit.conflict')).toContainText('war wach und interessiert.');
  await expect(mine).toHaveValue('war neugierig und fragte viel.');
  await shot('UJ-02.E90', 'YearReportTemplate');
  await page.getByTestId('yr.sentence.edit.keep').click();
  await expect(page.getByTestId('yr.sentence.edit.conflict')).toHaveCount(0);
  await page.getByTestId('yr.sentence.close').click();
  await expect(page.getByTestId('yr.sentence').first()).toContainText('war neugierig und fragte viel.');
  const other = await editSentence(page, 1);
  await other.fill('machte gern mit.');
  await page.getByTestId('yr.sentence.save').click();
  await expect(page.getByTestId('yr.sentence.edit.status')).toHaveText('Gespeichert um 14:02');
  await page.getByTestId('yr.sentence.close').click();
  await expect(page.getByTestId('yr.sentence').nth(1)).toContainText('machte gern mit.');
});
