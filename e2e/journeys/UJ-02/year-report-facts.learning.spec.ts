import { YearReportStart } from '../../../frontend/src/gen/schulkern/learning/v1/year_report_template';
import type { Locator } from '@playwright/test';
import { expect, test } from '../../fixtures';
import { withRpc } from '../../fixtures/catalog';
import { childId } from '../../fixtures/half-days';
import {
  ANDREA,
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

// UJ-02.E95 (slice 6B.2, feature learning, boards YearReport and PersonEdit; REQ-CUST-ACAD-070, REQ-CUST-GOV-046): the introduction of *Nach
// Fächern* waits for a date of birth, and names no form of address where the first name stands.

/** The text as it stands in the page, every space of it: toHaveText would fold two into one. */
const exactly = (field: Locator) =>
  field
    .getByTestId('yr.field.shown')
    .evaluate((e) => [...e.querySelectorAll('span, mark')].map((x) => x.textContent).join(''));

test.describe('UJ-02 what a report needs of a child', () => {
  test('Finn without a date of birth and with the tick, Lara without a sex: the introduction waits, then reads without Herr or Frau and without a space too many @UJ-02.E95', async ({
    page,
    server,
    mail,
    newPage,
    shot,
  }) => {
    await onDay(server, WRITING_DAY);
    const karin = await enter(await newPage(), server, mail, KARIN);
    const { finn, lara } = await withRpc(karin, server, async (rpc) => {
      await schoolWithLevels(rpc);
      await createTemplate(rpc, 'Oberstufe', 'Lernwil', YearReportStart.YEAR_REPORT_START_SUBJECTS);
      const [f, l] = [await childId(rpc, 'Finn Gerber'), await childId(rpc, 'Lara Wenger')];
      const enteredOn = { year: 2024, month: 8, day: 19 };
      await setFacts(rpc, f, { sex: 'M', firstName: true, birthDate: null, enteredOn });
      await setFacts(rpc, l, { sex: '', birthDate: { year: 2013, month: 5, day: 1 }, enteredOn });
      return { finn: f, lara: l };
    });
    await enter(page, server, mail, LUKAS);
    await openReport(page, lara, 'Lara Wenger');
    await expect((await fieldOf(page, 'Einleitung')).getByTestId('yr.field.shown')).toHaveText(
      'Lara Wenger wurde am 1. Mai 2013 geboren und ist seit August 2024 an unserer Schule.',
    );
    expect(await exactly(await fieldOf(page, 'Einleitung'))).toBe(
      'Lara Wenger wurde am 1. Mai 2013 geboren und ist seit August 2024 an unserer Schule.',
    );
    await openReport(page, finn, 'Finn Gerber');
    const introduction = await fieldOf(page, 'Einleitung');
    await expect(introduction.getByTestId('yr.field.state')).toHaveText('Offen');
    await expect(introduction.getByTestId('yr.field.birth')).toContainText('Geburtsdatum fehlt.');
    await expect(introduction.getByTestId('yr.field.shown')).toHaveCount(0);
    await expect(introduction.getByTestId('yr.field.person')).toHaveAttribute('href', `/student/${finn}`);
    await shot('UJ-02.E95', 'YearReport');

    const office = await enter(await newPage(), server, mail, ANDREA);
    await office.goto(`/people/${finn}/edit`);
    await office.getByTestId('people.edit.birthDate').fill('14.02.2013');
    await office.getByTestId('people.edit.reason.birth_date').fill('Von den Eltern gemeldet');
    await shot('UJ-02.E95', 'PersonEdit', office);
    await office.getByTestId('people.edit.save').click();
    await expect(office.getByTestId('people.person.report')).toBeVisible();
    await expect(introduction.getByTestId('yr.field.shown')).toHaveText(
      'Finn Gerber wurde am 14. Februar 2013 geboren und ist seit August 2024 an unserer Schule.',
    );
    expect(await exactly(introduction)).toBe(
      'Finn Gerber wurde am 14. Februar 2013 geboren und ist seit August 2024 an unserer Schule.',
    );
  });
});
