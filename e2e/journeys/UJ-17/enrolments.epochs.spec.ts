import { expect, test } from '../../fixtures';
import { askedForRobotik } from '../../fixtures/enrol-admin';
import { signIn } from '../../fixtures/login';
import { enrolAll } from '../../fixtures/planner';
import { moduleId, offer, setRules } from '../../fixtures/warnings';

// UJ-17.S68: the catalog shows where places are short before the draw (slice 2B.6, feature epochs, board Catalog).

test.describe('UJ-17 the catalog after requests', () => {
  test('rules chip, enrolled and requested, Ziehung nötig and Unter Mindestgrösse @UJ-17.S68', async ({
    page,
    server,
    mail,
    newPage,
    shot,
  }) => {
    let toepfern = '';
    const { world, others } = await askedForRobotik(page, newPage, server, mail, async (admin, w) => {
      // Robotik-Labor: the rule ab OS 8 (HarmoS 9–11); Töpfern (Tue W4) wants at least 6.
      await setRules(admin, await moduleId(admin, 'Robotik-Labor'), [{ grade: [9, 11] }]);
      toepfern = await offer(admin, await moduleId(admin, 'Töpfern'), 'Ruth Ammann', {
        epochId: w.epoch,
        weekday: 2,
        firstWindow: 4,
        lastWindow: 4,
        minParticipants: 6,
      });
    });
    for (const student of others.slice(0, 3)) {
      const studentPage = await newPage();
      await signIn(studentPage, server, mail, student.email);
      await enrolAll(studentPage, server, [toepfern]);
    }

    await page.goto(`/modules/catalog?epoch=${world.epoch}`);
    const robotik = page.getByTestId('catalog.row').filter({ hasText: 'Robotik-Labor' });
    await expect(robotik.getByTestId('catalog.row.rules')).toHaveText('1 Regel');
    await expect(robotik.getByTestId('catalog.row.enrolled')).toHaveText('11 angefragt');
    await expect(robotik.getByTestId('catalog.row.places')).toHaveText('max. 8');
    await expect(robotik.getByTestId('catalog.row.hint')).toHaveText('Ziehung nötig');
    const pottery = page.getByTestId('catalog.row').filter({ hasText: 'Töpfern' });
    await expect(pottery.getByTestId('catalog.row.enrolled')).toHaveText('3');
    await expect(pottery.getByTestId('catalog.row.places')).toHaveText('min. 6');
    await expect(pottery.getByTestId('catalog.row.hint')).toHaveText('Unter Mindestgrösse');
    await shot('UJ-17.S68', 'Catalog');
  });
});
