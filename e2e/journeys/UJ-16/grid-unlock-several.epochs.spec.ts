import type { Page } from '@playwright/test';
import { GrpcStatus } from 'nggorpc';
import { expect, test } from '../../fixtures';
import { withRpc } from '../../fixtures/catalog';
import { noticeTexts } from '../../fixtures/decide';
import { gridId } from '../../fixtures/grids';
import type { Server } from '../../fixtures/harness';
import { signIn, signInByLink, useSession } from '../../fixtures/login';
import type { Mail } from '../../fixtures/mail';
import { rawRpc } from '../../fixtures/rpc';
import { seed } from '../../fixtures/seed';
import {
  OBERSTUFE_SPIELHAUSEN,
  UNLOCK_DAY,
  type UnlockWorld,
  cell,
  noticeList,
  showThursday,
  titlesIn,
  unlockAudit,
  unlockMany,
  unlockWorld,
} from '../../fixtures/unlock';
import { guardianAccepts, studentIds } from '../../fixtures/week';

// UJ-16.S34, E28: the coach unlocks another level for several coachees in one step (slice 2D.18, feature epochs, board
// CoachPlans; REQ-CUST-ACAD-044, ADR-23, ADR-27). Lukas Meier coaches Leo Keller (Mirjam's) and Mael Wyss (Reto's and
// Sandra's), both of 3./4. Klasse at Spielhausen, and Elin Bucher (OS 7/8 at Lernwil). The school admin writes the grids
// and the offerings of UJ-16.S33 through the domain services; the day is 2026-12-08, when the Epoch 3 window is open.

const YEAR = seed.roster.schoolYear;
const upper = OBERSTUFE_SPIELHAUSEN.name;
const mittelHaupt = seed.grids.grids[1]!.name;
const mittelSpielhausen = seed.grids.grids[0]!.name;
const petra = seed.roster.staff.find((s) => s.name === 'Petra Lang')!;
const UNLOCKED = `Freigeschaltet: ${upper} · Schuljahr ${YEAR}`;
const told = (child: string) =>
  `Für ${child} sind jetzt auch die Angebote von «${upper}» sichtbar, bis Ende Schuljahr ${YEAR}.`;

interface World extends UnlockWorld {
  ids: Map<string, string>;
  mirjam: Page;
  lukas: Page;
}

/** The grids and offerings, the students' IDs, Mirjam on her page and Lukas with the coachees. */
async function setUp(fx: { page: Page; server: Server; mail: Mail; newPage: () => Promise<Page> }): Promise<World> {
  const { page, server, mail, newPage } = fx;
  await server.clock.set(UNLOCK_DAY);
  await server.quiesce();
  await useSession(page, 'karin');
  const made = await withRpc(page, server, async (admin) => ({
    world: await unlockWorld(admin),
    ids: await studentIds(admin),
  }));
  const [mirjam, lukas] = await Promise.all([newPage(), newPage()]);
  await Promise.all([useSession(lukas, 'lukas'), signInByLink(mirjam, server, mail, seed.people.mirjam.email)]);
  await server.quiesce();
  return { ...made.world, ids: made.ids, mirjam, lukas };
}

/** Mirjam's planner for Leo, Thursday shown. */
async function leosPlanner(mirjam: Page): Promise<void> {
  await mirjam.goto('/plan');
  await expect(mirjam.getByTestId('plan.child').first()).toHaveAttribute('aria-pressed', 'true');
  await expect(mirjam.getByTestId('plan.grid')).toBeVisible();
  await showThursday(mirjam);
}

/** *Auswählen* in the coachees of Lukas, Epoch 3, with the students ticked. */
async function selectStudents(lukas: Page, names: string[]): Promise<void> {
  await lukas.goto('/coachees');
  await expect(lukas.getByTestId('coach.over')).toContainText('Epoche 3');
  await lukas.getByTestId('coach.select').click();
  for (const name of names) {
    await lukas.getByTestId('coach.select.row').filter({ hasText: name }).getByTestId('coach.select.box').check();
  }
}

/** The plan of a coachee opened from the list. */
async function openStudent(lukas: Page, name: string): Promise<void> {
  // On a phone the plan replaces the list: *Alle Coachees* brings it back.
  const back = lukas.getByTestId('coach.back');
  if (await back.isVisible()) await back.click();
  await lukas.getByTestId('coach.row').filter({ hasText: name }).click();
  await expect(lukas.getByTestId('coach.detail.name')).toHaveText(name);
}

test.describe('UJ-16 the coach unlocks another level for several coachees', () => {
  test('Leo, Mael and Elin ticked: the choice, Elin skipped for her site, two unlocked, live in the planner, the notices, two audit rows @UJ-16.S34 @phone', async ({
    page,
    newPage,
    server,
    mail,
    shot,
  }) => {
    const w = await setUp({ page, server, mail, newPage });
    const { mirjam, lukas } = w;
    // Reto, the other parent of Mael, accepts his invitation: he is told like Sandra.
    const reto = seed.roster.guardians.find((g) => g.name === 'Reto Wyss')!;
    const retoPage = await newPage();
    await guardianAccepts(page, retoPage, server, mail, reto);
    const sandra = await newPage();
    await signInByLink(sandra, server, mail, 'sandra@example.ch');
    await server.quiesce();
    await leosPlanner(mirjam);
    await expect(titlesIn(cell(mirjam, 4, 3))).toHaveCount(0);
    const lukasBefore = await noticeList(lukas);

    // UP-04 ticks the three and opens the choice: Mittelstufe Lernwil (Elin) and Oberstufe Spielhausen (Leo, Mael).
    await selectStudents(lukas, ['Leo Keller', 'Mael Wyss', 'Elin Bucher']);
    await expect(lukas.getByTestId('coach.select.unlock')).toHaveText('Andere Stufe freischalten (3)');
    await lukas.getByTestId('coach.select.unlock').click();
    await expect(lukas.getByTestId('unlockMany.option')).toHaveCount(2);
    await expect(lukas.getByTestId('unlockMany').locator('fieldset label')).toHaveText([mittelHaupt, upper]);
    await expect(lukas.getByTestId('unlockMany.year')).toHaveText(`Schuljahr ${YEAR}`);
    await shot('UJ-16.S34', 'CoachPlans', lukas);
    await lukas.getByTestId('unlockMany').locator('fieldset label').filter({ hasText: upper }).click();
    const elin = lukas.getByTestId('unlockMany.row').filter({ hasText: 'Elin Bucher' });
    await expect(elin.getByTestId('unlockMany.row.skip')).toHaveText('nicht möglich: anderer Standort');
    await expect(lukas.getByTestId('unlockMany.row.skip')).toHaveCount(1);
    await expect(lukas.getByTestId('unlockMany.save')).toHaveText('Freischalten (2)');
    await shot('UJ-16.S34', 'CoachPlans', lukas);
    await lukas.getByTestId('unlockMany.save').click();
    await expect(lukas.getByTestId('unlockMany.result')).toHaveText(
      '2 freigeschaltet, 1 übersprungen: Elin Bucher (anderer Standort).',
    );
    await shot('UJ-16.S34', 'CoachPlans', lukas);
    await lukas.getByTestId('unlockMany.close').click();

    // Leo's and Mael's plans read the unlock with Aufheben; Elin's is unchanged.
    for (const name of ['Leo Keller', 'Mael Wyss']) {
      await openStudent(lukas, name);
      await expect(lukas.getByTestId('unlock.line')).toHaveText(UNLOCKED);
      await expect(lukas.getByTestId('unlock.remove')).toHaveText('Aufheben');
    }
    await openStudent(lukas, 'Elin Bucher');
    await expect(lukas.getByTestId('unlock.line')).toHaveCount(0);

    // Live in the planner of UP-01: Fotografie and Schach with their real times.
    await showThursday(mirjam);
    await expect(titlesIn(cell(mirjam, 4, 3))).toHaveText(['Fotografie', 'Schach']);
    await expect(cell(mirjam, 4, 3).getByTestId('plan.option.meta').first()).toContainText('13:15–14:45');
    await shot('UJ-16.S34', 'Planner', mirjam);

    // The notices (by Lukas Meier): UP-01 for Leo, Sandra and Reto for Mael; UP-04 none; two audit rows.
    expect(await noticeTexts(mirjam)).toContain(told('Leo'));
    await expect(mirjam.getByTestId('notifications.entry.by').first()).toContainText('Lukas Meier');
    expect(await noticeTexts(sandra)).toContain(told('Mael'));
    await expect(sandra.getByTestId('notifications.entry.by').first()).toContainText('Lukas Meier');
    expect(await noticeTexts(retoPage)).toContain(told('Mael'));
    await expect(retoPage.getByTestId('notifications.entry.by').first()).toContainText('Lukas Meier');
    await server.quiesce();
    expect(await noticeList(lukas)).toEqual(lukasBefore);
    expect(await unlockAudit(page, server, 'STUDENT_GRID_UNLOCKED')).toEqual([
      ` → ${upper} · ${YEAR}`,
      ` → ${upper} · ${YEAR}`,
    ]);
  });

  test('foreign students, the Standardraster, the own grid and UP-01: refused or skipped, nothing changes, nobody is told @UJ-16.E28', async ({
    page,
    newPage,
    server,
    mail,
    shot,
  }) => {
    const w = await setUp({ page, server, mail, newPage });
    const { mirjam, lukas } = w;
    const leo = w.ids.get('Leo Keller')!;
    const mael = w.ids.get('Mael Wyss')!;
    const anna = w.ids.get('Anna Nussbaum')!;
    const petraPage = await newPage();
    await signIn(petraPage, server, mail, petra.email);
    await server.quiesce();
    const noticesBefore = [await noticeList(mirjam), await noticeList(lukas)];

    // Petra Lang's *Auswählen* lists only her own coachees.
    await petraPage.goto('/coachees');
    await expect(petraPage.getByTestId('coach.over')).toContainText('Epoche 3');
    await petraPage.getByTestId('coach.select').click();
    const own = seed.roster.students.filter((s) => s.coach === 'Petra Lang').map((s) => s.name);
    expect((await petraPage.getByTestId('coach.select.name').allTextContents()).sort()).toEqual([...own].sort());
    await shot('UJ-16.E28', 'CoachPlans', petraPage);

    const standard = await withRpc(lukas, server, (rpc) => gridId(rpc, seed.grids.defaultName));
    const call = async (who: Page, students: string[], grid: string) => {
      const rpc = await rawRpc(who.request, server.url);
      try {
        return await unlockMany(rpc, students, w.epochId, grid);
      } finally {
        rpc.close();
      }
    };
    const denied = `${GrpcStatus.PERMISSION_DENIED}:student`;
    expect((await call(petraPage, [leo, mael], w.grids[upper]!)).refusal).toBe(denied);
    expect((await call(lukas, [leo, anna], w.grids[upper]!)).refusal).toBe(denied);
    expect((await call(mirjam, [leo], w.grids[upper]!)).refusal).toMatch(
      new RegExp(`^${GrpcStatus.PERMISSION_DENIED}:`),
    );
    expect((await call(lukas, [leo], standard)).refusal).toBe(`${GrpcStatus.FAILED_PRECONDITION}:grid_not_unlockable`);
    const own2 = await call(lukas, [leo, mael], w.grids[mittelSpielhausen]!);
    expect(own2.refusal).toBeUndefined();
    expect(own2.unlocked).toBe(0);
    expect(own2.skipped).toEqual({ [leo]: 'own_grid', [mael]: 'own_grid' });

    // Leo is not unlocked by the refused call that named Anna either.
    await server.quiesce();
    expect(await unlockAudit(page, server, 'STUDENT_GRID_UNLOCKED')).toEqual([]);
    await withRpc(page, server, async (admin) => {
      const preview = await unlockMany(admin, [leo, mael], w.epochId, w.grids[upper]!, true);
      expect(preview.unlocked).toBe(2);
    });
    await leosPlanner(mirjam);
    await expect(titlesIn(cell(mirjam, 4, 3))).toHaveCount(0);
    expect([await noticeList(mirjam), await noticeList(lukas)]).toEqual(noticesBefore);
  });
});
