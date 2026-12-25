import type { Page } from '@playwright/test';
import { expect, test } from '../../fixtures';
import { withRpc } from '../../fixtures/catalog';
import { NORA, coachWorld, type CoachWorld } from '../../fixtures/coach';
import { DONE, closingWeek, entry, record, recordAllBut } from '../../fixtures/completions';
import { ELIN } from '../../fixtures/decide';
import {
  EPOCH3_FIRST_DAY,
  FAILED_PRECONDITION,
  PERMISSION_DENIED,
  notifyParents,
  onTheDay,
  signedIn,
} from '../../fixtures/evaluation';
import type { Server } from '../../fixtures/harness';
import { useSession } from '../../fixtures/login';
import type { Mail } from '../../fixtures/mail';
import { seed } from '../../fixtures/seed';
import { decideSelf, proposeSelf } from '../../fixtures/self';
import { noticeList } from '../../fixtures/unlock';
import { enrolFor, studentIds } from '../../fixtures/week';
import { PETRA } from '../../fixtures/weekplans';

// UJ-16.S55, E45 (slice 2F.10, feature epochs, boards CoachPlans and Notifications; REQ-CUST-ACAD-018, REQ-CUST-COMM-005): once every
// completion of Nora's Epoch 2 is recorded her coach tells her parents with *Eltern benachrichtigen*, at most once.

const first = NORA.name.split(' ')[0]!;
const TOLD = `Die Abschlüsse von ${first} in Epoche 2 sind eingetragen.`;
const done = (texts: string[]) => texts.filter((t) => t.includes('sind eingetragen'));

/** After UJ-15.S46: all of Nora's Epoch 2 is recorded, Theater last by the school admin on 2026-12-17; the day is 2026-12-18. */
async function noraRecorded(
  server: Server,
  mail: Mail,
  newPage: () => Promise<Page>,
  before?: (w: CoachWorld) => Promise<void>,
): Promise<CoachWorld> {
  const w = await coachWorld(server, mail, newPage);
  const self = await proposeSelf(w.nora, server, { title: 'Solar-Wetterstation', tenths: 15 });
  await decideSelf(w.lukas, server, self, true);
  await before?.(w);
  await closingWeek(server, w.office);
  await recordAllBut(w, server, 'theater', self);
  await onTheDay(server, '2026-12-17T10:40:00+01:00');
  await record(w.office, server, w.world.offerings['theater']!, [entry(w.studentIds.nora, DONE)]);
  await onTheDay(server, '2026-12-18T08:15:00+01:00');
  return w;
}

test.describe('UJ-16 Eltern benachrichtigen', () => {
  test('Lukas clicks Eltern benachrichtigen in Nora’s plan: her mother gets one notice, the plan says when and by whom, and the first day of Epoch 3 sends no second one @UJ-16.S55 @phone', async ({
    server,
    mail,
    newPage,
    shot,
  }) => {
    const w = await noraRecorded(server, mail, newPage);
    const lukas = w.lukas;
    const [nora, mirjam] = await Promise.all([
      signedIn(newPage, server, mail, seed.people.nora.email),
      signedIn(newPage, server, mail, seed.people.mirjam.email),
    ]);
    const [ofNora, ofLukas, ofMirjam] = await Promise.all([nora, lukas, mirjam].map(noticeList));
    const before = { nora: ofNora!, lukas: ofLukas!, mirjam: ofMirjam! };

    await lukas.goto(`/coachees?student=${w.studentIds.nora}&epoch=${w.world.epoch}`);
    const card = lukas.getByTestId('coach.done');
    await expect(card.getByTestId('coach.done.chip')).toHaveText('Eingetragen');
    await expect(card.getByTestId('coach.done.line')).toHaveText(
      'Abschlüsse eingetragen · Eltern noch nicht benachrichtigt',
    );
    await expect(card.getByTestId('coach.done.auto')).toContainText('am 04.01.2027, dem ersten Tag der Epoche 3');
    await expect(card.getByTestId('coach.done.tells')).toContainText('Mirjam Keller');
    await shot('UJ-16.S55', 'CoachPlans', lukas);
    await card.getByTestId('coach.done.notify').click();
    await expect(card.getByTestId('coach.done.line')).toHaveText('Eltern benachrichtigt am 18.12.2026 von Lukas Meier');
    await expect(card.getByTestId('coach.done.notify')).toHaveCount(0);
    await shot('UJ-16.S55', 'CoachPlans', lukas);

    await server.quiesce();
    expect(await noticeList(mirjam)).toEqual([TOLD, ...before.mirjam]);
    await shot('UJ-16.S55', 'Notifications', mirjam);
    const [letter] = await mail.to(seed.people.mirjam.email);
    for (const word of [first, 'Epoche 2', 'eingetragen']) expect(letter!.text).not.toContain(word);
    await mirjam.getByTestId('notifications.entry').filter({ hasText: TOLD }).click();
    await mirjam.getByTestId('notice.go').click();
    await expect(mirjam.getByTestId('cp.title')).toHaveText(`Modulabschlüsse von ${first}`);
    await expect(mirjam.getByTestId('cp.standing')).toHaveText(
      `Alle Abschlüsse von ${first} in der Epoche 2 sind eingetragen.`,
    );
    expect(await noticeList(nora)).toEqual(before.nora);
    expect(await noticeList(lukas)).toEqual(before.lukas);

    // On the first day of Epoch 3 nobody gets a second notice for Epoch 2.
    await onTheDay(server, EPOCH3_FIRST_DAY);
    const [noraLater, mirjamLater] = await Promise.all([
      signedIn(newPage, server, mail, seed.people.nora.email),
      signedIn(newPage, server, mail, seed.people.mirjam.email),
    ]);
    const [nowNora, nowMirjam] = await Promise.all([noraLater, mirjamLater].map(noticeList));
    expect(done(nowNora!)).toHaveLength(1);
    expect(done(nowMirjam!)).toEqual([TOLD]);
  });

  test('Elin has one module open: the action is unavailable and the call refused; a second call for Nora and Petra Lang’s are refused @UJ-16.E45', async ({
    server,
    mail,
    newPage,
    shot,
  }) => {
    let elin = '';
    const w = await noraRecorded(server, mail, newPage, async (world) => {
      await withRpc(world.office, server, async (admin) => {
        elin = (await studentIds(admin)).get(ELIN.name)!;
        for (const key of ['holz', 'klassenrat']) await enrolFor(admin, elin, world.world.offerings[key]!);
      });
    });
    const lukas = await newPage();
    await useSession(lukas, 'lukas');
    await record(lukas, server, w.world.offerings['klassenrat']!, [entry(elin, DONE)]);
    await lukas.goto(`/coachees?student=${elin}&epoch=${w.world.epoch}`);
    const card = lukas.getByTestId('coach.done');
    await expect(card.getByTestId('coach.done.line')).toHaveText('Noch 1 Abschluss offen.');
    await expect(card.getByTestId('coach.done.notify')).toBeDisabled();
    await expect(card.getByTestId('coach.done.why')).toContainText('am 04.01.2027, dem ersten Tag der Epoche 3');
    await shot('UJ-16.E45', 'CoachPlans', lukas);

    const mirjam = await signedIn(newPage, server, mail, seed.people.mirjam.email);
    const petra = await signedIn(newPage, server, mail, PETRA.email);
    const nora = w.studentIds.nora;
    const before = await noticeList(mirjam);
    expect(await notifyParents(lukas, server, elin, w.world.epoch)).toBe(`${FAILED_PRECONDITION}:completions_open`);
    expect(await notifyParents(petra, server, nora, w.world.epoch)).toBe(`${PERMISSION_DENIED}:coachee`);
    expect(await noticeList(mirjam)).toEqual(before);
    expect(await notifyParents(lukas, server, nora, w.world.epoch)).toBeUndefined();
    expect(await notifyParents(lukas, server, nora, w.world.epoch)).toBe(`${FAILED_PRECONDITION}:already_sent`);
    await server.quiesce();
    expect(await noticeList(mirjam)).toHaveLength(before.length + 1);
  });
});
