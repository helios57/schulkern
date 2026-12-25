import { PickupServiceDefinition } from '../../../frontend/src/gen/schulkern/core/v1/pickup';
import { expect, test } from '../../fixtures';
import {
  endByRpc,
  isMissing,
  isThere,
  openAlarm,
  plannedAtLernwil,
  startByRpc,
  tick,
  tapsAt,
} from '../../fixtures/alarm';
import { withRpc } from '../../fixtures/catalog';
import { call } from '../../fixtures/comm';
import { SECRET, textOf } from '../../fixtures/family';
import { PETRA, childId, staffId } from '../../fixtures/lists';
import { signIn, useSession } from '../../fixtures/login';
import { seed } from '../../fixtures/seed';

// UJ-09.E90: whom a pickup restriction names for Emma Vogel, whose class is at Lernwil, counts there without a number (slice 7B.4; REQ-CUST-SAFE-012, boards
// AttendanceList, AssemblyPoint). It needs the feature safety. The day is Tuesday 2027-01-12.

test.describe('UJ-09 counting without numbers', () => {
  test('he reads no number and no all-clear, ticks whom he sees, and somebody else ends the drill @UJ-09.E90', async ({
    page: claudia,
    server,
    mail,
    newPage,
    shot,
  }) => {
    const [karin, petra] = [await newPage(), await newPage()];
    await useSession(karin, 'karin');
    await plannedAtLernwil(karin, server);
    const [emma, user] = await withRpc(karin, server, async (rpc) => [
      await childId(rpc, 'Emma Vogel'),
      await staffId(rpc, 'Claudia Schmid'),
    ]);
    await call(karin, server, PickupServiceDefinition, 'savePickupRestriction', {
      idempotencyKey: crypto.randomUUID(),
      studentId: emma,
      personName: 'Claudia Schmid',
      userId: user,
      reference: 'KESB 2027-3',
    });
    await server.clock.set(tapsAt('14:05'));
    await signIn(claudia, server, mail, seed.people.claudia.email);
    await signIn(petra, server, mail, PETRA.email);
    await claudia.goto('/attendance');
    await expect(claudia.getByTestId('attendance.ask')).toHaveText('Den Stand für die Feuerwehr gibt Petra Lang.');
    await expect(claudia.getByTestId('attendance.all')).toHaveCount(0);
    await shot('UJ-09.E90', 'AttendanceList', claudia);
    const id = await startByRpc(petra, server, 'drill');
    await claudia.getByTestId('alarm.bar').click();
    await expect(claudia.getByTestId('alarm.ask')).toHaveText('Den Stand für die Feuerwehr gibt Petra Lang.');
    await expect(claudia.getByTestId('alarm.open')).toHaveCount(0);
    await expect(isMissing(claudia, 'Emma V.')).toHaveCount(0);
    await openAlarm(petra, id);
    await expect(isMissing(petra, 'Emma V.')).toHaveCount(1);
    await tick(claudia, 'Mia R.');
    await expect(isThere(petra, 'Mia R.')).toContainText('Claudia Schmid');
    // Everybody she sees is there, and still she does not read that all are.
    await expect(isMissing(claudia, 'Mia R.')).toHaveCount(0);
    const boxes = claudia.getByTestId('alarm.missing').getByTestId('alarm.tick');
    for (let left = await boxes.count(); left > 0; left--) {
      await boxes.first().click();
      await expect(boxes).toHaveCount(left - 1);
    }
    await expect(claudia.getByTestId('alarm.missing.person')).toHaveCount(0);
    await expect(claudia.getByTestId('alarm.allThere')).toHaveCount(0);
    await shot('UJ-09.E90', 'AssemblyPoint', claudia);
    await claudia.getByTestId('alarm.end').click();
    await expect(claudia.getByTestId('alarm.end.ask')).toContainText(
      'Den Stand für die Feuerwehr gibt Petra Lang. Sie oder die Schulleitung beendet den Alarm.',
    );
    await expect(claudia.getByTestId('alarm.end.yes')).toHaveCount(0);
    expect(await textOf(claudia)).not.toMatch(SECRET);
    await shot('UJ-09.E90', 'AssemblyPoint', claudia);

    await expect(petra.getByTestId('alarm.open')).toHaveText('1');
    await endByRpc(petra, server, id);
    await claudia.goto('/notifications');
    const notices = claudia.getByTestId('shell.main');
    await expect(notices).toContainText('Übung in Lernwil beendet.');
    await expect(notices).not.toContainText('fehlt');
    await expect(notices).not.toContainText('Alle sind da');
  });
});
