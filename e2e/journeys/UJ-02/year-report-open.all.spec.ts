import { expect, test } from '../../fixtures';
import { type Lesson, modulesWorld } from '../../fixtures/modules-world';
import { RUTH, enter, middleTemplate, setTimeline } from '../../fixtures/year-report';

// UJ-02.S87 (slice 6B.7, features learning and epochs, boards TeacherWeek and YearReportTodo; REQ-CUST-ACAD-073): a teacher finds what she has to write
// on her start page and writes it in one place.

const LESSONS: readonly Lesson[] = [
  {
    title: 'Theater Mittelstufe',
    subject: '',
    teacher: 'Ruth Ammann',
    epochs: [2],
    students: ['Julia Widmer', 'Emma Vogel'],
    feedback: { 'Julia Widmer': 'Julia spielte eine Hauptrolle.' },
  },
  {
    title: 'Kochen',
    subject: '',
    teacher: 'Ruth Ammann',
    epochs: [3],
    students: ['Julia Widmer', 'Levin Kaufmann'],
  },
];

test('UJ-02 a teacher writes her fields of the year reports in one place, and the numbers fall live @UJ-02.S87 @phone', async ({
  page,
  server,
  mail,
  newPage,
  newTab,
  shot,
}) => {
  const karin = await newPage();
  await modulesWorld(server, karin, mail, LESSONS, '2027-05-24T14:02:00+02:00', {
    template: async (admin) => {
      const id = await middleTemplate(admin);
      await setTimeline(admin, id);
      return id;
    },
  });

  await enter(page, server, mail, RUTH);
  await page.goto('/start');
  // Theater: two children and the description; Kochen: two and the description.
  await expect(page.getByTestId('yr.start.open')).toHaveText(/6\s*Felder für Jahresberichte offen, bis 31.05.2027/);
  await shot('UJ-02.S87', 'TeacherWeek');
  await page.getByTestId('yr.start.open').click();

  await expect(page.getByTestId('yo.sub')).toContainText('Deine Felder bis 31.05.2027');
  await expect(page.getByTestId('yo.group')).toHaveText([/Kochen · 3 offen/, /Theater Mittelstufe · 3 offen/]);
  const second = await newTab();
  await second.goto('/year-reports/open');
  await expect(second.getByTestId('yo.group')).toHaveText([/Kochen · 3 offen/, /Theater Mittelstufe · 3 offen/]);

  // The draft of the epoch stands there to look at; Kochen has nothing yet.
  const choose = async (name: string) => {
    await page.getByTestId('yo.group').filter({ hasText: name }).click();
    await expect(page.locator('[data-e2e="yo.group"][aria-current="true"]')).toContainText(name);
    await expect(page.locator('#yo-t-gen')).toContainText(name);
  };
  await choose('Theater');
  const child = (name: string) => page.locator(`[data-e2e="yo.child"][data-name="${name}"]`);
  await expect(child('Julia Widmer').getByTestId('yr.field.state')).toContainText('Entwurf prüfen');
  await child('Julia Widmer').getByTestId('yr.field.confirm').click();
  await expect(page.getByTestId('yo.left')).toHaveText('2 offen');
  await choose('Kochen');
  const julia = child('Julia Widmer').getByTestId('yr.field.text');
  await julia.fill('Julia schmeckte jede Sauce ab.');
  await julia.blur();
  await expect(page.getByTestId('yo.left')).toHaveText('2 offen');
  await child('Levin Kaufmann').getByTestId('yr.field.omit').click();
  await expect(page.getByTestId('yo.left')).toHaveText('1 offen');
  await expect(second.getByTestId('yo.group').first()).toHaveText(/Kochen · 1 offen/);
  await shot('UJ-02.S87', 'YearReportTodo');

  // The last ones: the two descriptions and Emma's sentences.
  const general = page.getByTestId('yo.general.text');
  await general.fill('Wir kochten für viele.');
  await general.blur();
  await expect(page.getByTestId('yo.left')).toHaveText('Alles geschrieben');
  await choose('Theater');
  await general.fill('Wir spielten zwei Stücke.');
  await general.blur();
  const emma = child('Emma Vogel').getByTestId('yr.field.text');
  await emma.fill('Emma malte das Bühnenbild.');
  await emma.blur();
  await expect(page.getByTestId('yo.thanks')).toContainText('Alles geschrieben. Danke!');
  await expect(second.getByTestId('yo.thanks')).toBeVisible();
});
