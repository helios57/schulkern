import type { Page } from '@playwright/test';
import { GrpcError, GrpcStatus } from 'nggorpc';
import { firstValueFrom } from 'rxjs';
import { DaySheetServiceDefinition } from '../../../frontend/src/gen/schulkern/epochs/v1/daysheet';
import { ModuleKind } from '../../../frontend/src/gen/schulkern/epochs/v1/modules';
import { expect, test } from '../../fixtures';
import {
  FIXED_GREY,
  NOT_THERE_GREY,
  cellOf,
  columnOf,
  day,
  dayWorld,
  fillsIn,
  find,
  mark,
  names,
  setMarks,
  sheetPages,
  tint,
  windowIds,
} from '../../fixtures/daysheet';
import { ELIN, TIM } from '../../fixtures/decide';
import { bytesOf, downloadOf, trialIn } from '../../fixtures/exports';
import { setUpSites } from '../../fixtures/grids';
import { signIn, signInByLink, simonEmail, useSession } from '../../fixtures/login';
import { openEntry } from '../../fixtures/nav';
import { enrolAll, noraAccepts } from '../../fixtures/planner';
import { rawRpc } from '../../fixtures/rpc';
import { seed } from '../../fixtures/seed';
import { staffPlans } from '../../fixtures/staff-plan';
import { enrolFor, studentIds } from '../../fixtures/week';
import { noticeCount } from '../../fixtures/weekplans';
import { createModule, moduleId, moveWindow, offer, setRules } from '../../fixtures/warnings';

// UJ-17.S64, S65, E32, E33, E34: *Tagblatt* of the office and the teachers (slice 2E.6, feature epochs, boards DaySheet and
// DaySheetPdf): the marks *nicht da* per student, day and time window, and the day sheet as a server PDF, A4 portrait. What the
// PDF sets is read from its pages column by column, as a reader of the printed sheet would see it.

const service = DaySheetServiceDefinition;

const row = (page: Page, name: string) => page.getByTestId('ds.row').filter({ hasText: name });

/** Opens *Tagblatt* and chooses the epoch and the date. */
async function choose(page: Page, epoch: string, date: string): Promise<void> {
  await page.goto('/modules/daysheet');
  await expect(page.getByTestId('ds.title')).toHaveText('Tagblatt');
  await page.getByTestId('ds.epoch').selectOption({ label: epoch });
  await page.getByTestId('ds.date').fill(date);
}

/** Shows the students of the n-th window (from 0). */
async function showWindow(page: Page, n: number): Promise<void> {
  await page.getByTestId('ds.window').nth(n).click();
  await expect(page.getByTestId('ds.window').nth(n)).toHaveAttribute('aria-pressed', 'true');
}

/** Switches *nicht da* of a student in the window shown on or off. */
async function flip(page: Page, name: string, on: boolean): Promise<void> {
  await row(page, name).getByTestId('ds.switch').click();
  if (on) await expect(row(page, name).getByTestId('ds.toggle')).toBeChecked();
  else await expect(row(page, name).getByTestId('ds.toggle')).not.toBeChecked();
}

/** The status code and message of a raw call that was refused (code 0 for success). */
async function refusal(call: Promise<unknown>): Promise<{ code: number; message: string }> {
  try {
    await call;
  } catch (error) {
    if (error instanceof GrpcError) return { code: error.code, message: error.message };
    throw error;
  }
  return { code: 0, message: '' };
}

/** The staff plan of UJ-17.S220 and E224, by the weekday (issue 561). */
const PLACES = [
  { name: 'Lukas Meier', weekday: 1, site: 'Lernwil', level: 'Orientierungsschule' },
  { name: 'Lukas Meier', weekday: 3, site: 'Spielhausen', level: 'Primarschule' },
  { name: 'Simon Hunziker', weekday: 2, site: 'Lernwil', level: 'Orientierungsschule' },
];

test.describe('UJ-17 Tagblatt', () => {
  test('nicht da: the secretary, the school admin and a teacher mark on Mon 02.11.2026; five marks with who and when, "5 nicht da" live on every screen, Elins removed mark is gone, nobody is told @UJ-17.S64 @phone', async ({
    server,
    page,
    mail,
    newPage,
    shot,
  }) => {
    await dayWorld(server, page);
    const [andrea, lukas, nora, mirjam] = await Promise.all([newPage(), newPage(), newPage(), newPage()]);
    await Promise.all([useSession(andrea, 'andrea'), useSession(lukas, 'lukas')]);
    await noraAccepts(page, nora, server, mail);
    await signIn(mirjam, server, mail, seed.people.mirjam.email);
    const told = [await noticeCount(nora, server), await noticeCount(mirjam, server)];
    const mails = [(await mail.to(seed.people.nora.email)).length, (await mail.to(seed.people.mirjam.email)).length];

    // UP-12 opens Tagblatt, chooses Epoch 2 and the date: five windows, the 55 students, no mark yet, no field for a reason.
    await andrea.goto('/');
    await openEntry(andrea, 'daysheet');
    await expect(andrea.getByTestId('ds.title')).toHaveText('Tagblatt');
    await andrea.getByTestId('ds.epoch').selectOption({ label: 'Epoche 2' });
    await andrea.getByTestId('ds.date').fill('2026-11-02');
    await expect(andrea.getByTestId('ds.window')).toHaveCount(5);
    await expect(andrea.getByTestId('ds.window').first()).toHaveText('W1 08:30–09:30');
    await expect(andrea.getByTestId('ds.row')).toHaveCount(55);
    await expect(andrea.getByTestId('ds.count')).toHaveText('0 nicht da');
    await expect(andrea.getByTestId('ds.marks.none')).toBeVisible();
    await expect(andrea.getByTestId('ds.list').locator('textarea, input[type="text"]')).toHaveCount(0);
    expect((await row(andrea, 'Lara Wenger').getByTestId('ds.switch').boundingBox())!.height).toBeGreaterThanOrEqual(
      44,
    );
    await shot('UJ-17.S64', 'DaySheet', andrea);

    // UP-09 and UP-04 have the same day open, so every change reaches them live.
    await choose(page, 'Epoche 2', '2026-11-02');
    await choose(lukas, 'Epoche 2', '2026-11-02');
    await expect(lukas.getByTestId('ds.readonly')).toBeVisible();

    // UP-12 marks Lara in W1 and W2.
    await flip(andrea, 'Lara Wenger', true);
    await showWindow(andrea, 1);
    await flip(andrea, 'Lara Wenger', true);
    await expect(andrea.getByTestId('ds.count')).toHaveText('2 nicht da');
    await expect(page.getByTestId('ds.count')).toHaveText('2 nicht da');
    await expect(lukas.getByTestId('ds.count')).toHaveText('2 nicht da');

    // UP-09 marks Ben in W4, and by mistake Elin in W3, which she removes again.
    await showWindow(page, 3);
    await flip(page, 'Ben Kaufmann', true);
    await showWindow(page, 2);
    await flip(page, 'Elin Bucher', true);
    await expect(page.getByTestId('ds.count')).toHaveText('4 nicht da');
    await expect(andrea.getByTestId('ds.count')).toHaveText('4 nicht da');
    await flip(page, 'Elin Bucher', false);
    await expect(page.getByTestId('ds.count')).toHaveText('3 nicht da');
    await expect(andrea.getByTestId('ds.count')).toHaveText('3 nicht da');
    await expect(andrea.getByTestId('ds.mark').filter({ hasText: 'Elin Bucher' })).toHaveCount(0);

    // UP-04 marks his coachee Tim and Noah, a participant of his Mathematik: Prozentrechnen, in W4; the children of another level are read-only for him.
    await showWindow(lukas, 3);
    await expect(row(lukas, 'Ben Aeschlimann').getByTestId('ds.toggle')).toBeDisabled();
    await expect(row(lukas, 'Noah Stucki').getByTestId('ds.row.cell')).toHaveText('Mathematik: Prozentrechnen');
    await flip(lukas, 'Tim Aebi', true);
    await flip(lukas, 'Noah Stucki', true);
    for (const p of [andrea, page, lukas]) await expect(p.getByTestId('ds.count')).toHaveText('5 nicht da');

    // Five marks remain, each with who and when, by window, class and name; Elin's is gone.
    const lines = andrea.getByTestId('ds.mark');
    await expect(lines).toHaveCount(5);
    const expected: [string, string][] = [
      ['Lara Wenger · W1', 'Andrea Brunner'],
      ['Lara Wenger · W2', 'Andrea Brunner'],
      ['Ben Kaufmann · W4', 'Karin Tobler'],
      ['Tim Aebi · W4', 'Lukas Meier'],
      ['Noah Stucki · W4', 'Lukas Meier'],
    ];
    for (const [i, [what, who]] of expected.entries())
      await expect(lines.nth(i)).toHaveText(new RegExp(`^${what} · ${who} · 02\\.11\\.2026, \\d\\d:\\d\\d$`));
    await shot('UJ-17.S64', 'DaySheet', andrea);
    await shot('UJ-17.S64', 'DaySheet', lukas);

    // Nobody is told: no new mail and no new notice for Nora or her mother, who see nothing of the marks.
    await server.quiesce();
    expect([await noticeCount(nora, server), await noticeCount(mirjam, server)]).toEqual(told);
    expect([(await mail.to(seed.people.nora.email)).length, (await mail.to(seed.people.mirjam.email)).length]).toEqual(
      mails,
    );
  });

  test('Eigener Standort und Stufe: a teacher marks children neither taught nor coached, takes a mark of the office away, and two teachers mark the same child at once: one mark, live, nobody told @UJ-17.S220 @phone', async ({
    server,
    page,
    mail,
    newPage,
    shot,
  }) => {
    const w = await dayWorld(server, page);
    const date = '2026-11-02';
    const admin = await rawRpc(page.request, server.url);
    try {
      await setUpSites(admin);
      await staffPlans(admin, day(date), PLACES);
    } finally {
      admin.close();
    }
    const [andrea, lukas, simon] = await Promise.all([newPage(), newPage(), newPage()]);
    await Promise.all([useSession(andrea, 'andrea'), useSession(lukas, 'lukas')]);
    await signIn(simon, server, mail, simonEmail());
    const told = await noticeCount(simon, server);
    const office = await rawRpc(andrea.request, server.url);
    let third: string;
    try {
      const windows = await windowIds(office, date);
      third = windows.get(3)!;
      await mark(office, w.ids.get('Anna Nussbaum')!, date, windows.get(1)!);
    } finally {
      office.close();
    }
    await choose(andrea, 'Epoche 2', date);
    await choose(lukas, 'Epoche 2', date);
    for (const p of [andrea, lukas]) await expect(p.getByTestId('ds.count')).toHaveText('1 nicht da');
    await expect(lukas.getByTestId('ds.readonly')).toContainText('die Kinder deines Standorts und deiner Stufe');

    // By the staff plan UP-04 works in Spielhausen and in Lernwil: he takes the office's mark away and marks two children of his places.
    await expect(row(lukas, 'Anna Nussbaum').getByTestId('ds.toggle')).toBeChecked();
    await flip(lukas, 'Anna Nussbaum', false);
    await expect(andrea.getByTestId('ds.count')).toHaveText('0 nicht da');
    await flip(lukas, 'Rafael Oberli', true);
    await flip(lukas, 'Sara Ramadani', true);
    await expect(andrea.getByTestId('ds.count')).toHaveText('2 nicht da');

    // Two teachers mark Tim in W3 at the same moment: both calls are answered, and one mark stands.
    const [l, s] = await Promise.all([rawRpc(lukas.request, server.url), rawRpc(simon.request, server.url)]);
    try {
      const tim = w.ids.get('Tim Aebi')!;
      await Promise.all([mark(l, tim, date, third), mark(s, tim, date, third)]);
    } finally {
      l.close();
      s.close();
    }
    for (const p of [andrea, lukas]) await expect(p.getByTestId('ds.count')).toHaveText('3 nicht da');
    const lines = andrea.getByTestId('ds.mark');
    await expect(lines.filter({ hasText: 'Lukas Meier' }).filter({ hasText: 'Rafael Oberli · W1' })).toHaveCount(1);
    await expect(lines.filter({ hasText: 'Lukas Meier' }).filter({ hasText: 'Sara Ramadani · W1' })).toHaveCount(1);
    await expect(lines.filter({ hasText: 'Tim Aebi · W3' })).toHaveCount(1);
    await shot('UJ-17.S220', 'DaySheet', lukas);
    await server.quiesce();
    expect(await noticeCount(simon, server)).toBe(told);
  });

  test('Standort und Stufe gehören zusammen: the switch shows the mark of a child of the own site in another level and cannot be set, and the calls are refused @UJ-17.E224', async ({
    server,
    page,
    mail,
    newPage,
    shot,
  }) => {
    const w = await dayWorld(server, page);
    const date = '2026-11-02';
    const [lukas, simon] = await Promise.all([newPage(), newPage()]);
    await useSession(lukas, 'lukas');
    await signIn(simon, server, mail, simonEmail());
    const [ben, leo] = [w.ids.get('Ben Kaufmann')!, w.ids.get('Leo Keller')!];
    const admin = await rawRpc(page.request, server.url);
    try {
      await setUpSites(admin);
      await staffPlans(admin, day(date), PLACES);
      const fourth = (await windowIds(admin, date)).get(4)!;
      await mark(admin, ben, date, fourth);

      await choose(lukas, 'Epoche 2', date);
      await showWindow(lukas, 3);
      await expect(row(lukas, 'Ben Kaufmann').getByTestId('ds.toggle')).toBeChecked();
      await expect(row(lukas, 'Ben Kaufmann').getByTestId('ds.toggle')).toBeDisabled();
      await expect(row(lukas, 'Leo Keller').getByTestId('ds.toggle')).toBeEnabled();
      await shot('UJ-17.E224', 'DaySheet', lukas);

      const refused = { code: GrpcStatus.PERMISSION_DENIED, message: 'student' };
      for (const [person, student] of [
        [lukas, ben],
        [simon, leo],
      ] as const) {
        const rpc = await rawRpc(person.request, server.url);
        try {
          expect(await refusal(mark(rpc, student, date, fourth))).toEqual(refused);
          const clear = rpc.transport.request(service, service.methods.clearNotThere, {
            idempotencyKey: crypto.randomUUID(),
            studentId: student,
            date: day(date),
            windowId: fourth,
          });
          expect(await refusal(firstValueFrom(clear))).toEqual(refused);
        } finally {
          rpc.close();
        }
      }
      const { marks } = await firstValueFrom(
        admin.transport.request(service, service.methods.listNotThere, { date: day(date) }),
      );
      expect(marks.map((m) => [m.studentName, m.markedByName])).toEqual([['Ben Kaufmann', 'Karin Tobler']]);
    } finally {
      admin.close();
    }
  });

  test('Tagblatt als PDF: Mon 02.11.2026 on two pages with the head repeated, the teachers first, the colours and the marks in their columns, no mark without a date @UJ-17.S65', async ({
    server,
    page,
    newPage,
    shot,
  }) => {
    const w = await dayWorld(server, page);
    const [andrea, lukas] = await Promise.all([newPage(), newPage()]);
    await Promise.all([useSession(andrea, 'andrea'), useSession(lukas, 'lukas')]);
    await setMarks(server, w, { andrea, karin: page, lukas });

    await choose(andrea, 'Epoche 2', '2026-11-02');
    await expect(andrea.getByTestId('ds.count')).toHaveText('5 nicht da');
    const order = (await andrea.getByTestId('ds.row.name').allTextContents()).map((n) => n.trim());
    expect(order).toHaveLength(55);
    await shot('UJ-17.S65', 'DaySheet', andrea);

    // With the date: A4 portrait on two pages, headed Tagblatt · Montag 02.11.2026 · Epoche 2.
    const download = await downloadOf(andrea, () => andrea.getByTestId('ds.pdf').click());
    expect(download.suggestedFilename()).toBe('tagblatt-epoche-2-mo-2026-11-02.pdf');
    const file = await bytesOf(download);
    expect(file.toString('latin1')).toContain('/MediaBox [0 0 595.28 841.89]');
    const pages = sheetPages(file);
    expect(pages).toHaveLength(2);
    for (const [i, p] of pages.entries()) {
      const heads = p.texts.map((t) => t.text);
      for (const text of [
        'Tagblatt · Montag 02.11.2026 · Epoche 2',
        'Name',
        'W1',
        '08:30–09:30',
        'W5',
        '14:45–15:45',
        'Notizen',
        `Seite ${i + 1} von 2`,
      ])
        expect(heads, `page ${i + 1}: ${text}`).toContain(text);
      expect(names(p).length, `page ${i + 1} has rows`).toBeGreaterThan(20);
    }

    // The teachers of the Monday offerings first, by last name; then the 55 students by class and name, each once.
    const shown = pages.flatMap((p) => names(p).map((n) => n.text));
    expect(shown.slice(0, 4)).toEqual(['Ruth Ammann', 'Petra Lang', 'Lukas Meier', 'Daniel Ryser']);
    expect(shown.slice(4)).toEqual(order);
    const classes = await andrea.getByTestId('ds.row.class').allTextContents();
    expect([...new Set(classes)]).toEqual(['3./4. Klasse', '5./6. Klasse', 'Basisstufe', 'OS 7/8', 'OS 8/9']);

    // Nora's confirmed enrolments in their windows; Lara's W1 and W2 and the W4 cells of Ben, Tim and Noah read nicht da.
    const cells = (name: string) => {
      const { row: items } = find(pages, name);
      return [1, 2, 3, 4, 5].map((c) => cellOf(items, 5, c));
    };
    expect(cells('Norah Keller')).toEqual([
      'Holzwerkstatt I',
      'Geschichte: Entdeckungen',
      'Englisch A2',
      'Mathematik: Prozentrechnen',
      '',
    ]);
    expect(cells('Lara Wenger')).toEqual(['nicht da', 'nicht da', '', '', '']);
    for (const name of ['Ben Kaufmann', 'Tim Aebi', 'Noah Stucki'])
      expect(cells(name), name).toEqual(['', '', '', 'nicht da', '']);
    expect(cells('Lukas Meier')).toEqual(['Holzwerkstatt I', '', '', 'Mathematik: Prozentrechnen', '']);
    expect(cells('Ruth Ammann')).toEqual(['', '', '', 'Sport: Ballspiele', 'Sport: Ballspiele']);
    expect(cells('Elin Bucher')).toEqual(['', '', '', '', '']);

    // The colours sit in their columns: Werken orange in W1 (Nora and Lukas; Lara's is replaced), Mathematik blue in W4 (Nora and
    // Lukas; Noah's is replaced), Geschichte and Englisch neutral, nicht da grey in W1, W2 and W4.
    const count = (rgb: string, column: number) => pages.reduce((n, p) => n + fillsIn(p, 5, column, rgb).length, 0);
    expect([1, 2, 3, 4, 5].map((c) => count(tint(2), c))).toEqual([2, 0, 0, 0, 0]);
    expect([1, 2, 3, 4, 5].map((c) => count(tint(8), c))).toEqual([0, 0, 0, 2, 0]);
    expect([1, 2, 3, 4, 5].map((c) => count(NOT_THERE_GREY, c))).toEqual([1, 1, 0, 3, 0]);

    // The school admin downloads the same file.
    const karin = await bytesOf(
      await downloadOf(page, async () => {
        await choose(page, 'Epoche 2', '2026-11-02');
        await page.getByTestId('ds.pdf').click();
      }),
    );
    expect(karin.equals(file)).toBe(true);

    // Without the date: the weekday's sheet, no mark anywhere, Lara's Holzwerkstatt I back in W1.
    await andrea.getByTestId('ds.printDate.switch').click();
    await expect(andrea.getByTestId('ds.printDate')).not.toBeChecked();
    const plain = await downloadOf(andrea, () => andrea.getByTestId('ds.pdf').click());
    expect(plain.suggestedFilename()).toBe('tagblatt-epoche-2-mo.pdf');
    const without = sheetPages(await bytesOf(plain));
    expect(without).toHaveLength(2);
    const texts = without.flatMap((p) => p.texts.map((t) => t.text));
    expect(texts).toContain('Tagblatt · Montag · Epoche 2');
    expect(texts).not.toContain('nicht da');
    for (const c of [1, 2, 3, 4, 5])
      expect(without.reduce((n, p) => n + fillsIn(p, 5, c, NOT_THERE_GREY).length, 0)).toBe(0);
    const lara = find(without, 'Lara Wenger').row;
    expect([1, 2, 3, 4, 5].map((c) => cellOf(lara, 5, c))).toEqual(['Holzwerkstatt I', '', '', '', '']);
    expect(cellOf(find(without, 'Tim Aebi').row, 5, 4)).toBe('');
  });

  test('Verweigerungen: a teacher of another level who is neither teacher nor coach, a student and a guardian are refused; every teacher reads the sheet @UJ-17.E32', async ({
    server,
    page,
    mail,
    newPage,
    shot,
  }) => {
    const w = await dayWorld(server, page);
    const [andrea, lukas, simon, nora, mirjam] = await Promise.all([
      newPage(),
      newPage(),
      newPage(),
      newPage(),
      newPage(),
    ]);
    await Promise.all([useSession(andrea, 'andrea'), useSession(lukas, 'lukas')]);
    await signIn(simon, server, mail, simonEmail());
    await noraAccepts(page, nora, server, mail);
    await signIn(mirjam, server, mail, seed.people.mirjam.email);
    await setMarks(server, w, { andrea, karin: page, lukas });

    const office = await rawRpc(andrea.request, server.url);
    const date = '2026-11-02';
    const ben = w.ids.get('Ben Kaufmann')!;
    try {
      const windows = await windowIds(office, date);
      const marks = async () =>
        (await firstValueFrom(office.transport.request(service, service.methods.listNotThere, { date: day(date) })))
          .marks;
      expect(await marks()).toHaveLength(5);

      // Simon Hunziker teaches nothing Ben attends, is not his coach and has nobody in his level: PERMISSION_DENIED, nothing stored; he reads the marks.
      const s = await rawRpc(simon.request, server.url);
      try {
        expect(await refusal(mark(s, ben, date, windows.get(1)!))).toEqual({
          code: GrpcStatus.PERMISSION_DENIED,
          message: 'student',
        });
        const read = await firstValueFrom(
          s.transport.request(service, service.methods.listNotThere, { date: day(date) }),
        );
        expect(read.marks).toHaveLength(5);
      } finally {
        s.close();
      }
      expect(await marks()).toHaveLength(5);

      // UP-04 gets the sheet from the screen: every teacher reads it.
      await choose(lukas, 'Epoche 2', date);
      const got = sheetPages(await bytesOf(await downloadOf(lukas, () => lukas.getByTestId('ds.pdf').click())));
      expect(got).toHaveLength(2);
      expect(find(got, 'Lara Wenger').row.map((t) => t.text)).toContain('nicht da');
      await shot('UJ-17.E32', 'DaySheet', lukas);

      // Nora and UP-01 are refused for the sheet, the marks, the screen, the mark and its removal; nothing is stored.
      for (const person of [nora, mirjam]) {
        const rpc = await rawRpc(person.request, server.url);
        try {
          const calls: (() => Promise<unknown>)[] = [
            () =>
              firstValueFrom(
                rpc.transport.request(service, service.methods.getDaySheetPdf, {
                  epochId: '',
                  date: day(date),
                  weekday: 0,
                  gridId: '',
                }),
              ),
            () => firstValueFrom(rpc.transport.request(service, service.methods.listNotThere, { date: day(date) })),
            () =>
              firstValueFrom(
                rpc.transport.request(service, service.methods.getDaySheet, {
                  epochId: '',
                  date: day(date),
                  weekday: 0,
                  gridId: '',
                }),
              ),
            () => mark(rpc, w.ids.get('Norah Keller')!, date, windows.get(1)!),
            () =>
              firstValueFrom(
                rpc.transport.request(service, service.methods.clearNotThere, {
                  idempotencyKey: crypto.randomUUID(),
                  studentId: w.ids.get('Lara Wenger')!,
                  date: day(date),
                  windowId: windows.get(1)!,
                }),
              ),
          ];
          for (const call of calls) expect((await refusal(call())).code).toBe(GrpcStatus.PERMISSION_DENIED);
        } finally {
          rpc.close();
        }
      }
      expect(await marks()).toHaveLength(5);
    } finally {
      office.close();
    }
  });

  test('Fester Block und Datum ausserhalb: a fixed block takes no mark, a date between the epochs is in no epoch, nothing is stored @UJ-17.E33', async ({
    server,
    page,
    newPage,
    shot,
  }) => {
    const w = await dayWorld(server, page);
    const andrea = await newPage();
    await useSession(andrea, 'andrea');
    const lara = w.ids.get('Lara Wenger')!;

    // On the screen: Wed 2026-10-28 has the fixed block Coaching, which can be looked at and not marked.
    await choose(andrea, 'Epoche 2', '2026-10-28');
    await expect(andrea.getByTestId('ds.window')).toHaveCount(3);
    await andrea.getByTestId('ds.window').nth(2).click();
    await expect(andrea.getByTestId('ds.window').nth(2)).toHaveText('Coaching 11:00–11:45');
    await expect(andrea.getByTestId('ds.fixed')).toHaveText('Für einen festen Block kann nichts markiert werden.');
    await expect(andrea.getByTestId('ds.toggle')).toHaveCount(0);
    await shot('UJ-17.E33', 'DaySheet', andrea);
    // 2026-12-21 lies after Epoch 2 and before Epoch 3.
    await andrea.getByTestId('ds.date').fill('2026-12-21');
    await expect(andrea.getByTestId('ds.error')).toHaveText('Das Datum liegt in keiner Epoche.');
    await expect(andrea.getByTestId('ds.list')).toHaveCount(0);
    await shot('UJ-17.E33', 'DaySheet', andrea);

    // The calls are refused with FAILED_PRECONDITION and the codes of the texts; nothing is stored.
    const rpc = await rawRpc(andrea.request, server.url);
    try {
      const wednesday = await firstValueFrom(
        rpc.transport.request(service, service.methods.getDaySheet, {
          epochId: '',
          date: day('2026-10-28'),
          weekday: 0,
          gridId: '',
        }),
      );
      const coaching = wednesday.windows.find((x) => x.fixed)!.id;
      const monday = (await windowIds(rpc, '2026-11-02')).get(1)!;
      expect(await refusal(mark(rpc, lara, '2026-10-28', coaching))).toEqual({
        code: GrpcStatus.FAILED_PRECONDITION,
        message: 'fixed_block',
      });
      expect(await refusal(mark(rpc, lara, '2026-12-21', monday))).toEqual({
        code: GrpcStatus.FAILED_PRECONDITION,
        message: 'outside_epoch',
      });
      for (const date of ['2026-10-28', '2026-11-02']) {
        const list = await firstValueFrom(
          rpc.transport.request(service, service.methods.listNotThere, { date: day(date) }),
        );
        expect(list.marks, date).toHaveLength(0);
      }
    } finally {
      rpc.close();
    }
  });

  test('Eigene Zeit, Schnuppern, fester Block: Wed 06.01.2027 with the shaded Coaching column, Thu 07.01.2027 with Holzwerkstatt III over two windows, Zeichnen in W5 only, only confirmed enrolments @UJ-17.E34', async ({
    server,
    page,
    mail,
    newPage,
    shot,
  }) => {
    // The Epoch 3 window is open on 2026-12-01; the offerings of UJ-15's precondition 4 and the self module Vogelbeobachtung.
    await server.clock.set('2026-12-01T09:00:00+01:00');
    await server.quiesce();
    await useSession(page, 'karin');
    const [lukas, tim, elin] = await Promise.all([newPage(), newPage(), newPage()]);
    await useSession(lukas, 'lukas');
    await signInByLink(tim, server, mail, TIM.email);
    await signInByLink(elin, server, mail, ELIN.email);
    const admin = await rawRpc(page.request, server.url);
    try {
      const epochId = await moveWindow(admin, 3, '2026-11-30', '2026-12-11');
      const ids = await studentIds(admin);
      const garden = await createModule(admin, 'Schulgarten', '', ModuleKind.MODULE_KIND_GUIDED, 10);
      await createModule(admin, 'Vogelbeobachtung', '', ModuleKind.MODULE_KIND_SELF, 10);
      const gardenOffering = await offer(admin, garden, 'Simon Hunziker', {
        epochId,
        weekday: 4,
        firstWindow: 4,
        lastWindow: 4,
      });
      const wood = await offer(admin, await moduleId(admin, 'Holzwerkstatt III'), 'Lukas Meier', {
        epochId,
        weekday: 4,
        ownStart: '13:45',
        ownEnd: '15:15',
      });
      const drawing = await offer(admin, await moduleId(admin, 'Zeichnen'), 'Ruth Ammann', {
        epochId,
        weekday: 4,
        ownStart: '14:30',
        ownEnd: '15:00',
      });
      const birds = await offer(admin, await moduleId(admin, 'Vogelbeobachtung'), 'Daniel Ryser', {
        epochId,
        noFixedTime: true,
      });
      // Schulgarten has a rule that Elin (grade 9) does not meet, so her enrolment waits for a decision.
      await setRules(admin, garden, [{ grade: [1, 6] }]);
      const id = (name: string) => ids.get(name)!;
      await enrolFor(admin, id('Lara Wenger'), wood);
      await enrolFor(admin, id('Norah Keller'), drawing);
      await enrolFor(admin, id('Tim Aebi'), birds);
      // Elin enrols herself in Schulgarten, which she does not meet the rule of: her enrolment waits for a decision.
      await enrolAll(elin, server, [gardenOffering]);
      // Tim asks for a trial himself (staff cannot enrol on trial); it takes effect at once, so it is CONFIRMED.
      await trialIn(server, tim, wood);
    } finally {
      admin.close();
    }
    await server.clock.set('2027-01-04T08:00:00+01:00');
    await server.quiesce();
    const andrea = await newPage();
    await useSession(andrea, 'andrea');
    await andrea.goto('/modules/daysheet');
    await expect(andrea.getByTestId('ds.title')).toHaveText('Tagblatt');
    await andrea.getByTestId('ds.epoch').selectOption({ label: 'Epoche 3' });

    const sheet = async (date: string, file: string) => {
      await andrea.getByTestId('ds.date').fill(date);
      await expect(andrea.getByTestId('ds.window').first()).toBeVisible();
      const download = await downloadOf(andrea, () => andrea.getByTestId('ds.pdf').click());
      expect(download.suggestedFilename()).toBe(file);
      return sheetPages(await bytesOf(download));
    };

    // Wednesday: W1 and W2, the shaded Coaching column with its label, Notizen last; the fixed block holds nothing.
    const wed = await sheet('2027-01-06', 'tagblatt-epoche-3-mi-2027-01-06.pdf');
    await shot('UJ-17.E34', 'DaySheet', andrea);
    // 55 rows do not fit on one page: two pages, the head repeated, every row once.
    expect(wed).toHaveLength(2);
    for (const p of wed) {
      const head = p.texts.filter(
        (t) =>
          t.y > 755 ||
          (t.y > 735 && t.size !== 8) ||
          t.text === 'Name' ||
          ['W1', 'W2', 'Coaching', 'Notizen'].includes(t.text),
      );
      expect(head.map((t) => t.text)).toEqual(
        expect.arrayContaining([
          'Tagblatt · Mittwoch 06.01.2027 · Epoche 3',
          'Name',
          'W1',
          '08:45–09:45',
          'W2',
          '10:00–11:00',
          'Coaching',
          '11:00–11:45',
          'Notizen',
        ]),
      );
      const top = p.texts.filter(
        (t) => t.text === 'W1' || t.text === 'W2' || t.text === 'Coaching' || t.text === 'Notizen',
      );
      expect(top.map((t) => columnOf(t.x, 3))).toEqual([1, 2, 3, 4]);
      // The fixed block holds nothing and is shaded in every row; the windows are not.
      const headBottom = p.texts.find((t) => t.text === '11:00–11:45')!.y;
      expect(p.texts.filter((t) => t.y < headBottom - 1 && t.y > 40 && columnOf(t.x, 3) === 3)).toEqual([]);
      expect(fillsIn(p, 3, 3, FIXED_GREY)).toHaveLength(names(p).length);
      expect(fillsIn(p, 3, 1, FIXED_GREY).length + fillsIn(p, 3, 2, FIXED_GREY).length).toBe(0);
    }
    expect(wed.flatMap((p) => names(p))).toHaveLength(55);
    expect(wed.some((p) => p.texts.some((t) => t.text.includes('Holzwerkstatt')))).toBe(false);

    // Thursday: W1 to W5 and Notizen; the teachers of Thursday offerings first, by last name.
    const thu = await sheet('2027-01-07', 'tagblatt-epoche-3-do-2027-01-07.pdf');
    await shot('UJ-17.E34', 'DaySheet', andrea);
    const shown = thu.flatMap((p) => names(p).map((n) => n.text));
    expect(shown.slice(0, 3)).toEqual(['Ruth Ammann', 'Simon Hunziker', 'Lukas Meier']);
    expect(shown).toHaveLength(58);
    const cells = (name: string) => {
      const { row: items } = find(thu, name);
      return [1, 2, 3, 4, 5].map((c) => cellOf(items, 5, c));
    };
    const wood = 'Holzwerkstatt III 13:45–15:15';
    // Every participant of Holzwerkstatt III has the title with the real times in both W4 and W5; Tim's cell is marked Schnuppern.
    expect(cells('Lara Wenger')).toEqual(['', '', '', wood, wood]);
    expect(cells('Lukas Meier')).toEqual(['', '', '', wood, wood]);
    expect(cells('Tim Aebi')).toEqual([
      '',
      '',
      '',
      'Holzwerkstatt III Schnuppern 13:45–15:15',
      'Holzwerkstatt III Schnuppern 13:45–15:15',
    ]);
    // Every participant of Zeichnen in W5 only: 14:30–15:00 touches the end of W4.
    expect(cells('Norah Keller')).toEqual(['', '', '', '', 'Zeichnen 14:30–15:00']);
    expect(cells('Ruth Ammann')).toEqual(['', '', '', '', 'Zeichnen 14:30–15:00']);
    // Simon teaches Schulgarten in W4; Elin's Schulgarten is still pending and not shown.
    expect(cells('Simon Hunziker')).toEqual(['', '', '', 'Schulgarten', '']);
    expect(cells('Elin Bucher')).toEqual(['', '', '', '', '']);
    // Vogelbeobachtung has no fixed time and stands in no column, although Tim holds a place in it.
    expect(thu.flatMap((p) => p.texts.map((t) => t.text)).some((t) => t.includes('Vogelbeobachtung'))).toBe(false);
  });
});
