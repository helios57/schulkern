import type { Page } from '@playwright/test';
import { GrpcStatus } from 'nggorpc';
import { firstValueFrom } from 'rxjs';
import { EnrolmentAdminServiceDefinition } from '../../../frontend/src/gen/schulkern/epochs/v1/enrolments';
import { expect, test } from '../../fixtures';
import { BEN, NICOLE, offerAll } from '../../fixtures/behalf';
import { writeOfferings } from '../../fixtures/catalog';
import { noticeTexts } from '../../fixtures/decide';
import { loginStudents, windowCloses } from '../../fixtures/enrol-admin';
import { signIn, signInByLink, useSession } from '../../fixtures/login';
import { JOURNEY_DAY, searchWorld } from '../../fixtures/planner';
import { outcome } from '../../fixtures/requests';
import { rawRpc } from '../../fixtures/rpc';
import { seed } from '../../fixtures/seed';
import { moduleId, moveWindow, setRules } from '../../fixtures/warnings';
import { enrolAllFor, enrolFor, showEpoch2, studentIds, weekCell } from '../../fixtures/week';

// UJ-17.S57, E29, S66, E37: the school admin enrols several students in one step (slice 2D.5, feature epochs, boards
// OfferingDetail, OfferingDetailPhone and MyWeek; REQ-CUST-ACAD-027, ADR-23). The day is Mon 2026-10-12: the Epoch 2
// window closed on Fri 09.10. at 18:00, so every enrolment meets the warning *Einschreibefenster geschlossen*.

const DAY = '2026-10-12T10:00:00+02:00';
const staff = (name: string) => seed.roster.staff.find((s) => s.name === name)!;
const admin = EnrolmentAdminServiceDefinition;

type Panel = 'severalStudents' | 'severalClass';
const row = (page: Page, panel: Panel, name: string) =>
  page
    .getByTestId(`${panel}.row`)
    .filter({ has: page.getByTestId(`${panel}.row.name`).getByText(name, { exact: true }) });
const warnings = (page: Page, panel: Panel, name: string) => row(page, panel, name).getByTestId(`${panel}.row.warning`);

/** The school admin's calls to `EnrolStudents` of a raw client: OK, or "<code>:<message>". */
const enrolStudents = async (page: Page, server: { url: string }, offeringId: string, studentIds: string[]) => {
  const rpc = await rawRpc(page.request, server.url);
  try {
    return await outcome(
      firstValueFrom(
        rpc.transport.request(admin, admin.methods.enrolStudents, {
          idempotencyKey: crypto.randomUUID(),
          offeringId,
          studentIds,
          overrideReason: 'ich möchte',
          preview: false,
        }),
      ),
    );
  } finally {
    rpc.close();
  }
};

test.describe('UJ-17 several students at once', () => {
  test('Karin Tobler enrols Lara, Tim and Ben in Klassenrat after the window with one reason; Mia is left out; families, coaches and Lukas Meier are told @UJ-17.S57 @phone', async ({
    page,
    server,
    mail,
    newPage,
    shot,
  }) => {
    await server.clock.set(DAY);
    await server.quiesce();
    await useSession(page, 'karin');
    // Signed in before any offering exists: an offering queues a neutral email to its teacher, which must not land
    // between the count of a person's mails and the sign-in link.
    const [lukas, nicole] = await Promise.all([newPage(), newPage()]);
    await Promise.all([useSession(lukas, 'lukas'), signInByLink(nicole, server, mail, NICOLE.email)]);
    const rpc = await rawRpc(page.request, server.url);
    let klassenrat: string;
    let ids: Map<string, string>;
    try {
      const made = await offerAll(rpc, [
        { title: 'Klassenrat', teacher: 'Lukas Meier', weekday: 5, window: 2, tenths: 10 },
        { title: 'Schach', teacher: 'Simon Hunziker', weekday: 5, window: 2, tenths: 10 },
      ]);
      klassenrat = made['Klassenrat']!;
      ids = await studentIds(rpc);
      // Ben holds Schach in Fri W2, Mia is in Klassenrat already.
      await enrolFor(rpc, ids.get(BEN.name)!, made['Schach']!);
      await enrolFor(rpc, ids.get('Mia Roth')!, klassenrat);
    } finally {
      rpc.close();
    }
    await nicole.goto('/');
    await showEpoch2(nicole);
    await expect(weekCell(nicole, 5, 2).getByTestId('week.cell.slot')).toHaveCount(1);
    await server.quiesce();

    await page.goto(`/modules/offerings/${klassenrat}`);
    await expect(page.getByTestId('offeringDetail.participant')).toHaveCount(1);
    await page.getByTestId('severalStudents.open').click();
    for (const name of ['Lara Wenger', 'Tim Aebi', 'Ben Kaufmann', 'Mia Roth']) {
      await page.getByTestId('severalStudents.search').fill(name.split(' ')[1]!);
      await row(page, 'severalStudents', name).getByTestId('severalStudents.row.check').check();
    }
    await page.getByTestId('severalStudents.search').fill('');

    // The warnings per student before anything is saved: Mia is skipped.
    await expect(warnings(page, 'severalStudents', 'Lara Wenger')).toHaveText(['Einschreibefenster geschlossen']);
    await expect(warnings(page, 'severalStudents', 'Tim Aebi')).toHaveText(['Einschreibefenster geschlossen']);
    await expect(warnings(page, 'severalStudents', 'Ben Kaufmann')).toHaveText([
      /^Zeitfenster schon belegt: Schach/,
      'Einschreibefenster geschlossen',
    ]);
    await expect(row(page, 'severalStudents', 'Mia Roth').getByTestId('severalStudents.row.skipped')).toHaveText(
      'Schon eingeschrieben',
    );
    await expect(page.getByTestId('severalStudents.submit')).toHaveText('Trotzdem einschreiben (3)');
    await shot('UJ-17.S57', 'OfferingDetail');

    // Without a reason nothing is saved.
    await page.getByTestId('severalStudents.submit').click();
    await expect(page.getByTestId('severalStudents.reasonMissing')).toHaveText(
      'Ohne Begründung wird nichts gespeichert.',
    );
    await expect(page.getByTestId('offeringDetail.participant')).toHaveCount(1);
    await page.getByTestId('severalStudents.reason').fill('Klassenrat für die ganze Gruppe');
    await page.getByTestId('severalStudents.submit').click();
    await expect(page.getByTestId('severalStudents.note')).toHaveText(
      '3 eingeschrieben, 1 übersprungen. Alle Betroffenen sind informiert.',
    );

    // Three confirmed enrolments more, entered by Karin Tobler with the Ausnahme chip; Mia's stays as it was.
    await expect(page.getByTestId('offeringDetail.participant')).toHaveCount(4);
    await expect(page.getByTestId('offeringDetail.participant.exception')).toHaveCount(3);
    await expect(page.getByTestId('offeringDetail.participant.by')).toHaveText([
      'eingetragen von Karin Tobler',
      'eingetragen von Karin Tobler',
      'eingetragen von Karin Tobler',
      'eingetragen von Karin Tobler',
    ]);
    await shot('UJ-17.S57', 'OfferingDetail');
    await page.goto('/audit');
    await expect(
      page.getByTestId('audit.row').filter({
        has: page.getByTestId('audit.reason').getByText('Klassenrat für die ganze Gruppe', { exact: true }),
      }),
    ).toHaveCount(3);

    // Ben's week follows live: his guardian sees Klassenrat beside Schach in Fri W2.
    await expect(weekCell(nicole, 5, 2).getByTestId('week.cell.doubled')).toHaveText([
      'Zeitfenster doppelt belegt: Klassenrat',
      'Zeitfenster doppelt belegt: Schach',
    ]);
    await shot('UJ-17.S57', 'MyWeek', nicole);
    // The family has the notice of an enrolment by staff, Ben's also the overlap; Lukas Meier one notice naming the three.
    await server.quiesce();
    expect(await noticeTexts(nicole)).toContain(
      'Karin Tobler hat Ben in «Klassenrat» eingeschrieben. Die Zeit überschneidet sich mit «Schach».',
    );
    const told = (await noticeTexts(lukas)).filter((t) => t.includes('«Klassenrat»'));
    // (the setup's own entry of Mia Roth is the other notice)
    expect(told).toEqual([
      'Karin Tobler hat Lara Wenger, Tim Aebi, Ben Kaufmann in «Klassenrat» eingeschrieben.',
      'Karin Tobler hat Mia Roth in «Klassenrat» eingeschrieben.',
    ]);
  });

  test('the secretary and a teacher who is not a teacher of Klassenrat have no action, and EnrolStudents is PERMISSION_DENIED for both: nobody is enrolled @UJ-17.E29', async ({
    page,
    server,
    mail,
    newPage,
    shot,
  }) => {
    await server.clock.set(DAY);
    await server.quiesce();
    await useSession(page, 'karin');
    const [andrea, simon] = await Promise.all([newPage(), newPage()]);
    await Promise.all([useSession(andrea, 'andrea'), signIn(simon, server, mail, staff('Simon Hunziker').email)]);
    const rpc = await rawRpc(page.request, server.url);
    let klassenrat: string;
    let lara: string;
    let tim: string;
    try {
      klassenrat = (
        await offerAll(rpc, [{ title: 'Klassenrat', teacher: 'Lukas Meier', weekday: 5, window: 2, tenths: 10 }])
      )['Klassenrat']!;
      const ids = await studentIds(rpc);
      lara = ids.get('Lara Wenger')!;
      tim = ids.get('Tim Aebi')!;
    } finally {
      rpc.close();
    }
    await andrea.goto(`/modules/offerings/${klassenrat}`);
    await expect(andrea.getByTestId('offeringDetail.title')).toHaveText('Klassenrat');
    await expect(andrea.getByTestId('severalStudents.open')).toHaveCount(0);
    await expect(andrea.getByTestId('severalClass.open')).toHaveCount(0);
    await shot('UJ-17.E29', 'OfferingDetail', andrea);
    const denied = `${GrpcStatus.PERMISSION_DENIED}:permission denied`;
    expect(await enrolStudents(andrea, server, klassenrat, [lara, tim])).toBe(denied);
    await simon.goto('/');
    // Simon Hunziker is a class teacher, but not of OS 7/8: the whole run is refused by the service (slice 2D.20).
    expect(await enrolStudents(simon, server, klassenrat, [lara, tim])).toBe(`${GrpcStatus.PERMISSION_DENIED}:class`);
    await page.goto(`/modules/offerings/${klassenrat}`);
    await expect(page.getByTestId('offeringDetail.noParticipants')).toBeVisible();
  });

  test('Karin Tobler adds the whole class OS 7/8 to Schulgarten: 14 listed, Lara left out, Elin unticked, Norah warned about Theater, twelve enrolled @UJ-17.S66 @phone', async ({
    page,
    server,
    mail,
    newPage,
    shot,
  }) => {
    await server.clock.set(DAY);
    await server.quiesce();
    await useSession(page, 'karin');
    const simon = await newPage();
    await signIn(simon, server, mail, staff('Simon Hunziker').email);
    // Norah's mother (her own account is still only invited) and her coach Lukas Meier are signed in first: the setup below sends
    // them notices, and the sign-in must be their only new mail.
    const mirjamPage = await newPage();
    await signInByLink(mirjamPage, server, mail, seed.roster.guardians.find((g) => g.name === 'Mirjam Keller')!.email);
    const coachPage = await newPage();
    await useSession(coachPage, 'lukas');
    const rpc = await rawRpc(page.request, server.url);
    let schulgarten: string;
    try {
      schulgarten = (
        await offerAll(rpc, [{ title: 'Schulgarten', teacher: 'Simon Hunziker', weekday: 4, window: 4, tenths: 10 }])
      )['Schulgarten']!;
      // Norah holds Theater in Thu W4-W5; Lara is in Schulgarten already.
      const [theater] = await writeOfferings(rpc, 2, [{ title: 'Theater', weekday: 4, first: 4, last: 5 }]);
      const ids = await studentIds(rpc);
      await enrolFor(rpc, ids.get('Norah Keller')!, theater!);
      await enrolFor(rpc, ids.get('Lara Wenger')!, schulgarten);
    } finally {
      rpc.close();
    }
    await server.quiesce();
    const before = (await noticeTexts(simon)).length;
    await page.goto(`/modules/offerings/${schulgarten}`);
    await expect(page.getByTestId('offeringDetail.participant')).toHaveCount(1);
    await page.getByTestId('severalClass.open').click();
    await page.getByTestId('severalClass.class').selectOption({ label: 'OS 7/8' });
    await expect(page.getByTestId('severalClass.row')).toHaveCount(14);
    await expect(row(page, 'severalClass', 'Lara Wenger').getByTestId('severalClass.row.skipped')).toHaveText(
      'Schon eingeschrieben',
    );
    await row(page, 'severalClass', 'Elin Bucher').getByTestId('severalClass.row.check').uncheck();
    await expect(warnings(page, 'severalClass', 'Norah Keller')).toHaveText([
      /^Zeitfenster schon belegt: Theater \(Do 13:30–15:45\)$/,
      'Einschreibefenster geschlossen',
    ]);
    await expect(warnings(page, 'severalClass', 'Tim Aebi')).toHaveText(['Einschreibefenster geschlossen']);
    await expect(warnings(page, 'severalClass', 'Elin Bucher')).toHaveCount(0);
    await expect(page.getByTestId('severalClass.submit')).toHaveText('Trotzdem einschreiben (12)');
    await shot('UJ-17.S66', 'OfferingDetail');

    // Without a reason nothing is saved.
    await page.getByTestId('severalClass.submit').click();
    await expect(page.getByTestId('severalClass.reasonMissing')).toBeVisible();
    await expect(page.getByTestId('offeringDetail.participant')).toHaveCount(1);
    await page.getByTestId('severalClass.reason').fill('Schulgarten für die ganze Klasse');
    await page.getByTestId('severalClass.submit').click();
    await expect(page.getByTestId('severalClass.note')).toHaveText(
      '12 eingeschrieben. Alle Betroffenen sind informiert.',
    );
    await expect(page.getByTestId('offeringDetail.participant')).toHaveCount(13);
    await expect(page.getByTestId('offeringDetail.participant.exception')).toHaveCount(12);
    await shot('UJ-17.S66', 'OfferingDetail');

    // The teacher of Schulgarten has one notice naming the twelve.
    await server.quiesce();
    // (the setup's own entry of Lara Wenger is the other notice)
    const told = (await noticeTexts(simon)).filter((t) => t.includes('«Schulgarten»'));
    expect(told).toHaveLength(2);
    const run = told.filter((t) => t.includes(', '));
    expect(run).toHaveLength(1);
    expect(run[0]).toMatch(/^Karin Tobler hat .* in «Schulgarten» eingeschrieben\.$/);
    expect(run[0]!.split(', ')).toHaveLength(12);
    expect((await noticeTexts(simon)).length).toBeGreaterThan(before);

    // Norah's mother has the notice of an enrolment by staff with the overlap; her coach, Lukas Meier, the one of her circle too.
    expect((await noticeTexts(mirjamPage)).filter((n) => n.includes('Norah') && n.includes('«Schulgarten»'))).toEqual([
      expect.stringContaining('Die Zeit überschneidet sich mit «Theater».'),
    ]);
    expect((await noticeTexts(coachPage)).filter((n) => n.includes('Norah') && n.includes('«Schulgarten»'))).toEqual([
      expect.stringContaining('Norah'),
    ]);
  });

  test('in the full Robotik-Labor the class filter and two searches keep the ticks; both carry Das Angebot ist voll, Einschreibefenster geschlossen and Ab OS 8; saved: 10 / 8 with the Ausnahme chip @UJ-17.E37', async ({
    page,
    server,
    shot,
  }) => {
    await server.clock.set(JOURNEY_DAY);
    await server.quiesce();
    await useSession(page, 'karin');
    const rpc = await rawRpc(page.request, server.url);
    let robotik: string;
    try {
      robotik = (await searchWorld(rpc)).offerings['robotik']!;
      // Robotik-Labor: the rule *Ab OS 8* (HarmoS 10-11).
      await setRules(rpc, await moduleId(rpc, 'Robotik-Labor'), [{ grade: [10, 11] }]);
      // Saving the epoch queues the draw for the close of its window (Fri 09.10., 18:00): 8 requests fit, nobody waits.
      await moveWindow(rpc, 2, '2026-09-28', '2026-10-09');
      const ids = await studentIds(rpc);
      const eight = loginStudents()
        .filter((s) => !['Lara Wenger', 'Tim Aebi'].includes(s.name) && s.grade >= 10)
        .slice(0, 8);
      expect(eight).toHaveLength(8);
      await enrolAllFor(
        rpc,
        eight.map((s) => [ids.get(s.name)!, robotik] as const),
      );
    } finally {
      rpc.close();
    }
    await windowCloses(server);
    await server.clock.set(DAY);
    await server.quiesce();

    await page.goto(`/modules/offerings/${robotik}`);
    await expect(page.getByTestId('offeringDetail.confirmed')).toHaveText('8 / 8');
    await expect(page.getByTestId('offeringDetail.exception')).toHaveCount(0);
    await page.getByTestId('severalStudents.open').click();
    await page.getByTestId('severalStudents.filter').selectOption({ label: 'OS 7/8' });
    // The filter lists only OS 7/8, the search narrows by name.
    await expect(page.getByTestId('severalStudents.row.name')).not.toHaveCount(0);
    const inClass = new Set(seed.roster.students.filter((s) => s.class === 'OS 7/8').map((s) => s.name));
    for (const text of await page.getByTestId('severalStudents.row.name').allTextContents()) {
      expect(inClass.has(text.trim()), text).toBe(true);
    }
    // A student of another class is not listed.
    await expect(row(page, 'severalStudents', 'Yara Sommer')).toHaveCount(0);
    await page.getByTestId('severalStudents.search').fill('Lara');
    await expect(page.getByTestId('severalStudents.row')).toHaveCount(1);
    await row(page, 'severalStudents', 'Lara Wenger').getByTestId('severalStudents.row.check').check();
    await page.getByTestId('severalStudents.search').fill('Tim');
    await row(page, 'severalStudents', 'Tim Aebi').getByTestId('severalStudents.row.check').check();
    await page.getByTestId('severalStudents.search').fill('');
    for (const name of ['Lara Wenger', 'Tim Aebi']) {
      await expect(row(page, 'severalStudents', name).getByTestId('severalStudents.row.check')).toBeChecked();
      await expect(warnings(page, 'severalStudents', name)).toHaveText([
        'Ab OS 8',
        'Einschreibefenster geschlossen',
        'Das Angebot ist voll (8 / 8).',
      ]);
    }
    await shot('UJ-17.E37', 'OfferingDetail');
    await page.getByTestId('severalStudents.reason').fill('Zweiter Roboter ist da');
    await page.getByTestId('severalStudents.submit').click();
    await expect(page.getByTestId('severalStudents.note')).toHaveText(
      '2 eingeschrieben. Alle Betroffenen sind informiert.',
    );
    await expect(page.getByTestId('offeringDetail.confirmed')).toHaveText('10 / 8');
    await expect(page.getByTestId('offeringDetail.exception')).toHaveText('Ausnahme');
    await expect(page.getByTestId('offeringDetail.participant.exception')).toHaveCount(2);
    await shot('UJ-17.E37', 'OfferingDetail');
    await page.goto('/audit');
    await expect(
      page.getByTestId('audit.row').filter({
        has: page.getByTestId('audit.reason').getByText('Zweiter Roboter ist da', { exact: true }),
      }),
    ).toHaveCount(2);
  });
});
