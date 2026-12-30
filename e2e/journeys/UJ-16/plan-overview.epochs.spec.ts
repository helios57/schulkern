import { GrpcStatus } from 'nggorpc';
import { expect, test } from '../../fixtures';
import { withRpc } from '../../fixtures/catalog';
import { bytesOf, downloadOf, pdfPageLines } from '../../fixtures/exports';
import { signIn, simonEmail, useSession } from '../../fixtures/login';
import {
  LEO,
  askAll,
  askPdf,
  block,
  coachOf,
  dayOf,
  names,
  newChild,
  overviewWorld,
  setOverview,
} from '../../fixtures/plan-overview';
import { seed } from '../../fixtures/seed';
import { codeOf } from '../../fixtures/weekplans';
import { offer, moduleId } from '../../fixtures/warnings';
import { enrolFor } from '../../fixtures/week';

// UJ-16.S81 to S84, E81: the overview of the week plans and all of them in one file (issue 457, feature epochs, boards PlanOverview and Epochs).
// The half-days a child is not there and which children a teacher finds are Go tests (TestPlanOverview_week, TestPlanOverview_rights).

/** Leo and Mael have a week; the others, of a level without the overview, come after them. */
const LUKAS_CHILDREN = [
  'Leo K.',
  'Mael W.',
  'Tim A.',
  'Luca B.',
  'Elin B.',
  'Jonas F.',
  'Finn G.',
  'Norah K.',
  'Mia R.',
  'Lara W.',
];

test.describe('UJ-16 the overview of the week plans', () => {
  test('Lukas sees the weeks of his coachees below each other, live, and opens Leo’s plan @UJ-16.S81 @phone', async ({
    server,
    mail,
    newPage,
    page,
    shot,
  }) => {
    const w = await overviewWorld(server, mail, newPage);
    await useSession(page, 'lukas');
    await page.goto('/coachees');
    await page.getByTestId('coach.nav.overview').click();
    await expect(page.getByTestId('overview.child')).toHaveCount(LUKAS_CHILDREN.length);
    expect(await names(page)).toEqual(LUKAS_CHILDREN);
    const leo = block(page, 'Leo K.');
    await expect(leo.getByTestId('overview.child.about')).toHaveText('Lukas Meier · 3./4. Klasse');
    await expect(leo.getByTestId('overview.week.epoch')).toHaveText('E3');
    // The three windows of his grid, and between them the lunch lesson of another one; the line of the noon stands before it.
    await expect(leo.getByTestId('overview.column')).toHaveText([
      '1 08:15–09:45',
      '2 10:15–11:45',
      '12:00–13:15',
      '3 13:30–15:00',
    ]);
    expect(await dayOf(leo, 1)).toEqual(['frei', 'frei', '', 'frei']);
    expect(await dayOf(leo, 2)).toEqual(['Werken', 'frei', 'Kochen 12:00–13:15 Oberstufe Spielhausen', 'frei']);
    await expect(leo.getByTestId('overview.unplaced')).toHaveText('Ohne feste Zeit: Fotografie Oberstufe Spielhausen');
    // Mael holds nothing: his grid alone. Nobody of the other levels has a week.
    await expect(block(page, 'Mael W.').getByTestId('overview.column')).toHaveCount(3);
    await expect(page.getByTestId('overview.week')).toHaveCount(2);
    await expect(page.getByTestId('overview.without')).toContainText('Oberstufe');
    await shot('UJ-16.S81', 'PlanOverview', page);

    // Live: the school admin enrols him while the page is open.
    await withRpc(w.office, server, async (admin) => {
      const singing = await offer(admin, await moduleId(admin, 'Theater'), 'Daniel Ryser', {
        epochId: w.epochId,
        weekday: 4,
        firstWindow: 3,
        lastWindow: 3,
        gridId: w.ownGrid,
      });
      await enrolFor(admin, w.leo, singing);
    });
    await expect(leo.locator('[data-day="4"]').getByTestId('overview.entry')).toHaveText('Theater');

    // Live for the coach too: a new child is enrolled with him as her coach, and gets another one.
    await withRpc(w.office, server, async (admin) => {
      const mira = await newChild(admin, 'Mira', 'Zeller');
      await expect(block(page, 'Mira Z.').getByTestId('overview.week')).toBeVisible();
      await coachOf(admin, mira, 'Ruth Ammann');
      await expect(block(page, 'Mira Z.')).toHaveCount(0);
    });

    await leo.getByTestId('overview.child.open').click();
    await expect(page.getByTestId('coach.detail.name')).toHaveText(LEO.name);
    await expect(page.getByTestId('coach.over')).toContainText('Epoche 3');
  });

  test('Lukas chooses Ruth Ammann’s coachees; the choice is there the next time, the epoch is the current one again @UJ-16.S82 @phone', async ({
    server,
    mail,
    newPage,
    page,
    shot,
  }) => {
    await overviewWorld(server, mail, newPage);
    await useSession(page, 'lukas');
    await page.goto('/coachees/overview');
    await expect(page.getByTestId('overview.mine')).toHaveAttribute('aria-pressed', 'true');
    await expect(page.getByTestId('overview.epoch').locator('option:checked')).toContainText('Epoche 3');
    // The site first, then the levels there; the coaches and classes are those of the children who are left.
    const kept = page.locator('sk-place-filter');
    await page.getByTestId('overview.coach').selectOption({ label: 'Ruth Ammann' });
    await expect(page.getByTestId('overview.child')).toHaveCount(7);
    await expect(page.getByTestId('overview.class').locator('option')).toHaveText(['Alle Klassen', '3./4. Klasse']);
    await page.getByTestId('lists.filter.site').selectOption({ label: 'Spielhausen' });
    await expect(page.getByTestId('lists.filter.level').locator('option')).not.toContainText(['Oberstufe']);
    await page.getByTestId('overview.epoch').selectOption({ label: 'Epoche 4 · 2026/27' });
    await expect(page.getByTestId('overview.week.epoch').first()).toHaveText('E4');
    await expect(kept).toHaveAttribute('data-kept', /\S+ .+/);
    await shot('UJ-16.S82', 'PlanOverview', page);

    await page.reload();
    await expect(page.getByTestId('overview.child')).toHaveCount(7);
    await expect(page.getByTestId('overview.coach').locator('option:checked')).toHaveText('Ruth Ammann');
    await expect(page.getByTestId('lists.filter.site').locator('option:checked')).toHaveText('Spielhausen');
    await expect(page.getByTestId('overview.week.epoch').first()).toHaveText('E3');
    await expect(page.getByTestId('overview.mine')).toHaveAttribute('aria-pressed', 'false');

    await page.getByTestId('overview.mine').click();
    await expect(page.getByTestId('overview.child')).toHaveCount(LUKAS_CHILDREN.length);
    expect(await names(page)).toEqual(LUKAS_CHILDREN);
  });

  test('all week plans in one PDF, a page for each child who is ticked, on every level @UJ-16.S83 @phone', async ({
    server,
    mail,
    newPage,
    page,
    shot,
  }) => {
    await overviewWorld(server, mail, newPage);
    await useSession(page, 'lukas');
    await page.goto('/coachees/overview');
    await expect(page.getByTestId('overview.pdf')).toHaveText('Alle Epochenpläne als PDF');
    await block(page, 'Mael W.').getByTestId('overview.child.tick').uncheck();
    await expect(page.getByTestId('overview.pdf')).toHaveText('Epochenpläne als PDF (9 von 10)');
    await shot('UJ-16.S83', 'PlanOverview', page);
    const download = await downloadOf(page, () => page.getByTestId('overview.pdf').click());
    expect(download.suggestedFilename()).toBe('epochenplaene-epoche-3.pdf');
    const pages = pdfPageLines(await bytesOf(download));
    expect(pages).toHaveLength(9);
    // Each is the week plan of a child as she has it alone, the Oberstufe without an overview too.
    const titles = pages.map((lines) => lines.find((l) => l.startsWith('Epochenplan ')));
    expect(titles).toContain('Epochenplan Norah Keller');
    expect(titles).not.toContain('Epochenplan Mael Wyss');
    const leo = pages[titles.indexOf(`Epochenplan ${LEO.name}`)]!;
    for (const line of ['Werken', 'Kochen', '12:00–13:15', 'Oberstufe Spielhausen', 'Seite 1 von 1'])
      expect(leo, line).toContain(line);
    expect(leo.join('\n')).toContain('Fotografie');
  });

  test('the school admin switches the overview of a level on and off @UJ-16.S84 @phone', async ({
    server,
    mail,
    newPage,
    page,
    shot,
  }) => {
    const w = await overviewWorld(server, mail, newPage, []);
    await useSession(page, 'lukas');
    await page.goto('/coachees/overview');
    await expect(page.getByTestId('overview.child')).toHaveCount(LUKAS_CHILDREN.length);
    await expect(page.getByTestId('overview.week')).toHaveCount(0);

    await w.office.goto('/modules/epochs');
    const setting = w.office.getByTestId('planOverview');
    const middle = setting.getByLabel('Mittelstufe');
    await expect(middle).not.toBeChecked();
    await middle.check();
    await expect(setting.getByTestId('planOverview.status')).toContainText('Gespeichert.');
    await shot('UJ-16.S84', 'Epochs', w.office);
    // Live on the open page of the coach.
    await expect(page.getByTestId('overview.week')).toHaveCount(2);
    await middle.uncheck();
    await expect(page.getByTestId('overview.week')).toHaveCount(0);
    await expect(page.getByTestId('overview.pdf')).toBeVisible();

    await w.office.goto('/audit');
    await expect(w.office.getByTestId('audit.row').first()).toContainText(
      'Übersicht der Epochenpläne für die Stufe Mittelstufe ausgeschaltet',
    );
  });

  test('a coach of another level finds no child of the Mittelstufe, a family nothing, the secretary everybody @UJ-16.E81', async ({
    server,
    mail,
    newPage,
    page,
    shot,
  }) => {
    const w = await overviewWorld(server, mail, newPage);
    await withRpc(w.office, server, (admin) => setOverview(admin, 'Oberstufe', true));
    await signIn(page, server, mail, simonEmail());
    await page.goto('/coachees/overview');
    await expect(page.getByTestId('overview.child')).toHaveCount(9);
    // He coaches at one site and on one level: nothing to choose there.
    await expect(page.getByTestId('lists.filter.site')).toHaveCount(0);
    await expect(page.getByTestId('lists.filter.level')).toHaveCount(0);
    await page.getByTestId('overview.coach').selectOption({ label: 'Alle Coaches' });
    await expect(block(page, 'Norah K.')).toBeVisible();
    await expect(block(page, 'Leo K.')).toHaveCount(0);
    await withRpc(page, server, async (rpc) => {
      expect(await askAll(rpc)).not.toContain(w.leo);
      expect(await codeOf(askPdf(rpc, [w.leo]))).toBe(GrpcStatus.PERMISSION_DENIED);
    });
    // Five weeks have passed since she signed in.
    await signIn(w.mirjam, server, mail, seed.people.mirjam.email);
    await withRpc(w.mirjam, server, async (rpc) => {
      expect(await codeOf(askAll(rpc))).toBe(GrpcStatus.PERMISSION_DENIED);
      expect(await codeOf(askPdf(rpc, [w.leo]))).toBe(GrpcStatus.PERMISSION_DENIED);
    });
    await w.mirjam.goto('/coachees/overview');
    await expect(w.mirjam).toHaveURL('/');

    const andrea = await newPage();
    await useSession(andrea, 'andrea');
    await andrea.goto('/coachees/overview');
    await expect(andrea.getByTestId('overview.mine')).toHaveCount(0);
    const all = await withRpc(andrea, server, askAll);
    await expect(andrea.getByTestId('overview.child')).toHaveCount(all.length);
    expect(all.length).toBeGreaterThan(40);
    await shot('UJ-16.E81', 'PlanOverview', andrea);
    // Live for the office: a new child is enrolled.
    await withRpc(w.office, server, (admin) => newChild(admin, 'Mira', 'Zeller'));
    await expect(block(andrea, 'Mira Z.').getByTestId('overview.week')).toBeVisible();
    // She has no page of the coach: the child opens in the planner, in the child's name.
    await block(andrea, 'Leo K.').getByTestId('overview.child.open').click();
    await expect(andrea).toHaveURL(new RegExp(`/plan\\?.*student=${w.leo}`));
    await expect(andrea.getByTestId('planner.grid')).toContainText('Mittelstufe Spielhausen');
  });
});
