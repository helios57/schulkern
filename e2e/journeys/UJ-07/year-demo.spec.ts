import { GrpcStatus } from 'nggorpc';
import { firstValueFrom, toArray } from 'rxjs';
import { ContactListServiceDefinition as lists } from '../../../frontend/src/gen/schulkern/core/v1/lists';
import { expect, test } from '../../fixtures';
import { become } from '../../fixtures/demo';
import { codeOf, withRpc } from '../../fixtures/health';
import { listStudents } from '../../fixtures/next-year';
import { child, openChild } from '../../fixtures/school-year';
import { seed } from '../../fixtures/seed';

// UJ-07.S33: the public demo has a school year in preparation to try (slice 11A.2c; REQ-TECH-QA-012; boards Rollover, YearStudents, ClassList, Demo). That the
// nightly reset brings it back, also after a release: Go tests of internal/seed.

test.describe('UJ-07 the demo prepares a school year', () => {
  test.use({ demo: true });

  test('a visitor changes a coach and reads the class list of the new year, a mother finds nothing of it @UJ-07.S33', async ({
    page,
    newPage,
    server,
    shot,
  }) => {
    await page.goto('/demo');
    await shot('UJ-07.S33', 'Demo');
    await page.getByTestId(`auth.demo.pick-${seed.people.karin.persona}`).click();
    await page.getByTestId('people.dashboard.year').click();
    await expect(page.getByTestId('schoolyear.title')).toHaveText('Schuljahr 2027/28');
    await expect(page.getByTestId('schoolyear.open.point')).toHaveCount(3);
    await expect(page.getByTestId('schoolyear.number.children')).toContainText('1 neu');
    await expect(page.getByTestId('schoolyear.coaches.state')).not.toContainText('noch nicht');
    await expect(page.getByTestId('schoolyear.classes.state')).toContainText('noch nicht');
    await shot('UJ-07.S33', 'Rollover');

    await page.getByTestId('schoolyear.tab.children').click();
    await openChild(page, 'Leo Keller');
    await page.getByTestId('schoolyear.child.coach').selectOption('Petra Lang');
    await page.getByTestId('schoolyear.child.save').click();
    await expect(child(page, 'Leo Keller').getByTestId('schoolyear.child.meta')).toContainText('Petra Lang');
    await shot('UJ-07.S33', 'YearStudents');
    const yearId = await withRpc(page, server, async (rpc) => (await listStudents(rpc)).yearId);
    await page.goto(`/lists/classes?year=${yearId}`);
    await expect(page.getByTestId('lists.prepared')).toBeVisible();
    await expect(
      page.getByTestId('lists.pupil').filter({ hasText: 'Leo' }).getByTestId('lists.pupil.coach'),
    ).toContainText('Petra');
    await shot('UJ-07.S33', 'ClassList');

    const mother = await newPage();
    await mother.goto('/demo');
    await become(mother, seed.people.mirjam.persona);
    await mother.goto('/notifications');
    await expect(mother.getByRole('heading', { level: 1 })).toBeVisible();
    await expect(mother.getByText('2027/28')).toHaveCount(0);
    const list = await withRpc(mother, server, (rpc) =>
      codeOf(firstValueFrom(rpc.transport.request(lists, lists.methods.getClassList, { yearId }).pipe(toArray()))),
    );
    expect(list).toBe(GrpcStatus.PERMISSION_DENIED);
  });
});
