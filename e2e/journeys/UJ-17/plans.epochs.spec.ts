import { expect, test } from '../../fixtures';
import { askedForRobotik, loginStudents } from '../../fixtures/enrol-admin';
import { signIn } from '../../fixtures/login';
import { enrolAll } from '../../fixtures/planner';

// UJ-17.S32: the enrolment overview (slice 2B.7, feature epochs, boards Catalog and Enrolments): the tiles
// of the state of the plans, the students without a plan with class and coach, and the limited offerings,
// live. Eleven students ask for Robotik-Labor (max. 8); two of them submit their plan. Confirming a plan is
// the coach's (slice 2C.1), so no plan is confirmed here.

test.describe('UJ-17 the enrolment overview', () => {
  test('tiles, students without a plan and the limited offerings follow a request and a submitted plan live @UJ-17.S32 @phone', async ({
    page,
    server,
    mail,
    newPage,
    shot,
  }) => {
    const { world, asked, others } = await askedForRobotik(page, newPage, server, mail, undefined, {
      byLink: true,
    });

    // Catalog: the way in.
    await page.goto(`/modules/catalog?epoch=${world.epoch}`);
    await shot('UJ-17.S32', 'Catalog');
    await page.getByTestId('catalog.enrolments').click();
    await expect(page.getByTestId('enrolments.title')).toHaveText('Einschreibungen Epoche 2');

    const tile = (name: string) => page.getByTestId(`enrolments.tile.${name}`).getByTestId('enrolments.tile.value');
    const students = Number((await page.getByTestId('enrolments.students').innerText()).split(' ')[0]);
    expect(students).toBeGreaterThan(11);
    const limited = await page.getByTestId('enrolments.offering').count();
    const robotik = page.getByTestId('enrolments.offering').filter({ hasText: 'Robotik-Labor' });

    // Eleven students hold a draft with Robotik-Labor; nobody submitted, nobody is confirmed.
    await expect(tile('confirmed')).toHaveText(`0 / ${students}`);
    await expect(tile('submitted')).toHaveText('0');
    await expect(tile('without')).toHaveText(String(students - 11));
    await expect(tile('overbooked')).toHaveText(`1 / ${limited}`);
    await expect(page.getByTestId('enrolments.without.item')).toHaveCount(students - 11);
    await expect(robotik.getByTestId('enrolments.offering.state')).toHaveText('Ziehung nötig');
    await expect(robotik.getByTestId('enrolments.offering.count')).toHaveText('11 / 8');

    // The students without a plan, with class and coach.
    const quiet = others[0]!;
    const row = page.getByTestId('enrolments.without.item').filter({ hasText: quiet.name });
    await expect(row).toContainText(`${quiet.class}, Coach `);
    await shot('UJ-17.S32', 'Enrolments');

    // Two students submit their plan: the tile follows without a reload.
    for (const [i, student] of asked.slice(0, 2).entries()) {
      await student.page.goto('/plan');
      await student.page.getByTestId('plan.submit').click();
      await expect(student.page.getByTestId('plan.state')).toHaveText('Eingereicht');
      await expect(tile('submitted')).toHaveText(String(i + 1));
    }

    // A student without a plan asks for a place in Robotik-Labor: 11 become 12 and she leaves the list, live.
    const late = await newPage();
    await signIn(late, server, mail, quiet.email);
    await enrolAll(late, server, [world.offerings['robotik']!]);
    await expect(robotik.getByTestId('enrolments.offering.count')).toHaveText('12 / 8');
    await expect(tile('without')).toHaveText(String(students - 12));
    await expect(page.getByTestId('enrolments.without.item').filter({ hasText: quiet.name })).toHaveCount(0);
    expect(loginStudents().length).toBeGreaterThan(12);
  });
});
