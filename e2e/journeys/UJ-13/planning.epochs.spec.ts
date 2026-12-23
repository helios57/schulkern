import { firstValueFrom } from 'rxjs';
import { SessionServiceDefinition } from '../../../frontend/src/gen/schulkern/core/v1/session';
import { expect, test } from '../../fixtures';
import { useSession } from '../../fixtures/login';
import type { Mail } from '../../fixtures/mail';
import { JOURNEY_DAY, noraWithHerPlan, plannerWorld } from '../../fixtures/planner';
import { rawRpc } from '../../fixtures/rpc';
import { seed } from '../../fixtures/seed';

// UJ-13.S2: planning works on time windows alone (slice 2B.7, feature epochs, board Planner). Only
// SCHULKERN_FEATURES=epochs is on: the planner shows the time windows, Nora builds her plan and submits it.

const session = SessionServiceDefinition;

/** The neutral emails a person got about a change (no child, no module). */
const notices = async (mail: Mail, email: string) =>
  (await mail.to(email)).filter((m) => m.subject === `Neue Mitteilung von ${seed.school.name}`);

test.describe('UJ-13 epochs without other features', () => {
  test('Nora builds and submits her plan on time windows alone; WhoAmI lists only epochs @UJ-13.S2', async ({
    page,
    server,
    mail,
    newPage,
    shot,
  }) => {
    await server.clock.set(JOURNEY_DAY);
    await server.quiesce();
    const office = await newPage();
    await useSession(office, 'karin');
    const admin = await rawRpc(office.request, server.url);
    const world = await plannerWorld(admin).finally(() => admin.close());
    await noraWithHerPlan(office, page, server, mail, world);
    const nora = seed.roster.students.find((s) => s.persona === seed.people.nora.persona)!;

    // The planner: every window offers its offerings, no half-day hint anywhere, a draft with Plan einreichen.
    await page.getByTestId('shell.nav.plan').click();
    await expect(page).toHaveURL('/plan');
    await expect(page.getByTestId('plan.cell').first()).toBeVisible();
    await expect(page.getByTestId('plan.option').first()).toBeVisible();
    await expect(page.getByText(/Halbtag|halbtag/)).toHaveCount(0);
    await expect(page.getByTestId('plan.state')).toHaveText('Entwurf · gespeichert');

    // Submitted: the chip, the time and the coach, who confirms.
    await page.getByTestId('plan.submit').click();
    await expect(page.getByTestId('plan.state')).toHaveText('Eingereicht');
    await expect(page.getByTestId('plan.submitted')).toContainText(
      'am 06.10.2026, 09:00. Lukas Meier bestätigt den Plan; bei einer Änderung wird er wieder ein Entwurf. Ein bestätigter Plan ist verbindlich.',
    );
    await expect(page.getByTestId('plan.submit')).toHaveCount(0);
    await shot('UJ-13.S2', 'Planner');

    // WhoAmI lists only epochs, and the navigation has no entry of another feature.
    const rpc = await rawRpc(page.request, server.url);
    try {
      const me = await firstValueFrom(rpc.transport.request(session, session.methods.whoAmI, {}));
      expect(me.features).toEqual(['epochs']);
    } finally {
      rpc.close();
    }
    const entries = await page
      .locator('[data-e2e^="shell.nav."]')
      .evaluateAll((els) => els.map((e) => e.getAttribute('data-e2e')));
    expect(entries).toEqual(['shell.nav.start', 'shell.nav.plan', 'shell.nav.dates']);

    // The coach has the notice, and the neutral email names no child.
    const lukas = await newPage();
    await useSession(lukas, 'lukas');
    await lukas.goto('/notifications');
    await expect(lukas.getByTestId('notifications.entry.what').first()).toHaveText(
      `${nora.name} hat den Plan für Epoche 2 eingereicht.`,
    );
    await server.quiesce();
    const staff = seed.roster.staff.find((s) => s.name === 'Lukas Meier')!;
    expect((await notices(mail, staff.email)).length).toBeGreaterThan(0);
  });
});
