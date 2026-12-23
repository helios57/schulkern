import { expect, test } from '../../fixtures';
import { withRpc } from '../../fixtures/catalog';
import { openEntry } from '../../fixtures/nav';
import {
  CLAUDIA,
  KARIN,
  RYSER,
  enter,
  fieldOf,
  namePeople,
  onDay,
  openReport,
  reportWorld,
  setTeam,
  setTimeline,
} from '../../fixtures/year-report';

// UJ-02.S88 (slice 6B.7, feature learning, boards YearReportTodo, YearReportTemplate, YearReports, YearReport; REQ-CUST-ACAD-071, -073): care staff
// write the field the template names them for and see nothing else, until the school takes them into the team.

const OBSERVED = 'Beobachtungen aus dem Schulalltag';

test('UJ-02 care staff write what they observed, and whole reports once they are in the team @UJ-02.S88 @phone', async ({
  page,
  server,
  mail,
  newPage,
  shot,
}) => {
  const karin = await newPage();
  await onDay(server, '2027-05-24T09:10:00+02:00');
  await enter(karin, server, mail, KARIN);
  const w = await reportWorld(server, karin);
  await enter(page, server, mail, CLAUDIA);
  await page.goto('/');
  await expect(page.getByTestId('shell.nav.lists').first()).toBeAttached();
  await expect(page.getByTestId('shell.nav.reports')).toHaveCount(0);

  await withRpc(karin, server, async (rpc) => {
    await setTimeline(rpc, w.template);
    await namePeople(rpc, w.template, OBSERVED, ['Claudia Schmid']);
  });
  await expect(page.getByTestId('shell.nav.reports')).toHaveCount(1);
  await expect(page.getByTestId('yr.start.open')).toHaveText(/9\s*Felder für Jahresberichte offen, bis 31.05.2027/);
  await shot('UJ-02.S88', 'Home');
  await openEntry(page, 'reports');
  await page.getByTestId('yr.tab.open').click();
  await expect(page.getByTestId('yo.sub')).toContainText('Deine Felder bis 31.05.2027');
  await expect(page.getByTestId('yo.group.title')).toHaveText(OBSERVED);
  const child = page.locator('[data-e2e="yo.child"][data-name="Julia Widmer"]');
  await expect(child).toContainText('5./6. Klasse');
  await expect(page.getByTestId('yo.coachees')).toHaveCount(0);
  await page.getByTestId('yo.guide').click();
  await expect(page.locator('#yo-guide')).toContainText('Schreibe in der Vergangenheit');
  const text = child.getByTestId('yr.field.text');
  await text.fill('Julia baute im Garten eine Hütte und lud alle ein.');
  await text.blur();
  await expect(child.getByTestId('yr.field.text.status')).toHaveText('Gespeichert um 09:10');
  await shot('UJ-02.S88', 'YearReportTodo');

  const daniel = await enter(await newPage(), server, mail, RYSER);
  await openReport(daniel, w.julia, 'Julia Widmer');
  const field = await fieldOf(daniel, OBSERVED);
  await expect(field.getByTestId('yr.field.text')).toHaveValue('Julia baute im Garten eine Hütte und lud alle ein.');
  await expect(field).toContainText('Claudia Schmid');

  await karin.goto(`/year-reports/templates/${w.template}?tab=people`);
  await karin.getByTestId('yr.team.care').check();
  await expect(karin.getByTestId('yr.team.status')).toHaveText('Gespeichert');
  await shot('UJ-02.S88', 'YearReportTemplate', karin);
  await withRpc(karin, server, (rpc) =>
    setTeam(rpc, w.template, ['Daniel Ryser', 'Petra Lang', 'Ruth Ammann', 'Claudia Schmid'], true),
  );

  await page.getByTestId('yr.tab.all').click();
  const row = page.locator(`[data-e2e="yr.row"][data-student="${w.julia}"]`);
  await expect(row.getByTestId('yr.row.open')).toBeVisible();
  await shot('UJ-02.S88', 'YearReports');
  await row.getByTestId('yr.row.open').click();
  const goals = await fieldOf(page, 'Persönlicher Schlusssatz');
  await goals.getByTestId('yr.field.text').fill('Alles Gute!');
  await goals.getByTestId('yr.field.text').blur();
  await expect(goals.getByTestId('yr.field.text.status')).toHaveText('Gespeichert um 09:10');
  await shot('UJ-02.S88', 'YearReport');
});
