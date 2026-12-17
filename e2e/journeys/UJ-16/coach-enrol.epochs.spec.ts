import type { Page } from '@playwright/test';
import { GrpcStatus } from 'nggorpc';
import { firstValueFrom } from 'rxjs';
import { EnrolmentAdminServiceDefinition } from '../../../frontend/src/gen/schulkern/epochs/v1/enrolments';
import { expect, test } from '../../fixtures';
import { guardian, offerAll } from '../../fixtures/behalf';
import { noticeTexts } from '../../fixtures/decide';
import { signIn, signInByLink, useSession } from '../../fixtures/login';
import { outcome } from '../../fixtures/requests';
import { rawRpc } from '../../fixtures/rpc';
import { seed } from '../../fixtures/seed';
import { enrolFor, studentIds } from '../../fixtures/week';

// UJ-16.S45, E37: a coach who is not the class teacher enrols several coachees at once (slice 2E.10, feature epochs, boards
// Modules and TeacherModule; REQ-CUST-ACAD-027, REQ-CUST-GOV-030, ADR-23, ADR-27). Ruth Ammann coaches seven students of
// *3./4. Klasse* (class teacher Lukas Meier, who coaches Leo Keller and Mael Wyss); *Singen* is Miriam Hofer's (Wed W1) and
// Anna Nussbaum holds *Zeichnen* (Ruth Ammann, Wed W1).

const DAY = '2026-10-06T10:00:00+02:00';
const staff = (name: string) => seed.roster.staff.find((s) => s.name === name)!;
const admin = EnrolmentAdminServiceDefinition;
const COACHEES = seed.roster.students.filter((s) => s.class === '3./4. Klasse' && s.coach === 'Ruth Ammann');
const ENROLLED = ['Anna Nussbaum', 'Lea Pfister', 'Nina Schär'];

const row = (page: Page, name: string) =>
  page
    .getByTestId('severalStudents.row')
    .filter({ has: page.getByTestId('severalStudents.row.name').getByText(name, { exact: true }) });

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

/** *Singen* (Miriam Hofer, Wed W1) and *Zeichnen* (Ruth Ammann, Wed W1) with Anna Nussbaum in *Zeichnen*; returns the IDs. */
async function setUp(page: Page, server: { url: string }): Promise<{ singen: string; ids: Map<string, string> }> {
  const rpc = await rawRpc(page.request, server.url);
  try {
    const made = await offerAll(rpc, [
      { title: 'Zeichnen', teacher: 'Ruth Ammann', weekday: 3, window: 1, tenths: 10, subject: 'Gestalten' },
      { title: 'Singen', teacher: 'Miriam Hofer', weekday: 3, window: 1, tenths: 10 },
    ]);
    const ids = await studentIds(rpc);
    await enrolFor(rpc, ids.get('Anna Nussbaum')!, made['Zeichnen']!);
    return { singen: made['Singen']!, ids };
  } finally {
    rpc.close();
  }
}

/** From *Alle Module der Schule* to the participants of *Singen*. */
async function openParticipants(page: Page): Promise<void> {
  await page.goto('/modules');
  await page.getByTestId('modules.view.all').click();
  const module = page
    .getByTestId('modules.row')
    .filter({ has: page.getByTestId('modules.row.title').getByText('Singen', { exact: true }) });
  await module.getByTestId('modules.row.people').click();
  await expect(page.getByTestId('tm.title')).toHaveText('Singen');
}

test.describe('UJ-16 a coach enrols several coachees', () => {
  test('Ruth Ammann enrols Anna, Lea and Nina in Singen with one reason: her seven coachees are offered, three confirmed, the families and Miriam Hofer are told @UJ-16.S45 @phone', async ({
    page,
    server,
    mail,
    newPage,
    shot,
  }) => {
    await server.clock.set(DAY);
    await server.quiesce();
    await useSession(page, 'karin');
    const [ruth, miriam, lukas, esther] = await Promise.all([newPage(), newPage(), newPage(), newPage()]);
    await Promise.all([
      signIn(ruth, server, mail, staff('Ruth Ammann').email),
      signIn(miriam, server, mail, staff('Miriam Hofer').email),
      useSession(lukas, 'lukas'),
      signInByLink(esther, server, mail, guardian('Esther Nussbaum').email),
    ]);
    const { singen } = await setUp(page, server);
    await server.quiesce();
    await miriam.goto(`/modules/offering/${singen}`);
    await expect(miriam.getByTestId('tm.participant')).toHaveCount(0);

    // *Alle Module der Schule*, Singen, *Teilnehmende*: only her seven coachees, and no whole class.
    await openParticipants(ruth);
    await expect(ruth.getByTestId('severalStudents.open')).toBeVisible();
    await expect(ruth.getByTestId('severalClass.open')).toHaveCount(0);
    await shot('UJ-16.S45', 'Modules', ruth);
    await ruth.getByTestId('severalStudents.open').click();
    await expect(ruth.getByTestId('severalStudents.filter').locator('option')).toHaveText([
      'Alle Klassen',
      '3./4. Klasse',
    ]);
    await expect(ruth.getByTestId('severalStudents.row.name')).toHaveText(
      [...COACHEES].sort((a, b) => a.lastName.localeCompare(b.lastName, 'de-CH')).map((s) => s.name),
    );
    for (const name of ENROLLED) {
      await ruth.getByTestId('severalStudents.search').fill(name.split(' ')[1]!);
      await row(ruth, name).getByTestId('severalStudents.row.check').check();
    }
    await ruth.getByTestId('severalStudents.search').fill('');
    // Anna's clash is her coach's own warning: it needs the reason of the run but her entry does not wait.
    await expect(row(ruth, 'Anna Nussbaum').getByTestId('severalStudents.row.warning')).toHaveText([
      /^Zeitfenster schon belegt: Zeichnen/,
    ]);
    await expect(ruth.getByTestId('severalStudents.row.pending')).toHaveCount(0);
    await ruth.getByTestId('severalStudents.reason').fill('Chor für meine Coachees');
    await expect(ruth.getByTestId('severalStudents.submit')).toHaveText('Trotzdem einschreiben (3)');
    await shot('UJ-16.S45', 'TeacherModule', ruth);
    await ruth.getByTestId('severalStudents.submit').click();
    await expect(ruth.getByTestId('severalStudents.note')).toHaveText(
      '3 eingeschrieben. Alle Betroffenen sind informiert.',
    );

    // Three participants, all entered by Ruth Ammann, Anna's with the exception; live in Miriam Hofer's page.
    await expect(ruth.getByTestId('tm.participant')).toHaveCount(3);
    await expect(ruth.getByTestId('tm.participant.by')).toHaveText(Array(3).fill('eingetragen von Ruth Ammann'));
    await expect(ruth.getByTestId('tm.participant.exception')).toHaveCount(1);
    await expect(miriam.getByTestId('tm.participant')).toHaveCount(3);
    await shot('UJ-16.S45', 'TeacherModule', miriam);

    // Three audit rows, Anna's with the reason.
    await page.goto('/audit');
    await expect(page.getByTestId('audit.row').filter({ hasText: 'Singen' })).toHaveCount(3);
    await expect(
      page.getByTestId('audit.row').filter({
        has: page.getByTestId('audit.reason').getByText('Chor für meine Coachees', { exact: true }),
      }),
    ).toHaveCount(1);

    // The family gets the notice of an enrolment by staff, Miriam Hofer one for the run; Ruth Ammann, who acted, and Lukas
    // Meier, who is not their coach, nothing.
    await server.quiesce();
    const family = (await noticeTexts(esther)).filter((n) => n.includes('Singen'));
    expect(family).toHaveLength(1);
    expect(family[0]).toContain('Ruth Ammann hat Anna');
    const teacher = (await noticeTexts(miriam)).filter((n) => n.includes('Singen'));
    expect(teacher).toHaveLength(1);
    for (const name of ['Ruth Ammann', ...ENROLLED]) expect(teacher[0]).toContain(name);
    for (const who of [ruth, lukas]) {
      await who.goto('/notifications');
      await expect(who.getByTestId('notifications.entry.what').filter({ hasText: 'Singen' })).toHaveCount(0);
    }
  });

  test('Singen: the three are listed as enrolled; EnrolStudents is PERMISSION_DENIED for a student who is not her coachee and for a teacher with no coachee there: nobody is enrolled @UJ-16.E37', async ({
    page,
    server,
    mail,
    newPage,
    shot,
  }) => {
    await server.clock.set(DAY);
    await server.quiesce();
    await useSession(page, 'karin');
    const [ruth, petra, miriam] = await Promise.all([newPage(), newPage(), newPage()]);
    await Promise.all([
      signIn(ruth, server, mail, staff('Ruth Ammann').email),
      signIn(petra, server, mail, staff('Petra Lang').email),
      signIn(miriam, server, mail, staff('Miriam Hofer').email),
    ]);
    const { singen, ids } = await setUp(page, server);
    const ok = (name: string) => ids.get(name)!;
    expect(await enrolStudents(ruth, server, singen, ENROLLED.map(ok))).toBe('OK');
    await server.quiesce();
    await openParticipants(ruth);
    await ruth.getByTestId('severalStudents.open').click();
    for (const name of ENROLLED) {
      await expect(row(ruth, name).getByTestId('severalStudents.row.skipped')).toHaveText('Schon eingeschrieben');
      await expect(row(ruth, name).getByTestId('severalStudents.row.check')).toBeDisabled();
    }
    await expect(ruth.getByTestId('severalStudents.row')).toHaveCount(7);
    await shot('UJ-16.E37', 'TeacherModule', ruth);

    const before = await noticeTexts(miriam);
    const denied = new RegExp(`^${GrpcStatus.PERMISSION_DENIED}:`);
    // Leo is Lukas Meier's coachee: the whole run is refused, Samuel Rüegg (hers) too; Petra Lang coaches none of the two.
    expect(
      await enrolStudents(ruth, server, singen, [ok('Lea Pfister'), ok('Samuel Rüegg'), ok('Leo Keller')]),
    ).toMatch(denied);
    expect(await enrolStudents(petra, server, singen, [ok('Samuel Rüegg')])).toMatch(denied);

    await server.quiesce();
    await miriam.goto(`/modules/offering/${singen}`);
    await expect(miriam.getByTestId('tm.participant')).toHaveCount(3);
    await expect(miriam.getByTestId('tm.participant.name')).not.toContainText(['Samuel Rüegg', 'Leo Keller']);
    expect(await noticeTexts(miriam)).toEqual(before);
  });
});
