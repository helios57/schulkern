import type { Page } from '@playwright/test';
import { firstValueFrom } from 'rxjs';
import { CoachServiceDefinition } from '../../../frontend/src/gen/schulkern/epochs/v1/coach';
import { expect, test } from '../../fixtures';
import { cell } from '../../fixtures/behalf';
import { withRpc } from '../../fixtures/catalog';
import { bytesOf, downloadOf, pdfLines } from '../../fixtures/exports';
import { signInByLink, useSession } from '../../fixtures/login';
import { JOURNEY_DAY, noraAccepts, plannerWorld } from '../../fixtures/planner';
import { clickIfNarrow } from '../../fixtures/viewport';
import { moduleId, offer } from '../../fixtures/warnings';
import { enrolFor, studentIds } from '../../fixtures/week';

// UJ-15.S70, S71 (slice 2F.32, #481 and #482, feature epochs, boards Browse, OfferingInfo and Planner; REQ-CUST-ACAD-008, -059): one place
// for the PDF of both views, and the way back to the week plan after an offering was chosen in the place of another.

test.describe('UJ-15 where a click leads', () => {
  test('the PDF of the list and of the timetable stand at the same place in the head @UJ-15.S70 @phone', async ({
    page,
    newPage,
    server,
    mail,
    shot,
  }) => {
    await server.clock.set(JOURNEY_DAY);
    await server.quiesce();
    const office = await newPage();
    await useSession(office, 'karin');
    await withRpc(office, server, plannerWorld);
    await server.quiesce();
    await noraAccepts(office, page, server, mail);
    await page.goto('/plan/search');
    const list = page.getByTestId('browse.pdf');
    await expect(list).toBeVisible();
    const at = (await list.boundingBox())!;
    await shot('UJ-15.S70', 'Browse');
    await page.getByTestId('browse.view.timetable').click();
    const table = page.getByTestId('timetable.pdf');
    await expect(table).toBeVisible();
    await expect(list).toHaveCount(0);
    // The same line; its right end too where the head has room for both.
    const now = (await table.boundingBox())!;
    expect(Math.abs(now.y - at.y)).toBeLessThanOrEqual(1);
    const ends = [now.x - at.x, now.x + now.width - (at.x + at.width)].map(Math.abs);
    expect(Math.min(...ends)).toBeLessThanOrEqual(1);
    await shot('UJ-15.S70', 'Browse');
    const file = await bytesOf(await downloadOf(page, () => table.click()));
    expect(pdfLines(file)).toContain('Angebote nach Zeitfenstern');

    await office.goto('/modules/catalog?view=timetable');
    await expect(office.locator('header.sk-pagehead').getByTestId('timetable.pdf')).toBeVisible();
  });

  test('Mirjam chooses Zeichnen instead of Töpfern for Leo, then the coach Töpfern again: his week plan with the message, and the way back never leads to the offering given up @UJ-15.S71 @phone', async ({
    page: office,
    newPage,
    server,
    mail,
    shot,
  }) => {
    await server.clock.set(JOURNEY_DAY);
    await server.quiesce();
    await useSession(office, 'karin');
    const w = await withRpc(office, server, async (admin) => {
      const world = await plannerWorld(admin);
      const at = { epochId: world.epoch, weekday: 2, firstWindow: 4, lastWindow: 4 };
      const toepfern = await offer(admin, await moduleId(admin, 'Töpfern'), 'Ruth Ammann', at);
      const zeichnen = await offer(admin, await moduleId(admin, 'Zeichnen'), 'Petra Lang', at);
      const leo = (await studentIds(admin)).get('Leo Keller')!;
      await enrolFor(admin, leo, toepfern);
      return { toepfern, zeichnen, leo, epoch: world.epoch };
    });
    await server.quiesce();
    /** What Leo is enrolled in, as the school admin reads it. */
    const leosPlan = () =>
      withRpc(office, server, async (admin) => {
        const got = await firstValueFrom(
          admin.transport.request(CoachServiceDefinition, CoachServiceDefinition.methods.getCoacheePlan, {
            studentId: w.leo,
            epochId: w.epoch,
          }),
        );
        const titles = new Map(got.grid!.offerings.map((o) => [o.id, o.moduleTitle]));
        return got.plan!.enrolments.map((e) => [titles.get(e.offeringId), e.status]);
      });

    /** From Leo's week plan to the page of the one he has, out of it and into the other. */
    const replace = async (who: Page, from: { id: string; title: string }, to: string) => {
      await clickIfNarrow(who.getByTestId('plan.day').nth(1));
      await cell(who, 2, 4)
        .getByRole('link', { name: `Details zu ${from.title}` })
        .click();
      await expect(who).toHaveURL(new RegExp(from.id));
      await who.getByTestId('info.remove').click();
      await who
        .getByTestId('info.replace')
        .getByRole('button', { name: `Einschreiben: ${to}` })
        .click();
      await expect(who).toHaveURL(new RegExp(`/plan[?]epoch=${w.epoch}`));
      await expect(who.getByTestId('plan.arrived')).toHaveText(`«${to}»: eingeschrieben.`);
      await expect(who.getByTestId('plan.removed')).toHaveText(`${from.title} entfernt`);
      // On the phone the day of the new one is open.
      const tuesday = cell(who, 2, 4);
      await expect(tuesday).toBeVisible();
      await expect.poll(leosPlan).toEqual([[to, 3]]);
      await shot('UJ-15.S71', 'Planner', who);
      // The way back never leads to the page of the offering that was given up.
      await who.goBack();
      await expect(who).toHaveURL(/\/plan(\?|$)/);
    };
    const mirjam = await newPage();
    await signInByLink(mirjam, server, mail, 'mirjam@example.ch');
    await mirjam.goto('/plan');
    await mirjam.getByTestId('plan.child').filter({ hasText: 'Leo' }).click();
    await replace(mirjam, { id: w.toepfern, title: 'Töpfern' }, 'Zeichnen');
    const lukas = await newPage();
    await useSession(lukas, 'lukas');
    await lukas.goto(`/plan?student=${w.leo}`);
    await expect(lukas.getByTestId('plan.cell').first()).toBeAttached();
    await replace(lukas, { id: w.zeichnen, title: 'Zeichnen' }, 'Töpfern');
  });
});
