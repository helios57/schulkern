import type { Page } from '@playwright/test';
import { GrpcStatus } from 'nggorpc';
import { firstValueFrom, toArray } from 'rxjs';
import { ContactListServiceDefinition as lists } from '../../../frontend/src/gen/schulkern/core/v1/lists';
import { expect, test } from '../../fixtures';
import { asStaff } from '../../fixtures/early-dates';
import { pdfText } from '../../fixtures/exports';
import { codeOf, withRpc } from '../../fixtures/health';
import { download, openPhones } from '../../fixtures/lists';
import { listStudents, noaEntersIdaGoes } from '../../fixtures/next-year';
import { inPreparation } from '../../fixtures/school-year';

// UJ-07.S23: the class list and the coach list of the year in preparation, for the office (slice 11A.2c; REQ-CUST-GOV-062; boards ClassList, CoachList).

const NEXT = '2027/28 · In Vorbereitung';
const at = (page: Page, id: string) => page.getByTestId(`lists.${id}`);

test.describe('UJ-07 the lists of the next school year', () => {
  test('the secretary prints both lists of the new year, and the running one stays chosen @UJ-07.S23', async ({
    page,
    newPage,
    server,
    mail,
    shot,
  }) => {
    const [admin, teacher] = [await newPage(), await newPage()];
    await inPreparation(admin, server, mail, '2027-06-14');
    const yearId = await withRpc(admin, server, async (rpc) => {
      await noaEntersIdaGoes(rpc);
      return (await listStudents(rpc)).yearId;
    });
    await asStaff(page, server, mail, 'andrea');
    await openPhones(page);
    for (const [tab, list, board] of [
      ['classList', 'classes', 'ClassList'],
      ['coaches', 'coaches', 'CoachList'],
    ] as const) {
      await page.getByTestId(`people.tab.${tab}`).click();
      const year = at(page, `${list}.year`);
      await expect(year.locator('option:checked')).toHaveText('2026/27');
      await expect(at(page, 'prepared')).toHaveCount(0);
      await year.selectOption({ label: NEXT });
      await expect(at(page, 'prepared')).toHaveText('In Vorbereitung');
      const names = at(page, list === 'classes' ? 'pupil.lastName' : 'coachee.name');
      await expect(names).toHaveCount(46);
      await expect(names.getByText(list === 'classes' ? 'Zimmerli' : 'Noa Z.', { exact: true })).toHaveCount(1);
      await expect(names.getByText(list === 'classes' ? 'Kälin' : 'Ida K.', { exact: true })).toHaveCount(0);
      await shot('UJ-07.S23', board);
      const text = pdfText((await download(page, `lists.${list}.pdf`)).data);
      expect(text).toContain('In Vorbereitung');
      expect(text).toContain('14.06.2027');
      expect(text).toContain('Noa');
      expect(text).not.toContain('Kälin');
      // Opened again, the list shows the running year.
      await page.reload();
      await expect(year.locator('option:checked')).toHaveText('2026/27');
    }

    await asStaff(teacher, server, mail, 'lukas');
    await openPhones(teacher);
    await teacher.getByTestId('people.tab.classList').click();
    await expect(at(teacher, 'classes.year').locator('option')).toHaveText(['2026/27']);
    const refused = await withRpc(teacher, server, async (rpc) => [
      await codeOf(
        firstValueFrom(rpc.transport.request(lists, lists.methods.getClassList, { yearId }).pipe(toArray())),
      ),
      await codeOf(
        firstValueFrom(rpc.transport.request(lists, lists.methods.getCoachList, { yearId }).pipe(toArray())),
      ),
    ]);
    expect(refused).toEqual([GrpcStatus.NOT_FOUND, GrpcStatus.NOT_FOUND]);
  });
});
