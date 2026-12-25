import { firstValueFrom } from 'rxjs';
import { MasterDataServiceDefinition } from '../../../frontend/src/gen/schulkern/core/v1/people';
import { expect, test } from '../../fixtures';
import { withRpc } from '../../fixtures/catalog';
import { noticeWhat } from '../../fixtures/deputy';
import { KATRIN, PERMISSION_DENIED, answerOf } from '../../fixtures/evaluation';
import { bytesOf, downloadOf, pdfLines } from '../../fixtures/exports';
import { openEntry } from '../../fixtures/nav';
import { seed } from '../../fixtures/seed';
import {
  FAMILY_DAY,
  FINISH_DAY,
  KARIN,
  enter,
  finishReport,
  onDay,
  reportWorld,
  reports,
  setVisible,
} from '../../fixtures/year-report';

// UJ-02.S94, E88 (slice 6B.3, feature learning, boards Home, Documents, YearReportFamily, YearReportPdf and Notifications; REQ-CUST-ACAD-075): the
// families read the finished reports from 2027-06-30 on, and nothing speaks of them before.

const people = MasterDataServiceDefinition;
const NICOLE = seed.roster.guardians.find((g) => g.name === 'Nicole Kaufmann')!.email;
const MARKUS = seed.roster.guardians.find((g) => g.name === 'Markus Vogel')!.email;

test.describe('UJ-02 the family reads the year report', () => {
  test('Katrin Widmer finds nothing the day before, and on the day a notice, the report and its PDF @UJ-02.S94 @phone', async ({
    page,
    server,
    mail,
    newPage,
    shot,
  }) => {
    await onDay(server, FINISH_DAY);
    const karin = await enter(await newPage(), server, mail, KARIN);
    const w = await reportWorld(server, karin);
    await withRpc(karin, server, async (rpc) => {
      await setVisible(rpc, w.template, { year: 2027, month: 6, day: 30 });
      await finishReport(rpc, w.julia);
    });

    await onDay(server, '2027-06-29T18:00:00+02:00');
    await enter(page, server, mail, KATRIN.email);
    await page.goto('/documents');
    await expect(page.getByTestId('docs.none')).toContainText('Noch leer.');
    await shot('UJ-02.S94', 'Documents');
    expect(await noticeWhat(page)).toEqual([]);
    expect(
      await answerOf(page, server, (rpc) =>
        firstValueFrom(
          rpc.transport.request(reports, reports.methods.getFinishedYearReport, {
            studentId: w.julia,
            academicYearId: '',
            version: 0,
          }),
        ),
      ),
    ).toBe(`${PERMISSION_DENIED}:year_report`);
    const before = (await mail.to(KATRIN.email)).length;

    await onDay(server, FAMILY_DAY);
    const told = (await mail.to(KATRIN.email)).slice(0, (await mail.to(KATRIN.email)).length - before);
    expect(told).toHaveLength(1);
    const words = JSON.stringify(told[0]);
    expect(words).toContain('Jahresbericht');
    for (const secret of ['Julia', 'Text zu']) expect(words).not.toContain(secret);

    await page.goto('/');
    await expect(page.getByTestId('shell.child.documents')).toHaveText('Dokumente');
    await shot('UJ-02.S94', 'Home');
    await openEntry(page, 'documents');
    const row = page.getByTestId('docs.row');
    await expect(row).toHaveCount(1);
    await expect(row.getByTestId('docs.row.name')).toHaveText('Jahresbericht 2026/27');
    await expect(row.getByTestId('docs.row.meta')).toHaveText('Fertig am 25.06.2027');
    await expect(row.getByTestId('docs.row.new')).toHaveText('Neu');
    await shot('UJ-02.S94', 'Documents');

    expect(await noticeWhat(page)).toEqual(['Der Jahresbericht von Julia ist da.']);
    await shot('UJ-02.S94', 'Notifications');
    await page.getByTestId('notifications.entry').first().getByRole('link').first().click();
    await page.getByTestId('notice.go').click();
    await expect(page.getByTestId('yf.title')).toHaveText('Jahresbericht Julia Widmer');
    const article = page.getByTestId('yr.article');
    await expect(article).toHaveAttribute('lang', 'de-CH');
    await expect(article.getByRole('heading', { level: 3 }).first()).toBeVisible();
    await expect(article).toContainText('Text zu Gruppencoaching.');
    // No writer, no stage and no draft is on her page.
    await expect(page.getByTestId('shell.main')).not.toContainText('Karin Tobler');
    await expect(page.getByTestId('shell.main')).not.toContainText('Entwurf');
    await shot('UJ-02.S94', 'YearReportFamily');
    const file = await downloadOf(page, () => page.getByTestId('yf.pdf').click());
    expect(file.suggestedFilename()).toBe('jahresbericht-julia-widmer-2026-27.pdf');
    expect(pdfLines(await bytesOf(file)).join('\n')).toContain('Text zu Gruppencoaching.');
  });

  test('Nicole Kaufmann has two children: at Ben, who has no report yet, she never reads the one of Levin', async ({
    page,
    server,
    mail,
    newPage,
    shot,
  }) => {
    await onDay(server, FINISH_DAY);
    const karin = await enter(await newPage(), server, mail, KARIN);
    const w = await reportWorld(server, karin);
    await withRpc(karin, server, (rpc) => finishReport(rpc, w.levin));
    await server.quiesce(); // the mail about it is out before she asks for her link
    await enter(page, server, mail, NICOLE);
    await page.goto('/');
    const cards = page.getByTestId('shell.child');
    await cards.filter({ hasText: 'Ben' }).getByTestId('shell.child.documents').click();
    await expect(page.getByTestId('docs.child')).toHaveText('Ben');
    await expect(page.getByTestId('docs.none')).toContainText('Noch leer.');
    await expect(page.getByTestId('docs.row')).toHaveCount(0);
    await shot('UJ-02.S94', 'Documents');
    await page.getByTestId('docs.child.choose').filter({ hasText: 'Levin' }).click();
    await expect(page.getByTestId('docs.row')).toHaveCount(1);
    await shot('UJ-02.S94', 'Documents');
    await page.getByTestId('docs.row.read').click();
    await expect(page.getByTestId('yf.title')).toHaveText('Jahresbericht Levin Kaufmann');
    await page.getByTestId('yf.back').click();
    await expect(page.getByTestId('docs.child')).toHaveText('Levin');
  });

  test('Markus Vogel, entered for information only, finds the report untold; when his link ends everything of it closes at once @UJ-02.E88', async ({
    page,
    server,
    mail,
    newPage,
    shot,
  }) => {
    await onDay(server, FINISH_DAY);
    const karin = await enter(await newPage(), server, mail, KARIN);
    const w = await reportWorld(server, karin);
    const markus = await withRpc(karin, server, async (rpc) => {
      const child = (await firstValueFrom(rpc.transport.request(people, people.methods.getPerson, { id: w.emma })))
        .person!;
      const link = child.guardians.find((g) => g.name === 'Markus Vogel')!.guardianId;
      const { setGuardianFlags } = people.methods;
      await firstValueFrom(
        rpc.transport.request(
          people,
          setGuardianFlags,
          setGuardianFlags.requestType.fromPartial({
            idempotencyKey: crypto.randomUUID(),
            reason: 'Entscheid vom Januar',
            studentId: w.emma,
            guardianId: link,
            flags: { infoOnly: true },
          }),
        ),
      );
      await finishReport(rpc, w.emma);
      return link;
    });
    await onDay(server, '2027-07-05T10:00:00+02:00');
    await enter(page, server, mail, MARKUS);
    expect((await noticeWhat(page)).filter((n) => n.includes('Jahresbericht'))).toEqual([]);
    await page.goto('/documents');
    await expect(page.getByTestId('docs.row')).toHaveCount(1);
    await expect(page.getByTestId('docs.infoOnly')).toContainText(
      'Du bist für Emma als «nur Information» eingetragen.',
    );
    await shot('UJ-02.E88', 'Documents');
    await page.getByTestId('docs.row.read').click();
    await expect(page.getByTestId('yf.title')).toHaveText('Jahresbericht Emma Vogel');
    await expect(page.getByTestId('yf.infoOnly')).toBeVisible();
    await shot('UJ-02.E88', 'YearReportFamily');

    // Her session of June is over by then.
    await enter(karin, server, mail, KARIN);
    const { unlinkGuardian } = people.methods;
    await withRpc(karin, server, (rpc) =>
      firstValueFrom(
        rpc.transport.request(
          people,
          unlinkGuardian,
          unlinkGuardian.requestType.fromPartial({
            idempotencyKey: crypto.randomUUID(),
            studentId: w.emma,
            guardianId: markus,
          }),
        ),
      ),
    );
    const academicYearId = page.url().split('/').at(-1)!;
    for (const version of [0, 1]) {
      expect(
        await answerOf(page, server, (rpc) =>
          firstValueFrom(
            rpc.transport.request(reports, reports.methods.getYearReportFile, {
              studentId: w.emma,
              academicYearId,
              version,
              offset: 0,
              view: 0,
            }),
          ),
        ),
      ).toBe(`${PERMISSION_DENIED}:year_report`);
    }
    await page.reload();
    await expect(page.getByTestId('yf.failed')).toHaveText('Dieser Bericht ist für dich nicht offen.');
    await expect(page.getByTestId('yr.article')).toHaveCount(0);
    await page.getByTestId('yf.back').click();
    await expect(page.getByTestId('docs.none')).toBeVisible();
  });
});
