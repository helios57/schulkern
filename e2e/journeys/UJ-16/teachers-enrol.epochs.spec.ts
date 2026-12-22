import type { Page } from '@playwright/test';
import { GrpcStatus } from 'nggorpc';
import { firstValueFrom } from 'rxjs';
import { ModuleKind } from '../../../frontend/src/gen/schulkern/epochs/v1/modules';
import { EnrolmentAdminServiceDefinition } from '../../../frontend/src/gen/schulkern/epochs/v1/enrolments';
import { expect, test } from '../../fixtures';
import { chooseEpoch } from '../../fixtures/module-list';
import { guardian, offerAll, studentAccepts } from '../../fixtures/behalf';
import { NORA } from '../../fixtures/coach';
import { card, noticeTexts } from '../../fixtures/decide';
import { signIn, signInByLink, useSession } from '../../fixtures/login';
import { outcome } from '../../fixtures/requests';
import { rawRpc } from '../../fixtures/rpc';
import { seed } from '../../fixtures/seed';
import { createModule, epochOf, moduleId, offer } from '../../fixtures/warnings';
import { enrolFor, studentIds } from '../../fixtures/week';

// UJ-16.S36, S37, E30: a class teacher and the teacher of an offering enrol several students (slice 2D.20, feature epochs,
// boards Modules and TeacherModule; REQ-CUST-ACAD-027, ADR-23). Lukas Meier (UP-04) is the class teacher of *3./4. Klasse*
// (nine students; he coaches Leo and Mael, Ruth Ammann the other seven), Ruth Ammann teaches *Zeichnen* (Wed W1) and *Töpfern*
// (Tue W4); Anna Nussbaum and Leo hold *Singen* (Miriam Hofer, Wed W1).

const DAY = '2026-10-06T10:00:00+02:00';
const AFTER_WINDOW = '2026-10-12T10:00:00+02:00';
const staff = (name: string) => seed.roster.staff.find((s) => s.name === name)!;
const CLASS = seed.roster.students.filter((s) => s.class === '3./4. Klasse');
const admin = EnrolmentAdminServiceDefinition;

type Panel = 'severalStudents' | 'severalClass';
const row = (page: Page, panel: Panel, name: string) =>
  page
    .getByTestId(`${panel}.row`)
    .filter({ has: page.getByTestId(`${panel}.row.name`).getByText(name, { exact: true }) });
const warnings = (page: Page, panel: Panel, name: string) => row(page, panel, name).getByTestId(`${panel}.row.warning`);

/** `EnrolStudents` through a raw client of the page's person: OK, or "<code>:<message>". */
const enrolStudents = async (page: Page, server: { url: string }, offeringId: string, ids: string[]) => {
  const rpc = await rawRpc(page.request, server.url);
  try {
    return await outcome(
      firstValueFrom(
        rpc.transport.request(admin, admin.methods.enrolStudents, {
          idempotencyKey: crypto.randomUUID(),
          offeringId,
          studentIds: ids,
          overrideReason: 'ich möchte',
          preview: false,
        }),
      ),
    );
  } finally {
    rpc.close();
  }
};

/** From *Alle Module der Schule* to the participants of a colleague's offering. */
async function openParticipants(page: Page, title: string): Promise<void> {
  await page.goto('/modules');
  await page.getByTestId('modules.view.all').click();
  await chooseEpoch(page, 2);
  const module = page
    .getByTestId('modules.row')
    .filter({ has: page.getByTestId('modules.row.title').getByText(title, { exact: true }) });
  await expect(module.getByTestId('modules.row.edit')).toHaveCount(0);
  await module.getByTestId('modules.row.people').click();
  await expect(page.getByTestId('tm.title')).toHaveText(title);
}

/** *Geografie: Alpen* (Petra Lang, Fri W2, maximum 2, released) on the open window of Epoch 2. */
async function limitedOffering(
  page: Page,
  server: { url: string },
): Promise<{ offering: string; ids: Map<string, string> }> {
  const rpc = await rawRpc(page.request, server.url);
  try {
    const epoch = (await epochOf(rpc, 2)).id;
    const offering = await offer(rpc, await moduleId(rpc, 'Geografie: Alpen'), 'Petra Lang', {
      epochId: epoch,
      weekday: 5,
      firstWindow: 2,
      lastWindow: 2,
      maxParticipants: 2,
    });
    return { offering, ids: await studentIds(rpc) };
  } finally {
    rpc.close();
  }
}

/** Opens *Schülerinnen und Schüler hinzufügen* of the offering and ticks the students by name. */
async function tick(page: Page, names: string[]): Promise<void> {
  await page.getByTestId('severalStudents.open').click();
  for (const name of names) {
    await page.getByTestId('severalStudents.search').fill(name.split(' ')[1]!);
    await row(page, 'severalStudents', name).getByTestId('severalStudents.row.check').check();
  }
  await page.getByTestId('severalStudents.search').fill('');
}

test.describe('UJ-16 teachers enrol several students', () => {
  test('Lukas Meier enrols the whole class 3./4. Klasse in Zeichnen: seven confirmed, Leo with the exception, Anna waits for Ruth Ammann @UJ-16.S36 @phone', async ({
    page,
    server,
    mail,
    newPage,
    shot,
  }) => {
    await server.clock.set(DAY);
    await server.quiesce();
    await useSession(page, 'karin');
    const [lukas, ruth, esther, mirjam] = await Promise.all([newPage(), newPage(), newPage(), newPage()]);
    // The families of Anna (waits) and Leo (confirmed) are signed in first: the setup below sends them nothing.
    await Promise.all([
      useSession(lukas, 'lukas'),
      signIn(ruth, server, mail, staff('Ruth Ammann').email),
      signInByLink(esther, server, mail, guardian('Esther Nussbaum').email),
      signInByLink(mirjam, server, mail, guardian('Mirjam Keller').email),
    ]);
    const rpc = await rawRpc(page.request, server.url);
    let zeichnenId: string;
    try {
      const made = await offerAll(rpc, [
        { title: 'Zeichnen', teacher: 'Ruth Ammann', weekday: 3, window: 1, tenths: 10, subject: 'Gestalten' },
        { title: 'Singen', teacher: 'Miriam Hofer', weekday: 3, window: 1, tenths: 10 },
      ]);
      zeichnenId = made['Zeichnen']!;
      const ids = await studentIds(rpc);
      for (const name of ['Anna Nussbaum', 'Leo Keller']) await enrolFor(rpc, ids.get(name)!, made['Singen']!);
    } finally {
      rpc.close();
    }
    await server.quiesce();
    await ruth.goto(`/modules/offering/${zeichnenId}`);
    await expect(ruth.getByTestId('tm.title')).toHaveText('Zeichnen');
    await expect(ruth.getByTestId('tm.participant')).toHaveCount(0);

    // *Alle Module der Schule*, Zeichnen, *Teilnehmende*, *Ganze Klasse hinzufügen*: only his own class is offered.
    await openParticipants(lukas, 'Zeichnen');
    await shot('UJ-16.S36', 'Modules', lukas);
    await lukas.getByTestId('severalClass.open').click();
    await expect(lukas.getByTestId('severalClass.class').locator('option')).toHaveText(['', '3./4. Klasse']);
    await lukas.getByTestId('severalClass.class').selectOption({ label: '3./4. Klasse' });
    await expect(lukas.getByTestId('severalClass.row')).toHaveCount(9);
    await expect(lukas.getByTestId('severalClass.row.check')).toHaveCount(9);
    for (const s of CLASS)
      await expect(row(lukas, 'severalClass', s.name).getByTestId('severalClass.row.check')).toBeChecked();
    for (const name of ['Leo Keller', 'Anna Nussbaum']) {
      await expect(warnings(lukas, 'severalClass', name)).toHaveText([/^Zeitfenster schon belegt: Singen/]);
    }
    await expect(lukas.getByTestId('severalClass.row.warning')).toHaveCount(2);
    // The warning of Anna is Ruth Ammann's (her coach and the teacher): her entry waits.
    await expect(row(lukas, 'severalClass', 'Anna Nussbaum').getByTestId('severalClass.row.pending')).toBeVisible();
    await expect(row(lukas, 'severalClass', 'Leo Keller').getByTestId('severalClass.row.pending')).toHaveCount(0);
    await lukas.getByTestId('severalClass.reason').fill('Zeichnen für die ganze Klasse');
    await expect(lukas.getByTestId('severalClass.submit')).toHaveText('Trotzdem einschreiben (9)');
    await shot('UJ-16.S36', 'TeacherModule', lukas);
    await lukas.getByTestId('severalClass.submit').click();
    await expect(lukas.getByTestId('severalClass.note')).toHaveText(
      '9 eingeschrieben. Alle Betroffenen sind informiert.',
    );

    // Eight participants (Anna waits), live in Ruth Ammann's page, where her decision waits. Seven are marked as entered by
    // Lukas Meier; Leo's carries the exception.
    await expect(lukas.getByTestId('tm.participant')).toHaveCount(8);
    await expect(lukas.getByTestId('tm.participant.by')).toHaveText(Array(8).fill('eingetragen von Lukas Meier'));
    await expect(lukas.getByTestId('tm.participant.exception')).toHaveCount(1);
    await expect(
      lukas
        .getByTestId('tm.participant')
        .filter({ has: lukas.getByTestId('tm.participant.name').getByText('Leo Keller', { exact: true }) })
        .getByTestId('tm.participant.exception'),
    ).toHaveText('Ausnahme');
    await expect(ruth.getByTestId('tm.participant')).toHaveCount(8);
    await expect(ruth.getByTestId('tm.places')).toContainText('8');
    const waiting = card(ruth, 'Anna Nussbaum');
    await expect(waiting).toBeVisible();
    await expect(waiting).toContainText('Zeichnen für die ganze Klasse');
    await expect(waiting).toContainText('Das Zeitfenster ist schon belegt');
    await shot('UJ-16.S36', 'TeacherModule', ruth);

    // Nine audit rows, Leo's with the exception and the reason.
    await page.goto('/audit');
    await expect(
      page.getByTestId('audit.row').filter({
        has: page.getByTestId('audit.reason').getByText('Zeichnen für die ganze Klasse', { exact: true }),
      }),
    ).toHaveCount(1);
    await expect(page.getByTestId('audit.row').filter({ hasText: 'Zeichnen' })).toHaveCount(9);

    // Ruth Ammann (teacher and coach of seven) is told once for the run, which says that Anna's entry waits for her. The
    // families get the notice of an enrolment by staff, Anna's with *wartet auf Entscheid*; Lukas Meier, who acted, nothing.
    await server.quiesce();
    const told = (await noticeTexts(ruth)).filter((n) => n.includes('Zeichnen'));
    expect(told).toHaveLength(1);
    expect(told[0]).toContain('Lukas Meier');
    expect(told[0]).toContain('Anna Nussbaum');
    expect(told[0]).toContain('Leo Keller');
    expect(told[0]).toContain('wartet auf Entscheid');
    const anna = (await noticeTexts(esther)).filter((n) => n.includes('Zeichnen'));
    expect(anna).toHaveLength(1);
    expect(anna[0]).toContain('Lukas Meier hat Anna');
    expect(anna[0]).toContain('wartet auf Entscheid');
    const leoFamily = (await noticeTexts(mirjam)).filter((n) => n.includes('Zeichnen'));
    expect(leoFamily).toHaveLength(1);
    expect(leoFamily[0]).toContain('Lukas Meier hat Leo');
    expect(leoFamily[0]).not.toContain('wartet auf Entscheid');
    await lukas.goto('/notifications');
    await expect(lukas.getByTestId('notifications.entry.what').filter({ hasText: 'Zeichnen' })).toHaveCount(0);

    // She decides it: nine participants.
    await ruth.goto(`/modules/offering/${zeichnenId}`);
    await card(ruth, 'Anna Nussbaum').getByTestId('decide.accept').click();
    await expect(ruth.getByTestId('tm.participant')).toHaveCount(9);
    // Anna's family gets the notice of that decision (UJ-16.S7).
    await server.quiesce();
    expect((await noticeTexts(esther)).filter((n) => n.includes('Zeichnen'))).toHaveLength(2);
    await lukas.goto(`/modules/offering/${zeichnenId}`);
    await expect(lukas.getByTestId('tm.participant')).toHaveCount(9);
  });

  test('Ruth Ammann enrols Lara, Tim and Noah in Töpfern after the window: the reason is required, three confirmed with the exception, their coaches are told @UJ-16.S37', async ({
    page,
    server,
    mail,
    newPage,
    shot,
  }) => {
    await server.clock.set(DAY);
    await server.quiesce();
    await useSession(page, 'karin');
    const [lukas, ruth, petra, ursula] = await Promise.all([newPage(), newPage(), newPage(), newPage()]);
    await Promise.all([
      useSession(lukas, 'lukas'),
      signIn(ruth, server, mail, staff('Ruth Ammann').email),
      signIn(petra, server, mail, staff('Petra Lang').email),
      signInByLink(ursula, server, mail, guardian('Ursula Aebi').email),
    ]);
    const rpc = await rawRpc(page.request, server.url);
    let toepfern: string;
    try {
      // *Töpfern*: Tue W4, no maximum, minimum 6, three participants who hold nothing in Tue W4.
      const epoch = (await epochOf(rpc, 2)).id;
      const module = await createModule(rpc, 'Töpfern', 'Gestalten', ModuleKind.MODULE_KIND_GUIDED, 10);
      toepfern = await offer(rpc, module, 'Ruth Ammann', {
        epochId: epoch,
        weekday: 2,
        firstWindow: 4,
        lastWindow: 4,
        minParticipants: 6,
      });
      const ids = await studentIds(rpc);
      for (const name of ['Norah Keller', 'Luca Bianchi', 'Elin Bucher']) await enrolFor(rpc, ids.get(name)!, toepfern);
    } finally {
      rpc.close();
    }
    await server.clock.set(AFTER_WINDOW);
    await server.quiesce();
    await ruth.goto(`/modules/offering/${toepfern}`);
    await expect(ruth.getByTestId('tm.title')).toHaveText('Töpfern');
    await expect(ruth.getByTestId('tm.participant')).toHaveCount(3);

    // The search offers students of every class.
    await ruth.getByTestId('severalStudents.open').click();
    const picks = ['Lara Wenger', 'Tim Aebi', 'Noah Stucki'];
    for (const name of picks) {
      await ruth.getByTestId('severalStudents.search').fill(name.split(' ')[1]!);
      await row(ruth, 'severalStudents', name).getByTestId('severalStudents.row.check').check();
    }
    await ruth.getByTestId('severalStudents.search').fill('');
    await expect(ruth.getByTestId('severalStudents.filter').locator('option')).toHaveCount(6);
    for (const name of picks) {
      await expect(warnings(ruth, 'severalStudents', name)).toHaveText(['Einschreibefenster geschlossen']);
    }
    // Without a reason nothing is saved.
    await ruth.getByTestId('severalStudents.submit').click();
    await expect(ruth.getByTestId('severalStudents.reasonMissing')).toBeVisible();
    await shot('UJ-16.S37', 'TeacherModule', ruth);
    await ruth.getByTestId('severalStudents.reason').fill('Gruppe aus OS 7/8 für Töpfern');
    await expect(ruth.getByTestId('severalStudents.submit')).toHaveText('Trotzdem einschreiben (3)');
    await ruth.getByTestId('severalStudents.submit').click();
    await expect(ruth.getByTestId('severalStudents.note')).toHaveText(
      '3 eingeschrieben. Alle Betroffenen sind informiert.',
    );
    await expect(ruth.getByTestId('tm.participant')).toHaveCount(6);
    await expect(ruth.getByTestId('tm.places')).toContainText('6');
    await expect(ruth.getByTestId('tm.minimum')).toHaveText('Minimum erreicht');
    // Three enrolments by Ruth Ammann with the exception.
    await expect(ruth.getByTestId('tm.participant.exception')).toHaveCount(3);
    await expect(ruth.getByTestId('tm.participant.by').filter({ hasText: 'eingetragen von Ruth Ammann' })).toHaveCount(
      3,
    );
    await shot('UJ-16.S37', 'TeacherModule', ruth);

    // Enrolled by Ruth Ammann with the exception and the reason; three audit rows.
    await page.goto('/audit');
    await expect(
      page.getByTestId('audit.row').filter({
        has: page.getByTestId('audit.reason').getByText('Gruppe aus OS 7/8 für Töpfern', { exact: true }),
      }),
    ).toHaveCount(3);

    // The coaches are told, Ruth Ammann is not.
    await server.quiesce();
    const about = (texts: string[], name: string) => texts.filter((n) => n.includes(name) && n.includes('Töpfern'));
    const lukasTexts = await noticeTexts(lukas);
    expect(about(lukasTexts, 'Lara')).toHaveLength(1);
    expect(about(lukasTexts, 'Tim')).toHaveLength(1);
    expect(about(await noticeTexts(petra), 'Noah')).toHaveLength(1);
    // The family of Tim is told as for an enrolment by staff.
    const family = about(await noticeTexts(ursula), 'Tim');
    expect(family).toHaveLength(1);
    expect(family[0]).toContain('Ruth Ammann hat Tim');
    await ruth.goto('/notifications');
    await expect(ruth.getByTestId('notifications.entry.what').filter({ hasText: 'Töpfern' })).toHaveCount(0);
  });

  test('Lukas Meier is offered only his class; EnrolStudents is PERMISSION_DENIED for a student of another class, another class teacher and a student: nobody is enrolled @UJ-16.E30', async ({
    page,
    server,
    mail,
    newPage,
    shot,
  }) => {
    await server.clock.set(DAY);
    await server.quiesce();
    await useSession(page, 'karin');
    const [lukas, petra, nora, ruth, mirjam] = await Promise.all([
      newPage(),
      newPage(),
      newPage(),
      newPage(),
      newPage(),
    ]);
    await Promise.all([
      useSession(lukas, 'lukas'),
      signIn(petra, server, mail, staff('Petra Lang').email),
      signIn(ruth, server, mail, staff('Ruth Ammann').email),
      signInByLink(mirjam, server, mail, guardian('Mirjam Keller').email),
      studentAccepts(page, nora, server, mail, NORA),
    ]);
    const rpc = await rawRpc(page.request, server.url);
    let zeichnenId: string;
    let ids: Map<string, string>;
    try {
      zeichnenId = (
        await offerAll(rpc, [
          { title: 'Zeichnen', teacher: 'Ruth Ammann', weekday: 3, window: 1, tenths: 10, subject: 'Gestalten' },
        ])
      )['Zeichnen']!;
      ids = await studentIds(rpc);
    } finally {
      rpc.close();
    }
    await server.quiesce();
    await openParticipants(lukas, 'Zeichnen');
    await lukas.getByTestId('severalStudents.open').click();
    // His nine and the eight coachees of other classes (he is their coach); the whole-class panel offers only his own class.
    await expect(lukas.getByTestId('severalStudents.row')).toHaveCount(17);
    expect((await lukas.getByTestId('severalStudents.filter').locator('option').allTextContents()).sort()).toEqual([
      '3./4. Klasse',
      'Alle Klassen',
      'OS 7/8',
      'OS 8/9',
    ]);
    await shot('UJ-16.E30', 'TeacherModule', lukas);

    const denied = `${GrpcStatus.PERMISSION_DENIED}`;
    const leo = ids.get('Leo Keller')!;
    const sofia = ids.get('Sofia Berisha')!;
    expect(await enrolStudents(lukas, server, zeichnenId, [leo, sofia])).toMatch(new RegExp(`^${denied}:`));
    expect(await enrolStudents(petra, server, zeichnenId, [leo])).toMatch(new RegExp(`^${denied}:`));
    expect(await enrolStudents(nora, server, zeichnenId, [ids.get(NORA.name)!])).toMatch(new RegExp(`^${denied}:`));

    // The whole run was refused, Leo too: no enrolment was written (the office's roster is empty) and nobody was told.
    await server.quiesce();
    const office = await rawRpc(page.request, server.url);
    try {
      const roster = await firstValueFrom(
        office.transport.request(admin, admin.methods.getOfferingEnrolments, { offeringId: zeichnenId }),
      );
      expect(roster.participants).toHaveLength(0);
      expect(roster.waitlist).toHaveLength(0);
      expect(roster.pending).toBe(0);
    } finally {
      office.close();
    }
    await lukas.goto(`/modules/offering/${zeichnenId}`);
    await expect(lukas.getByTestId('tm.participants.none')).toBeVisible();
    for (const who of [lukas, petra, ruth, mirjam]) {
      await who.goto('/notifications');
      await expect(who.getByTestId('notifications.list').or(who.getByTestId('notifications.empty'))).toBeVisible();
      await expect(who.getByTestId('notifications.entry.what').filter({ hasText: 'eingeschrieben' })).toHaveCount(0);
    }
  });
  test('Lukas Meier asks for places for Leo, Mael and Anna in the limited Geografie: Alpen: three REQUESTED, nobody confirmed, the families and Petra Lang are told @UJ-16.S42', async ({
    page,
    server,
    mail,
    newPage,
    shot,
  }) => {
    await server.clock.set(DAY);
    await server.quiesce();
    await useSession(page, 'karin');
    const [lukas, petra, esther, mirjam] = await Promise.all([newPage(), newPage(), newPage(), newPage()]);
    await Promise.all([
      useSession(lukas, 'lukas'),
      signIn(petra, server, mail, staff('Petra Lang').email),
      signInByLink(esther, server, mail, guardian('Esther Nussbaum').email),
      signInByLink(mirjam, server, mail, guardian('Mirjam Keller').email),
    ]);
    await limitedOffering(page, server);
    await server.quiesce();
    await openParticipants(lukas, 'Geografie: Alpen');
    await tick(lukas, ['Leo Keller', 'Mael Wyss', 'Anna Nussbaum']);
    // No warning; each of the three asks for a place that the draw decides.
    await expect(lukas.getByTestId('severalStudents.row.warning')).toHaveCount(0);
    await expect(lukas.getByTestId('severalStudents.row.requested')).toHaveText(
      Array(3).fill('Fragt einen Platz an, die Ziehung entscheidet'),
    );
    await expect(lukas.getByTestId('severalStudents.submit')).toHaveText('Einschreiben (3)');
    await shot('UJ-16.S42', 'TeacherModule', lukas);
    await lukas.getByTestId('severalStudents.submit').click();
    await expect(lukas.getByTestId('severalStudents.note')).toHaveText(
      '3 angefragt, die Ziehung entscheidet. Alle Betroffenen sind informiert.',
    );
    // Nobody is confirmed: three requests, no participant.
    await expect(lukas.getByTestId('tm.asking')).toHaveCount(3);
    await expect(lukas.getByTestId('tm.participant')).toHaveCount(0);
    await expect(lukas.getByTestId('tm.places')).toContainText('0');
    await shot('UJ-16.S42', 'TeacherModule', lukas);
    await page.goto('/audit');
    await expect(page.getByTestId('audit.row').filter({ hasText: 'Geografie: Alpen' })).toHaveCount(3);
    // The families are told that a place was asked for; Petra Lang once for the run, as asked for, never as enrolled.
    await server.quiesce();
    const anna = (await noticeTexts(esther)).filter((n) => n.includes('Geografie'));
    expect(anna).toHaveLength(1);
    expect(anna[0]).toContain('Lukas Meier hat Anna für einen Platz in «Geografie: Alpen» angemeldet');
    const leo = (await noticeTexts(mirjam)).filter((n) => n.includes('Geografie'));
    expect(leo).toHaveLength(1);
    expect(leo[0]).toContain('Lukas Meier hat Leo für einen Platz');
    const teacher = (await noticeTexts(petra)).filter((n) => n.includes('Geografie'));
    expect(teacher).toHaveLength(1);
    expect(teacher[0]).toContain('angefragt');
    for (const name of ['Leo Keller', 'Mael Wyss', 'Anna Nussbaum']) expect(teacher[0]).toContain(name);
    expect(teacher[0]).not.toContain('eingeschrieben');
    await lukas.goto('/notifications');
    await expect(lukas.getByTestId('notifications.list').or(lukas.getByTestId('notifications.empty'))).toBeVisible();
    await expect(lukas.getByTestId('notifications.entry.what').filter({ hasText: 'Geografie' })).toHaveCount(0);
  });

  test('a second run for Leo, Mael, Anna and Rafael leaves the three requests alone and asks only for Rafael @UJ-16.E34', async ({
    page,
    server,
    newPage,
    shot,
  }) => {
    await server.clock.set(DAY);
    await server.quiesce();
    await useSession(page, 'karin');
    const lukas = await newPage();
    await useSession(lukas, 'lukas');
    const { offering, ids } = await limitedOffering(page, server);
    // The first run (UJ-16.S42) through the raw client of Lukas Meier.
    expect(
      await enrolStudents(
        lukas,
        server,
        offering,
        ['Leo Keller', 'Mael Wyss', 'Anna Nussbaum'].map((n) => ids.get(n)!),
      ),
    ).toBe('OK');
    await server.quiesce();
    await openParticipants(lukas, 'Geografie: Alpen');
    await tick(lukas, ['Leo Keller', 'Mael Wyss', 'Anna Nussbaum', 'Rafael Oberli']);
    for (const name of ['Leo Keller', 'Mael Wyss', 'Anna Nussbaum']) {
      await expect(row(lukas, 'severalStudents', name).getByTestId('severalStudents.row.skipped')).toHaveText(
        'Schon eingeschrieben',
      );
    }
    await expect(
      row(lukas, 'severalStudents', 'Rafael Oberli').getByTestId('severalStudents.row.requested'),
    ).toBeVisible();
    await expect(lukas.getByTestId('severalStudents.submit')).toHaveText('Einschreiben (1)');
    await shot('UJ-16.E34', 'TeacherModule', lukas);
    await lukas.getByTestId('severalStudents.submit').click();
    await expect(lukas.getByTestId('severalStudents.note')).toHaveText(
      '1 angefragt, 3 übersprungen, die Ziehung entscheidet. Alle Betroffenen sind informiert.',
    );
    await expect(lukas.getByTestId('tm.asking')).toHaveCount(4);
    await expect(lukas.getByTestId('tm.participant')).toHaveCount(0);
  });
});
