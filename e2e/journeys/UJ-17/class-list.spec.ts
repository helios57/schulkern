import type { Page } from '@playwright/test';
import { GrpcStatus } from 'nggorpc';
import { firstValueFrom, toArray } from 'rxjs';
import { ContactListServiceDefinition } from '../../../frontend/src/gen/schulkern/core/v1/lists';
import { MasterDataServiceDefinition as master } from '../../../frontend/src/gen/schulkern/core/v1/people';
import { SettingsServiceDefinition } from '../../../frontend/src/gen/schulkern/core/v1/settings';
import { expect, test } from '../../fixtures';
import { pdfText } from '../../fixtures/exports';
import { withRpc } from '../../fixtures/health';
import { acceptInvitation, invite } from '../../fixtures/invitation';
import { NORAH, PETRA, childId, download, openPhones, setUpPlaces } from '../../fixtures/lists';
import { signIn, useSession } from '../../fixtures/login';
import type { RawRpc } from '../../fixtures/rpc';
import { seed } from '../../fixtures/seed';

// UJ-17.S125 to S127, E127: the class list with the coaches (slice 9B.6; REQ-CUST-GOV-050, -052, boards ClassList, ClassListPdf, AuditTrail). The day of a former
// and of a coming year, the own sites and the order of the file: Go tests of core/lists.

const [LERNWIL, SPIELHAUSEN] = seed.grids.sites.map((s) => s.name) as [string, string];
const lists = ContactListServiceDefinition;
const LUKAS = seed.people.lukas.name;
const LEO = 'Leo Keller';
const at = (page: Page, id: string) => page.getByTestId(`lists.${id}`);
const site = (page: Page) => at(page, 'filter.site');
const level = (page: Page) => at(page, 'filter.level');
const chosen = (select: ReturnType<Page['getByTestId']>) => select.locator('option:checked');
const group = (page: Page, name: string) =>
  at(page, 'level').filter({ has: at(page, 'level.name').getByText(name, { exact: true }) });

async function openClasses(page: Page): Promise<void> {
  await openPhones(page);
  await page.getByTestId('people.tab.classList').click();
  await expect(page.getByRole('heading', { level: 1 })).toContainText('Klassenliste 20');
}

async function narrow(page: Page, siteName: string, levelName: string): Promise<void> {
  await site(page).selectOption({ label: siteName });
  await level(page).selectOption({ label: levelName });
}

/** Leo Keller gets Petra Lang as his coach, as on the office's page (UJ-17.S18). */
async function moveLeo(rpc: RawRpc): Promise<void> {
  const { coaches } = await firstValueFrom(rpc.transport.request(master, master.methods.getCoaching, { siteId: '' }));
  await firstValueFrom(
    rpc.transport.request(master, master.methods.moveCoachees, {
      idempotencyKey: crypto.randomUUID(),
      studentIds: [await childId(rpc, LEO)],
      coachUserId: coaches.find((c) => c.name === PETRA.name)!.userId,
      message: '',
      undoable: false,
    }),
  );
}

async function tryClasses(rpc: RawRpc, student: string): Promise<number[]> {
  const code = (call: Promise<unknown>) =>
    call.then(
      () => 0,
      (error: { code: number }) => error.code,
    );
  const request = { yearId: '', siteId: '', levelId: '', studentIds: [student], withCoach: true };
  return [
    await code(
      firstValueFrom(rpc.transport.request(lists, lists.methods.getClassList, { yearId: '' }).pipe(toArray())),
    ),
    await code(firstValueFrom(rpc.transport.request(lists, lists.methods.exportClassListPdf, request).pipe(toArray()))),
  ];
}

test.describe('UJ-17 the class list', () => {
  test('a level at a site, the whole school, the coachees of a coach @UJ-17.S125 @phone', async ({
    page,
    newPage,
    server,
    mail,
    shot,
  }) => {
    const admin = await newPage();
    await useSession(admin, 'karin');
    await setUpPlaces(admin, server);
    await signIn(page, server, mail, PETRA.email);
    await openClasses(page);
    await expect(page.getByRole('heading', { level: 1 })).toHaveText('Spiel-Schule – Klassenliste 2026/27');
    await expect(page.getByTestId('shell.nav.lists')).toHaveAttribute('aria-current', 'page');
    await narrow(page, LERNWIL, 'Oberstufe');
    await expect(at(page, 'level.name')).toHaveText(['Oberstufe']);
    await expect(at(page, 'class.name')).toHaveText(['OS 7/8', 'OS 8/9']);
    await expect(at(page, 'class.count')).toHaveText(['14 Kinder', '13 Kinder']);
    await expect(at(page, 'class.site')).toHaveCount(0);
    await expect(at(page, 'level.count')).toHaveText(['Oberstufe: 27 Kinder']);
    await expect(at(page, 'classes.total')).toHaveText('Total: 27 Kinder');
    const lara = at(page, 'pupil').filter({ hasText: 'Wenger' });
    await expect(lara.locator('td')).toHaveText(['Wenger', 'Lara', /\S/]);
    await shot('UJ-17.S125', 'ClassList');

    await narrow(page, 'Alle Standorte', 'Alle Stufen');
    await expect(at(page, 'classes.total')).toHaveText('Total: 55 Kinder');
    await expect(at(page, 'level.name')).toHaveText(['Kindergarten', 'Unterstufe', 'Mittelstufe', 'Oberstufe']);
    for (const [name, n] of [
      ['Kindergarten', 4],
      ['Unterstufe', 6],
    ] as const) {
      await expect(group(page, name).getByTestId('lists.class.name')).toHaveText(['Basisstufe']);
      await expect(group(page, name).getByTestId('lists.class.site')).toHaveText([SPIELHAUSEN]);
      await expect(group(page, name).getByTestId('lists.class.count')).toHaveText([`${n} Kinder`]);
    }

    // The coachees of Lukas, in their classes; every number counts only them.
    const search = at(page, 'classes.search');
    await at(page, 'classes.column').selectOption({ label: 'Coach' });
    await search.fill('lukas meier');
    await expect(at(page, 'classes.count')).toHaveText('10 von 55 Kindern');
    await expect(at(page, 'pupil.coach')).toHaveText(Array(10).fill(LUKAS));
    await expect(at(page, 'classes.total')).toHaveText('Total: 10 Kinder');
    const counts = await at(page, 'class.count').allInnerTexts();
    expect(counts.reduce((n, text) => n + Number.parseInt(text), 0)).toBe(10);
    await shot('UJ-17.S125', 'ClassList');
    await search.fill('');
    await expect(at(page, 'classes.count')).toHaveText('55 Kinder');

    // The office moves Leo to another coach: the open list shows it by itself.
    await withRpc(admin, server, (rpc) => moveLeo(rpc));
    const leo = at(page, 'pupil').filter({ hasText: 'Keller' }).filter({ hasText: 'Leo' });
    await expect(leo.getByTestId('lists.pupil.coach')).toHaveText(PETRA.name);

    // Another order within the classes, which stay where they are.
    const classes = await at(page, 'class.name').allInnerTexts();
    const first = () => at(page, 'class').last().getByTestId('lists.pupil.firstName');
    const before = await first().allInnerTexts();
    const by = new Intl.Collator('de-CH');
    await at(page, 'classes.sort').selectOption({ label: 'Vorname' });
    await expect(first()).toHaveText([...before].sort(by.compare));
    await expect(at(page, 'class.name')).toHaveText(classes);
  });

  test('on paper without the coach, unless somebody asks for him @UJ-17.S126', async ({
    page,
    newPage,
    server,
    mail,
    shot,
  }) => {
    const admin = await newPage();
    await useSession(admin, 'karin');
    await setUpPlaces(admin, server);
    await signIn(page, server, mail, PETRA.email);
    await openClasses(page);
    await narrow(page, LERNWIL, 'Oberstufe');
    await expect(at(page, 'classes.total')).toHaveText('Total: 27 Kinder');

    const file = await download(page, 'lists.classes.pdf');
    expect(file.name).toBe('klassenliste-2026-27.pdf');
    const text = pdfText(file.data);
    for (const part of [
      // The dash as the font of the PDF encodes it.
      'Spiel-Schule  Klassenliste 2026/27',
      'Stand: 11.01.2027 · Lernwil · Oberstufe · 27 Kinder',
      'OS 7/8',
      '14 Kinder',
      'Wenger',
      'Oberstufe: 27 Kinder',
      'Total: 27 Kinder',
      'Seite 1 von 1',
    ])
      expect(text).toContain(part);
    expect(text).not.toContain('Coach');
    const coach = at(page, 'pupil.coach').first();
    await expect(coach).toBeVisible();
    await page.emulateMedia({ media: 'print' });
    await expect(coach).toBeHidden();
    await expect(at(page, 'pupil.lastName').first()).toBeVisible();
    await expect(at(page, 'printed')).toHaveText('Stand: 11.01.2027 · Lernwil · Oberstufe · 27 Kinder');
    await expect(at(page, 'printed')).toBeVisible();

    await page.emulateMedia({ media: null });
    await at(page, 'classes.withCoach').check();
    await shot('UJ-17.S126', 'ClassList');
    expect(pdfText((await download(page, 'lists.classes.pdf')).data)).toContain('Coach');
    await page.emulateMedia({ media: 'print' });
    await expect(coach).toBeVisible();

    await admin.goto('/audit');
    const trail = admin.getByTestId('audit.row').filter({ hasText: PETRA.name });
    await expect(trail).toHaveCount(2);
    const what = 'Klassenliste als PDF: Lernwil · Oberstufe · 2026/27 · 27 Kinder';
    await expect(trail.nth(1).getByTestId('audit.change')).toHaveText(what);
    await expect(trail.nth(0).getByTestId('audit.change')).toHaveText(`${what} · mit Coach`);
    await shot('UJ-17.S126', 'AuditTrail', admin);
  });

  test('a former school year shows its last day @UJ-17.S127 @phone', async ({ page, newPage, server, mail, shot }) => {
    const admin = await newPage();
    await useSession(admin, 'karin');
    await setUpPlaces(admin, server);
    await withRpc(admin, server, async (rpc) => {
      await moveLeo(rpc);
      // The running year gets a week longer, and the next one is created.
      const settings = SettingsServiceDefinition;
      const day = (year: number, month: number, d: number) => ({ year, month, day: d });
      for (const next of [false, true]) {
        const now = await firstValueFrom(rpc.transport.request(settings, settings.methods.getSchoolSettings, {}));
        const { calendar, version } = now.settings!;
        await firstValueFrom(
          rpc.transport.request(settings, settings.methods.saveSchoolSettings, {
            idempotencyKey: crypto.randomUUID(),
            expectedVersion: version,
            section: {
              $case: 'calendar',
              calendar: next
                ? { yearId: '', firstDay: day(2027, 8, 16), lastDay: day(2028, 7, 7), holidays: [], released: false }
                : {
                    yearId: calendar!.yearId,
                    firstDay: calendar!.firstDay,
                    lastDay: day(2027, 7, 9),
                    holidays: calendar!.holidays,
                    released: true,
                  },
            },
          }),
        );
      }
    });
    await server.releaseYear();
    await server.clock.set('2027-09-06T08:00:00+02:00');
    await server.quiesce();
    await signIn(page, server, mail, PETRA.email);
    await openClasses(page);
    const title = page.getByRole('heading', { level: 1 });
    await expect(title).toHaveText('Spiel-Schule – Klassenliste 2027/28');
    await expect(at(page, 'classes.none')).toHaveText('Für 2027/28 sind noch keine Klassen erfasst.');
    await expect(at(page, 'classes.pdf')).toBeDisabled();

    await at(page, 'classes.year').selectOption({ label: '2026/27' });
    await expect(title).toHaveText('Spiel-Schule – Klassenliste 2026/27');
    // Until she chooses, the filter follows from her class; she keeps it while the new year has no classes.
    await expect(chosen(site(page))).toHaveText(LERNWIL);
    await expect(chosen(level(page))).toHaveText('Oberstufe');
    await expect(at(page, 'classes.total')).toHaveText('Total: 27 Kinder');
    await narrow(page, 'Alle Standorte', 'Alle Stufen');
    await expect(at(page, 'classes.total')).toHaveText('Total: 55 Kinder');
    await narrow(page, SPIELHAUSEN, 'Mittelstufe');
    await expect(at(page, 'class.name')).toHaveText(['3./4. Klasse']);
    const leo = at(page, 'pupil').filter({ hasText: 'Keller' }).filter({ hasText: 'Leo' });
    await expect(leo.locator('td')).toHaveText(['Keller', 'Leo', PETRA.name]);
    await shot('UJ-17.S127', 'ClassList');

    await page.reload();
    await expect(title).toHaveText('Spiel-Schule – Klassenliste 2027/28');
    await at(page, 'classes.year').selectOption({ label: '2026/27' });
    await expect(chosen(site(page))).toHaveText(SPIELHAUSEN);
    await expect(chosen(level(page))).toHaveText('Mittelstufe');
  });

  test('nobody else has it, and a search that finds nobody @UJ-17.E127', async ({
    page,
    newPage,
    server,
    mail,
    shot,
  }) => {
    const admin = await newPage();
    await useSession(admin, 'karin');
    const { mirjam, nora, elena, beat, claudia, thomas, marc } = seed.people;
    const leo = await withRpc(admin, server, async (rpc) => {
      await invite(rpc, [await childId(rpc, NORAH.name)]);
      return childId(rpc, LEO);
    });
    for (const person of [mirjam, nora, elena, beat, claudia, thomas, marc]) {
      const who = await newPage();
      if (person === nora) await acceptInvitation(who, server, mail, nora.email);
      else await signIn(who, server, mail, person.email);
      const codes = await withRpc(who, server, (rpc) => tryClasses(rpc, leo));
      expect(codes, person.name).toEqual([GrpcStatus.PERMISSION_DENIED, GrpcStatus.PERMISSION_DENIED]);
    }
    await signIn(page, server, mail, PETRA.email);
    await openClasses(page);
    await at(page, 'classes.search').fill('zzz');
    await expect(page.getByTestId('search.none')).toContainText('Niemand gefunden.');
    await expect(at(page, 'class')).toHaveCount(0);
    await expect(at(page, 'classes.total')).toHaveCount(0);
    await expect(at(page, 'classes.pdf')).toBeDisabled();
    await shot('UJ-17.E127', 'ClassList');
    await page.getByTestId('search.clear').click();
    await expect(at(page, 'pupil').first()).toBeVisible();
    await expect(at(page, 'classes.search')).toBeFocused();
  });
});
