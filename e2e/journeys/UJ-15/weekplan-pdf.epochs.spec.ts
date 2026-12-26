import { firstValueFrom } from 'rxjs';
import { PlanServiceDefinition } from '../../../frontend/src/gen/schulkern/epochs/v1/plans';
import { expect, test } from '../../fixtures';
import { DONE, chooseStatus } from '../../fixtures/completions';
import { ModuleKind } from '../../../frontend/src/gen/schulkern/epochs/v1/modules';
import { bytesOf, downloadOf, pdfLines, pdfPages, pdfPlaces } from '../../fixtures/exports';
import { gridId } from '../../fixtures/grids';
import { GREEN, saveArten } from '../../fixtures/kinds';
import { NORA } from '../../fixtures/coach';
import { signIn, useSession } from '../../fixtures/login';
import { JOURNEY_DAY, noraWithHerPlan, plannerWorld } from '../../fixtures/planner';
import { rawRpc } from '../../fixtures/rpc';
import { seed } from '../../fixtures/seed';

// UJ-15.S31: *Epochenplan als PDF* from *Meine Woche* (slice 2E.5, feature epochs, boards MyWeek and WeekPlanPdf) and, from slice 2F.1,
// the completion status of each module once the closing week has begun: *Abgeschlossen*, *Nicht abgeschlossen* or *Offen*. Every module has
// the colour the planner shows, also of an *Art* without a label of its own, and its text stands under the time of its window (#353).

const plans = PlanServiceDefinition;

test.describe('UJ-15 week plan as PDF', () => {
  test('Epochenplan als PDF: the week, the facts and, from the closing week, the completion of each module @UJ-15.S31', async ({
    server,
    mail,
    page,
    newPage,
    shot,
  }) => {
    await server.clock.set(JOURNEY_DAY);
    await server.quiesce();
    const office = await newPage();
    await useSession(office, 'karin');
    const admin = await rawRpc(office.request, server.url);
    let world;
    try {
      world = await plannerWorld(admin);
      // UJ-17.S70: an Art of the kind *Treffpunkt mit Aufträgen* without a label of its own, in green.
      await saveArten(admin, await gridId(admin, seed.grids.defaultName), [
        { label: '', kind: ModuleKind.MODULE_KIND_GUIDED_TASKS, colour: GREEN },
      ]);
    } finally {
      admin.close();
    }
    await noraWithHerPlan(office, page, server, mail, world);

    // Tue 2026-12-08, before the closing week: the plan without any completion.
    await server.clock.set('2026-12-08T09:00:00+01:00');
    await server.quiesce();
    // Her session of October is over: Nora signs in again.
    const nora = await newPage();
    await signIn(nora, server, mail, NORA.email);
    await expect(nora.getByTestId('week.grid')).toBeVisible();
    await shot('UJ-15.S31', 'MyWeek', nora);
    const early = await bytesOf(await downloadOf(nora, () => nora.getByTestId('week.pdf').click()));
    expect(early.subarray(0, 8).toString('latin1')).toBe('%PDF-1.4');
    expect(early.toString('latin1')).toContain('/MediaBox [0 0 595.28 841.89]');
    expect(pdfPages(early)).toBe(1);
    const first = pdfLines(early);
    expect(first).toContain('Epochenplan Norah Keller');
    expect(first.join(' ')).toContain('Mathematik: Prozentrechnen');
    // The colours: the Art's before the subject's (Mathematik is blue), the subject's without one, else none.
    const places = pdfPlaces(early);
    const line = (start: string) => places.find((p) => p.size === 7 && p.text.startsWith(start))!;
    const [mathe, geschichte, dreiecke, holz, theater] = [
      'Mathematik:',
      'Geschichte:',
      'Geometrie:',
      'Holzwerkstatt II',
      'Theater',
    ].map(line);
    expect(mathe!.fill).not.toBe('');
    expect(geschichte!.fill).toBe(mathe!.fill);
    expect(new Set([mathe!.fill, dreiecke!.fill, holz!.fill, '']).size).toBe(4);
    expect(theater!.fill).toBe('');
    // The time of the window stands in the line above the title, on the same colour.
    for (const title of [mathe!, geschichte!, dreiecke!, holz!, theater!]) {
      const above = places.filter((p) => p.size === 6 && p.x === title.x && p.y > title.y && p.y < title.y + 9);
      expect(
        above.map((p) => p.fill),
        title.text,
      ).toEqual([title.fill]);
      expect(above[0]!.text).toMatch(/^\d\d:\d\d–\d\d:\d\d$/);
      expect(above[0]!.y - title.y).toBeGreaterThan(7);
    }
    for (const word of ['Abgeschlossen', 'Offen']) expect(first.some((l) => l.includes(word))).toBe(false);

    // Lukas records Nora's completion of Mathematik: Prozentrechnen on 2026-12-19, after the epoch.
    await server.clock.set('2026-12-19T09:00:00+01:00');
    await server.quiesce();
    const lukas = await newPage();
    await useSession(lukas, 'lukas');
    await lukas.goto(`/modules/offering/${world.offerings['mathe']}`);
    await lukas.getByTestId('tm.tab.completion').click();
    const row = lukas.getByTestId('cmp.row').filter({ hasText: 'Norah Keller' });
    await chooseStatus(row, DONE);
    await expect(row.getByTestId('cmp.state')).toHaveText('Abgeschlossen');
    await expect(row.getByTestId('cmp.row.saved')).toBeVisible();

    // Her week plan of Epoche 2 now shows the completion of that module and *Offen* for the others she holds.
    // The notice of the completion has gone out to her before she signs in.
    await server.quiesce();
    const later = await newPage();
    await signIn(later, server, mail, NORA.email);
    const rpc = await rawRpc(later.request, server.url);
    try {
      const answer = await firstValueFrom(
        rpc.transport.request(plans, plans.methods.getWeekPlanPdf, {
          studentId: '',
          epochId: world.epoch,
          week: undefined,
        }),
      );
      const lines = pdfLines(Buffer.from(answer.file!.data));
      expect(lines).toContain('Epochenplan Norah Keller');
      expect(
        lines.filter((l) => l.includes('Abgeschlossen')),
        lines.join('|'),
      ).toHaveLength(1);
      expect(lines.filter((l) => l.includes('Offen')).length, lines.join('|')).toBeGreaterThan(3);
      expect(lines.some((l) => l.includes('Nicht abgeschlossen'))).toBe(false);
    } finally {
      rpc.close();
    }
  });
});
