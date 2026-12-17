import { GrpcStatus } from 'nggorpc';
import { expect, test } from '../../fixtures';
import { withRpc } from '../../fixtures/catalog';
import { signInByLink, useSession } from '../../fixtures/login';
import { RULE_GRADE, ruleRefusal, siteIds } from '../../fixtures/rules';
import { seed } from '../../fixtures/seed';
import {
  OBERSTUFE_SPIELHAUSEN,
  UNLOCK_DAY,
  noticeList,
  unlockAudit,
  unlockRefusal,
  unlockWorld,
} from '../../fixtures/unlock';
import { guardianAccepts, studentIds } from '../../fixtures/week';

// UJ-16.E27: the plan of a coachee shows a grid by the school's rule without *Aufheben* and offers nothing to unlock (slice
// 2D.17, feature epochs, board CoachPlans; REQ-CUST-ACAD-043). Mael Wyss (grade 6, 3./4. Klasse at Spielhausen, coach Lukas
// Meier); the rule of UJ-17.S79 is written by the school admin as the precondition; the day is 2026-12-08.

const upper = OBERSTUFE_SPIELHAUSEN.name;

test.describe('UJ-16 the plan of the coach shows a grid by the school’s rule', () => {
  test('Mael’s plan reads Sichtbar nach Regel der Schule without Aufheben and offers no grid; the raw unlock is refused @UJ-16.E27 @phone', async ({
    page,
    newPage,
    server,
    mail,
    shot,
  }) => {
    await server.clock.set(UNLOCK_DAY);
    await server.quiesce();
    await useSession(page, 'karin');
    const w = await withRpc(page, server, async (admin) => {
      const world = await unlockWorld(admin);
      const sites = await siteIds(admin);
      expect(
        await ruleRefusal(admin, world.grids[upper]!, [{ grade: RULE_GRADE, siteId: sites['Spielhausen']! }]),
      ).toBeUndefined();
      return { ...world, mael: (await studentIds(admin)).get('Mael Wyss')! };
    });
    await server.quiesce();
    const [lukas, sandra, reto] = await Promise.all([newPage(), newPage(), newPage()]);
    await useSession(lukas, 'lukas');
    await signInByLink(sandra, server, mail, 'sandra@example.ch');
    await guardianAccepts(
      page,
      reto,
      server,
      mail,
      seed.roster.guardians.find((g) => g.name === 'Reto Wyss')!,
    );
    await server.quiesce();
    const before = [await noticeList(lukas), await noticeList(sandra), await noticeList(reto)];

    await lukas.goto('/coachees');
    await expect(lukas.getByTestId('coach.over')).toContainText('Epoche 3');
    await lukas.getByTestId('coach.row').filter({ hasText: 'Mael Wyss' }).click();
    await expect(lukas.getByTestId('coach.detail')).toBeVisible();
    await expect(lukas.getByTestId('unlock.rule.line')).toHaveText(`Sichtbar nach Regel der Schule: ${upper}`);
    await expect(lukas.getByTestId('unlock.remove')).toHaveCount(0);
    await expect(lukas.getByTestId('unlock.line')).toHaveCount(0);
    await expect(lukas.getByTestId('unlock.open')).toHaveCount(0);
    await expect(lukas.getByTestId('unlock.none')).toHaveText('Für Mael ist keine weitere Stufe freischaltbar.');
    await shot('UJ-16.E27', 'CoachPlans', lukas);

    // The raw call is refused, and nothing changed: no notice, no unlock.
    await withRpc(lukas, server, async (rpc) => {
      expect(await unlockRefusal(rpc, w.mael, w.epochId, w.grids[upper]!)).toBe(
        `${GrpcStatus.FAILED_PRECONDITION}:grid_not_unlockable`,
      );
    });
    await server.quiesce();
    expect([await noticeList(lukas), await noticeList(sandra), await noticeList(reto)]).toEqual(before);
    // No unlock row was written: no audit row of an unlock or its removal.
    expect(await unlockAudit(page, server, 'STUDENT_GRID_UNLOCKED')).toEqual([]);
    expect(await unlockAudit(page, server, 'STUDENT_GRID_UNLOCK_REMOVED')).toEqual([]);
  });
});
