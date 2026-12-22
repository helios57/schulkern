import { expect, test } from '../../fixtures';
import { withRpc } from '../../fixtures/catalog';
import { DONE, closingWeek, entry, record } from '../../fixtures/completions';
import { loginStudents } from '../../fixtures/enrol-admin';
import { onTheDay, signedIn } from '../../fixtures/evaluation';
import { trialIn } from '../../fixtures/exports';
import { signInByLink, simonEmail, useSession } from '../../fixtures/login';
import { askFor } from '../../fixtures/places';
import { JOURNEY_DAY, searchWorld } from '../../fixtures/planner';
import { REPORT_DAY, tileOf } from '../../fixtures/reports';
import { seed } from '../../fixtures/seed';
import { enrolFor, studentIds } from '../../fixtures/week';

// UJ-15.E13 (slice 2G.1, feature epochs, boards Enrolments, TeacherModule and Reports; REQ-CUST-ACAD-021): eleven students ask for
// Robotik-Labor (max. 8) and Mia Roth tries it; nobody decides her trial. The draw leaves her out, the completion list has no row for
// her, and her report lists the module as *Schnuppern*, counted nowhere. Her Chor counts.

const MIA = seed.roster.students.find((s) => s.name === 'Mia Roth')!;

test.describe('UJ-15 a trial that nobody decided', () => {
  test('8 / 8 without Mia, no row in Abschluss, and Robotik-Labor · Schnuppern in her report @UJ-15.E13', async ({
    server,
    mail,
    newPage,
    shot,
  }) => {
    await server.clock.set(JOURNEY_DAY);
    await server.quiesce();
    const office = await newPage();
    await useSession(office, 'karin');
    const { epoch, robotik, chor, mia } = await withRpc(office, server, async (admin) => {
      const world = await searchWorld(admin);
      const id = (await studentIds(admin)).get(MIA.name)!;
      await enrolFor(admin, id, world.offerings['chor']!);
      return { epoch: world.epoch, robotik: world.offerings['robotik']!, chor: world.offerings['chor']!, mia: id };
    });
    const eleven = loginStudents()
      .filter((s) => s !== MIA)
      .slice(0, 11);
    await Promise.all(
      eleven.map(async (student) => {
        const page = await newPage();
        await signInByLink(page, server, mail, student.email);
        await askFor(page, server, robotik, '');
      }),
    );
    const trying = await newPage();
    await signInByLink(trying, server, mail, MIA.email);
    await trialIn(server, trying, robotik);

    await closingWeek(server, office);
    // The draw ran over the eleven: eight have a place, three wait, and Mia is neither.
    await office.goto(`/modules/enrolments?epoch=${epoch}`);
    const offering = office.getByTestId('enrolments.offering').filter({ hasText: 'Robotik-Labor' });
    await expect(offering.getByTestId('enrolments.offering.count')).toHaveText('8 / 8');
    await shot('UJ-15.E13', 'Enrolments', office);

    const simon = await signedIn(newPage, server, mail, simonEmail());
    await simon.goto(`/modules/offering/${robotik}`);
    await expect(simon.getByTestId('tm.participant.trial')).toHaveText('Schnuppern');
    await simon.goto(`/modules/offering/${robotik}?tab=completion`);
    await expect(simon.getByTestId('cmp.row')).toHaveCount(8);
    await expect(simon.getByTestId('cmp.row').filter({ hasText: MIA.name })).toHaveCount(0);
    await shot('UJ-15.E13', 'TeacherModule', simon);
    await record(office, server, chor, [entry(mia, DONE)]);

    await onTheDay(server, REPORT_DAY);
    const page = await signedIn(newPage, server, mail, MIA.email);
    await page.goto('/plan/report');
    await expect(page.getByTestId('rp.row.title')).toHaveText(['Chor']);
    await expect(tileOf(page, 'enrolled').getByTestId('rp.tile.value')).toHaveText('1');
    await expect(tileOf(page, 'modules').getByTestId('rp.tile.unit')).toHaveText('von 1');
    await expect(page.getByTestId('rp.uncounted.title')).toHaveText(['Robotik-Labor']);
    await expect(page.getByTestId('rp.uncounted.chip')).toHaveText(['Schnuppern']);
    await expect(page.getByTestId('rp.uncounted.text')).toHaveText(['Ohne Wochenstunden und ohne Abschluss.']);
    await shot('UJ-15.E13', 'Reports', page);
  });
});
