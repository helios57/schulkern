import type { Page } from '@playwright/test';
import { GrpcStatus } from 'nggorpc';
import { expect, test } from '../../fixtures';
import { withRpc } from '../../fixtures/catalog';
import { noticeTexts } from '../../fixtures/decide';
import { gridId } from '../../fixtures/grids';
import type { Server } from '../../fixtures/harness';
import { signIn, signInByLink, useSession } from '../../fixtures/login';
import type { Mail } from '../../fixtures/mail';
import { noraAccepts } from '../../fixtures/planner';
import {
  RULE_CLASS,
  RULE_GRADE,
  RULE_LABEL,
  RULE_STUDENTS,
  moveClass,
  openGrid,
  ruleAudit,
  ruleList,
  ruleRefusal,
  siteIds,
} from '../../fixtures/rules';
import { rawRpc } from '../../fixtures/rpc';
import { seed } from '../../fixtures/seed';
import {
  OBERSTUFE_SPIELHAUSEN,
  UNLOCK_DAY,
  cell,
  noticeList,
  showThursday,
  unlockRefusal,
  titlesIn,
  unlockWorld,
} from '../../fixtures/unlock';
import { guardianAccepts, studentIds } from '../../fixtures/week';

// UJ-17.S79, E57, E58: the school shows the offerings of another grid to a grade (slice 2D.17, feature epochs, boards
// TimeWindows and Planner; REQ-CUST-ACAD-043, ADR-23, ADR-27). Mael Wyss (4. Klasse = grade 6, 3./4. Klasse at Spielhausen,
// coach Lukas Meier) belongs to Reto and Sandra; Rafael Oberli, Samuel Rüegg and Tobias Suter are in the same grade and class
// (coach Ruth Ammann); Leo Keller (3. Klasse, UP-01) is not. The school admin writes the grids and the offerings of UJ-16.S33
// through the domain services, then sets the rule through *Zeitfenster*; the day is 2026-12-08, when the Epoch 3 window is open.

const upper = OBERSTUFE_SPIELHAUSEN.name;
const told = (child: string) =>
  `Für ${child} sind jetzt auch die Angebote von «${upper}» sichtbar (Regel der Schule für die 4. Klasse).`;
const hidden = (child: string) =>
  `Für ${child} sind die Angebote von «${upper}» nicht mehr sichtbar. Die Einschreibungen bleiben.`;
const ruth = seed.roster.staff.find((s) => s.name === 'Ruth Ammann')!;
const PARENTS = [
  { child: 'Rafael', email: 'heidi.oberli@example.ch' },
  { child: 'Samuel', email: 'brigitte.rueegg@example.ch' },
  { child: 'Tobias', email: 'anita.suter@example.ch' },
];

interface World {
  grids: Record<string, string>;
  epochId: string;
  mael: string;
  /** Sandra, with Mael's planner. */
  sandra: Page;
  /** Reto, the other parent, who accepted his invitation. */
  reto: Page;
  mirjam: Page;
  /** The parents of Rafael, Samuel and Tobias, signed in before the rule is set. */
  parents: { child: string; page: Page }[];
}

/** The grids and offerings as the school admin, the parents of Mael with his planner open on Thursday, and Mirjam with Leo's. */
async function setUp(fx: { page: Page; server: Server; mail: Mail; newPage: () => Promise<Page> }): Promise<World> {
  const { page, server, mail, newPage } = fx;
  await server.clock.set(UNLOCK_DAY);
  await server.quiesce();
  await useSession(page, 'karin');
  const made = await withRpc(page, server, async (admin) => {
    const world = await unlockWorld(admin);
    return { grids: world.grids, epochId: world.epochId, mael: (await studentIds(admin)).get('Mael Wyss')! };
  });
  const [sandra, reto, mirjam] = await Promise.all([newPage(), newPage(), newPage()]);
  await signInByLink(sandra, server, mail, 'sandra@example.ch');
  await signInByLink(mirjam, server, mail, seed.people.mirjam.email);
  await guardianAccepts(
    page,
    reto,
    server,
    mail,
    seed.roster.guardians.find((g) => g.name === 'Reto Wyss')!,
  );
  const parents: World['parents'] = [];
  for (const p of PARENTS) {
    const parent = await newPage();
    await signInByLink(parent, server, mail, p.email);
    parents.push({ child: p.child, page: parent });
  }
  await server.quiesce();
  for (const who of [sandra, reto, mirjam]) {
    await who.goto('/plan');
    await expect(who.getByTestId('plan.grid')).toBeVisible();
    await showThursday(who);
  }
  return { ...made, sandra, reto, mirjam, parents };
}

test.describe('UJ-17 the school shows the offerings of another grid to a grade', () => {
  test('Klassenstufe 6 for Oberstufe Spielhausen: four students reached, live in Mael’s planner, the families told, one audit row @UJ-17.S79 @phone', async ({
    page,
    newPage,
    server,
    mail,
    shot,
  }) => {
    const w = await setUp({ page, server, mail, newPage });
    const [lukas, ruthPage] = await Promise.all([newPage(), newPage()]);
    await useSession(lukas, 'lukas');
    await signIn(ruthPage, server, mail, ruth.email);
    const before = [await noticeList(w.mirjam), await noticeList(lukas), await noticeList(ruthPage)];
    const retoAddress = seed.roster.guardians.find((g) => g.name === 'Reto Wyss')!.email;
    const neutralOf = async () =>
      (await mail.to(retoAddress)).filter((m) => m.subject === `Neue Mitteilung von ${seed.school.name}`);
    const neutralBefore = (await neutralOf()).length;
    await expect(w.reto.getByTestId('planner.grid')).toHaveText('Zeitraster: Mittelstufe Spielhausen');
    await showThursday(w.reto);
    await expect(titlesIn(cell(w.reto, 4, 3))).toHaveCount(0);

    // UP-09 opens Zeitfenster, picks the grid and adds the grade; the site of the line is fixed.
    await openGrid(page, upper);
    await expect(page.getByTestId('rules')).toBeVisible();
    await expect(page.getByTestId('rules.empty')).toBeVisible();
    await page.getByTestId('rules.add').click();
    await page.getByTestId('rules.row.grade').selectOption({ label: RULE_LABEL });
    await expect(page.getByTestId('rules.row.siteFixed')).toContainText('Spielhausen');
    await shot('UJ-17.S79', 'TimeWindows', page);
    await page.getByTestId('rules.save').click();
    await expect(page.getByTestId('rules.note')).toHaveText('Gespeichert um 09:00');
    await expect(page.getByTestId('rules.row.title')).toHaveText(`${RULE_LABEL} · Spielhausen`);
    await expect(page.getByTestId('rules.row.count')).toHaveText('4 Schülerinnen und Schüler');
    await expect(page.getByTestId('rules.row.students')).toHaveText(RULE_STUDENTS.join(', '));
    await expect(page.getByTestId('tw.grid.scope')).toHaveText('Spielhausen · Oberstufe · auch 4. Klasse');
    await shot('UJ-17.S79', 'TimeWindows', page);

    // Live in Reto's planner: Fotografie and Schach with their real times, nothing unlocked; Mirjam's planner for Leo is unchanged.
    await showThursday(w.reto);
    await expect(titlesIn(cell(w.reto, 4, 3))).toHaveText(['Fotografie', 'Schach']);
    await expect(cell(w.reto, 4, 3).getByTestId('plan.option.meta').first()).toContainText('13:15–14:45');
    await expect(w.reto.getByTestId('unlock.line')).toHaveCount(0);
    await shot('UJ-17.S79', 'Planner', w.reto);
    await expect(titlesIn(cell(w.mirjam, 4, 3))).toHaveCount(0);

    // Both parents of Mael and the parents of the other three children are told by Karin Tobler; the push text names no child.
    expect(await noticeTexts(w.sandra)).toContain(told('Mael'));
    await expect(w.sandra.getByTestId('notifications.entry.by').first()).toContainText('Karin Tobler');
    expect(await noticeTexts(w.reto)).toContain(told('Mael'));
    for (const p of w.parents) expect(await noticeTexts(p.page)).toContain(told(p.child));
    await server.quiesce();
    // The neutral email names neither the child nor the grid; the push uses the same neutral topic text (the renderer's topic, asserted in the Go test of the notice).
    const neutral = await neutralOf();
    expect(neutral.length).toBeGreaterThan(neutralBefore);
    for (const m of neutral) expect(m.text).not.toMatch(new RegExp(`Mael|${upper}`));
    // Nobody else: not UP-01, not the coaches.
    expect([await noticeList(w.mirjam), await noticeList(lukas), await noticeList(ruthPage)]).toEqual(before);
    const audit = await ruleAudit(page, server);
    expect(audit).toHaveLength(1);
    expect(audit[0]).toContain('"rules":["6 · Spielhausen"]');
  });

  test('refused for the Standardraster and a foreign site and for everyone but UP-09; a rule on the own grid tells nobody; a class at another site stops seeing it @UJ-17.E57', async ({
    page,
    newPage,
    server,
    mail,
    shot,
  }) => {
    const w = await setUp({ page, server, mail, newPage });
    const sites = await withRpc(page, server, siteIds);
    const upperId = w.grids[upper]!;
    // The rule of UJ-17.S79 is the precondition.
    await withRpc(page, server, async (rpc) => {
      expect(await ruleRefusal(rpc, upperId, [{ grade: RULE_GRADE, siteId: sites['Spielhausen']! }])).toBeUndefined();
    });
    await server.quiesce();
    await showThursday(w.sandra);
    await expect(titlesIn(cell(w.sandra, 4, 3))).toHaveText(['Fotografie', 'Schach']);
    // Sandra enrols Mael in Fotografie before anything is refused or moved.
    await titlesIn(cell(w.sandra, 4, 3))
      .filter({ hasText: 'Fotografie' })
      .click();
    await expect(cell(w.sandra, 4, 3).getByTestId('plan.option').filter({ hasText: 'Fotografie' })).toHaveAttribute(
      'aria-checked',
      'true',
    );
    await server.quiesce();
    const noticesBefore = [await noticeList(w.sandra), await noticeList(w.reto)];
    const auditBefore = await ruleAudit(page, server);

    // The Standardraster has no *Auch sichtbar für*.
    await openGrid(page, seed.grids.defaultName);
    await expect(page.getByTestId('rules')).toHaveCount(0);
    await shot('UJ-17.E57', 'TimeWindows', page);
    const refusals = await withRpc(page, server, async (rpc) => [
      await ruleRefusal(rpc, await gridId(rpc, seed.grids.defaultName), [{ grade: RULE_GRADE, siteId: '' }]),
      await ruleRefusal(rpc, upperId, [{ grade: RULE_GRADE, siteId: sites['Lernwil']! }]),
    ]);
    expect(refusals[0]).toBe(`${GrpcStatus.FAILED_PRECONDITION}:grid_not_unlockable`);
    expect(refusals[1]).toBe(`${GrpcStatus.INVALID_ARGUMENT}:rule_site`);

    // The secretary, the coach, Nora and Reto are denied.
    const [andrea, lukas, nora] = await Promise.all([newPage(), newPage(), newPage()]);
    await useSession(andrea, 'andrea');
    await useSession(lukas, 'lukas');
    await noraAccepts(page, nora, server, mail);
    for (const who of [andrea, lukas, nora, w.reto]) {
      const rpc = await rawRpc(who.request, server.url);
      try {
        expect(await ruleRefusal(rpc, upperId, [{ grade: RULE_GRADE, siteId: sites['Spielhausen']! }])).toMatch(
          new RegExp(`^${GrpcStatus.PERMISSION_DENIED}:`),
        );
      } finally {
        rpc.close();
      }
    }
    // UP-04's SetGridUnlock for Mael with the grid the rule shows him is refused: grid_not_unlockable.
    const rpcLukas = await rawRpc(lukas.request, server.url);
    try {
      expect(await unlockRefusal(rpcLukas, w.mael, w.epochId, upperId)).toBe(
        `${GrpcStatus.FAILED_PRECONDITION}:grid_not_unlockable`,
      );
    } finally {
      rpcLukas.close();
    }
    expect(await ruleAudit(page, server)).toEqual(auditBefore);
    expect(await withRpc(page, server, (rpc) => ruleList(rpc, upperId))).toEqual([
      `${RULE_GRADE}/${sites['Spielhausen']!}`,
    ]);

    // The own grid of the children: the line is saved, one audit row, nobody is told.
    await openGrid(page, seed.grids.grids[0]!.name);
    await page.getByTestId('rules.add').click();
    await page.getByTestId('rules.row.grade').selectOption({ label: RULE_LABEL });
    await page.getByTestId('rules.save').click();
    await expect(page.getByTestId('rules.row.title')).toHaveText(`${RULE_LABEL} · Spielhausen`);
    await expect(page.getByTestId('rules.row.count')).toHaveText('0 Schülerinnen und Schüler');
    expect(await ruleAudit(page, server)).toHaveLength(auditBefore.length + 1);
    await server.quiesce();
    expect([await noticeList(w.sandra), await noticeList(w.reto)]).toEqual(noticesBefore);

    // The office opens Mael's plan: the grid by the rule shows as such, without Aufheben.
    await andrea.goto(`/plan?student=${w.mael}`);
    await expect(andrea.getByTestId('plan.behalf')).toContainText('Plan von Mael Wyss');
    await expect(andrea.getByTestId('unlock.rule.line')).toHaveText(`Sichtbar nach Regel der Schule: ${upper}`);
    await expect(andrea.getByTestId('unlock.remove')).toHaveCount(0);
    await shot('UJ-17.E57', 'Planner', andrea);

    // The class moves to the Lernwil: Schach of the Spielhausen is gone for Mael, without a notice, his enrolment in Fotografie
    // stays, and the rule stays as it was.
    await withRpc(page, server, (rpc) => moveClass(rpc, RULE_CLASS, 'Lernwil'));
    await server.quiesce();
    await w.sandra.goto('/plan');
    await w.sandra.getByTestId('plan.nav.search').click();
    await w.sandra.getByTestId('browse.showAll').click();
    await expect(w.sandra.getByTestId('browse.card.title').filter({ hasText: 'Fotografie' })).toHaveCount(1);
    await expect(w.sandra.getByTestId('browse.card.title').filter({ hasText: 'Schach' })).toHaveCount(0);
    await shot('UJ-17.E57', 'Browse', w.sandra);
    expect([await noticeList(w.sandra), await noticeList(w.reto)]).toEqual(noticesBefore);
    expect(await withRpc(page, server, (rpc) => ruleList(rpc, upperId))).toEqual([
      `${RULE_GRADE}/${sites['Spielhausen']!}`,
    ]);
  });

  test('Klassenstufe entfernt: Schach disappears live, Fotografie stays as Mael’s choice, the families are told @UJ-17.E58', async ({
    page,
    newPage,
    server,
    mail,
    shot,
  }) => {
    const w = await setUp({ page, server, mail, newPage });
    const [lukas, ruthPage] = await Promise.all([newPage(), newPage()]);
    await useSession(lukas, 'lukas');
    await signIn(ruthPage, server, mail, ruth.email);
    const sites = await withRpc(page, server, siteIds);
    await withRpc(page, server, async (rpc) => {
      expect(
        await ruleRefusal(rpc, w.grids[upper]!, [{ grade: RULE_GRADE, siteId: sites['Spielhausen']! }]),
      ).toBeUndefined();
    });
    await server.quiesce();

    // Reto enrols Mael in Fotografie.
    await w.reto.goto('/plan');
    await showThursday(w.reto);
    await expect(titlesIn(cell(w.reto, 4, 3))).toHaveText(['Fotografie', 'Schach']);
    await titlesIn(cell(w.reto, 4, 3))
      .filter({ hasText: 'Fotografie' })
      .click();
    const option = cell(w.reto, 4, 3).getByTestId('plan.option').filter({ hasText: 'Fotografie' });
    await expect(option).toHaveAttribute('aria-checked', 'true');

    await server.quiesce();
    const coachesBefore = [await noticeList(lukas), await noticeList(ruthPage)];

    // UP-09 removes the grade from the list and saves.
    await openGrid(page, upper);
    await expect(page.getByTestId('rules.row')).toHaveCount(1);
    await page.getByTestId('rules.row.remove').click();
    await shot('UJ-17.E58', 'TimeWindows', page);
    await page.getByTestId('rules.save').click();
    await expect(page.getByTestId('rules.note')).toHaveText('Gespeichert um 09:00');
    await expect(page.getByTestId('rules.row')).toHaveCount(0);

    // Live: Schach is gone, Fotografie stays with its state and its real times.
    await showThursday(w.reto);
    await expect(titlesIn(cell(w.reto, 4, 3))).toHaveText(['Fotografie']);
    await expect(option).toHaveAttribute('aria-checked', 'true');
    await expect(option.getByTestId('plan.option.meta')).toContainText('13:15–14:45');
    await shot('UJ-17.E58', 'Planner', w.reto);

    // Reto, Sandra and the parents of the other three children are told that the enrolments stay.
    expect(await noticeTexts(w.reto)).toContain(hidden('Mael'));
    expect(await noticeTexts(w.sandra)).toContain(hidden('Mael'));
    await expect(w.reto.getByTestId('notifications.entry.by').first()).toContainText('Karin Tobler');
    for (const p of w.parents) expect(await noticeTexts(p.page)).toContain(hidden(p.child));
    await server.quiesce();
    // Nobody else: not the coaches, not UP-01.
    expect([await noticeList(lukas), await noticeList(ruthPage)]).toEqual(coachesBefore);
    const mirjamNotices = await noticeList(w.mirjam);
    expect(mirjamNotices.filter((t) => t.includes(upper))).toHaveLength(0);
    expect(await ruleAudit(page, server)).toHaveLength(2);
  });
});
