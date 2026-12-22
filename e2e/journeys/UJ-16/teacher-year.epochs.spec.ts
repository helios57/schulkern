import { expect, test } from '../../fixtures';
import { onTheDay, signedIn } from '../../fixtures/evaluation';
import { bytesOf, downloadOf } from '../../fixtures/exports';
import { storedFactor } from '../../fixtures/login';
import { NORA } from '../../fixtures/coach';
import { reportWorld } from '../../fixtures/reports';
import { seed } from '../../fixtures/seed';

// UJ-16.S27 (slice 2G.6, feature epochs, boards Modules and CoachReports; REQ-CUST-ACAD-026): the students of a teacher in the school year with
// the status and comment of each module, on screen and as a CSV; the school admin opens the list of any teacher.
test.describe('UJ-16 the students of a teacher in the school year', () => {
  test('Lukas reads Nora’s Holzwerkstatt II with his comment and saves the CSV; the school admin picks Petra Lang @UJ-16.S27 @phone', async ({
    server,
    mail,
    newPage,
    shot,
  }) => {
    await reportWorld(server, mail, newPage);
    // The closing week of Epoch 5.
    await onTheDay(server, '2027-06-28T09:00:00+02:00');
    const { email } = seed.people.lukas;
    storedFactor(server, 'lukas', email);
    const lukas = await signedIn(newPage, server, mail, email);
    await lukas.goto('/modules');
    await lukas.getByTestId('modules.view.year').click();
    await expect(lukas.getByTestId('ty.title')).toHaveText('Meine Schülerinnen und Schüler im Schuljahr');
    await expect(lukas.getByTestId('ty.year')).toHaveText('Schuljahr 2026/27');
    const nora = lukas
      .getByTestId('ty.student')
      .filter({ has: lukas.getByTestId('ty.student.name').getByText(NORA.name) });
    await expect(nora.getByTestId('ty.student.meta')).toHaveText(`${NORA.class} · Coach Lukas Meier`);
    const holz = nora.getByTestId('ty.module').filter({ hasText: 'Holzwerkstatt II' });
    await expect(holz.getByTestId('ty.module.epoch')).toHaveText('Epoche 2');
    await expect(holz.getByTestId('ty.module.state')).toHaveText('Abgeschlossen');
    await expect(holz.getByTestId('ty.module.text')).toHaveText('Sorgfältig gearbeitet, die Zinken sitzen sauber.');
    const students = await lukas.getByTestId('ty.student').count();
    await expect(lukas.getByTestId('ty.count')).toHaveText(
      students === 1 ? '1 Schülerin oder Schüler' : `${students} Schülerinnen und Schüler`,
    );
    await shot('UJ-16.S27', 'Modules', lukas);
    const download = await downloadOf(lukas, () => lukas.getByTestId('ty.csv').click());
    expect(download.suggestedFilename()).toMatch(/2026-27\.csv$/);
    const csv = (await bytesOf(download)).toString('utf8');
    expect(csv).toMatch(
      /^\uFEFFexternal_id,name,class,coach,epoch,module_code,status,comment,feedback,general_feedback\n/,
    );
    expect(csv).toContain(`,${NORA.name},${NORA.class},Lukas Meier,2,`);
    expect(csv).toContain('COMPLETED,"Sorgfältig gearbeitet, die Zinken sitzen sauber."');
    // One epoch: the list and the file hold only it.
    await lukas.getByTestId('ty.epoch').selectOption({ label: 'Epoche 1' });
    await expect(lukas.getByTestId('ty.empty')).toContainText('Keine Schülerinnen und Schüler in dieser Epoche.');
    await lukas.getByTestId('ty.epoch').selectOption({ label: 'Epoche 2' });
    await expect(holz).toHaveCount(1);
    const second = await downloadOf(lukas, () => lukas.getByTestId('ty.csv').click());
    expect(second.suggestedFilename()).toMatch(/epoche-2\.csv$/);

    // The school admin, from *Auswertungen*.
    storedFactor(server, 'karin', seed.people.karin.email);
    const karin = await signedIn(newPage, server, mail, seed.people.karin.email);
    await karin.goto('/coachees/reports');
    await karin.getByTestId('cr.students').click();
    await karin.getByTestId('ty.teacher').selectOption({ label: 'Petra Lang' });
    await expect(karin.getByTestId('ty.title')).toHaveText('Schülerinnen und Schüler von Petra Lang im Schuljahr');
    await expect(
      karin.getByTestId('ty.module.title').filter({ hasText: 'Deutsch: Rechtschreibung' }).first(),
    ).toBeVisible();
    await shot('UJ-16.S27', 'CoachReports', karin);
  });
});
