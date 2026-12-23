import { firstValueFrom } from 'rxjs';
import { MasterDataServiceDefinition } from '../../../frontend/src/gen/schulkern/core/v1/people';
import { expect, test } from '../../fixtures';
import { withRpc } from '../../fixtures/catalog';
import { staffId } from '../../fixtures/deputy';
import { KARIN, enter, onDay, reportWorld, reports, setTimeline } from '../../fixtures/year-report';

// UJ-02.E91 (slice 6B.9, feature learning, boards YearReports and YearReportTodo; REQ-CUST-ACAD-071, -073): the parts of a missing coach are the school
// admin's. A child who left is in Go and in Vitest: the app has no way to enter that yet.

const people = MasterDataServiceDefinition;

test('UJ-02 the parts of a missing coach are with the school admin, who finds the child in the overview @UJ-02.E91', async ({
  page,
  server,
  mail,
  shot,
}) => {
  await onDay(server, '2027-05-14T09:00:00+02:00');
  await enter(page, server, mail, KARIN);
  const w = await reportWorld(server, page);
  await withRpc(page, server, async (rpc) => {
    await setTimeline(rpc, w.template);
    // The coach of the others is named for each of them; then the class has no teacher, and Laura nobody.
    const { reports: rows } = await firstValueFrom(
      rpc.transport.request(reports, reports.methods.listYearReports, { academicYearId: '', view: 0 }),
    );
    const others = rows.filter((r) => r.coachName === 'Daniel Ryser' && r.name !== 'Laura Dubach');
    await firstValueFrom(
      rpc.transport.request(people, people.methods.moveCoachees, {
        idempotencyKey: crypto.randomUUID(),
        studentIds: others.map((r) => r.studentId),
        coachUserId: await staffId(rpc, 'Petra Lang'),
        message: '',
        undoable: false,
      }),
    );
    const { classes } = await firstValueFrom(rpc.transport.request(people, people.methods.listClasses, {}));
    const c = classes.find((x) => x.name === '5./6. Klasse')!;
    await firstValueFrom(
      rpc.transport.request(people, people.methods.saveClass, {
        idempotencyKey: crypto.randomUUID(),
        classId: c.id,
        name: c.name,
        siteId: c.siteId,
        classTeacherId: '',
        confirmNoCoach: true,
        opened: c,
      }),
    );
  });

  await onDay(server, '2027-06-15T09:00:00+02:00');
  await enter(page, server, mail, KARIN);
  await page.goto('/overview');
  await expect(page.getByTestId('yr.start.open')).toContainText('Felder für Jahresberichte offen, bis 14.06.2027');
  await shot('UJ-02.E91', 'Dashboard');
  await page.goto('/year-reports');
  await expect(page.getByTestId('yr.stage')).toHaveCount(4);
  const counts = await page.getByTestId('yr.stage.count').allTextContents();
  expect(counts.map(Number).reduce((a, b) => a + b)).toBe(await page.getByTestId('yr.row').count());
  await expect(page.getByTestId('yr.noCoach')).toContainText('Ohne Coach: Laura Dubach.');
  await expect(page.getByTestId('yr.noCoach.person')).toHaveAttribute('href', /\/people\//);
  await shot('UJ-02.E91', 'YearReports');
  await page.getByTestId('yr.tab.open').click();
  await expect(page.getByTestId('yo.mine')).toHaveCount(1);
  await expect(page.getByTestId('yo.mine')).toContainText('Laura Dubach');
  await expect(page.getByTestId('yo.mine.missing')).toContainText('Teile von dir');
  await shot('UJ-02.E91', 'YearReportTodo');
});
