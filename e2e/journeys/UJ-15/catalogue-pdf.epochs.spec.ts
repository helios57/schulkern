import type { Page } from '@playwright/test';
import { ModuleKind } from '../../../frontend/src/gen/schulkern/epochs/v1/modules';
import { expect, test } from '../../fixtures';
import { bytesOf, downloadOf, pdfLines, pdfPages } from '../../fixtures/exports';
import { signIn, useSession } from '../../fixtures/login';
import { JOURNEY_DAY, noraAccepts, noraWithHerPlan, requestPlaces, searchWorld } from '../../fixtures/planner';
import { rawRpc } from '../../fixtures/rpc';
import { seed } from '../../fixtures/seed';
import { createModule, moduleId, moveWindow, offer, studentId } from '../../fixtures/warnings';

// UJ-15.S34, E23: *Katalog als PDF* of an epoch (slice 2E.5, feature epochs, boards Browse and MyWeek; REQ-CUST-ACAD-023): the
// released offerings a reader sees, by subject and title, as a server PDF, A4 portrait. The text is read from the file, and the
// search list is the oracle for what the reader sees.

const fold = (s: string) => s.toLowerCase().normalize('NFD').replace(/\p{M}/gu, '');

/** The cards of the search list: title and subject of each, as the reader sees them. */
async function cards(page: Page): Promise<{ title: string; subject: string }[]> {
  const list = page.getByTestId('browse.card');
  await expect(list.first()).toBeVisible();
  return list.evaluateAll((els) =>
    els.map((el) => ({
      title: el.querySelector('[data-e2e="browse.card.title"]')!.textContent!.trim(),
      subject: el.querySelector('[data-e2e="browse.card.subject"]')?.textContent?.trim() ?? '',
    })),
  );
}

test.describe('UJ-15 catalogue as PDF', () => {
  test('Katalog als PDF: the header, the released offerings by subject and title with the free places; Mirjam’s file lacks Nora’s personal offering @UJ-15.S34 @phone', async ({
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
      world = await searchWorld(admin);
      // Nora's personal offering Lesebegleitung (Fri W1), a draft nobody sees, and the five requests for Kochen (UJ-15.S8).
      const personal = await createModule(admin, 'Lesebegleitung', 'Deutsch', ModuleKind.MODULE_KIND_GUIDED, 10);
      await offer(admin, personal, 'Ruth Ammann', {
        epochId: world.epoch,
        weekday: 5,
        firstWindow: 1,
        lastWindow: 1,
        personalForStudentId: await studentId(admin, 'Norah Keller'),
      });
      const draftModule = await createModule(admin, 'Entwurf-Angebot', '', ModuleKind.MODULE_KIND_GUIDED, 10);
      await offer(
        admin,
        draftModule,
        'Ruth Ammann',
        { epochId: world.epoch, weekday: 4, firstWindow: 3, lastWindow: 3 },
        false,
      );
    } finally {
      admin.close();
    }
    await requestPlaces(newPage, server, mail, world);
    await noraWithHerPlan(office, page, server, mail, world);

    // Nora: the search list with every released offering she sees, then the catalogue.
    await page.getByTestId('shell.nav.plan').click();
    await page.getByTestId('plan.nav.search').click();
    await page.getByTestId('browse.chip.free').click();
    // 23 released offerings and her personal one.
    await expect(page.getByTestId('browse.card')).toHaveCount(24);
    const seen = await cards(page);
    expect(seen.map((c) => c.title)).toContain('Lesebegleitung');
    expect(seen.map((c) => c.title)).not.toContain('Entwurf-Angebot');
    await shot('UJ-15.S34', 'Browse', page);
    const noras = await downloadOf(page, () => page.getByTestId('browse.pdf').click());
    expect(noras.suggestedFilename()).toBe('modulkatalog-epoche-2.pdf');
    const hers = await bytesOf(noras);
    expect(hers.toString('latin1')).toContain('/MediaBox [0 0 595.28 841.89]');
    expect(pdfPages(hers)).toBeGreaterThanOrEqual(1);
    const lines = pdfLines(hers);
    expect(lines.filter((l) => l.includes('…'))).toEqual([]);
    for (const fact of ['Modulkatalog', 'Epoche 2 · 26.10.–18.12.2026', 'Gedruckt am 06.10.2026 um 09:00'])
      expect(lines).toContain(fact);
    // Every offering of her list is in the file, none of the draft; the places that are free of the maximum.
    const flat = lines.join('\n');
    for (const c of seen) expect(flat, c.title).toContain(c.title);
    expect(flat).not.toContain('Entwurf-Angebot');
    expect(lines).toContain('Kochen: 3 von 8 frei');
    expect(lines).toContain('Robotik-Labor: 0 von 8 frei');
    // Grouped by subject (a subject with its colour first, without a subject last) and sorted by title.
    // The card says "ohne Fach", the catalogue "Ohne Fach".
    const none = 'Ohne Fach';
    const subjectOf = (c: { subject: string }) => (c.subject === 'ohne Fach' ? none : c.subject);
    const subjects = [...new Set(seen.map(subjectOf))].sort((a, b) =>
      a === none ? 1 : b === none ? -1 : fold(a) < fold(b) ? -1 : 1,
    );
    // A subject that is also the title of an offering (Theater) is set twice; the headings are the first lines of each name.
    expect([...new Set(lines.filter((l) => subjects.includes(l)))]).toEqual(subjects);
    for (const subject of subjects) {
      const titles = seen
        .filter((c) => subjectOf(c) === subject)
        .map((c) => c.title)
        .sort((a, b) => (fold(a) < fold(b) ? -1 : 1));
      const at = titles.map((t) => lines.findIndex((l) => l === t || l.startsWith(`${t}: `)));
      expect(at, subject).toEqual([...at].sort((a, b) => a - b));
      expect(at.every((i) => i >= 0)).toBe(true);
    }

    // Nora's own week plan from *Meine Woche*, the other place of the action.
    await page.goto('/');
    await expect(page.getByTestId('week.grid')).toBeVisible();
    await shot('UJ-15.S34', 'MyWeek', page);
    const week = pdfLines(await bytesOf(await downloadOf(page, () => page.getByTestId('week.pdf').click())));
    expect(week).toContain('Epochenplan Norah Keller');

    // Mirjam looks at Leo: the same catalogue without Nora's personal offering.
    const mirjam = await newPage();
    await signIn(mirjam, server, mail, seed.people.mirjam.email);
    await mirjam.getByTestId('week.child').filter({ hasText: 'Leo' }).click();
    await mirjam.getByTestId('shell.nav.plan').click();
    await mirjam.getByTestId('plan.nav.search').click();
    await mirjam.getByTestId('browse.chip.free').click();
    await expect(mirjam.getByTestId('browse.card')).toHaveCount(23);
    const leos = await cards(mirjam);
    expect(leos.map((c) => c.title)).not.toContain('Lesebegleitung');
    expect(leos).toHaveLength(seen.length - 1);
    await shot('UJ-15.S34', 'Browse', mirjam);
    const mine = pdfLines(await bytesOf(await downloadOf(mirjam, () => mirjam.getByTestId('browse.pdf').click())));
    expect(mine).toContain('Kochen: 3 von 8 frei');
    expect(mine.join('\n')).not.toContain('Lesebegleitung');
    for (const c of leos) expect(mine.join('\n'), c.title).toContain(c.title);
  });

  test('own time: Holzwerkstatt III with Do 13:45–15:15 and Lauftreff with Do 16:00–16:45 are marked eigene Zeit, Schulgarten shows the time of its window @UJ-15.E23', async ({
    server,
    mail,
    page,
    newPage,
    shot,
  }) => {
    await server.clock.set('2026-12-01T09:00:00+01:00');
    await server.quiesce();
    const office = await newPage();
    await useSession(office, 'karin');
    const admin = await rawRpc(office.request, server.url);
    try {
      // The Epoch 3 window is open on the journey's day.
      const epochId = await moveWindow(admin, 3, '2026-11-30', '2026-12-11');
      await createModule(admin, 'Schulgarten', '', ModuleKind.MODULE_KIND_GUIDED, 10);
      await offer(admin, await moduleId(admin, 'Schulgarten'), 'Simon Hunziker', {
        epochId,
        weekday: 4,
        firstWindow: 4,
        lastWindow: 4,
      });
      await offer(admin, await moduleId(admin, 'Holzwerkstatt III'), 'Lukas Meier', {
        epochId,
        weekday: 4,
        ownStart: '13:45',
        ownEnd: '15:15',
      });
      await createModule(admin, 'Lauftreff', '', ModuleKind.MODULE_KIND_GUIDED, 5);
      await offer(admin, await moduleId(admin, 'Lauftreff'), 'Lukas Meier', {
        epochId,
        weekday: 4,
        ownStart: '16:00',
        ownEnd: '16:45',
      });
    } finally {
      admin.close();
    }
    await noraAccepts(office, page, server, mail);
    await page.goto('/plan/search');
    await expect(page.getByTestId('browse.count')).toBeVisible();
    await page.getByTestId('browse.chip.free').click();
    await shot('UJ-15.E23', 'Browse', page);
    const file = await bytesOf(await downloadOf(page, () => page.getByTestId('browse.pdf').click()));
    const lines = pdfLines(file);
    const [first, last] = [seed.epochs[2]!.firstDay, seed.epochs[2]!.lastDay].map((d) => d.split('-').reverse());
    expect(lines).toContain(`Epoche 3 · ${first![0]}.${first![1]}.–${last!.join('.')}`);
    expect(lines).toContain('Treffpunkt · 2 WS · Do 13:45–15:15 · eigene Zeit · Lukas Meier');
    expect(lines).toContain('Treffpunkt · 0,5 WS · Do 16:00–16:45 · eigene Zeit · Lukas Meier');
    expect(lines.some((l) => l.startsWith('Treffpunkt · 1 WS · Do 13:30–14:30 · Simon Hunziker'))).toBe(true);
    expect(lines.filter((l) => l.includes('eigene Zeit'))).toHaveLength(2);
    expect(lines.filter((l) => l.includes('…'))).toEqual([]);
  });
});
