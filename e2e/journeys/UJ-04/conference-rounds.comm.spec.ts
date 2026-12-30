import { LEO, MAEL, RETO, SANDRA, apart, call, day, key, refusal } from '../../fixtures/comm';
import {
  DEADLINE,
  LOWER,
  NORAH,
  ROUND,
  ROUND_DAY,
  UPPER,
  besideTheText,
  bookSlot,
  listed,
  makeRound,
  offerFor,
  openRound,
  rounds,
  rowIn,
  rowOf,
  writeRoundDate,
} from '../../fixtures/conference-rounds';
import { bytesOf, downloadOf, pdfText } from '../../fixtures/exports';
import { expect, test } from '../../fixtures';
import { signIn, signInByLink, storedFactor, useSession } from '../../fixtures/login';
import { seed } from '../../fixtures/seed';
import { noticeList } from '../../fixtures/unlock';
import { guardianAccepts } from '../../fixtures/week';

// UJ-04.S90 to S94, E92, E93 (slice 9B.40; wish #516): rounds of conferences whose slots the families choose. Boards ConferenceRounds, Conferences.

const { andrea, mirjam, lukas, claudia, elena } = seed.people;
const INVITED = (child: string) =>
  `${ROUND} für ${child} am ${ROUND_DAY}: Bitte tragen Sie sich bis am ${DEADLINE} ein. Sonst teilen wir Ihnen einen Termin zu.`;

test.describe('UJ-04 rounds of conferences', () => {
  test('the office keeps a template and makes a round from it @UJ-04.S90 @phone', async ({
    page,
    server,
    newPage,
    shot,
  }) => {
    const admin = await newPage();
    await useSession(admin, 'karin');
    await writeRoundDate(admin, server);
    await useSession(page, 'andrea');
    await page.goto('/post/conferences');
    await page.getByTestId('conferences.rounds').click();
    await expect(page.getByTestId('rounds.none')).toContainText('Noch keine Gesprächsrunde');
    await page.getByTestId('rounds.setup').click();

    await page.getByTestId('setup.plan.new').click();
    await page.getByTestId('setup.name').fill(ROUND);
    const lower = page.getByTestId('setup.group').first();
    await lower.getByTestId('setup.level').selectOption({ label: LOWER });
    await lower.getByTestId('setup.sum').click();
    await expect(lower.getByTestId('setup.sum.first')).toHaveValue('08:00');
    await lower.getByTestId('setup.sum.work').click();
    await expect(lower.getByTestId('setup.starts')).toHaveValue(
      '08:00, 08:25, 08:50, 09:15, 09:40, 10:05, 10:30, 10:55, 11:20, 11:45, 12:10, 12:35',
    );
    // Two times that overlap are refused, and what she typed stays.
    await lower.getByTestId('setup.starts').fill('08:00, 08:10');
    await page.getByTestId('setup.save').click();
    await expect(page.getByTestId('setup.error')).toContainText('Sie dürfen sich nicht überschneiden.');
    await expect(lower.getByTestId('setup.starts')).toHaveValue('08:00, 08:10');
    await lower.getByTestId('setup.starts').fill('08:00, 08:25, 08:50, 09:50, 10:15');
    await lower.getByTestId('setup.texts').click();
    await lower.getByTestId('setup.text.de-CH').fill('Bis {Frist} für {Vorname}, danke.');
    await page.getByTestId('setup.group.add').click();
    await expect(page.getByTestId('setup.group')).toHaveCount(2);
    const upper = page.getByTestId('setup.group').last();
    await upper.getByTestId('setup.level').selectOption({ label: UPPER });
    await upper.getByTestId('setup.mode').selectOption('free');
    await expect(upper.getByTestId('setup.assign')).toHaveCount(0);
    await upper.getByTestId('setup.minutes').fill('35');
    await upper.getByTestId('setup.starts').fill('08:00, 08:40');
    await shot('UJ-04.S90', 'ConferenceRounds');
    // Leaving the page would lose what she typed: it asks first, and staying keeps everything.
    await page.getByTestId('setup.list').click();
    await expect(page.getByTestId('shell.leave.stay')).toBeFocused();
    await page.getByTestId('shell.leave.stay').click();
    await expect(upper.getByTestId('setup.starts')).toHaveValue('08:00, 08:40');
    await page.getByTestId('setup.save').click();
    await expect(page.getByTestId('setup.note')).toHaveText('Gespeichert.');

    // The round: only the date is missing, and it brings its deadline along.
    await page.getByTestId('setup.plan.use').click();
    await expect(page.getByTestId('setup.group')).toHaveCount(2);
    for (const group of await page.getByTestId('setup.group').all())
      await group.getByTestId('setup.date').selectOption({ label: `${ROUND_DAY} · Elterngespräche` });
    await expect(page.getByTestId('setup.deadline').first()).toHaveValue(DEADLINE);
    await page.getByTestId('setup.save').click();
    await expect(page.getByTestId('setup.round')).toContainText(`${LOWER}: ${ROUND_DAY}, ${UPPER}: ${ROUND_DAY}`);
    await expect(page.getByTestId('setup.round')).toContainText('in Vorbereitung');
    await expect(page.getByTestId('setup.plan')).toHaveCount(1);
    await besideTheText(page, 'setup.round');
    await besideTheText(page, 'setup.plan');
    await shot('UJ-04.S90', 'ConferenceRounds');
  });

  test('the teams are set, times are blocked, and the families invited @UJ-04.S91 @phone', async ({
    page,
    server,
    mail,
    newPage,
    shot,
  }) => {
    const office = await newPage();
    await useSession(office, 'karin');
    const id = await makeRound(office, server);
    await useSession(page, 'lukas');
    expect((await noticeList(page))[0]).toBe(
      `${ROUND} am ${ROUND_DAY}: Bitte Gesprächsteams prüfen und Zeiten sperren, in denen du nicht da bist.`,
    );
    await page.goto(`/post/conferences/rounds/${id}`);
    await expect(page.getByTestId('rounds.ready')).toContainText('Die Zeitslots sind noch nicht offen');
    await expect(rowIn(page, listed(LEO)).getByTestId('rounds.row.status')).toHaveText('noch nicht eingeladen');

    // Lukas takes Claudia along and is not there for the first hour.
    await rowIn(page, listed(LEO)).getByTestId('rounds.row.edit').click();
    await expect(page.getByTestId('round.child.member')).toHaveText([lukas.name]);
    await page.getByTestId('round.child.add').selectOption({ label: claudia.name });
    await expect(page.getByTestId('round.child.member')).toHaveText([lukas.name, claudia.name]);
    await page.getByTestId('round.child.remark').fill('Claudia kennt die Familie.');
    await shot('UJ-04.S91', 'ConferenceRounds');
    // The team is saved, and the remark she has typed as well is still there to save.
    await page.getByTestId('round.child.save').click();
    await expect(page.getByTestId('round.child.part')).toContainText('noch nicht gespeichert');
    await expect(page.getByTestId('round.child.remark')).toHaveValue('Claudia kennt die Familie.');
    await page.getByTestId('round.child.remark.save').click();
    const both = page.getByTestId('rounds.section').filter({ hasText: `${lukas.name}, ${claudia.name}` });
    await expect(both).toContainText(listed(LEO));
    await expect(both).toContainText('Intern: Claudia kennt die Familie.');
    await page.getByTestId('rounds.block.from').fill('8:00');
    await page.getByTestId('rounds.block.to').fill('9:00');
    await page.getByTestId('rounds.block.add').click();
    await expect(page.getByTestId('rounds.block')).toContainText(`${lukas.name}, ${ROUND_DAY}, 08:00–09:00`);

    // Claudia in her view of the care.
    const care = await newPage();
    await signIn(care, server, mail, claudia.email);
    await care.goto('/post');
    await expect(care.getByTestId('rounds.title')).toHaveText('Gesprächsrunden');
    await care.getByTestId('rounds.block.from').fill('09:00');
    await care.getByTestId('rounds.block.to').fill('10:00');
    await care.getByTestId('rounds.block.add').click();
    await expect(care.getByTestId('rounds.block')).toContainText('09:00–10:00');

    // The office leaves Mael out and opens the slots.
    await office.goto(`/post/conferences/rounds/${id}`);
    await rowIn(office, listed(MAEL)).getByTestId('rounds.row.edit').click();
    await office.getByTestId('round.child.exclude').check();
    await office.getByTestId('round.child.reason').fill('Es gab schon mehrere Gespräche.');
    await office.getByTestId('round.child.save').click();
    await expect(rowIn(office, listed(MAEL)).getByTestId('rounds.row.status')).toHaveText('nicht eingeladen');
    await office.getByTestId('rounds.open').click();
    await expect(office.getByTestId('rounds.open.ask')).toContainText(/Die Eltern von \d+ Kindern erhalten/);
    await office.getByTestId('rounds.open.confirm').click();
    await expect(office.getByTestId('rounds.note')).toContainText('Familien sind eingeladen.');
    await expect(office.getByTestId('rounds.ready')).toHaveCount(0);
    await server.quiesce();

    // Live for Lukas, who reads the reason; Claudia does not, and her time is fixed now.
    await expect(rowIn(page, listed(LEO)).getByTestId('rounds.row.status')).toHaveText('noch offen');
    await expect(rowIn(page, listed(MAEL))).toContainText('Grund: Es gab schon mehrere Gespräche.');
    await expect(rowIn(care, listed(MAEL)).getByTestId('rounds.row.status')).toHaveText('nicht eingeladen');
    await expect(rowIn(care, listed(MAEL))).not.toContainText('Grund');
    await expect(rowIn(care, listed(MAEL)).getByTestId('rounds.row.edit')).toHaveCount(0);
    await expect(care.getByTestId('rounds.blocks')).toContainText('Eine Zeit sperrt jetzt das Sekretariat.');
    await expect(care.getByTestId('rounds.block.add')).toHaveCount(0);
    await shot('UJ-04.S91', 'ConferenceRounds', care);

    const family = await newPage();
    await signInByLink(family, server, mail, mirjam.email);
    expect(await noticeList(family)).toContain(INVITED(LEO.firstName));
    await shot('UJ-04.S91', 'Notifications', family);
    const sandra = await newPage();
    await signInByLink(sandra, server, mail, SANDRA.email);
    // Of the date itself every family hears; she is not invited.
    expect(await noticeList(sandra)).toEqual(['Neuer Termin: Elterngespräche, 10.02.2027']);
  });

  test('a family chooses two slots that follow each other @UJ-04.S92 @phone', async ({
    page,
    server,
    mail,
    newPage,
    shot,
  }) => {
    const office = await newPage();
    await useSession(office, 'karin');
    const id = await makeRound(office, server);
    await openRound(office, server, id);
    const sandra = await newPage();
    await signInByLink(sandra, server, mail, SANDRA.email);
    await sandra.goto('/post/conferences');
    const mael = offerFor(sandra, MAEL.firstName);
    await expect(mael.getByTestId('conferences.slot')).toHaveCount(12);

    await signInByLink(page, server, mail, mirjam.email);
    await page.goto('/post/conferences');
    await expect(offerFor(page, LEO.firstName).getByTestId('conferences.round')).toHaveText(
      `${ROUND}. Bitte wählt bis ${DEADLINE} einen Termin. Wer sich nicht meldet, bekommt einen Termin zugeteilt.`,
    );
    await expect(offerFor(page, NORAH.firstName).getByTestId('conferences.round')).toContainText('freiwillig');
    const suggested = page.getByTestId('conferences.together');
    await expect(suggested).toContainText('Diese Zeiten passen für alle deine Kinder.');
    const pair = (await suggested.getByRole('listitem').first().locator('span').first().textContent())!.trim();
    const [first, second] = pair.split(' · ').map((x) => x.split(' ')[1]!) as [string, string];
    await shot('UJ-04.S92', 'Conferences');
    await suggested.getByTestId('conferences.together.take').first().click();
    await expect(page.getByTestId('conferences.note')).toHaveText(`Eingetragen: ${pair}.`);
    const mine = page.getByTestId('conferences.booking');
    await expect(mine).toHaveCount(2);
    await expect(mine.first()).toContainText(`${ROUND_DAY}, ${first}`);
    await expect(mine.last()).toContainText(`${ROUND_DAY}, ${second}`);
    // For the other family both times are gone, and nothing says why.
    const leosTime = pair.startsWith(LEO.firstName) ? first : second;
    await expect(mael.getByTestId('conferences.slot').filter({ hasText: leosTime })).toHaveCount(0);
    await expect(mael.getByTestId('conferences.taken')).toHaveCount(0);
    await expect(mael).not.toContainText(LEO.firstName);

    // She moves Leo: a time beside the conference of his sister says so.
    await mine.filter({ hasText: LEO.firstName }).getByTestId('conferences.move').click();
    await expect(page.getByTestId('conferences.beside').first()).toContainText(`direkt neben ${NORAH.firstName}`);
    const free = offerFor(page, LEO.firstName).getByTestId('conferences.slot').last();
    const to = (await free.locator('span').first().textContent())!.trim();
    await free.click();
    await page.getByTestId('conferences.book').click();
    await expect(mine.filter({ hasText: LEO.firstName })).toContainText(`${ROUND_DAY}, ${to}`);
    await expect(mael.getByTestId('conferences.slot').filter({ hasText: leosTime })).toHaveCount(1);
    await office.goto(`/post/conferences/rounds/${id}`);
    await expect(rowIn(office, listed(LEO))).toContainText(`${ROUND_DAY}, ${to}`);
    await expect(rowIn(office, listed(LEO)).getByTestId('rounds.row.status')).toHaveText('eingetragen');
    await besideTheText(page, 'conferences.booking');
    await besideTheText(office, 'rounds.row');
    await shot('UJ-04.S92', 'Conferences');
  });

  test('another date, or no conference @UJ-04.S93 @phone', async ({ page, server, mail, newPage, shot }) => {
    const office = await newPage();
    await useSession(office, 'karin');
    const id = await makeRound(office, server);
    await openRound(office, server, id);
    await signInByLink(page, server, mail, mirjam.email);
    await page.goto('/post/conferences');
    const leo = offerFor(page, LEO.firstName);
    await leo.getByTestId('conferences.instead').click();
    await expect(leo).toContainText('Ein anderer Termin ist nur möglich, wenn es für das Team machbar ist.');
    await leo.getByTestId('conferences.answer.other').click();
    await expect(leo.getByTestId('conferences.said')).toContainText('Ihr habt um einen anderen Termin gebeten.');
    const norah = offerFor(page, NORAH.firstName);
    await norah.getByTestId('conferences.instead').click();
    await norah.getByTestId('conferences.answer.none').click();
    await expect(norah.getByTestId('conferences.said')).toContainText('dass ihr kein Gespräch möchtet');
    await shot('UJ-04.S93', 'Conferences');
    await server.quiesce();

    const coach = await newPage();
    await useSession(coach, 'lukas');
    expect((await noticeList(coach)).slice(0, 2)).toEqual([
      `Elterngespräch von ${NORAH.firstName}: Die Familie möchte kein Gespräch.`,
      `Elterngespräch von ${LEO.firstName}: Die Familie möchte wenn möglich einen anderen Termin.`,
    ]);
    // He opens a date of his own for Leo alone.
    await coach.goto(`/post/conferences/rounds/${id}`);
    await expect(rowIn(coach, listed(NORAH)).getByTestId('rounds.row.status')).toHaveText('kein Gespräch');
    await rowIn(coach, listed(LEO)).getByTestId('rounds.row.edit').click();
    await expect(coach.getByTestId('round.child.other')).toBeVisible();
    await shot('UJ-04.S93', 'ConferenceRounds', coach);
    await coach.getByTestId('round.child.own').click();
    await expect(coach.getByTestId('conferences.form.student').locator('option:checked')).toContainText(LEO.name);
    await expect(coach.getByTestId('conferences.form.round')).toHaveValue(id);
    await coach.getByTestId('conferences.form.day').fill('11.02.2027');
    await coach.getByTestId('conferences.form.first').fill('17:00');
    await coach.getByTestId('conferences.form.offer').click();
    await expect(coach.getByTestId('conferences.day')).toContainText('11.02.2027');
    const own = page.getByTestId('conferences.offer').filter({ hasText: '11.02.2027' });
    await own.getByTestId('conferences.slot').filter({ hasText: '17:00' }).click();
    await own.getByTestId('conferences.book').click();
    await expect(page.getByTestId('conferences.booking')).toContainText('Donnerstag, 11.02.2027, 17:00');
    await expect(leo).toHaveCount(0);
    await coach.goto(`/post/conferences/rounds/${id}`);
    await expect(rowIn(coach, listed(LEO))).toContainText('11.02.2027, 17:00–17:30');

    // Sandra asks too, and there is none.
    const sandra = await newPage();
    await signInByLink(sandra, server, mail, SANDRA.email);
    await sandra.goto('/post/conferences');
    await sandra.getByTestId('conferences.instead').click();
    await sandra.getByTestId('conferences.answer.other').click();
    await expect(sandra.getByTestId('conferences.said')).toBeVisible();
    await rowIn(coach, listed(MAEL)).getByTestId('rounds.row.edit').click();
    await coach.getByTestId('round.child.message').fill('Leider sind wir nur an diesem Tag da.');
    await coach.getByTestId('round.child.decline').click();
    await expect(rowIn(coach, listed(MAEL)).getByTestId('rounds.row.status')).toHaveText('noch offen');
    await expect(sandra.getByTestId('conferences.said')).toHaveCount(0);
    await expect(sandra.getByTestId('conferences.slot').first()).toBeEnabled();
    await server.quiesce();
    await sandra.goto('/notifications');
    await expect(sandra.getByRole('main')).toContainText(
      `Bitte wählen Sie bis am ${DEADLINE} einen freien Zeitslot. Sonst teilen wir Ihnen einen Termin zu.`,
    );
    await expect(sandra.getByRole('main')).toContainText('Leider sind wir nur an diesem Tag da.');
    await shot('UJ-04.S93', 'Notifications', sandra);
  });

  test('reminded, assigned, and what the list and the page of the child say @UJ-04.S94 @phone', async ({
    page,
    server,
    mail,
    newPage,
    shot,
  }) => {
    await useSession(page, 'andrea');
    const admin = await newPage();
    await useSession(admin, 'karin');
    const id = await makeRound(admin, server);
    await openRound(admin, server, id);
    const family = await newPage();
    await signInByLink(family, server, mail, mirjam.email);
    await bookSlot(family, server, LEO.firstName, '09:15', 'Lesen zu Hause');
    const row = await rowOf(page, server, id, listed(LEO));
    await call(page, server, rounds, 'saveConferenceRemark', {
      idempotencyKey: key(),
      roundId: id,
      studentId: row.studentId,
      version: row.version,
      remark: 'Nur für das Team gedacht',
    });
    // Three days before the deadline. A session ends after 7 days: whoever looks later signs in again.
    await server.clock.set('2027-01-24T08:00:00+01:00');
    await server.quiesce();
    const sandra = await newPage();
    await signInByLink(sandra, server, mail, SANDRA.email);
    await signInByLink(family, server, mail, mirjam.email);
    const reminder = `Bitte tragen Sie sich bis am ${DEADLINE} für das Elterngespräch von ${MAEL.firstName} ein. Sonst teilen wir Ihnen einen Termin zu.`;
    expect((await noticeList(sandra))[0]).toBe(reminder);
    expect(await noticeList(family)).not.toContain(reminder.replace(MAEL.firstName, LEO.firstName));
    await server.clock.set('2027-01-28T08:00:00+01:00');
    await server.quiesce();
    expect((await noticeList(sandra)).filter((n) => n === reminder)).toHaveLength(1);
    expect((await noticeList(sandra))[0]).toMatch(
      new RegExp(`^Gespräch zu ${MAEL.firstName} am 10\\.02\\.2027, \\d\\d:\\d\\d mit ${lukas.name}: Schulkern hat`),
    );
    expect(await noticeList(family)).toContain(
      `Gespräch zu ${LEO.firstName} am ${ROUND_DAY}, 09:15 mit ${lukas.name}: Der Termin steht fest.`,
    );
    await family.goto('/post/conferences');
    await expect(family.getByTestId('conferences.fixed')).toHaveText(
      'Dieser Termin steht fest. Für Änderungen meldet euch bitte bei der Schule.',
    );
    await expect(family.getByTestId('conferences.cancel')).toHaveCount(0);

    // The list of the office: by person, narrowed to Lukas, and kept.
    storedFactor(server, 'andrea', andrea.email);
    await signIn(page, server, mail, andrea.email);
    await page.goto('/post/conferences/rounds');
    await expect(page.getByTestId('rounds.groups')).toContainText(`Frist vorbei seit ${DEADLINE}`);
    await expect(rowIn(page, listed(MAEL)).getByTestId('rounds.row.status')).toHaveText('von Schulkern eingeteilt');
    await expect(rowIn(page, listed(NORAH)).getByTestId('rounds.row.status')).toHaveText('nicht angemeldet');
    await page.getByTestId('rounds.byPerson').click();
    await page.getByTestId('rounds.person').selectOption({ label: lukas.name });
    await page.getByTestId('rounds.level').selectOption({ label: LOWER });
    await expect(page.getByTestId('rounds.section')).toHaveCount(1);
    await expect(page.getByTestId('rounds.row')).toHaveCount(2);
    await expect(rowIn(page, listed(LEO))).toContainText('Intern: Nur für das Team gedacht');
    await shot('UJ-04.S94', 'ConferenceRounds');
    const file = pdfText(await bytesOf(await downloadOf(page, () => page.getByTestId('rounds.pdf').click())));
    expect(file).toContain(listed(LEO));
    expect(file).toContain('Lesen zu Hause');
    expect(file).toContain('09:15');
    expect(file).not.toContain('Team gedacht');
    expect(file).not.toContain(listed(NORAH));
    // Searched, the list and its PDF hold the found ones alone; the word is not kept.
    await page.getByTestId('search').fill('KELLER');
    await expect(page.getByTestId('rounds.row')).toHaveCount(1);
    await expect(page.getByTestId('search.found')).toHaveText('1 von 2');
    const part = pdfText(await bytesOf(await downloadOf(page, () => page.getByTestId('rounds.pdf').click())));
    expect(part).toContain(listed(LEO));
    expect(part).toContain('Suche: «KELLER»');
    expect(part).not.toContain(listed(MAEL));
    await page.reload();
    await expect(page.getByTestId('search')).toHaveValue('');
    await expect(page.getByTestId('rounds.person')).toContainText(lukas.name);
    await expect(page.getByTestId('rounds.row')).toHaveCount(2);
    await expect(page.getByTestId('rounds.byPerson')).toHaveAttribute('aria-pressed', 'true');

    // Two weeks later the conference has taken place.
    await shot('UJ-04.S94', 'Notifications', sandra);
    await server.clock.set('2027-02-11T08:00:00+01:00');
    await signIn(page, server, mail, andrea.email);
    await page.goto(`/people/${row.studentId}`);
    await expect(page.getByTestId('person.conference')).toContainText(`${ROUND_DAY}, 09:15 · ${ROUND}`);
    await expect(page.getByTestId('person.conference')).toContainText(`Gesprächsteam: ${lukas.name}`);
    await shot('UJ-04.S94', 'PersonDetail');
  });

  test('the office blocks a time after the opening; everybody else is refused @UJ-04.E92', async ({
    page,
    server,
    mail,
    newPage,
    shot,
  }) => {
    await useSession(page, 'andrea');
    const admin = await newPage();
    await useSession(admin, 'karin');
    const id = await makeRound(admin, server);
    const before = await rowOf(admin, server, id, 'Nussbaum Anna');
    const me = await rowOf(admin, server, id, listed(LEO));
    const coach = await newPage();
    await useSession(coach, 'lukas');
    const care = await newPage();
    await signIn(care, server, mail, claudia.email);
    // Claudia is in the team of Anna alone.
    const { staff } = await call(admin, server, rounds, 'getConferenceRound', { roundId: id });
    await call(admin, server, rounds, 'saveConferenceChild', {
      idempotencyKey: key(),
      roundId: id,
      studentId: before.studentId,
      version: before.version,
      team: [...before.team.map((m) => m.userId), staff.find((s) => s.name === claudia.name)!.userId],
    });
    await openRound(admin, server, id);
    const family = await newPage();
    await signInByLink(family, server, mail, mirjam.email);
    await bookSlot(family, server, LEO.firstName, '08:50');

    const block = { roundId: id, day: day(2027, 2, 10), startsAt: '08:00', endsAt: '12:00' };
    expect(await refusal(call(coach, server, rounds, 'blockConferenceTime', { idempotencyKey: key(), ...block }))).toBe(
      '9:opened',
    );
    expect(
      await refusal(
        call(care, server, rounds, 'saveConferenceRemark', {
          idempotencyKey: key(),
          roundId: id,
          studentId: me.studentId,
          version: me.version,
          remark: 'x',
        }),
      ),
    ).toBe('7:student');
    const kitchen = await newPage();
    await signIn(kitchen, server, mail, elena.email);
    expect(await refusal(call(kitchen, server, rounds, 'getConferenceRound', { roundId: id }))).toMatch(/^7:/);

    await page.goto(`/post/conferences/rounds/${id}`);
    await page.getByTestId('rounds.block.who').selectOption({ label: lukas.name });
    await page.getByTestId('rounds.block.from').fill('08:00');
    await page.getByTestId('rounds.block.to').fill('12:00');
    await page.getByTestId('rounds.block.add').click();
    await expect(page.getByTestId('rounds.block.ask')).toContainText(
      `Zu dieser Zeit sind schon Familien eingetragen: ${LEO.firstName}.`,
    );
    await expect(rowIn(page, listed(LEO)).getByTestId('rounds.row.status')).toHaveText('eingetragen');
    await shot('UJ-04.E92', 'ConferenceRounds');
    await page.getByTestId('rounds.block.add').click();
    await expect(page.getByTestId('rounds.block')).toContainText('08:00–12:00');
    await expect(rowIn(page, listed(LEO)).getByTestId('rounds.row.status')).toHaveText('noch offen');
    await server.quiesce();
    expect((await noticeList(family))[0]).toBe(
      `Gespräch zu ${LEO.firstName} am ${ROUND_DAY}, 08:50: Das Gesprächsteam ist dann nicht da. Bitte wählen Sie bis am ${DEADLINE} einen neuen Termin. Sonst teilen wir Ihnen einen Termin zu.`,
    );
    await shot('UJ-04.E92', 'Notifications', family);
    await family.goto('/post/conferences');
    await expect(offerFor(family, LEO.firstName).getByTestId('conferences.slot').first()).toHaveText('12:00');
  });

  test('separated parents have a conference each @UJ-04.E93', async ({ page, server, mail, newPage, shot }) => {
    const office = await newPage();
    await useSession(office, 'karin');
    await apart(office, server);
    const id = await makeRound(office, server);
    await openRound(office, server, id);
    await guardianAccepts(office, page, server, mail, RETO);
    const coach = await newPage();
    await useSession(coach, 'lukas');
    await coach.goto(`/post/conferences/rounds/${id}`);
    // The office writes a remark about Mael meanwhile.
    await office.goto(`/post/conferences/rounds/${id}`);
    await rowIn(office, listed(MAEL)).getByTestId('rounds.row.edit').click();
    await office.getByTestId('round.child.remark').fill('Beide möchten einzeln kommen.');
    await rowIn(coach, listed(MAEL)).getByTestId('rounds.row.edit').click();
    await expect(coach.getByTestId('round.child.time')).toBeVisible();
    await coach.getByTestId('round.child.separate').check();
    await coach.getByTestId('round.child.remark').fill('Einzeln einladen.');
    await coach.getByTestId('round.child.save').click();
    // The sheet stays for the remark, but offers no appointment any more: whom it would be for only the new list knows.
    await expect(coach.getByTestId('round.child.part')).toBeVisible();
    await expect(coach.getByTestId('round.child.time')).toHaveCount(0);
    await coach.getByTestId('round.child.remark.save').click();
    await expect(rowIn(coach, listed(MAEL))).toHaveCount(2);

    const sandra = await newPage();
    await signInByLink(sandra, server, mail, SANDRA.email);
    await bookSlot(sandra, server, MAEL.firstName, '08:25');
    await page.goto('/post/conferences');
    const offer = page.getByTestId('conferences.offer');
    await expect(offer.getByTestId('conferences.offer.apart')).toContainText('sieht deine Buchung nicht');
    await expect(offer.getByTestId('conferences.slot').filter({ hasText: '08:25' })).toHaveCount(0);
    await expect(offer).not.toContainText(SANDRA.name);
    await offer.getByTestId('conferences.slot').filter({ hasText: '08:50' }).click();
    await offer.getByTestId('conferences.book').click();
    await expect(page.getByTestId('conferences.booking')).toHaveCount(1);
    await expect(page.getByTestId('conferences.booking')).toContainText(`${ROUND_DAY}, 08:50`);
    await expect(page.getByTestId('conferences.booking')).not.toContainText(SANDRA.name);
    await shot('UJ-04.E93', 'Conferences');
    await expect(rowIn(coach, listed(MAEL)).filter({ hasText: 'Reto' })).toContainText('08:50');
    await expect(rowIn(coach, listed(MAEL)).filter({ hasText: 'Sandra' })).toContainText('08:25');
    await shot('UJ-04.E93', 'ConferenceRounds', coach);
    // The sheet of the office is still open with what she typed; saving says that something changed, and leaving asks first.
    await office.getByTestId('round.child.remark.save').click();
    await expect(office.getByTestId('round.child.error')).toContainText(
      'Inzwischen hat jemand anderes etwas geändert.',
    );
    await office.getByTestId('round.child.back').click();
    await office.getByTestId('shell.leave.stay').click();
    await expect(office.getByTestId('round.child.remark')).toHaveValue('Beide möchten einzeln kommen.');
    await office.getByTestId('round.child.back').click();
    await office.getByTestId('shell.leave.go').click();
    await expect(rowIn(office, listed(MAEL))).toHaveCount(2);
    await server.quiesce();
    expect((await noticeList(page)).filter((n) => n.includes('08:25'))).toEqual([]);
  });
});
