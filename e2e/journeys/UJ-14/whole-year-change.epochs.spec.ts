import { firstValueFrom } from 'rxjs';
import { GovernanceServiceDefinition } from '../../../frontend/src/gen/schulkern/core/v1/governance';
import { EnrolmentStatus, PlanServiceDefinition } from '../../../frontend/src/gen/schulkern/epochs/v1/plans';
import { expect, test } from '../../fixtures';
import { option, showDay } from '../../fixtures/behalf';
import { withRpc } from '../../fixtures/catalog';
import { CatalogServiceDefinition as catalog } from '../../../frontend/src/gen/schulkern/epochs/v1/catalog';
import { NORA } from '../../fixtures/coach';
import { signIn, signInByLink, storedFactor, useSession } from '../../fixtures/login';
import { noraAccepts } from '../../fixtures/planner';
import { seriesAudit } from '../../fixtures/series';
import { mailFor } from '../../fixtures/mail';
import { noticeList } from '../../fixtures/unlock';
import {
  accept,
  danielEmail,
  enrolFor,
  enrolOnce,
  enrolSeriesFor,
  heldIn,
  noraGuardian,
  removeFromSeries,
  waitingFor,
  wholeYearWorld,
} from '../../fixtures/whole-year';
import { seed } from '../../fixtures/seed';
import { setDay, setYearPlanning } from '../../fixtures/year-planning';
import { moveWindow, studentId } from '../../fixtures/warnings';
import type { Page } from '@playwright/test';
import type { Server } from '../../fixtures/harness';
import type { Mail } from '../../fixtures/mail';

// UJ-14.S30, E27, E28: a whole-year series with enrolments changes (slice 2D.24, feature epochs, board OfferingEdit;
// REQ-CUST-ACAD-047, ADR-27): a later epoch is added and enrols the students, the mark is cleared and the enrolments stay,
// and the maximum of the series is one for all its offerings, with places that are settled after the one draw.

const STATUS = EnrolmentStatus;

/** Lukas Meier's address (the coach of Nora, Jonas, Elin and Mia). */
const lukasEmail = (): string => seed.roster.staff.find((s) => s.name === 'Lukas Meier')!.email;

/** The state of a student's enrolment in each of the epochs of *Theater* ('–' for none), one raw read per epoch. */
async function statesIn(
  page: Page,
  server: Server,
  epochs: Record<number, string>,
  student: string,
  numbers: number[],
): Promise<string[]> {
  return withRpc(page, server, async (rpc) => {
    const out: string[] = [];
    for (const n of numbers) {
      const got = await firstValueFrom(
        rpc.transport.request(PlanServiceDefinition, PlanServiceDefinition.methods.getPlan, {
          studentId: student,
          epochId: epochs[n]!,
        }),
      );
      const held = got.plan!.enrolments;
      out.push(held.length === 0 ? '–' : STATUS[held[0]!.status]!.replace('ENROLMENT_STATUS_', ''));
    }
    return out;
  });
}

/** The series form of an offering of *Theater*, open in the change form of the teacher's page. */
async function openSeries(page: Page, moduleId: string, offeringId: string): Promise<void> {
  await page.goto(`/modules/${moduleId}/offer?offering=${offeringId}`);
  await page.getByTestId('offeringEdit.reopen').click();
  await page.getByTestId('offeringEdit.series.open').click();
}

/** Nora, enrolled on 2026-08-20 in the whole-year series Theater of Epochs 1–`last`, her Epoch 1 entry accepted by Lukas Meier. */
async function noraInTheater(
  server: Server,
  mail: Mail,
  page: Page,
  newPage: () => Promise<Page>,
  last: number,
  day: string,
) {
  await setDay(server, '2026-08-20');
  const office = await newPage();
  await useSession(office, 'karin');
  const world = await withRpc(office, server, async (admin) => {
    await setYearPlanning(admin, '2026-08-17');
    return wholeYearWorld(admin, true, { linkTo: last });
  });
  await noraAccepts(office, page, server, mail);
  await enrolOnce(page, server, world.theater[2]!);
  const lukas = await newPage();
  await useSession(lukas, 'lukas');
  await accept(lukas, server, (await waitingFor(lukas, server))[0]!);
  await setDay(server, day);
  // The session of August has run out on the test clock: Nora and her mother sign in again.
  const nora = await newPage();
  await signInByLink(nora, server, mail, NORA.email);
  const mother = await newPage();
  await signInByLink(mother, server, mail, noraGuardian().email);
  const daniel = await newPage();
  await signIn(daniel, server, mail, danielEmail());
  await server.quiesce();
  return { world, office, lukas, nora, mother, daniel };
}

test.describe('UJ-14 a whole-year series with enrolments changes', () => {
  test('on 2026-11-02 Daniel Ryser adds Epoch 5 to Theater: Nora is enrolled in it at once, Nora, her mother and Lukas Meier are told, one audit row each, her planner follows live @UJ-14.S30 @phone', async ({
    page,
    server,
    mail,
    newPage,
    shot,
  }) => {
    const w = await noraInTheater(server, mail, page, newPage, 4, '2026-11-02');
    expect(await heldIn(w.nora, server, w.world.epochs[5]!)).toEqual([]);
    const before = {
      nora: await noticeList(w.nora),
      mother: await noticeList(w.mother),
      lukas: await noticeList(w.lukas),
      daniel: await noticeList(w.daniel),
    };
    const sent = (await mail.to(noraGuardian().email)).length;

    // Nora has her Epoch 5 planner open in her own context (Epoch 1 is over, so Epoch 5 is the fourth tab).
    await w.nora.goto('/plan');
    await w.nora.getByTestId('plan.epoch').nth(3).click();
    await expect(w.nora.getByTestId('plan.epoch').nth(3)).toHaveAttribute('aria-pressed', 'true');
    await showDay(w.nora, 4);
    await expect(option(w.nora, 4, 4, 'Theater')).toHaveAttribute('aria-checked', 'false');

    await openSeries(w.daniel, w.world.module, w.world.theater[1]!);
    await expect(w.daniel.getByTestId('offeringEdit.series.choice')).toHaveCount(4);
    await w.daniel.getByTestId('offeringEdit.series.choice').nth(3).check();
    await expect(w.daniel.getByTestId('offeringEdit.series.joinHint')).toHaveText(
      '1 eingeschriebene Person wird auch in Epoche 5 eingeschrieben.',
    );
    await shot('UJ-14.S30', 'OfferingEdit', w.daniel);
    await w.daniel.getByTestId('offeringEdit.series.save').click();
    await expect(w.daniel.getByTestId('offeringEdit.series.line')).toHaveText(
      'Reihe: Epoche 1 – 5 · Nur für alle Epochen',
    );

    // Nora holds Epoch 5, entered by Daniel Ryser; one audit row for the series and one for the enrolment.
    const held = await heldIn(w.nora, server, w.world.epochs[5]!);
    expect(held.map((e) => [e.offeringId, e.status, e.enteredBy])).toEqual([
      [w.world.theater[5], STATUS.ENROLMENT_STATUS_CONFIRMED, 'Daniel Ryser'],
    ]);
    expect(await seriesAudit(w.office, server)).toEqual([' → 1–4*', '1–4* → 1–5*']);
    const rows = await withRpc(w.office, server, (rpc) =>
      firstValueFrom(
        rpc.transport.request(GovernanceServiceDefinition, GovernanceServiceDefinition.methods.listAuditEntries, {
          from: undefined,
          to: undefined,
          actorUserId: '',
          actions: ['ENROLLED_ON_BEHALF'],
          overridesOnly: false,
          pageToken: '',
          limit: 0,
        }),
      ),
    );
    expect(rows.entries.filter((e) => e.after.startsWith('Theater'))).toHaveLength(1);

    // Her planner follows live; Nora, her mother and her coach are told once, Daniel Ryser, who did it, not.
    await expect(option(w.nora, 4, 4, 'Theater')).toHaveAttribute('aria-checked', 'true');
    await server.quiesce();
    const text = `«Theater» geht weiter: ${NORA.firstName} ist auch in Epoche 5 eingeschrieben (Do 13:30–15:45).`;
    for (const [who, page] of [
      ['nora', w.nora],
      ['mother', w.mother],
      ['lukas', w.lukas],
    ] as const) {
      const now = await noticeList(page);
      expect(now, who).toContain(text);
      expect(
        now.filter((t) => t === text),
        who,
      ).toHaveLength(1);
      expect(now.length, who).toBe(before[who].length + 1);
    }
    expect(await noticeList(w.daniel)).toEqual(before.daniel);
    // The neutral email of the mother names no child and no module.
    const mails = await mail.to(noraGuardian().email);
    expect(mails.length).toBe(sent + 1);
    expect(JSON.stringify(mails.at(-1)!)).not.toContain('Theater');
  });

  test('on 2026-08-24 Daniel Ryser switches off Nur für alle Epochen: Nora stays enrolled in all five epochs as plain enrolments, she can remove single epochs again, three people are told @UJ-14.E27', async ({
    page,
    server,
    mail,
    newPage,
    shot,
  }) => {
    await setDay(server, '2026-08-20');
    const office = await newPage();
    await useSession(office, 'karin');
    const world = await withRpc(office, server, async (admin) => {
      await setYearPlanning(admin, '2026-08-17');
      return wholeYearWorld(admin);
    });
    await noraAccepts(office, page, server, mail);
    await enrolOnce(page, server, world.theater[2]!);
    const lukas = await newPage();
    await useSession(lukas, 'lukas');
    await accept(lukas, server, (await waitingFor(lukas, server))[0]!);
    await setDay(server, '2026-08-24');
    const nora = await newPage();
    await signInByLink(nora, server, mail, NORA.email);
    const mother = await newPage();
    await signInByLink(mother, server, mail, noraGuardian().email);
    const daniel = await newPage();
    await signIn(daniel, server, mail, danielEmail());
    await server.quiesce();
    const before = {
      nora: await noticeList(nora),
      mother: await noticeList(mother),
      lukas: await noticeList(lukas),
      daniel: await noticeList(daniel),
    };

    // Her Epoch 4 planner has Theater with the mark and no way to stop.
    await nora.goto('/plan');
    await nora.getByTestId('plan.epoch').nth(3).click();
    await expect(nora.getByTestId('plan.epoch').nth(3)).toHaveAttribute('aria-pressed', 'true');
    await showDay(nora, 4);
    await expect(option(nora, 4, 4, 'Theater').getByTestId('plan.option.whole')).toBeVisible();

    await openSeries(daniel, world.module, world.theater[1]!);
    await daniel.getByTestId('offeringEdit.series.whole').uncheck();
    await expect(daniel.getByTestId('offeringEdit.series.keepHint')).toHaveText(
      '1 eingeschriebene Person bleibt in allen Epochen eingeschrieben und kann einzelne Epochen wieder selbst entfernen.',
    );
    await shot('UJ-14.E27', 'OfferingEdit', daniel);
    await daniel.getByTestId('offeringEdit.series.save').click();
    await expect(daniel.getByTestId('offeringEdit.series.line')).toHaveText('Reihe: Epoche 1 – 5');

    // Five plain enrolments, all CONFIRMED; one audit row; her planner no longer holds her to the whole year, live.
    for (const n of [1, 2, 3, 4, 5]) {
      expect((await heldIn(nora, server, world.epochs[n]!)).map((e) => [e.offeringId, e.status])).toEqual([
        [world.theater[n], STATUS.ENROLMENT_STATUS_CONFIRMED],
      ]);
    }
    expect(await seriesAudit(office, server)).toEqual([' → 1–5*', '1–5* → 1–5']);
    await expect(option(nora, 4, 4, 'Theater').getByTestId('plan.option.series')).toHaveText('Reihe: Epoche 1 – 5');
    await expect(option(nora, 4, 4, 'Theater').getByTestId('plan.option.whole')).toHaveCount(0);

    // Told once each: Nora, her mother and Lukas Meier; Daniel Ryser, who did it and is the only teacher, is not.
    await server.quiesce();
    const text = `«Theater» gilt nicht mehr nur für alle Epochen: ${NORA.firstName} bleibt in Epoche 1–5 eingeschrieben und kann einzelne Epochen entfernen.`;
    for (const [who, p] of [
      ['nora', nora],
      ['mother', mother],
      ['lukas', lukas],
    ] as const) {
      const now = await noticeList(p);
      expect(now, who).toContain(text);
      expect(
        now.filter((t) => t === text),
        who,
      ).toHaveLength(1);
      expect(now.length, who).toBe(before[who].length + 1);
    }
    expect(await noticeList(daniel)).toEqual(before.daniel);
  });

  test('on 2026-10-20 the maximum of the Theater series is one for all offerings: after the one draw the places are settled, the waitlist moves up only when every offering has a place, one epoch can be freed alone @UJ-14.E28', async ({
    page,
    server,
    mail,
    launch, // before newPage: its server closes after the pages of the test
    newPage,
    shot,
  }) => {
    await setDay(server, '2026-08-10');
    const office = await newPage();
    await useSession(office, 'karin');
    const world = await withRpc(office, server, async (admin) => wholeYearWorld(admin, true, { from: 2, max: 2 }));
    await setDay(server, '2026-08-20');
    await withRpc(office, server, async (admin) => {
      await setYearPlanning(admin, '2026-08-17');
      // Saving the window queues the draw of Epoch 2, the earliest window of the series that has not closed.
      await moveWindow(admin, 2, '2026-09-28', '2026-10-09');
    });
    await noraAccepts(office, page, server, mail);
    const lukas = await newPage();
    await useSession(lukas, 'lukas');
    const ids = await withRpc(lukas, server, async (rpc) => ({
      nora: await studentId(rpc, NORA.name),
      jonas: await studentId(rpc, 'Jonas Flury'),
      finn: await studentId(rpc, 'Finn Gerber'),
      mia: await studentId(rpc, 'Mia Roth'),
      tim: await studentId(rpc, 'Tim Aebi'),
    }));
    // Three students ask for the places (their coach enters them): each is REQUESTED in all four offerings.
    for (const id of [ids.jonas, ids.finn, ids.mia]) await enrolFor(lukas, server, world.theater[2]!, id);
    // One raw call per read: the tickets of one person are rate limited.
    const states = (student: string) =>
      withRpc(lukas, server, async (rpc) => {
        const out: string[] = [];
        for (const n of [2, 3, 4, 5]) {
          const got = await firstValueFrom(
            rpc.transport.request(PlanServiceDefinition, PlanServiceDefinition.methods.getPlan, {
              studentId: student,
              epochId: world.epochs[n]!,
            }),
          );
          const held = got.plan!.enrolments;
          out.push(held.length === 0 ? '–' : STATUS[held[0]!.status]!.replace('ENROLMENT_STATUS_', ''));
        }
        return out;
      });
    const all = (state: string) => [state, state, state, state];
    expect(await states(ids.jonas)).toEqual(all('REQUESTED'));
    // The window of Epoch 2 closes: the one draw of the series runs; one student is left on the waitlist, in all four.
    await setDay(server, '2026-10-09', '18:00');
    await server.quiesce();
    // The session of August has run out on the test clock: the page signs in again by its refresh before the raw calls.
    await lukas.goto('/');
    const first = { jonas: await states(ids.jonas), finn: await states(ids.finn), mia: await states(ids.mia) };
    const waitlisted = (Object.keys(first) as (keyof typeof first)[]).filter((name) => first[name][0] === 'WAITLISTED');
    expect(waitlisted).toHaveLength(1);
    for (const name of Object.keys(first) as (keyof typeof first)[])
      expect(first[name], name).toEqual(all(waitlisted.includes(name) ? 'WAITLISTED' : 'CONFIRMED'));
    const last = ids[waitlisted[0]!];
    const kept = [ids.jonas, ids.finn, ids.mia].filter((id) => id !== last);

    // On 2026-10-20 Nora enrols in the whole series with the raw RPC (the late one of the story): Epoch 2 waits for a decision
    // (its window has closed), and the places are settled, so the others wait behind the waitlisted student.
    await setDay(server, '2026-10-20');
    await lukas.goto('/');
    const nora = await newPage();
    await signInByLink(nora, server, mail, NORA.email);
    expect(await enrolSeriesFor(nora, server, world.theater[2]!, ids.nora, 2)).toEqual([2, 3, 4, 5]);
    expect(await states(ids.nora)).toEqual(['PENDING', 'WAITLISTED', 'WAITLISTED', 'WAITLISTED']);
    await server.quiesce();
    const told = (await noticeList(lukas)).length;

    // Daniel Ryser enters the maximum 3 in Epoch 3: all four offerings have it and the waitlisted student moves up in all of them.
    const daniel = await newPage();
    await signIn(daniel, server, mail, danielEmail());
    const maxima = () =>
      withRpc(daniel, server, async (rpc) => {
        const out: number[] = [];
        for (const n of [2, 3, 4, 5]) {
          const got = await firstValueFrom(
            rpc.transport.request(catalog, catalog.methods.getOffering, { offeringId: world.theater[n]! }),
          );
          out.push(got.offering!.fields!.maxParticipants);
        }
        return out;
      });
    const enter = async (max: string, step: boolean) => {
      await daniel.goto(`/modules/${world.module}/offer?offering=${world.theater[3]!}`);
      await daniel.getByTestId('offeringEdit.reopen').click();
      await expect(daniel.getByRole('heading', { level: 1 })).toHaveText('Angebot ändern');
      await daniel.getByTestId('offeringEdit.max').fill(max);
      await expect(daniel.getByTestId('offeringEdit.max.series')).toHaveText(
        'Die Höchstzahl gilt für alle Angebote der Reihe.',
      );
      if (step) await shot('UJ-14.E28', 'OfferingEdit', daniel);
      await daniel.getByTestId('offeringEdit.saveChange').click();
      await expect(daniel.getByTestId('offeringEdit.status')).toHaveText('Gespeichert.');
    };
    await enter('3', true);
    expect(await maxima()).toEqual([3, 3, 3, 3]);
    expect(await states(last)).toEqual(all('CONFIRMED'));
    expect(await states(ids.nora)).toEqual(['PENDING', 'WAITLISTED', 'WAITLISTED', 'WAITLISTED']);
    await server.quiesce();
    expect((await noticeList(lukas)).length).toBe(told + 1);

    // The maximum 4: Nora, whose Epoch 2 enrolment still waits for a decision, is skipped.
    await enter('4', false);
    expect(await maxima()).toEqual([4, 4, 4, 4]);
    expect(await states(ids.nora)).toEqual(['PENDING', 'WAITLISTED', 'WAITLISTED', 'WAITLISTED']);
    // Lukas Meier accepts her Epoch 2 entry: she takes the free place in all four.
    await accept(lukas, server, (await waitingFor(lukas, server))[0]!);
    expect(await states(ids.nora)).toEqual(all('CONFIRMED'));
    // He enters Tim on his behalf, his own entry accepted in the same step: every place is taken, so he waits in all four.
    await enrolFor(lukas, server, world.theater[2]!, ids.tim);
    expect(await states(ids.tim)).toEqual(all('WAITLISTED'));
    // He removes one confirmed student from Epoch 4 only: that place stays free for that epoch, and Tim stays on the waitlist in every epoch.
    expect(await removeFromSeries(lukas, server, kept[0]!, world.theater[2]!, 4, true, 'Klassenlager')).toEqual([4]);
    expect(await states(kept[0]!)).toEqual(['CONFIRMED', 'CONFIRMED', '–', 'CONFIRMED']);
    expect(await states(ids.tim)).toEqual(all('WAITLISTED'));
    await server.quiesce();

    // On a second clone the Theater series has no maximum and Nora, Jonas and Elin are CONFIRMED in it. After the last window of its
    // epochs closed (2027-04-19) Daniel Ryser sets the maximum 2: nobody changes and no draw is queued, and the places are settled,
    // so Mia, whom Lukas Meier enters on her behalf and accepts in the same step, waits in Epochs 4 and 5, the epochs not ended.
    const other = await launch();
    const on = { baseURL: other.url };
    await setDay(other, '2026-08-10');
    const office2 = await newPage(on);
    await useSession(office2, 'karin');
    const plain = await withRpc(office2, other, async (admin) => wholeYearWorld(admin, true, { from: 2 }));
    await setDay(other, '2026-08-20');
    await withRpc(office2, other, (admin) => setYearPlanning(admin, '2026-08-17'));
    const coach = await newPage(on);
    await useSession(coach, 'lukas');
    const people = await withRpc(coach, other, async (rpc) => ({
      nora: await studentId(rpc, NORA.name),
      jonas: await studentId(rpc, 'Jonas Flury'),
      elin: await studentId(rpc, 'Elin Bucher'),
      mia: await studentId(rpc, 'Mia Roth'),
    }));
    for (const id of [people.nora, people.jonas, people.elin]) await enrolFor(coach, other, plain.theater[2]!, id);
    const numbers = [2, 3, 4, 5];
    for (const id of [people.nora, people.jonas, people.elin])
      expect(await statesIn(coach, other, plain.epochs, id, numbers)).toEqual(all('CONFIRMED'));
    await setDay(other, '2027-04-19');
    // The sessions of August have run out by 2027: the coach and the teacher sign in for real.
    const lukas2 = await newPage(on);
    storedFactor(other, 'lukas', lukasEmail());
    await signIn(lukas2, other, mailFor(other.database), lukasEmail());
    const teacher = await newPage(on);
    await signIn(teacher, other, mailFor(other.database), danielEmail());
    await teacher.goto(`/modules/${plain.module}/offer?offering=${plain.theater[3]!}`);
    await teacher.getByTestId('offeringEdit.reopen').click();
    await expect(teacher.getByRole('heading', { level: 1 })).toHaveText('Angebot ändern');
    await teacher.getByTestId('offeringEdit.max').fill('2');
    await expect(teacher.getByTestId('offeringEdit.max.series')).toHaveText(
      'Die Höchstzahl gilt für alle Angebote der Reihe.',
    );
    // Two is below the three confirmed students: a capacity override, saved with its reason; nobody loses a place.
    await teacher.getByTestId('offeringEdit.capacity.reason').fill('Nur zwei Gruppen');
    await teacher.getByTestId('offeringEdit.saveChange').click();
    await expect(teacher.getByTestId('offeringEdit.status')).toHaveText('Gespeichert.');
    await other.quiesce();
    for (const id of [people.nora, people.jonas, people.elin])
      expect(await statesIn(lukas2, other, plain.epochs, id, numbers), 'nobody changes with the new maximum').toEqual(
        all('CONFIRMED'),
      );
    const drawn = await withRpc(teacher, other, async (rpc) =>
      firstValueFrom(rpc.transport.request(catalog, catalog.methods.getOffering, { offeringId: plain.theater[4]! })),
    );
    expect(drawn.offering!.drawn, 'no draw of the series').toBe(false);
    await enrolFor(lukas2, other, plain.theater[4]!, people.mia);
    await other.quiesce();
    expect(await statesIn(lukas2, other, plain.epochs, people.mia, [4, 5])).toEqual(['WAITLISTED', 'WAITLISTED']);
  });
});
