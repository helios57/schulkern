import { expect, test } from '../../fixtures';
import { withRpc } from '../../fixtures/catalog';
import { childId } from '../../fixtures/half-days';
import {
  KARIN,
  LUKAS,
  WRITING_DAY,
  createTemplate,
  enter,
  fieldOf,
  onDay,
  openReport,
  schoolWithLevels,
  setFacts,
} from '../../fixtures/year-report';
import { YearReportStart } from '../../../frontend/src/gen/schulkern/learning/v1/year_report_template';

// UJ-02.E93 (slice 6B.9, feature learning, boards YearReportTemplate and YearReport; REQ-CUST-ACAD-069, -070): a report in French, written by somebody whose app speaks
// German: the sentences agree with the child, the buttons stay as they are.

test('UJ-02 a French report is written in a German app, and its words agree with the child @UJ-02.E93', async ({
  page,
  server,
  mail,
  newPage,
  shot,
}) => {
  const karin = await newPage();
  await onDay(server, WRITING_DAY);
  await enter(karin, server, mail, KARIN);
  const { leo, template } = await withRpc(karin, server, async (rpc) => {
    await schoolWithLevels(rpc);
    const leo = await childId(rpc, 'Leo Keller');
    await setFacts(rpc, leo, { sex: 'M', enteredOn: { year: 2023, month: 8, day: 21 } });
    const template = await createTemplate(rpc, '', 'Spielhausen', YearReportStart.YEAR_REPORT_START_SENTENCES, 'fr-CH');
    return { leo, template };
  });
  await karin.goto(`/year-reports/templates/${template}`);
  await expect(karin.getByTestId('yr.section.title').nth(1)).toHaveText('Apprendre et travailler');
  await expect(karin.getByTestId('yr.tab.structure')).toHaveText('Aufbau');
  await shot('UJ-02.E93', 'YearReportTemplate', karin);

  await enter(page, server, mail, LUKAS);
  await openReport(page, leo, 'Leo Keller');
  for (const [name, i] of [
    ['Intérêt', 2],
    ['Objectifs', 0],
  ] as const) {
    const field = await fieldOf(page, name);
    await field.getByTestId('yr.choice').nth(i).click();
    await expect(field.getByTestId('yr.field.shown')).toBeVisible();
  }
  await expect((await fieldOf(page, 'Intérêt')).getByTestId('yr.field.shown')).toHaveText(
    "Leo a montré de l'intérêt pour certains thèmes et a participé après avoir été encouragé.",
  );
  const goals = await fieldOf(page, 'Objectifs');
  await expect(goals.getByTestId('yr.field.shown')).toHaveText(
    'Il a choisi ses propres objectifs et les a atteints le plus souvent sans aide.',
  );
  await expect(goals.getByTestId('yr.field.other')).toHaveText('Anderer Satz');
  await shot('UJ-02.E93', 'YearReport');
});
