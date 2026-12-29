import { expect, test } from '../../fixtures';
import { option } from '../../fixtures/behalf';
import { noticeTexts } from '../../fixtures/decide';
import { askedForRobotik, loginStudents, windowCloses } from '../../fixtures/enrol-admin';
import { signIn, signInByLink, simonEmail, useSession } from '../../fixtures/login';
import { JOURNEY_DAY, enrolAll, searchWorld } from '../../fixtures/planner';
import { rawRpc } from '../../fixtures/rpc';
import { seed } from '../../fixtures/seed';
import { moduleId, moveWindow, offer, setRules } from '../../fixtures/warnings';
import { enrolAllFor, studentIds } from '../../fixtures/week';

// UJ-17.S68, E253: the catalog shows where places are short before the draw, and after it the office enrols a student in a full offering
// (slice 2B.6, feature epochs, boards Catalog, Planner and OfferingDetail).

const YARA = loginStudents().find((s) => s.name === 'Yara Sommer')!;

test.describe('UJ-17 the catalog after requests and a full offering', () => {
  test('rules chip, enrolled and requested, Ziehung nötig and Unter Mindestgrösse @UJ-17.S68', async ({
    page,
    server,
    mail,
    newPage,
    shot,
  }) => {
    let toepfern = '';
    const { world, others } = await askedForRobotik(page, newPage, server, mail, async (admin, w) => {
      // Robotik-Labor: the rule ab OS 8 (HarmoS 9–11); Töpfern (Tue W4) wants at least 6.
      await setRules(admin, await moduleId(admin, 'Robotik-Labor'), [{ grade: [9, 11] }]);
      toepfern = await offer(admin, await moduleId(admin, 'Töpfern'), 'Ruth Ammann', {
        epochId: w.epoch,
        weekday: 2,
        firstWindow: 4,
        lastWindow: 4,
        minParticipants: 6,
      });
    });
    for (const student of others.slice(0, 3)) {
      const studentPage = await newPage();
      await signIn(studentPage, server, mail, student.email);
      await enrolAll(studentPage, server, [toepfern]);
    }

    await page.goto(`/modules/catalog?epoch=${world.epoch}`);
    const robotik = page.getByTestId('catalog.row').filter({ hasText: 'Robotik-Labor' });
    await expect(robotik.getByTestId('catalog.row.rules')).toHaveText('1 Regel');
    await expect(robotik.getByTestId('catalog.row.enrolled')).toHaveText('11 angefragt');
    await expect(robotik.getByTestId('catalog.row.places')).toHaveText('max. 8');
    await expect(robotik.getByTestId('catalog.row.hint')).toHaveText('Ziehung nötig');
    const pottery = page.getByTestId('catalog.row').filter({ hasText: 'Töpfern' });
    await expect(pottery.getByTestId('catalog.row.enrolled')).toHaveText('3');
    await expect(pottery.getByTestId('catalog.row.places')).toHaveText('min. 6');
    await expect(pottery.getByTestId('catalog.row.hint')).toHaveText('Unter Mindestgrösse');
    await shot('UJ-17.S68', 'Catalog');
  });

  test('Karin Tobler enrols Yara in the full Robotik-Labor after the draw: she is on the waitlist, and everybody reads that @UJ-17.E253', async ({
    page,
    server,
    mail,
    newPage,
    shot,
  }) => {
    await server.clock.set(JOURNEY_DAY);
    await server.quiesce();
    // Everybody signs in before there is an offering: its mails must not land between a request and the sign-in link.
    const [yara, jasmin, petra, simon] = await Promise.all([newPage(), newPage(), newPage(), newPage()]);
    await Promise.all([
      useSession(page, 'karin'),
      signInByLink(yara, server, mail, YARA.email),
      signInByLink(jasmin, server, mail, 'jasmin.sommer@example.ch'),
      signIn(petra, server, mail, seed.roster.staff.find((s) => s.name === YARA.coach)!.email),
      signIn(simon, server, mail, simonEmail()),
    ]);
    const rpc = await rawRpc(page.request, server.url);
    let robotik: string;
    let yaraId: string;
    try {
      robotik = (await searchWorld(rpc)).offerings['robotik']!;
      await moveWindow(rpc, 2, '2026-09-28', '2026-10-09');
      const ids = await studentIds(rpc);
      yaraId = ids.get(YARA.name)!;
      const eight = loginStudents()
        .filter((s) => s.name !== YARA.name)
        .slice(0, 8);
      await enrolAllFor(
        rpc,
        eight.map((s) => [ids.get(s.name)!, robotik] as const),
      );
    } finally {
      rpc.close();
    }
    await windowCloses(server);

    // Her plan, on her behalf: the window is closed, which the school admin decides herself.
    await page.goto(`/plan?student=${yaraId}`);
    const pick = option(page, 2, 4, 'Robotik-Labor');
    await pick.click();
    await expect(page.getByTestId('plan.sheet.warning')).toContainText('Einschreibefenster geschlossen');
    await page.getByTestId('plan.sheet.confirm').click();
    await expect(pick.getByTestId('plan.option.chip')).toHaveText('Warteliste');
    await expect(pick.getByTestId('plan.option.entered')).toHaveText('eingetragen von Karin Tobler');
    await shot('UJ-17.E253', 'Planner');

    // The offering keeps its eight; she is on the waitlist, marked with who entered her.
    await page.goto(`/modules/offerings/${robotik}`);
    await expect(page.getByTestId('offeringDetail.confirmed')).toHaveText('8 / 8');
    await expect(page.getByTestId('offeringDetail.exception')).toHaveCount(0);
    const waits = page.getByTestId('offeringDetail.waitlist.row');
    await expect(waits).toHaveCount(1);
    await expect(waits.getByTestId('offeringDetail.waitlist.name')).toHaveText(YARA.name);
    await expect(waits.getByTestId('offeringDetail.waitlist.late')).toContainText('nach der Ziehung dazugekommen');
    await expect(waits.getByTestId('offeringDetail.waitlist.by')).toContainText('eingetragen von Karin Tobler');
    await shot('UJ-17.E253', 'OfferingDetail');

    // Nobody reads that she is enrolled: neither she nor her mother, her coach or the teacher of the offering.
    const entry = (texts: string[]) =>
      texts.filter((t) => t.startsWith('Karin Tobler hat') && t.includes('Robotik-Labor'));
    expect(entry(await noticeTexts(yara))).toEqual([
      'Karin Tobler hat dich auf die Warteliste von «Robotik-Labor» gesetzt.',
    ]);
    expect(entry(await noticeTexts(jasmin))).toEqual([
      'Karin Tobler hat Yara auf die Warteliste von «Robotik-Labor» gesetzt.',
    ]);
    for (const staff of [petra, simon]) {
      expect(entry(await noticeTexts(staff)).filter((t) => t.includes(YARA.name))).toEqual([
        'Karin Tobler hat Yara Sommer auf die Warteliste von «Robotik-Labor» gesetzt.',
      ]);
    }
  });
});
