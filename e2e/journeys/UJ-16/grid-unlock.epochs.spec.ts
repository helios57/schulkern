import type { Page } from '@playwright/test';
import { GrpcStatus } from 'nggorpc';
import { expect, test } from '../../fixtures';
import { withRpc } from '../../fixtures/catalog';
import { noticeTexts } from '../../fixtures/decide';
import { gridId } from '../../fixtures/grids';
import type { Server } from '../../fixtures/harness';
import { signIn, signInByLink, useSession } from '../../fixtures/login';
import type { Mail } from '../../fixtures/mail';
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
  unlockCode,
  unlockRefusal,
  unlockWorld,
} from '../../fixtures/unlock';
import { rawRpc } from '../../fixtures/rpc';
import { studentIds } from '../../fixtures/week';

// UJ-16.S33, E24, E25: the coach unlocks the offerings of another level for one student (slice 2D.13, feature epochs,
// boards CoachPlans, Planner and Browse; REQ-CUST-ACAD-042, ADR-23, ADR-27). Leo Keller (3. Klasse, 3./4. Klasse at
// Spielhausen, no login, coach Lukas Meier) is Mirjam's; Mael Wyss (4. Klasse, the same class) is Reto's and Sandra's.
// The school admin writes the grids of UJ-17.S69, *Oberstufe Spielhausen* with Fotografie and Schach and the Standardraster's
// Schulgarten through the domain services; the day is 2026-12-08, when the Epoch 3 window is open.

const YEAR = seed.roster.schoolYear;
const upper = OBERSTUFE_SPIELHAUSEN.name;
const petra = seed.roster.staff.find((s) => s.name === 'Petra Lang')!;
const UNLOCKED = `Freigeschaltet: ${upper} · Schuljahr ${YEAR}`;
const TOLD = `Für Leo sind jetzt auch die Angebote von «${upper}» sichtbar, bis Ende Schuljahr ${YEAR}.`;
const TAKEN_BACK = `Für Leo sind die Angebote von «${upper}» nicht mehr sichtbar. Die Einschreibungen bleiben.`;

interface World extends UnlockWorld {
  leo: string;
  mael: string;
  /** Mirjam, with Leo's planner. */
  mirjam: Page;
  lukas: Page;
}

/** The grids and offerings, the ids of Leo and Mael, Mirjam on her page and Lukas with the coachees. */
async function setUp(fx: { page: Page; server: Server; mail: Mail; newPage: () => Promise<Page> }): Promise<World> {
  const { page, server, mail, newPage } = fx;
  await server.clock.set(UNLOCK_DAY);
  await server.quiesce();
  await useSession(page, 'karin');
  const made = await withRpc(page, server, async (admin) => {
    const world = await unlockWorld(admin);
    const ids = await studentIds(admin);
    return { ...world, leo: ids.get('Leo Keller')!, mael: ids.get('Mael Wyss')! };
  });
  const [mirjam, lukas] = await Promise.all([newPage(), newPage()]);
  await Promise.all([useSession(lukas, 'lukas'), signInByLink(mirjam, server, mail, seed.people.mirjam.email)]);
  await server.quiesce();
  return { ...made, mirjam, lukas };
}

/** Leo's row in the coachees of Lukas, with his plan open. */
async function openLeo(lukas: Page): Promise<void> {
  await lukas.goto('/coachees');
  await expect(lukas.getByTestId('coach.over')).toContainText('Epoche 3');
  await lukas.getByTestId('coach.row').filter({ hasText: 'Leo Keller' }).click();
  await expect(lukas.getByTestId('coach.detail')).toBeVisible();
}

/** Mirjam's planner for Leo, Thursday shown. */
async function leosPlanner(mirjam: Page): Promise<void> {
  await mirjam.goto('/plan');
  await expect(mirjam.getByTestId('plan.child').first()).toHaveAttribute('aria-pressed', 'true');
  await expect(mirjam.getByTestId('plan.grid')).toBeVisible();
  await showThursday(mirjam);
}

test.describe('UJ-16 the coach unlocks another level for one student', () => {
  test('Oberstufe Spielhausen for Leo: the choice, the line with Aufheben, live in his mother’s planner and search, the notice, one audit row, Mael unchanged @UJ-16.S33 @phone', async ({
    page,
    newPage,
    server,
    mail,
    shot,
  }) => {
    const w = await setUp({ page, server, mail, newPage });
    const { mirjam, lukas } = w;
    await leosPlanner(mirjam);
    // Before: Leo's grid Mittelstufe Spielhausen, Thursday's third window holds nothing but Frei lassen.
    await expect(mirjam.getByTestId('planner.grid')).toHaveText('Zeitraster: Mittelstufe Spielhausen');
    await expect(titlesIn(cell(mirjam, 4, 3))).toHaveCount(0);
    const lukasBefore = await noticeList(lukas);

    // UP-04 opens Coachees, Epoche 3, Leo: the choice lists only Oberstufe Spielhausen.
    await openLeo(lukas);
    await lukas.getByTestId('unlock.open').click();
    await expect(lukas.getByTestId('unlock.option')).toHaveCount(1);
    await expect(lukas.getByTestId('unlock.form').locator('label')).toHaveText([upper]);
    await shot('UJ-16.S33', 'CoachPlans', lukas);
    await lukas.getByTestId('unlock.save').click();
    await expect(lukas.getByTestId('unlock.line')).toHaveText(UNLOCKED);
    await expect(lukas.getByTestId('unlock.remove')).toHaveText('Aufheben');
    await expect(lukas.getByTestId('unlock.open')).toHaveCount(0);
    await shot('UJ-16.S33', 'CoachPlans', lukas);

    // Live in the planner of UP-01: Fotografie and Schach with their real times next to Frei lassen.
    await showThursday(mirjam);
    const third = cell(mirjam, 4, 3);
    await expect(titlesIn(third)).toHaveText(['Fotografie', 'Schach']);
    await expect(third.getByTestId('plan.option.meta').first()).toContainText('13:15–14:45');
    await expect(third.getByTestId('plan.free')).toBeVisible();
    await expect(mirjam.getByTestId('plan.option.title').filter({ hasText: 'Schulgarten' })).toHaveCount(0);
    await shot('UJ-16.S33', 'Planner', mirjam);

    // The search list finds them, and not Schulgarten of the Standardraster.
    await mirjam.getByTestId('plan.nav.search').click();
    await expect(mirjam.getByTestId('browse.card.title').filter({ hasText: /^(Fotografie|Schach)$/ })).toHaveCount(2);
    await expect(mirjam.getByTestId('browse.card.title').filter({ hasText: 'Schulgarten' })).toHaveCount(0);
    await shot('UJ-16.S33', 'Browse', mirjam);

    // UP-01 is told (by Lukas Meier), UP-04 is not; one audit row; Mael sees only Mittelstufe Spielhausen.
    expect(await noticeTexts(mirjam)).toContain(TOLD);
    await expect(mirjam.getByTestId('notifications.entry.by').first()).toContainText('Lukas Meier');
    await server.quiesce();
    expect(await noticeList(lukas)).toEqual(lukasBefore);
    expect(await unlockAudit(page, server, 'STUDENT_GRID_UNLOCKED')).toEqual([` → ${upper} · ${YEAR}`]);
    const sandra = await newPage();
    await signInByLink(sandra, server, mail, 'sandra@example.ch');
    await leosPlanner(sandra);
    await expect(sandra.getByTestId('planner.grid')).toHaveText('Zeitraster: Mittelstufe Spielhausen');
    await expect(titlesIn(cell(sandra, 4, 3))).toHaveCount(0);
  });

  test('Aufheben: Schach disappears live from the planner and the search list, Fotografie stays with its state and real times, UP-01 is told @UJ-16.E24', async ({
    page,
    newPage,
    server,
    mail,
    shot,
  }) => {
    const w = await setUp({ page, server, mail, newPage });
    const { mirjam, lukas } = w;
    await withRpc(lukas, server, async (rpc) => {
      expect(await unlockCode(rpc, w.leo, w.epochId, w.grids[upper]!)).toBeUndefined();
    });

    // UP-01 enrols Leo in Fotografie in her planner.
    await leosPlanner(mirjam);
    const fotografie = titlesIn(cell(mirjam, 4, 3)).filter({ hasText: 'Fotografie' });
    await expect(titlesIn(cell(mirjam, 4, 3))).toHaveText(['Fotografie', 'Schach']);
    await fotografie.click();
    const option = cell(mirjam, 4, 3).getByTestId('plan.option').filter({ hasText: 'Fotografie' });
    await expect(option).toHaveAttribute('aria-checked', 'true');

    // UP-04 clicks Aufheben on the line of Leo's plan.
    await openLeo(lukas);
    await expect(lukas.getByTestId('unlock.line')).toHaveText(UNLOCKED);
    await lukas.getByTestId('unlock.remove').click();
    await expect(lukas.getByTestId('unlock.line')).toHaveCount(0);
    await shot('UJ-16.E24', 'CoachPlans', lukas);

    // Live: Schach is gone, Fotografie stays as Leo's choice with its real times; the search list shows only it.
    await showThursday(mirjam);
    await expect(titlesIn(cell(mirjam, 4, 3))).toHaveText(['Fotografie']);
    await expect(option).toHaveAttribute('aria-checked', 'true');
    await expect(option.getByTestId('plan.option.meta')).toContainText('13:15–14:45');
    await shot('UJ-16.E24', 'Planner', mirjam);
    await mirjam.getByTestId('plan.nav.search').click();
    await mirjam.getByTestId('browse.showAll').click(); // the filter *Nur freie Zeitfenster* hides her own choice
    await expect(mirjam.getByTestId('browse.card.title').filter({ hasText: 'Fotografie' })).toHaveCount(1);
    await expect(mirjam.getByTestId('browse.card.title').filter({ hasText: 'Schach' })).toHaveCount(0);
    await shot('UJ-16.E24', 'Browse', mirjam);

    // UP-01 is told that the enrolments stay, by Lukas Meier; one audit row of the removal.
    expect(await noticeTexts(mirjam)).toContain(TAKEN_BACK);
    expect(await unlockAudit(page, server, 'STUDENT_GRID_UNLOCK_REMOVED')).toEqual([`${upper} · ${YEAR} → `]);
  });

  test('another teacher reads the unlock without actions; the calls of Petra Lang, UP-01 and the refused grids change nothing @UJ-16.E25', async ({
    page,
    newPage,
    server,
    mail,
    shot,
  }) => {
    const w = await setUp({ page, server, mail, newPage });
    const { mirjam, lukas } = w;
    await withRpc(lukas, server, async (rpc) => {
      expect(await unlockCode(rpc, w.leo, w.epochId, w.grids[upper]!)).toBeUndefined();
    });
    await server.quiesce();
    const petraPage = await newPage();
    await signIn(petraPage, server, mail, petra.email);
    const noticesBefore = [await noticeTexts(mirjam), await noticeList(lukas)];
    const auditBefore = await unlockAudit(page, server, 'STUDENT_GRID_UNLOCKED');

    // Petra Lang: Epochenplan ansehen → Leo: the line, read only, without Andere Stufe freischalten and Aufheben.
    await petraPage.goto('/');
    await petraPage.getByTestId('week.find.input').fill('Leo');
    await petraPage.getByTestId('week.find.hit').filter({ hasText: 'Leo Keller' }).click();
    await expect(petraPage.getByTestId('coach.detail.name')).toHaveText('Leo Keller');
    await expect(petraPage.getByTestId('unlock.line')).toHaveText(UNLOCKED);
    await expect(petraPage.getByTestId('unlock.open')).toHaveCount(0);
    await expect(petraPage.getByTestId('unlock.remove')).toHaveCount(0);
    await shot('UJ-16.E25', 'CoachPlans', petraPage);

    const standard = await withRpc(lukas, server, (rpc) => gridId(rpc, seed.grids.defaultName));
    // The raw calls: Petra Lang and UP-01 are refused, UP-04 with another site, the default grid and Leo's own grid.
    const refused = async (who: Page, grid: string): Promise<number | undefined> => {
      const rpc = await rawRpc(who.request, server.url);
      try {
        return await unlockCode(rpc, w.leo, w.epochId, grid);
      } finally {
        rpc.close();
      }
    };
    expect(await refused(petraPage, standard)).toBe(GrpcStatus.PERMISSION_DENIED);
    expect(await refused(petraPage, w.grids[upper]!)).toBe(GrpcStatus.PERMISSION_DENIED);
    expect(await refused(mirjam, w.grids[upper]!)).toBe(GrpcStatus.PERMISSION_DENIED);
    for (const grid of [w.grids[seed.grids.grids[1]!.name]!, standard, w.grids[seed.grids.grids[0]!.name]!]) {
      const rpc = await rawRpc(lukas.request, server.url);
      try {
        expect(await unlockRefusal(rpc, w.leo, w.epochId, grid)).toBe(
          `${GrpcStatus.FAILED_PRECONDITION}:grid_not_unlockable`,
        );
      } finally {
        rpc.close();
      }
    }
    await server.quiesce();
    expect(await unlockAudit(page, server, 'STUDENT_GRID_UNLOCKED')).toEqual(auditBefore);
    expect([await noticeTexts(mirjam), await noticeList(lukas)]).toEqual(noticesBefore);
  });
});
