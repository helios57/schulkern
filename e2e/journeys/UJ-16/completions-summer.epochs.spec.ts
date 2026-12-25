import { expect, test } from '../../fixtures';
import { withRpc } from '../../fixtures/catalog';
import { DONE, entry, record } from '../../fixtures/completions';
import { FINN, PERMISSION_DENIED, notifyParents, onTheDay, signedIn } from '../../fixtures/evaluation';
import { storedFactor, useSession } from '../../fixtures/login';
import { JOURNEY_DAY } from '../../fixtures/planner';
import { seed } from '../../fixtures/seed';
import { noticeList } from '../../fixtures/unlock';
import { moduleId, moveWindow, offer } from '../../fixtures/warnings';
import { enrolFor, studentIds } from '../../fixtures/week';
import { PETRA } from '../../fixtures/weekplans';

// UJ-16.E61 (slice 2F.10, feature epochs, boards CoachPlans, Notifications and Completions; REQ-CUST-ACAD-018): the enrolments end with the
// school year on 2 July, and the last completion of Epoch 5 comes on 5 July. The coach of the epoch's last day is told and tells the parents.

const MARTIN = seed.roster.guardians.find((g) => g.name === 'Martin Gerber')!;
const RYSER = seed.roster.staff.find((s) => s.name === 'Daniel Ryser')!;
const first = FINN.name.split(' ')[0]!;
const ALL = 'Die Abschlüsse der Epoche 5 sind eingetragen.';
const TOLD = `Die Abschlüsse von ${first} in Epoche 5 sind eingetragen.`;

test.describe('UJ-16 the last epoch in the summer', () => {
  test('Petra Lang records Finn’s last sheet on 5 July: Lukas Meier finds the notice, tells the parents from the read-only plan, and Finn’s father opens the school year that ended @UJ-16.E61', async ({
    server,
    mail,
    page: office,
    newPage,
    shot,
  }) => {
    await server.clock.set(JOURNEY_DAY);
    await server.quiesce();
    await useSession(office, 'karin');
    const w = await withRpc(office, server, async (admin) => {
      const epoch = await moveWindow(admin, 5, '2026-09-28', '2026-10-09');
      const at = { epochId: epoch, weekday: 5, firstWindow: 1, lastWindow: 1 };
      const offering = await offer(admin, await moduleId(admin, 'Deutsch: Rechtschreibung'), PETRA.name, at);
      const finn = (await studentIds(admin)).get(FINN.name)!;
      await enrolFor(admin, finn, offering);
      return { epoch, offering, finn };
    });

    await onTheDay(server, '2027-07-05T09:00:00+02:00');
    const petra = await signedIn(newPage, server, mail, PETRA.email);
    await record(petra, server, w.offering, [entry(w.finn, DONE)]);
    await server.quiesce();

    // His stored session is over in July; he signs in again with the second factor of the setup project.
    storedFactor(server, 'lukas', seed.people.lukas.email);
    const lukas = await signedIn(newPage, server, mail, seed.people.lukas.email);
    expect(await noticeList(lukas)).toContain(ALL);
    await lukas.getByTestId('notifications.entry').filter({ hasText: ALL }).click();
    await lukas.getByTestId('notice.go').click();
    const card = lukas.getByTestId('coach.done');
    await expect(card.getByTestId('coach.done.line')).toHaveText(
      'Abschlüsse eingetragen · Eltern noch nicht benachrichtigt',
    );
    await expect(lukas.getByTestId('coach.confirm')).toHaveCount(0);
    await shot('UJ-16.E61', 'CoachPlans', lukas);
    const ryser = await signedIn(newPage, server, mail, RYSER.email);
    expect(await notifyParents(ryser, server, w.finn, w.epoch)).toBe(`${PERMISSION_DENIED}:coachee`);
    await card.getByTestId('coach.done.notify').click();
    await expect(card.getByTestId('coach.done.line')).toHaveText('Eltern benachrichtigt am 05.07.2027 von Lukas Meier');
    await server.quiesce();

    const martin = await signedIn(newPage, server, mail, MARTIN.email);
    expect(await noticeList(martin)).toContain(TOLD);
    await martin.getByTestId('notifications.entry').filter({ hasText: TOLD }).click();
    await martin.getByTestId('notice.go').click();
    await expect(martin.getByTestId('cp.title')).toHaveText(`Modulabschlüsse von ${first}`);
    await expect(martin.getByTestId('cp.list.title')).toContainText('Epoche 5');
    await expect(martin.getByTestId('cp.standing')).toHaveText(
      `Alle Abschlüsse von ${first} in der Epoche 5 sind eingetragen.`,
    );
    await expect(martin.getByTestId('cp.row')).toHaveCount(1);
    await shot('UJ-16.E61', 'Completions', martin);
  });
});
