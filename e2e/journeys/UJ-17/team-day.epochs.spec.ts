import type { Page } from '@playwright/test';
import { GrpcError, GrpcStatus } from 'nggorpc';
import { firstValueFrom } from 'rxjs';
import { TeamDayServiceDefinition } from '../../../frontend/src/gen/schulkern/epochs/v1/teamday';
import { expect, test } from '../../fixtures';
import { day } from '../../fixtures/daysheet';
import { bytesOf, downloadOf, pdfLines } from '../../fixtures/exports';
import type { Server } from '../../fixtures/harness';
import { START, signIn, signInByLink, simonEmail, useSession } from '../../fixtures/login';
import { type RawRpc, rawRpc } from '../../fixtures/rpc';
import { seed } from '../../fixtures/seed';
import { absencesOf, block, moveTo, openTeam, rowOf, standIn, teamWorld, weekdayOf } from '../../fixtures/team-day';
import { openEpochs } from '../../fixtures/epoch-groups';
import { epochOf, offer } from '../../fixtures/warnings';
import { noticeCount } from '../../fixtures/weekplans';

// UJ-17.S245 to S252, E248 (issue 565, feature epochs, boards DaySheet, OfferingEdit, Modules): the view *Team* of *Tagblatt* on Monday 2026-11-02 at Lernwil with the
// *Orientierungsschule*. Andrea Brunner is the secretary, Lukas Meier and Petra Lang teachers there, Simon Hunziker one of the other site.

const service = TeamDayServiceDefinition;
/** Petra Lang's address. */
const petraEmail = (): string => seed.roster.staff.find((s) => s.name === 'Petra Lang')!.email;
/** The first guardian with an account of Nora (UP-01). */
const noraGuardian = () =>
  seed.roster.guardians.find((g) => g.status === 'ACTIVE' && g.children.split(', ').includes('Norah Keller'))!;
const LESSON = 'Geschichte: Entdeckungen';
const TODAY = day('2026-11-02');

/** The office and Lukas, each with the view open. */
async function both(server: Server, page: Page, newPage: () => Promise<Page>): Promise<{ andrea: Page; lukas: Page }> {
  await teamWorld(server, page);
  const [andrea, lukas] = await Promise.all([newPage(), newPage()]);
  await Promise.all([useSession(andrea, 'andrea'), useSession(lukas, 'lukas')]);
  await openTeam(andrea);
  await openTeam(lukas);
  return { andrea, lukas };
}

/** Petra is not there in W2, entered by the office on the page. */
async function petraAway(andrea: Page): Promise<void> {
  await rowOf(andrea, 'Petra L.').getByTestId('td.edit').click();
  await andrea.getByTestId('td.away.window').nth(1).check();
  await andrea.getByTestId('td.away.save').click();
  await expect(andrea.getByTestId('td.panel')).toHaveCount(0);
}

test.describe('UJ-17 Tagblatt, Team', () => {
  test('who works in Lernwil and who does what when, the PDF says the same, and the view and the place are kept @UJ-17.S245 @phone', async ({
    server,
    page,
    newPage,
    shot,
  }) => {
    await teamWorld(server, page);
    const andrea = await newPage();
    await useSession(andrea, 'andrea');
    await andrea.goto('/modules/daysheet');
    await andrea.getByTestId('td.view.team').click();
    await expect(andrea.getByTestId('td.date')).toHaveValue('2026-11-02');
    await andrea.getByTestId('td.site').selectOption('Lernwil');
    await andrea.getByTestId('td.level').selectOption('Orientierungsschule');

    await expect(block(andrea, 'Petra L.', 2)).toHaveText(LESSON);
    await expect(block(andrea, 'Petra L.', 1)).toHaveText('1 da, nicht eingeteilt');
    await expect(block(andrea, 'Lukas M.', 1)).toHaveText('Holzwerkstatt I');
    await expect(block(andrea, 'Lukas M.', 4)).toHaveText('Mathematik: Prozentrechnen');
    await expect(block(andrea, 'Lukas M.', 5)).toHaveText('Spielhausen · Orientierungsschule');
    for (const n of [4, 5]) await expect(block(andrea, 'Lukas M.', n)).toHaveAttribute('data-look', 'elsewhere');
    await expect(rowOf(andrea, 'Simon H.')).toHaveCount(0);
    await expect(andrea.getByTestId('td.present')).toContainText('Personen sind da');
    await shot('UJ-17.S245', 'DaySheet', andrea);

    const file = await downloadOf(andrea, () => andrea.getByTestId('td.pdf').click());
    expect(file.suggestedFilename()).toBe('tagblatt-team-2026-11-02.pdf');
    const lines = pdfLines(await bytesOf(file));
    for (const text of ['Petra L.', 'Lukas M.', 'Erinnern', 'Notizen für diesen Tag']) expect(lines).toContain(text);
    expect(lines.join(' ')).toContain('Geschichte:');
    expect(lines).not.toContain('Simon H.');

    await andrea.goto('/overview');
    await andrea.goto('/modules/daysheet');
    await expect(andrea.getByTestId('td.site').locator('option:checked')).toHaveText('Lernwil');
    await expect(andrea.getByTestId('td.level').locator('option:checked')).toHaveText('Orientierungsschule');
    await andrea.getByTestId('td.view.children').click();
    await expect(andrea.getByTestId('ds.choose')).toBeVisible();
  });

  test('Petra is not there in W2: the lesson is open, Lukas is free, both see it live, and the staff plan has no absence @UJ-17.S246 @phone', async ({
    server,
    page,
    mail,
    newPage,
    shot,
  }) => {
    const { andrea, lukas } = await both(server, page, newPage);
    const petra = await newPage();
    await signIn(petra, server, mail, petraEmail());
    const before = await noticeCount(petra, server);
    await petraAway(andrea);
    for (const p of [andrea, lukas]) {
      await expect(block(p, 'Petra L.', 2)).toHaveText(`nicht da ${LESSON} offen`);
      await expect(p.getByTestId('td.open.what')).toContainText(LESSON);
      await expect(p.getByTestId('td.open.free')).toContainText('Lukas M.');
    }
    await expect(rowOf(lukas, 'Petra L.').getByTestId('td.edit')).toHaveCount(0);
    await expect(rowOf(lukas, 'Lukas M.').getByTestId('td.edit')).toBeVisible();
    await expect(lukas.getByTestId('td.sub')).toHaveCount(0);
    await shot('UJ-17.S246', 'DaySheet', andrea);
    await server.quiesce();
    expect(await noticeCount(petra, server)).toBe(before);
    expect(await absencesOf(page, server)).toBe(0);
  });

  test('Simon stands in on this day: asked first, marked at both, nothing is open any more, and he alone is told @UJ-17.S247 @phone', async ({
    server,
    page,
    mail,
    newPage,
    shot,
  }) => {
    const { andrea, lukas } = await both(server, page, newPage);
    const [petra, simon] = await Promise.all([newPage(), newPage()]);
    await signIn(petra, server, mail, petraEmail());
    await signIn(simon, server, mail, simonEmail());
    await petraAway(andrea);
    await server.quiesce();
    const before = await Promise.all([petra, simon].map((p) => noticeCount(p, server)));
    await standIn(andrea, 'Simon H.');
    await expect(andrea.getByTestId('td.warning')).toContainText(
      'Simon Hunziker arbeitet laut Einsatzplan am Montagmorgen an einem anderen Ort: Spielhausen · Orientierungsschule. Trotzdem speichern?',
    );
    await expect(andrea.getByTestId('td.open.item')).toHaveCount(1);
    await andrea.getByTestId('td.warning.anyway').click();
    for (const p of [andrea, lukas]) {
      await expect(block(p, 'Petra L.', 2)).toHaveText(`nicht da ${LESSON} vertreten durch Simon H.`);
      await expect(block(p, 'Simon H.', 2)).toHaveText(`${LESSON} (Stv.)`);
      await expect(p.getByTestId('td.open')).toHaveCount(0);
    }
    await block(andrea, 'Simon H.', 2).getByTestId('td.warn').click();
    await expect(andrea.getByTestId('td.warn.text')).toContainText('Simon Hunziker arbeitet laut Einsatzplan');
    await shot('UJ-17.S247', 'DaySheet', andrea);
    await server.quiesce();
    expect(await Promise.all([petra, simon].map((p) => noticeCount(p, server)))).toEqual([before[0], before[1]! + 1]);
  });

  test('Lukas enters a meeting with Petra: it stands in both rows and under her Termine, and she is told @UJ-17.S248 @phone', async ({
    server,
    page,
    mail,
    newPage,
    shot,
  }) => {
    const { andrea, lukas } = await both(server, page, newPage);
    const petra = await newPage();
    await signIn(petra, server, mail, petraEmail());
    const before = await noticeCount(petra, server);
    await lukas.getByTestId('td.meeting.new').click();
    await lukas.getByTestId('td.meeting.title').fill('Besprechung');
    await lukas.getByTestId('td.meeting.from').fill('16:00');
    await lukas.getByLabel('Petra L.', { exact: true }).check();
    await shot('UJ-17.S248', 'DaySheet', lukas);
    await lukas.getByTestId('td.meeting.save').click();
    for (const p of [lukas, andrea]) {
      await expect(rowOf(p, 'Lukas M.').getByTestId('td.remind')).toContainText('16:00 Besprechung mit Petra L.');
      await expect(rowOf(p, 'Petra L.').getByTestId('td.remind')).toContainText('16:00 Besprechung mit Lukas M.');
    }
    await server.quiesce();
    expect(await noticeCount(petra, server)).toBe(before + 1);
    await petra.goto('/dates');
    await expect(petra.getByText('Besprechung', { exact: true })).toBeVisible();
  });

  test('Andrea writes the note of the day and Lukas his own: both read both live, and the other site has none @UJ-17.S249 @phone', async ({
    server,
    page,
    newPage,
    shot,
  }) => {
    const { andrea, lukas } = await both(server, page, newPage);
    await andrea.getByTestId('td.dayNote').fill('Feueralarm um 10 Uhr');
    await andrea.getByTestId('td.dayNote.save').click();
    await expect(lukas.getByTestId('td.dayNote.text')).toHaveText('Feueralarm um 10 Uhr');
    await expect(lukas.getByTestId('td.dayNote')).toHaveCount(0);
    await rowOf(lukas, 'Lukas M.').getByTestId('td.edit').click();
    await lukas.getByTestId('td.note').fill('Schlüssel mitnehmen');
    await shot('UJ-17.S249', 'DaySheet', lukas);
    await lukas.getByTestId('td.note.save').click();
    await expect(rowOf(andrea, 'Lukas M.').getByTestId('td.personNote')).toHaveText('Schlüssel mitnehmen');
    // Karin writes too while Andrea has her own text open: Andrea sees both, and nothing is lost before she chooses.
    const karin = await newPage();
    await useSession(karin, 'karin');
    await openTeam(karin);
    await andrea.getByTestId('td.dayNote').fill('Feueralarm um 11 Uhr');
    await karin.getByTestId('td.dayNote').fill('Kein Feueralarm');
    await karin.getByTestId('td.dayNote.save').click();
    await expect(andrea.getByTestId('td.newer.text')).toHaveText('Kein Feueralarm');
    await expect(andrea.getByTestId('td.dayNote')).toHaveValue('Feueralarm um 11 Uhr');
    await andrea.getByTestId('td.dayNote.save').click();
    await expect(andrea.getByTestId('td.notSaved')).toContainText('Jemand hat inzwischen etwas geändert');
    await expect(lukas.getByTestId('td.dayNote.text')).toHaveText('Kein Feueralarm');
    await shot('UJ-17.S249', 'DaySheet', andrea);
    await andrea.getByTestId('td.newer.keep').click();
    await andrea.getByTestId('td.dayNote.save').click();
    await expect(lukas.getByTestId('td.dayNote.text')).toHaveText('Feueralarm um 11 Uhr');
    await andrea.getByTestId('td.site').selectOption('Spielhausen');
    await expect(rowOf(andrea, 'Simon H.')).toBeVisible();
    await expect(andrea.getByTestId('td.dayNote')).toHaveValue('');
  });

  test('Lukas moves an offering to a day he does not work: asked first, Abbrechen saves nothing, Trotzdem speichern does @UJ-17.S250 @phone', async ({
    server,
    page,
    newPage,
    shot,
  }) => {
    const { offering, module } = await teamWorld(server, page);
    const lukas = await newPage();
    await useSession(lukas, 'lukas');
    await lukas.goto(`/modules/${module}/offer?offering=${offering}`);
    const slot = lukas.getByTestId('offeringEdit.slot');
    await expect(slot).toContainText('Mo');
    await lukas.getByTestId('offeringEdit.cell.2.1').click();
    await expect(slot).toContainText('Di');
    const question = lukas.getByTestId('offeringEdit.unfit');
    const save = lukas.getByTestId('offeringEdit.saveChange');
    await save.click();
    await expect(question).toContainText(
      'Lukas Meier arbeitet laut Einsatzplan am Dienstagmorgen nicht. Trotzdem speichern?',
    );
    await shot('UJ-17.S250', 'OfferingEdit', lukas);
    await question.getByTestId('td.warning.cancel').click();
    await expect(question).toHaveCount(0);
    expect(await weekdayOf(page, server, offering)).toBe(1);

    await save.click();
    await question.getByTestId('td.warning.anyway').click();
    await expect(lukas.getByTestId('offeringEdit.status')).toHaveText('Gespeichert.');
    expect(await weekdayOf(page, server, offering)).toBe(2);
    await lukas.getByTestId('offeringEdit.message').fill('Neuer Tag');
    await save.click();
    await expect(lukas.getByTestId('offeringEdit.message')).toHaveValue('');
    await expect(question).toHaveCount(0);
  });

  test('Claudia of the care staff stands in: she checks the children of this lesson in on the view Team, and the sheet of the children stays closed @UJ-17.S251 @phone', async ({
    server,
    page,
    mail,
    newPage,
    shot,
  }) => {
    const { history } = await teamWorld(server, page);
    const [andrea, claudia] = await Promise.all([newPage(), newPage()]);
    await useSession(andrea, 'andrea');
    await signIn(claudia, server, mail, seed.people.claudia.email);
    await openTeam(andrea);
    await openTeam(claudia);
    await petraAway(andrea);
    await expect(claudia.getByTestId('td.checks')).toHaveCount(0);
    await standIn(andrea, 'Claudia S.');
    await expect(andrea.getByTestId('td.open')).toHaveCount(0);
    const checks = claudia.getByTestId('td.checks');
    await expect(checks.getByTestId('mc.title')).toHaveText(LESSON);
    const tick = checks.getByTestId('mc.tick').first();
    await tick.click();
    await expect(tick).toHaveAttribute('aria-checked', 'true');
    await expect(checks.getByTestId('mc.by').first()).toContainText('Claudia Schmid');
    await shot('UJ-17.S251', 'DaySheet', claudia);
    await server.quiesce();
    const before = await noticeCount(claudia, server);
    await moveTo(page, server, history, 2);
    await expect(checks).toHaveCount(0);
    await server.quiesce();
    expect(await noticeCount(claudia, server)).toBe(before);
    await claudia.goto('/modules/daysheet');
    await expect(claudia).toHaveURL(START);
  });

  test('Lukas releases a draft from the list of modules: the same question comes first, and nothing is released before Trotzdem speichern @UJ-17.S252 @phone', async ({
    server,
    page,
    newPage,
    shot,
  }) => {
    const { module } = await teamWorld(server, page);
    const lukas = await newPage();
    await useSession(lukas, 'lukas');
    const admin = await rawRpc(page.request, server.url);
    try {
      const epochId = (await epochOf(admin, 3)).id;
      const tuesday = { epochId, weekday: 2, firstWindow: 1, lastWindow: 1, groupLabel: 'G2' };
      await offer(admin, module, 'Lukas Meier', tuesday, false);
    } finally {
      admin.close();
    }
    await lukas.goto('/modules');
    const math = lukas.getByTestId('modules.card').filter({
      has: lukas.getByTestId('modules.card.title').getByText('Mathematik: Prozentrechnen', { exact: true }),
    });
    const release = (await openEpochs(math)).getByTestId('modules.card.release');
    await release.click();
    const question = math.getByTestId('modules.card.unfit');
    await expect(question).toContainText(
      'Lukas Meier arbeitet laut Einsatzplan am Dienstagmorgen nicht. Trotzdem speichern?',
    );
    await shot('UJ-17.S252', 'Modules', lukas);
    await question.getByTestId('td.warning.cancel').click();
    await expect(question).toHaveCount(0);
    await expect(release).toBeVisible();
    await release.click();
    await question.getByTestId('td.warning.anyway').click();
    await expect(lukas.getByTestId('modules.toast')).toContainText('ist freigegeben');
    await expect(question).toHaveCount(0);
  });

  test('a mother and a student get neither the page nor the day, a teacher enters nothing for others @UJ-17.E248', async ({
    server,
    page,
    mail,
    newPage,
    shot,
  }) => {
    const { andrea, lukas } = await both(server, page, newPage);
    const [mirjam, student] = await Promise.all([newPage(), newPage()]);
    await signInByLink(mirjam, server, mail, noraGuardian().email);
    await signInByLink(
      student,
      server,
      mail,
      seed.roster.students.find((s) => s.status === 'ACTIVE' && s.grade >= 9)!.email,
    );
    const refused = async (call: (rpc: RawRpc) => Promise<unknown>, who: Page) => {
      const rpc = await rawRpc(who.request, server.url);
      try {
        const error = await call(rpc).then(
          () => undefined,
          (e: unknown) => e,
        );
        expect((error as GrpcError | undefined)?.code).toBe(GrpcStatus.PERMISSION_DENIED);
      } finally {
        rpc.close();
      }
    };
    const ask = { epochId: '', date: TODAY, siteId: '', levelId: '' };
    for (const p of [mirjam, student]) {
      await p.goto('/modules/daysheet/team');
      await expect(p).toHaveURL(START);
      await refused((r) => firstValueFrom(r.transport.request(service, service.methods.getTeamDay, ask)), p);
      await refused(
        (r) => firstValueFrom(r.transport.request(service, service.methods.getTeamDayPdf, { day: ask })),
        p,
      );
    }
    const petra = (await rowOf(andrea, 'Petra L.').getAttribute('data-person'))!;
    const siteId = await andrea.getByTestId('td.site').inputValue();
    const levelId = await andrea.getByTestId('td.level').inputValue();
    const note = { idempotencyKey: crypto.randomUUID(), date: TODAY, text: 'x', expectedVersion: 0n };
    for (const about of [
      { userId: petra, siteId: '', levelId: '' },
      { userId: '', siteId, levelId },
    ])
      await refused(
        (r) => firstValueFrom(r.transport.request(service, service.methods.saveTeamNote, { ...note, ...about })),
        lukas,
      );
    await refused(
      (r) =>
        firstValueFrom(
          r.transport.request(service, service.methods.setTeamAway, {
            idempotencyKey: crypto.randomUUID(),
            date: TODAY,
            personId: petra,
            wholeDay: true,
            times: [],
            seen: '',
          }),
        ),
      lukas,
    );
    await refused(
      (r) =>
        firstValueFrom(
          r.transport.request(service, service.methods.saveSubstitute, {
            idempotencyKey: crypto.randomUUID(),
            date: TODAY,
            dutyId: petra,
            replacedId: petra,
            personId: petra,
            seen: '',
            anyway: false,
          }),
        ),
      lukas,
    );
    await expect(lukas.getByTestId('td.dayNote')).toHaveCount(0);
    await shot('UJ-17.E248', 'DaySheet', lukas);
  });
});
