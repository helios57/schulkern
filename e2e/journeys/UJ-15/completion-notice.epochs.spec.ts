import { expect, test } from '../../fixtures';
import { NORA, coachWorld } from '../../fixtures/coach';
import { DONE, UPGRADED, chooseStatus, closingWeek, entry, record, recordAllBut } from '../../fixtures/completions';
import { EPOCH3_FIRST_DAY, FINN, TIM, finnsWorld, onTheDay, signedIn } from '../../fixtures/evaluation';
import { signIn, useSession } from '../../fixtures/login';
import { seed } from '../../fixtures/seed';
import { decideSelf, proposeSelf } from '../../fixtures/self';
import { noticeList } from '../../fixtures/unlock';
import { PETRA } from '../../fixtures/weekplans';

// UJ-15.S46, E32 (slice 2F.10, feature epochs, boards Notifications and Completions; REQ-CUST-ACAD-018, REQ-CUST-COMM-005): one notice
// per epoch. A single entry tells nobody; the one that completes the epoch tells the student and her coach, and whoever was not told
// gets the notice on the first day of the next epoch with the state then.

const RYSER = seed.roster.staff.find((s) => s.name === 'Daniel Ryser')!;
const MARTIN = seed.roster.guardians.find((g) => g.name === 'Martin Gerber')!;
const ALL = 'Die Abschlüsse der Epoche 2 sind eingetragen.';
const ALL_RECORDED = 'Alle Abschlüsse der Epoche 2 sind eingetragen.';
const ONE_OPEN = 'Die Abschlüsse der Epoche 2 sind eingetragen, 1 ist noch offen.';
const done = (texts: string[]) => texts.filter((t) => t.includes('sind eingetragen'));

test.describe('UJ-15 one notice for the completions of an epoch', () => {
  test('thirteen entries tell nobody, the last one tells Nora and Lukas once, not Daniel Ryser and not her mother; a change after it is live only @UJ-15.S46 @phone', async ({
    server,
    mail,
    page: nora,
    newPage,
    newTab,
    shot,
  }) => {
    const w = await coachWorld(server, mail, newPage, { mirjam: true });
    const self = await proposeSelf(w.nora, server, { title: 'Solar-Wetterstation', tenths: 15 });
    await decideSelf(w.lukas, server, self, true);
    await closingWeek(server, w.office);
    const [mirjam] = await Promise.all([
      signedIn(newPage, server, mail, seed.people.mirjam.email),
      signIn(nora, server, mail, seed.people.nora.email),
    ]);
    await recordAllBut(w, server, 'theater', self);
    await server.quiesce();

    // Thirteen are recorded: nobody was told, and *Meine Abschlüsse* says that one is open.
    expect(done(await noticeList(nora))).toEqual([]);
    // A second tab of hers stays on *Meine Abschlüsse* and follows live.
    const list = await newTab();
    await list.goto('/plan/completions');
    await expect(list.getByTestId('cp.standing')).toContainText('Noch 1 Abschluss offen.');
    const theater = list.getByTestId('cp.row').filter({ hasText: 'Theater' });
    await expect(theater.getByTestId('cp.row.state')).toHaveText('Offen');
    await shot('UJ-15.S46', 'Completions', list);

    // On 2026-12-17 Daniel Ryser records the last one, Theater.
    await onTheDay(server, '2026-12-17T10:40:00+01:00');
    const ryser = await signedIn(newPage, server, mail, RYSER.email);
    const quiet = await noticeList(ryser);
    await ryser.goto(`/modules/offering/${w.world.offerings['theater']}?tab=completion`);
    await chooseStatus(ryser.getByTestId('cmp.row').filter({ hasText: NORA.name }), DONE);
    await expect(theater.getByTestId('cp.row.state')).toHaveText('Abgeschlossen');
    await expect(list.getByTestId('cp.standing')).toHaveText(ALL_RECORDED);
    await server.quiesce();
    const noras = await noticeList(nora);
    expect(done(noras)).toEqual([ALL]);
    await shot('UJ-15.S46', 'Notifications', nora);
    // The email is neutral, and the entry leads to *Meine Abschlüsse* of the epoch.
    const [letter] = await mail.to(seed.people.nora.email);
    expect(letter!.text).toContain('Abschluss');
    for (const word of ['Theater', 'Epoche 2', NORA.name]) expect(letter!.text).not.toContain(word);
    await nora.getByTestId('notifications.entry').filter({ hasText: ALL }).click();
    await nora.getByTestId('notice.go').click();
    await expect(nora.getByTestId('cp.list.title')).toContainText('Epoche 2');
    const lukas = await newPage();
    await useSession(lukas, 'lukas');
    expect(done(await noticeList(lukas))).toEqual([ALL]);
    await expect(
      lukas.getByTestId('notifications.entry').filter({ hasText: ALL }).getByTestId('notifications.entry.topic'),
    ).toHaveText(`${NORA.name} · Epoche 2 · Abschlüsse`);
    expect(await noticeList(ryser)).toEqual(quiet);
    expect(done(await noticeList(mirjam))).toEqual([]);

    // On 2026-12-18 Petra Lang changes Deutsch: Rechtschreibung: live for Nora, told to nobody.
    await onTheDay(server, '2026-12-18T09:00:00+01:00');
    const petra = await signedIn(newPage, server, mail, PETRA.email);
    await petra.goto(`/modules/offering/${w.world.offerings['recht']}?tab=completion`);
    await chooseStatus(petra.getByTestId('cmp.row').filter({ hasText: NORA.name }), UPGRADED);
    await expect(
      list.getByTestId('cp.row').filter({ hasText: 'Deutsch: Rechtschreibung' }).getByTestId('cp.row.state'),
    ).toHaveText('Abgeschlossen mit Upgrade');
    await server.quiesce();
    expect(await noticeList(nora)).toEqual(noras);
  });

  test('Holzwerkstatt II stays open: on 04.01.2027 Finn, his father and Lukas get the notice with 1 open, the entry of 06.01. is live only @UJ-15.E32', async ({
    server,
    mail,
    page,
    newPage,
    shot,
  }) => {
    const w = await finnsWorld(server, page);
    const [finnId, timId] = [w.ids.get(FINN.name)!, w.ids.get(TIM.name)!];
    await onTheDay(server, '2026-12-16T09:00:00+01:00');
    const office = await newPage();
    await useSession(office, 'karin');
    for (const o of [w.rat, w.recht]) await record(office, server, o, [entry(finnId, DONE), entry(timId, DONE)]);
    await onTheDay(server, '2027-01-03T20:00:00+01:00');
    const early = await signedIn(newPage, server, mail, FINN.email);
    expect(done(await noticeList(early))).toEqual([]);

    await onTheDay(server, EPOCH3_FIRST_DAY);
    const finn = await signedIn(newPage, server, mail, FINN.email);
    expect(done(await noticeList(finn))).toEqual([ONE_OPEN]);
    await shot('UJ-15.E32', 'Notifications', finn);
    const father = await signedIn(newPage, server, mail, MARTIN.email);
    expect(done(await noticeList(father))).toEqual([
      `Die Abschlüsse von ${FINN.name.split(' ')[0]!} in Epoche 2 sind eingetragen, 1 ist noch offen.`,
    ]);
    const lukas = await newPage();
    await useSession(lukas, 'lukas');
    await noticeList(lukas);
    await expect(
      lukas
        .getByTestId('notifications.entry')
        .filter({ hasText: ONE_OPEN })
        .filter({ has: lukas.getByTestId('notifications.entry.topic').filter({ hasText: FINN.name }) }),
    ).toHaveCount(1);

    // The entry of 2027-01-06 shows live in *Meine Abschlüsse* and tells nobody again.
    await onTheDay(server, '2027-01-06T09:00:00+01:00');
    const later = await signedIn(newPage, server, mail, FINN.email);
    const told = await noticeList(later);
    await later.goto(`/plan/completions?epoch=${w.epoch}`);
    const holz = later.getByTestId('cp.row').filter({ hasText: 'Holzwerkstatt II' });
    await expect(holz.getByTestId('cp.row.state')).toHaveText('Offen');
    // *Lernzeit* has no sheet and is never open.
    await expect(later.getByTestId('cp.row').filter({ hasText: 'Lernzeit' }).getByTestId('cp.row.state')).toHaveText(
      'kein Abschluss',
    );
    const teacher = await newPage();
    await useSession(teacher, 'lukas');
    await record(teacher, server, w.holz, [entry(finnId, DONE)]);
    await expect(holz.getByTestId('cp.row.state')).toHaveText('Abgeschlossen');
    await expect(later.getByTestId('cp.standing')).toHaveText(ALL_RECORDED);
    await shot('UJ-15.E32', 'Completions', later);
    await server.quiesce();
    expect(await noticeList(later)).toEqual(told);
  });
});
