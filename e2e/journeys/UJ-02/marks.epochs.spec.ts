import type { Page } from '@playwright/test';
import { expect, test } from '../../fixtures';
import { withRpc } from '../../fixtures/catalog';
import { NORA } from '../../fixtures/enrol-rules';
import { bytesOf, downloadOf, pdfLines } from '../../fixtures/exports';
import { signIn, useSession } from '../../fixtures/login';
import { JOURNEY_DAY, enrolAll, noraAccepts, searchWorld } from '../../fixtures/planner';
import { seed } from '../../fixtures/seed';
import { clickIfNarrow } from '../../fixtures/viewport';
import { moduleId, setRules } from '../../fixtures/warnings';

// UJ-02.S111 (#430, feature epochs, boards Browse and TimetablePdf; REQ-CUST-ACAD-087): the timetable of all offerings marks what the
// student is enrolled in or waits for, for herself and for her mother.

const slot = (page: Page, title: string) => page.getByTestId('timetable.slot').filter({ hasText: title });

test.describe('UJ-02 her own enrolments in the timetable of all offerings', () => {
  test('Nora sees a tick and an hourglass, her mother the same with her name, and the PDF marks them too @UJ-02.S111 @phone', async ({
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
    const { offerings } = await withRpc(office, server, async (rpc) => {
      const world = await searchWorld(rpc);
      await setRules(rpc, await moduleId(rpc, 'Geografie: Alpen'), [{ agreement: true }]);
      return world;
    });
    await noraAccepts(office, page, server, mail);
    await enrolAll(page, server, [offerings['franz']!, offerings['geo1']!]);

    await page.goto('/plan/search?view=timetable');
    await clickIfNarrow(page.getByTestId('timetable.day').nth(1));
    await expect(slot(page, 'Französisch B1').getByTestId('timetable.slot.mark')).toHaveText('eingeschrieben');
    await expect(slot(page, 'Alpen · G1').getByTestId('timetable.slot.mark')).toHaveText('wartet');
    await expect(slot(page, 'Alpen · G2').getByTestId('timetable.slot.mark')).toHaveCount(0);
    await expect(slot(page, 'Robotik-Labor').getByTestId('timetable.slot.mark')).toHaveCount(0);
    await slot(page, 'Französisch B1').click();
    const sentence = page.getByTestId('timetable.detail.mark');
    await expect(sentence).toHaveText('Du bist eingeschrieben.');
    await shot('UJ-02.S111', 'Browse');
    await slot(page, 'Alpen · G1').click();
    await expect(sentence).toHaveText('Deine Einschreibung wartet auf die Lehrperson oder den Coach.');
    await slot(page, 'Alpen · G2').click();
    await expect(page.getByTestId('timetable.detail')).toBeVisible();
    await expect(sentence).toHaveCount(0);

    // A place asked for in another tab: the mark comes live.
    await enrolAll(page, server, [offerings['robotik']!]);
    await expect(slot(page, 'Robotik-Labor').getByTestId('timetable.slot.mark')).toHaveText('wartet');
    await slot(page, 'Robotik-Labor').click();
    await expect(sentence).toHaveText('Deine Einschreibung wartet auf die Ziehung.');

    const lines = pdfLines(await bytesOf(await downloadOf(page, () => page.getByTestId('timetable.pdf').click())));
    expect(lines).toContain(NORA.name);
    expect(lines.filter((l) => l === 'eingeschrieben')).toHaveLength(1);
    expect(lines.filter((l) => l === 'wartet')).toHaveLength(2);

    const mirjam = await newPage();
    await signIn(mirjam, server, mail, seed.people.mirjam.email);
    await mirjam.goto('/plan');
    await mirjam.getByTestId('plan.child').filter({ hasText: NORA.firstName }).click();
    await mirjam.getByRole('link', { name: 'Module suchen' }).first().click();
    await mirjam.getByTestId('browse.view.timetable').click();
    await clickIfNarrow(mirjam.getByTestId('timetable.day').nth(1));
    await expect(slot(mirjam, 'Französisch B1').getByTestId('timetable.slot.mark')).toHaveText('eingeschrieben');
    await slot(mirjam, 'Französisch B1').click();
    await expect(mirjam.getByTestId('timetable.detail.mark')).toHaveText(`${NORA.firstName} ist eingeschrieben.`);

    // The office's own timetable of the epoch marks nobody.
    await office.goto('/modules/catalog?view=timetable');
    await clickIfNarrow(office.getByTestId('timetable.day').nth(1));
    await expect(slot(office, 'Französisch B1')).toBeVisible();
    await expect(office.getByTestId('timetable.slot.mark')).toHaveCount(0);
  });
});
