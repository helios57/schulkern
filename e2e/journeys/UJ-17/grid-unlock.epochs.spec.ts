import type { Page } from '@playwright/test';
import { expect, test } from '../../fixtures';
import { withRpc } from '../../fixtures/catalog';
import { noticeTexts } from '../../fixtures/decide';
import { signInByLink, useSession } from '../../fixtures/login';
import { seed } from '../../fixtures/seed';
import {
  OBERSTUFE_SPIELHAUSEN,
  UNLOCK_DAY,
  cell,
  noticeList,
  showThursday,
  titlesIn,
  unlockAudit,
  unlockWorld,
} from '../../fixtures/unlock';
import { guardianAccepts, studentIds } from '../../fixtures/week';

// UJ-17.S75: the office unlocks another level for one student (slice 2D.13, feature epochs, boards PersonDetail and
// Planner; REQ-CUST-ACAD-042, ADR-23). Mael Wyss (4. Klasse, 3./4. Klasse at Spielhausen, coach Lukas Meier) belongs to Reto
// and Sandra; the school admin writes the grids and the offerings of UJ-16.S33 through the domain services; the day is
// 2026-12-08, when the Epoch 3 window is open.

const YEAR = seed.roster.schoolYear;
const upper = OBERSTUFE_SPIELHAUSEN.name;
const TOLD = `Für Mael sind jetzt auch die Angebote von «${upper}» sichtbar, bis Ende Schuljahr ${YEAR}.`;

test.describe('UJ-17 the office unlocks another level for one student', () => {
  test('Andrea Brunner opens Mael’s plan from his person page and unlocks Oberstufe Spielhausen; the family and his coach are told, one audit row @UJ-17.S75 @phone', async ({
    page,
    newPage,
    server,
    mail,
    shot,
  }) => {
    await server.clock.set(UNLOCK_DAY);
    await server.quiesce();
    await useSession(page, 'karin');
    const mael = await withRpc(page, server, async (admin) => {
      await unlockWorld(admin);
      return (await studentIds(admin)).get('Mael Wyss')!;
    });
    const [andrea, lukas, sandra]: Page[] = await Promise.all([newPage(), newPage(), newPage()]);
    await Promise.all([
      useSession(andrea, 'andrea'),
      useSession(lukas, 'lukas'),
      signInByLink(sandra, server, mail, 'sandra@example.ch'),
    ]);
    // Reto, the other parent, accepts his invitation: he is told like Sandra.
    const reto = seed.roster.guardians.find((g) => g.name === 'Reto Wyss')!;
    const retoPage = await newPage();
    await guardianAccepts(page, retoPage, server, mail, reto);
    await server.quiesce();
    const neutralOf = async () =>
      (await mail.to(reto.email)).filter((m) => m.subject === `Neue Mitteilung von ${seed.school.name}`);
    const neutralBefore = (await neutralOf()).length;
    const lukasBefore = await noticeList(lukas);
    const andreaBefore = await noticeList(andrea);

    // His person page, the link to his Epoch 3 plan.
    await andrea.goto(`/people/${mael}`);
    await expect(andrea.getByTestId('people.person.plan.open')).toBeVisible();
    await shot('UJ-17.S75', 'PersonDetail', andrea);
    await andrea.getByTestId('people.person.plan.open').click();
    await expect(andrea).toHaveURL(/\/plan\?student=/);
    await expect(andrea.getByTestId('plan.behalf')).toContainText(
      'Plan von Mael Wyss, bearbeitet durch Andrea Brunner',
    );
    await expect(andrea.getByTestId('plan.over')).toContainText('Epoche 3');

    // Andere Stufe freischalten: only Oberstufe Spielhausen.
    await andrea.getByTestId('unlock.open').click();
    await expect(andrea.getByTestId('unlock.form').locator('label')).toHaveText([upper]);
    await shot('UJ-17.S75', 'Planner', andrea);
    await andrea.getByTestId('unlock.save').click();
    await expect(andrea.getByTestId('unlock.line')).toHaveText(`Freigeschaltet: ${upper} · Schuljahr ${YEAR}`);
    await expect(andrea.getByTestId('unlock.remove')).toHaveText('Aufheben');
    await showThursday(andrea);
    await expect(titlesIn(cell(andrea, 4, 3))).toHaveText(['Fotografie', 'Schach']);
    await expect(cell(andrea, 4, 3).getByTestId('plan.option.meta').first()).toContainText('13:15–14:45');
    await shot('UJ-17.S75', 'Planner', andrea);

    // Sandra and his coach are told (by Andrea Brunner); the secretary is not; one audit row.
    expect(await noticeTexts(sandra)).toContain(TOLD);
    await expect(sandra.getByTestId('notifications.entry.by').first()).toContainText('Andrea Brunner');
    await server.quiesce();
    expect(await noticeTexts(lukas)).toContain(TOLD);
    expect(await noticeList(lukas)).toHaveLength(lukasBefore.length + 1);
    expect(await noticeList(andrea)).toEqual(andreaBefore);
    // Reto has the notice too, and the neutral email, which names neither the child nor the grid.
    expect(await noticeTexts(retoPage)).toContain(TOLD);
    const neutral = await neutralOf();
    expect(neutral.length).toBeGreaterThan(neutralBefore);
    for (const m of neutral) expect(m.text).not.toMatch(new RegExp(`Mael|${upper}`));
    expect(await unlockAudit(page, server, 'STUDENT_GRID_UNLOCKED')).toEqual([` → ${upper} · ${YEAR}`]);
  });
});
