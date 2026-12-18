import type { Page } from '@playwright/test';
import { expect, test } from '../../fixtures';
import { withRpc } from '../../fixtures/catalog';
import { noticeTexts } from '../../fixtures/decide';
import { signIn, signInByLink, useSession } from '../../fixtures/login';
import { seed } from '../../fixtures/seed';
import {
  OBERSTUFE_SPIELHAUSEN,
  UNLOCK_DAY,
  noticeList,
  unlockAudit,
  unlockCode,
  unlockMany,
  unlockWorld,
} from '../../fixtures/unlock';
import { studentIds } from '../../fixtures/week';

// UJ-17.S80: the office unlocks another level for a whole class (slice 2D.18, feature epochs, board Classes;
// REQ-CUST-ACAD-044, ADR-23). 3./4. Klasse at Spielhausen holds nine students; Rafael Oberli (coach Ruth Ammann) has
// *Oberstufe Spielhausen* already; Andrea Brunner unticks Anna Nussbaum. The day is 2026-12-08, when the Epoch 3 window is open.

const YEAR = seed.roster.schoolYear;
const upper = OBERSTUFE_SPIELHAUSEN.name;
const CLASS = '3./4. Klasse';
const NINE = [
  'Leo Keller',
  'Mael Wyss',
  'Anna Nussbaum',
  'Rafael Oberli',
  'Lea Pfister',
  'Samuel Rüegg',
  'Nina Schär',
  'Tobias Suter',
  'Alina Tanner',
];
const SEVEN = NINE.filter((n) => n !== 'Anna Nussbaum' && n !== 'Rafael Oberli');
const told = (child: string) =>
  `Für ${child} sind jetzt auch die Angebote von «${upper}» sichtbar, bis Ende Schuljahr ${YEAR}.`;
const guardiansOf = (child: string) =>
  seed.roster.guardians.filter((g) => g.children.split(', ').includes(child) && g.status === 'ACTIVE');

test.describe('UJ-17 the office unlocks another level for a class', () => {
  test('3./4. Klasse: nine students ticked, Anna unticked, Rafael skipped; seven families and both coaches are told, seven audit rows @UJ-17.S80 @phone', async ({
    page,
    newPage,
    server,
    mail,
    shot,
  }) => {
    await server.clock.set(UNLOCK_DAY);
    await server.quiesce();
    await useSession(page, 'karin');
    const made = await withRpc(page, server, async (admin) => {
      const world = await unlockWorld(admin);
      const all = await studentIds(admin);
      // Only Rafael Oberli has *Oberstufe Spielhausen* unlocked already.
      expect(await unlockCode(admin, all.get('Rafael Oberli')!, world.epochId, world.grids[upper]!)).toBeUndefined();
      return { world, all };
    });
    await server.quiesce();
    const [andrea, lukas, ruth, mirjam, sandra, heidi]: Page[] = await Promise.all([
      newPage(),
      newPage(),
      newPage(),
      newPage(),
      newPage(),
      newPage(),
    ]);
    await Promise.all([
      useSession(andrea, 'andrea'),
      useSession(lukas, 'lukas'),
      signIn(ruth, server, mail, seed.roster.staff.find((s) => s.name === 'Ruth Ammann')!.email),
      signInByLink(mirjam, server, mail, seed.people.mirjam.email),
      signInByLink(sandra, server, mail, 'sandra@example.ch'),
      signInByLink(heidi, server, mail, 'heidi.oberli@example.ch'),
    ]);
    await server.quiesce();
    const neutral = async (email: string) =>
      (await mail.to(email)).filter((m) => m.subject === `Neue Mitteilung von ${seed.school.name}`).length;
    const families = SEVEN.flatMap((c) => guardiansOf(c).map((g) => g.email)).filter(
      (e) => !['mirjam@example.ch', 'sandra@example.ch'].includes(e),
    );
    const quiet = ['heidi.oberli@example.ch', 'esther.nussbaum@example.ch', 'bruno.nussbaum@example.ch'];
    const before = new Map<string, number>();
    for (const e of [...families, ...quiet]) before.set(e, await neutral(e));
    const [lukasBefore, ruthBefore, andreaBefore, heidiBefore] = [
      await noticeList(lukas),
      await noticeList(ruth),
      await noticeList(andrea),
      await noticeList(heidi),
    ];

    // UP-12 opens Klassen und Coaches and the action of 3./4. Klasse: nine students ticked, the school year, one grid.
    await andrea.goto('/people/classes');
    await andrea
      .getByTestId('people.classes.class')
      .filter({ hasText: CLASS })
      .getByTestId('people.classes.class.unlock')
      .click();
    await expect(andrea.getByTestId('unlockMany.title')).toContainText(CLASS);
    const panel = andrea.getByTestId('unlockMany');
    await expect(panel).toBeVisible();
    await expect(andrea.getByTestId('unlockMany.row')).toHaveCount(9);
    await expect(andrea.getByTestId('unlockMany.row.select')).toHaveCount(9);
    for (const box of await andrea.getByTestId('unlockMany.row.select').all()) await expect(box).toBeChecked();
    await expect(andrea.getByTestId('unlockMany.row.name')).toHaveText(
      NINE.slice().sort((a, b) => lastName(a).localeCompare(lastName(b), 'de')),
    );
    await expect(andrea.getByTestId('unlockMany.year')).toHaveText(`Schuljahr ${YEAR}`);
    await expect(panel.locator('fieldset label')).toHaveText([upper]);
    await expect(
      andrea.getByTestId('unlockMany.row').filter({ hasText: 'Rafael Oberli' }).getByTestId('unlockMany.row.skip'),
    ).toHaveText('nicht möglich: schon sichtbar');
    await expect(andrea.getByTestId('unlockMany.row.skip')).toHaveCount(1);
    await shot('UJ-17.S80', 'Classes', andrea);

    // She unticks Anna Nussbaum and saves.
    await andrea
      .getByTestId('unlockMany.row')
      .filter({ hasText: 'Anna Nussbaum' })
      .getByTestId('unlockMany.row.select')
      .uncheck();
    await expect(andrea.getByTestId('unlockMany.save')).toHaveText('Freischalten (7)');
    await andrea.getByTestId('unlockMany.save').click();
    await expect(andrea.getByTestId('unlockMany.result')).toHaveText(
      '7 freigeschaltet, 1 übersprungen: Rafael Oberli (schon sichtbar).',
    );
    await shot('UJ-17.S80', 'Classes', andrea);

    // Another class after the save starts with a fresh panel: no result of the run, every student ticked, its own list
    // (nothing of 3./4. Klasse carries over), and back at 3./4. Klasse Anna is ticked again and no result stands.
    await andrea
      .getByTestId('people.classes.class')
      .filter({ hasText: '5./6. Klasse' })
      .getByTestId('people.classes.class.unlock')
      .click();
    await expect(andrea.getByTestId('unlockMany.title')).toContainText('5./6. Klasse');
    await expect(andrea.getByTestId('unlockMany.result')).toHaveCount(0);
    await expect(andrea.getByTestId('unlockMany.row')).not.toHaveCount(0);
    await expect(andrea.getByTestId('unlockMany.row.name').filter({ hasText: 'Anna Nussbaum' })).toHaveCount(0);
    for (const box of await andrea.getByTestId('unlockMany.row.select').all()) await expect(box).toBeChecked();
    await andrea
      .getByTestId('people.classes.class')
      .filter({ hasText: CLASS })
      .getByTestId('people.classes.class.unlock')
      .click();
    await expect(andrea.getByTestId('unlockMany.title')).toContainText(CLASS);
    await expect(andrea.getByTestId('unlockMany.result')).toHaveCount(0);
    await expect(
      andrea.getByTestId('unlockMany.row').filter({ hasText: 'Anna Nussbaum' }).getByTestId('unlockMany.row.select'),
    ).toBeChecked();

    // The families are told (by Andrea Brunner), once per child; the coaches once per run with their students.
    expect(await noticeTexts(mirjam)).toContain(told('Leo'));
    await expect(mirjam.getByTestId('notifications.entry.by').first()).toContainText('Andrea Brunner');
    expect(await noticeTexts(sandra)).toContain(told('Mael'));
    await server.quiesce();
    const lukasNow = await noticeList(lukas);
    expect(lukasNow).toHaveLength(lukasBefore.length + 1);
    expect(await noticeTexts(lukas)).toContain(told('Leo Keller, Mael Wyss'));
    const ruthNow = await noticeList(ruth);
    expect(ruthNow).toHaveLength(ruthBefore.length + 1);
    expect(await noticeTexts(ruth)).toContain(
      told('Lea Pfister, Samuel Rüegg, Nina Schär, Tobias Suter, Alina Tanner'),
    );
    expect(await noticeList(andrea)).toEqual(andreaBefore);
    for (const e of families) expect(await neutral(e), e).toBeGreaterThan(before.get(e)!);
    // Anna's and Rafael's families get nothing.
    for (const e of quiet) expect(await neutral(e), e).toBe(before.get(e));
    expect(await noticeList(heidi)).toEqual(heidiBefore);
    // Anna's plan is unchanged (no unlock: a preview would unlock her), and so is Rafael's (still skipped as visible).
    await withRpc(page, server, async (admin) => {
      const preview = await unlockMany(
        admin,
        [made.all.get('Anna Nussbaum')!, made.all.get('Rafael Oberli')!],
        made.world.epochId,
        made.world.grids[upper]!,
        true,
      );
      expect(preview.unlocked).toBe(1);
      expect(preview.skipped).toEqual({ [made.all.get('Rafael Oberli')!]: 'already_visible' });
    });
    expect(await unlockAudit(page, server, 'STUDENT_GRID_UNLOCKED')).toEqual([
      ` → ${upper} · ${YEAR}`,
      ...SEVEN.map(() => ` → ${upper} · ${YEAR}`),
    ]);
  });
});

function lastName(name: string): string {
  return name.split(' ').slice(1).join(' ');
}
