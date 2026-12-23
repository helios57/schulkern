import { firstValueFrom } from 'rxjs';
import { MasterDataServiceDefinition } from '../../../frontend/src/gen/schulkern/core/v1/people';
import { YearReportStart } from '../../../frontend/src/gen/schulkern/learning/v1/year_report_template';
import { expect, test } from '../../fixtures';
import { withRpc } from '../../fixtures/catalog';
import {
  KARIN,
  RYSER,
  createTemplate,
  enter,
  fieldOf,
  onDay,
  openReport,
  reportWorld,
  saveField,
  templates,
} from '../../fixtures/year-report';

// UJ-02.E83 (slice 6B.7, feature learning, board YearReport; REQ-CUST-ACAD-071): a child changes her level after her report began. It keeps its template until
// the coach chooses the other one, and no text is lost on the way there and back.

const people = MasterDataServiceDefinition;

test('UJ-02 a report keeps its template until the coach changes it, and no text goes @UJ-02.E83', async ({
  page,
  server,
  mail,
  newPage,
  shot,
}) => {
  const karin = await newPage();
  await onDay(server, '2027-05-06T09:00:00+02:00');
  await enter(karin, server, mail, KARIN);
  const w = await reportWorld(server, karin);
  await enter(page, server, mail, RYSER);
  await withRpc(page, server, (rpc) => saveField(rpc, w.julia, 'Ziele', 0));
  await onDay(server, '2027-05-10T09:00:00+02:00');
  await enter(karin, server, mail, KARIN);
  await withRpc(karin, server, async (rpc) => {
    await createTemplate(rpc, 'Oberstufe', 'Lernwil', YearReportStart.YEAR_REPORT_START_SUBJECTS);
    const { levels } = await firstValueFrom(
      rpc.transport.request(templates, templates.methods.listYearReportTemplates, {}),
    );
    await firstValueFrom(
      rpc.transport.request(people, people.methods.setStudentLevel, {
        idempotencyKey: crypto.randomUUID(),
        studentId: w.julia,
        levelId: levels.find((l) => l.name === 'Oberstufe')!.id,
        fromDay: { year: 2027, month: 5, day: 10 },
        preview: false,
      }),
    );
  });

  await onDay(server, '2027-06-07T14:02:00+02:00');
  await enter(page, server, mail, RYSER);
  await openReport(page, w.julia, 'Julia Widmer');
  await expect(page.getByTestId('yr.other.text')).toHaveText(
    'Julia ist seit 10.05.2027 auf der Stufe Oberstufe. Dieser Bericht folgt der Vorlage Mittelstufe · Lernwil.',
  );
  await shot('UJ-02.E83', 'YearReport');
  await page.getByTestId('yr.other.go').click();
  await expect(page.getByTestId('yr.outside.text')).toContainText('setzte sich eigene Ziele');
  await fieldOf(page, 'Das Schuljahr im Überblick');
  await expect(page.locator('[data-e2e="yr.field"][data-name="Ziele"]')).toHaveCount(0);

  await expect(page.getByTestId('yr.other.go')).toHaveText('Zurück zu Mittelstufe · Lernwil');
  await page.getByTestId('yr.other.go').click();
  const goals = await fieldOf(page, 'Ziele');
  await expect(goals).toContainText('setzte sich eigene Ziele und erreichte sie meistens ohne Hilfe.');
  await expect(page.getByTestId('yr.outside')).toHaveCount(0);
});
