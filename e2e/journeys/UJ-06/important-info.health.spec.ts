import { firstValueFrom } from 'rxjs';
import { EmergencyListServiceDefinition } from '../../../frontend/src/gen/schulkern/health/v1/emergency_list';
import { expect, test } from '../../fixtures';
import { DIABETES, writeImportant } from '../../fixtures/emergency-list';
import { openHealth, studentId, withRpc } from '../../fixtures/health';
import { signIn, useSession } from '../../fixtures/login';
import { seed } from '../../fixtures/seed';

// UJ-06.S80, S81, E81: the important information of a child, entered once by the office or the coach, and what the parents report about it (slice 9B.16,
// feature health; REQ-CUST-GOV-070; boards PersonDetail, HealthProfile, Dashboard, Notifications).

const { mirjam } = seed.people;
const CHANGED = 'Die wichtigen Infos von Leo Keller wurden geändert';

test('Andrea writes it down once, Lukas goes on, and the parents hear that it changed @UJ-06.S80 @phone', async ({
  page,
  server,
  mail,
  newPage,
  shot,
}) => {
  await useSession(page, 'andrea');
  const leo = await withRpc(page, server, (rpc) => studentId(rpc, 'Leo Keller'));
  await page.goto(`/people/${leo}`);
  await page.getByTestId('important.show').click();
  await expect(page.getByTestId('important.none')).toHaveText('Es ist nichts erfasst.');
  await page.getByTestId('important.edit').click();
  await page.getByTestId('important.text').fill(DIABETES);
  await page.getByTestId('important.save').click();
  await expect(page.getByTestId('important.shown')).toHaveText(DIABETES);
  await expect(page.getByTestId('important.saved')).toContainText('Eltern und Coach haben einen Hinweis erhalten');
  await expect(page.getByTestId('important.onList')).toContainText('Die Eltern haben nicht zugestimmt');
  await shot('UJ-06.S80', 'PersonDetail');

  // The coach reads and changes the same text on the page he reads of Leo; hers follows live.
  const coach = await newPage();
  await useSession(coach, 'lukas');
  await coach.goto(`/student/${leo}`);
  await coach.getByTestId('important.show').click();
  await expect(coach.getByTestId('important.shown')).toHaveText(DIABETES);
  await expect(coach.getByTestId('important.shown')).toHaveCSS('border-top-width', '2px'); // seen without colour too
  await expect(coach.getByTestId('important.meta')).toHaveText('Geändert am 11.01.2027 von Andrea Brunner');
  await coach.getByTestId('important.edit').click();
  await coach.getByTestId('important.text').fill(`${DIABETES}, Test im Etui`);
  await coach.getByTestId('important.save').click();
  await expect(coach.getByTestId('important.shown')).toHaveText(`${DIABETES}, Test im Etui`);
  await expect(page.getByTestId('important.shown')).toHaveText(`${DIABETES}, Test im Etui`);
  await expect(page.getByTestId('important.meta')).toHaveText('Geändert am 11.01.2027 von Lukas Meier');

  // The email and the notice never say what it is.
  await server.quiesce();
  const [email] = await mail.to(mirjam.email);
  expect(email!.subject).toBe('Neue Mitteilung von Spiel-Schule');
  for (const word of ['Leo', 'Diabetes', 'Infos']) expect(email!.text).not.toContain(word);
  const parent = await newPage();
  await signIn(parent, server, mail, mirjam.email);
  await parent.goto('/notifications');
  await expect(parent.getByTestId('notifications.entry.what')).toHaveText([CHANGED, CHANGED]);
  await expect(parent.getByRole('main')).not.toContainText('Diabetes');
  await shot('UJ-06.S80', 'Notifications', parent);
  await parent.getByTestId('notifications.entry.open').first().click();
  await parent.getByTestId('notice.go').click();
  await expect(parent.getByTestId('important.shown')).toHaveText(`${DIABETES}, Test im Etui`);
});

test('what Mirjam reports holds once Andrea has confirmed it @UJ-06.S81 @phone', async ({
  page,
  server,
  mail,
  newPage,
  shot,
}) => {
  const office = await newPage();
  await useSession(office, 'andrea');
  const leo = await withRpc(office, server, (rpc) => studentId(rpc, 'Leo Keller'));
  await withRpc(office, server, (rpc) => writeImportant(rpc, leo, DIABETES));
  await office.goto('/overview');
  await expect(office.getByTestId('people.dashboard.importantInfo')).toHaveCount(0);
  // Somebody has Leo's page open, with the card still closed.
  const admin = await newPage();
  await useSession(admin, 'karin');
  await admin.goto(`/people/${leo}`);
  await expect(admin.getByTestId('important.show')).toBeVisible();
  await expect(admin.getByTestId('important.reported')).toHaveCount(0);

  await signIn(page, server, mail, mirjam.email);
  await openHealth(page, 'Leo');
  await expect(page.getByTestId('important.shown')).toHaveText(DIABETES);
  await page.getByTestId('important.edit').click();
  await page.getByTestId('important.text').fill('Diabetes – Pumpe am Gurt');
  // What is typed and not sent is asked for before she leaves.
  await page.getByTestId('health.child').filter({ hasText: 'Norah' }).click();
  await page.getByTestId('health.leave.stay').click();
  await expect(page.getByTestId('important.text')).toHaveValue('Diabetes – Pumpe am Gurt');
  await page.getByTestId('important.send').click();
  await expect(page.getByTestId('important.saved')).toContainText('sobald das Sekretariat ihn bestätigt hat');
  await expect(page.getByTestId('important.waiting.text')).toHaveText('Diabetes – Pumpe am Gurt');
  await expect(page.getByTestId('important.shown')).toHaveText(DIABETES);
  await shot('UJ-06.S81', 'HealthProfile');

  await expect(admin.getByTestId('important.reported')).toHaveText('Änderung gemeldet');
  const task = office.getByTestId('people.dashboard.importantInfo');
  await expect(task).toContainText('Änderung der wichtigen Infos von Leo Keller bestätigen');
  await expect(task).not.toContainText('Diabetes');
  await shot('UJ-06.S81', 'Dashboard', office);
  await task.click();
  await expect(office.getByTestId('important.reported')).toHaveText('Änderung gemeldet');
  await office.getByTestId('important.show').click();
  await expect(office.getByTestId('important.shown')).toHaveText(DIABETES);
  await expect(office.getByTestId('important.report.by')).toHaveText('Von Mirjam Keller am 11.01.2027');
  await expect(office.getByTestId('important.report.text')).toHaveText('Diabetes – Pumpe am Gurt');
  await shot('UJ-06.S81', 'PersonDetail', office);
  await office.getByTestId('important.confirm').click();
  await expect(office.getByTestId('important.shown')).toHaveText('Diabetes – Pumpe am Gurt');
  await expect(office.getByTestId('important.report')).toHaveCount(0);
  await expect(office.getByTestId('important.reported')).toHaveCount(0);
  await expect(admin.getByTestId('important.reported')).toHaveCount(0);

  await expect(page.getByTestId('important.shown')).toHaveText('Diabetes – Pumpe am Gurt');
  await expect(page.getByTestId('important.waiting')).toHaveCount(0);
});

test('a report that is not taken over changes nothing, and two who write at once lose nothing @UJ-06.E81', async ({
  page,
  server,
  mail,
  newPage,
  shot,
}) => {
  await useSession(page, 'andrea');
  const leo = await withRpc(page, server, (rpc) => studentId(rpc, 'Leo Keller'));
  await withRpc(page, server, (rpc) => writeImportant(rpc, leo, DIABETES));
  const parent = await newPage();
  await signIn(parent, server, mail, mirjam.email);
  await withRpc(parent, server, async (rpc) => {
    const service = EmergencyListServiceDefinition;
    const request = {
      idempotencyKey: crypto.randomUUID(),
      studentId: leo,
      rowVersion: 1n,
      reportVersion: 0n,
      text: '',
    };
    await firstValueFrom(rpc.transport.request(service, service.methods.reportImportantInfo, request));
  });
  await page.goto(`/people/${leo}`);
  await page.getByTestId('important.show').click();
  await expect(page.getByTestId('important.report.text')).toHaveText('Der Text soll leer sein.');
  await page.getByTestId('important.decline').click();
  await expect(page.getByTestId('important.saved')).toContainText('Nicht übernommen');
  await expect(page.getByTestId('important.shown')).toHaveText(DIABETES);
  await parent.goto('/notifications');
  await expect(parent.getByTestId('notifications.entry.what').first()).toHaveText(
    'Die Schule hat deine Änderung bei den wichtigen Infos von Leo nicht übernommen. Bitte ruf im Sekretariat an',
  );

  // Both have the form open; whoever saves second keeps what she typed and takes the new state at her own click.
  const coach = await newPage();
  await useSession(coach, 'lukas');
  await coach.goto(`/student/${leo}`);
  await coach.getByTestId('important.show').click();
  await coach.getByTestId('important.edit').click();
  await coach.getByTestId('important.text').fill('Vom Coach');
  await page.getByTestId('important.edit').click();
  await page.getByTestId('important.text').fill('Vom Sekretariat');
  await page.getByTestId('important.save').click();
  await expect(page.getByTestId('important.shown')).toHaveText('Vom Sekretariat');
  await coach.getByTestId('important.save').click();
  await expect(coach.getByTestId('important.failed')).toContainText('Jemand anders hat inzwischen gespeichert');
  await expect(coach.getByTestId('important.text')).toHaveValue('Vom Coach');
  await shot('UJ-06.E81', 'PersonDetail', coach);
  await coach.getByTestId('important.failed.reload').click();
  await expect(coach.getByTestId('important.text')).toHaveValue('Vom Sekretariat');
});
