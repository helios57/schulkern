import { GrpcStatus } from 'nggorpc';
import { firstValueFrom } from 'rxjs';
import { MasterDataServiceDefinition as master } from '../../../frontend/src/gen/schulkern/core/v1/people';
import { expect, test } from '../../fixtures';
import { asStaff, releaseDates } from '../../fixtures/early-dates';
import { SECRET, restrict, textOf } from '../../fixtures/family';
import { codeOf, withRpc } from '../../fixtures/health';
import { signIn } from '../../fixtures/login';
import { inYear, listStudents, years } from '../../fixtures/next-year';
import { child, inPreparation, openChild } from '../../fixtures/school-year';
import { seed } from '../../fixtures/seed';

// UJ-07.E33: who reads the children of the year in preparation (slice 11A.2c; REQ-CUST-GOV-062, REQ-CUST-SAFE-012; boards Rollover, YearStudents).

const { karin, andrea } = seed.people;

test.describe('UJ-07 who reads the preparation', () => {
  test('the office reads every child but the one of a restriction, a teacher with the dates none @UJ-07.E33', async ({
    page,
    newPage,
    server,
    mail,
    shot,
  }) => {
    await inPreparation(page, server, mail, '2027-05-20');
    const { yearId, emma } = await withRpc(page, server, async (rpc) => {
      // Leo is a child of the school admin, Mael one of the secretary, whom a restriction names.
      for (const [name, parent] of [
        ['Leo Keller', karin],
        ['Mael Wyss', andrea],
      ] as const) {
        const [firstName, lastName] = parent.name.split(' ') as [string, string];
        await firstValueFrom(
          rpc.transport.request(
            master,
            master.methods.linkGuardian,
            master.methods.linkGuardian.requestType.fromPartial({
              idempotencyKey: crypto.randomUUID(),
              studentId: (await inYear(rpc, name)).studentId,
              firstName,
              lastName,
              email: parent.email,
              flags: { custody: true, academicView: true },
            }),
          ),
        );
      }
      return { yearId: (await listStudents(rpc)).yearId, emma: await inYear(rpc, 'Emma Vogel') };
    });
    await restrict(page, server, 'Mael Wyss', andrea.name);
    await releaseDates(page, server, yearId);

    // The school admin prepares her own child like every other.
    const admin = await newPage();
    await signIn(admin, server, mail, karin.email);
    await admin.goto('/school-year/children');
    await expect(admin.getByTestId('schoolyear.children.count')).toHaveText('46 Kinder, 9 gehen');
    await openChild(admin, 'Leo Keller');
    await admin.getByTestId('schoolyear.child.coach').selectOption('Petra Lang');
    await admin.getByTestId('schoolyear.child.save').click();
    await expect(child(admin, 'Leo Keller').getByTestId('schoolyear.child.mark')).toContainText(['Coach von Hand']);
    await shot('UJ-07.E33', 'YearStudents', admin);

    // The secretary reads one child less, on the page and in the numbers, and nothing says so.
    const office = await newPage();
    await asStaff(office, server, mail, 'andrea');
    await office.goto('/school-year/children');
    await expect(office.getByTestId('schoolyear.children.count')).toHaveText('45 Kinder, 9 gehen');
    await expect(child(office, 'Leo Keller')).toHaveCount(1);
    await expect(child(office, 'Mael Wyss')).toHaveCount(0);
    expect(await textOf(office)).not.toMatch(SECRET);
    await office.getByTestId('schoolyear.tab.overview').click();
    await expect(office.getByTestId('schoolyear.title')).toBeVisible();
    expect(await textOf(office)).not.toMatch(/Mael|Abholverbot|KESB/);
    await shot('UJ-07.E33', 'Rollover', office);

    // The teacher has the dates and nothing else of the year.
    const teacher = await newPage();
    await asStaff(teacher, server, mail, 'lukas');
    await teacher.goto('/school-year/children');
    await expect(teacher).not.toHaveURL(/school-year/);
    const refused = await withRpc(teacher, server, async (rpc) => [
      await codeOf(listStudents(rpc)),
      await codeOf(
        firstValueFrom(
          rpc.transport.request(
            years,
            years.methods.saveYearStudents,
            years.methods.saveYearStudents.requestType.fromPartial({
              idempotencyKey: crypto.randomUUID(),
              yearId,
              students: [{ studentId: emma.studentId, version: emma.version, choice: { goes: true } }],
            }),
          ),
        ),
      ),
      await codeOf(firstValueFrom(rpc.transport.request(years, years.methods.getYearSettings, {}))),
    ]);
    expect(refused).toEqual(Array(3).fill(GrpcStatus.PERMISSION_DENIED));
  });
});
