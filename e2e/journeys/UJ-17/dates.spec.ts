import type { Page } from '@playwright/test';
import { GrpcStatus } from 'nggorpc';
import { firstValueFrom } from 'rxjs';
import { expect, test } from '../../fixtures';
import {
  LERNWIL,
  SPIELHAUSEN,
  dateCard,
  dates,
  listDates,
  localDate,
  openDates,
  titles,
  writeDates,
} from '../../fixtures/dates';
import { notices, noticeTexts } from '../../fixtures/decide';
import { codeOf, withRpc } from '../../fixtures/health';
import { PETRA, SANDRA_EMAIL, setUpPlaces, staffId } from '../../fixtures/lists';
import { signIn, useSession } from '../../fixtures/login';
import { createNextYear } from '../../fixtures/next-school-year';
import { seed } from '../../fixtures/seed';

// UJ-17.S142, S143, S145 to S148, E144: the dates of the school year (REQ-CUST-COMM-020 to -022, boards Dates, DateForm, DateKinds, DateLetters). The day is
// Monday 11.01.2027. Who sees what in every combination: Go test UJ-17.E142; the calendars: dates.comm.spec.ts.

const { mirjam } = seed.people;
const MIDDLE = `${SPIELHAUSEN} · Mittelstufe`;
const UPPER = `${LERNWIL} · Oberstufe`;
const form = (page: Page, id: string) => page.getByTestId(`date.form.${id}`);

/** The box of a level at a site in the form. */
const level = (page: Page, site: string, name: string) =>
  page.getByRole('group', { name: site }).getByLabel(name, { exact: true });

test.describe('UJ-17 the dates of the school year', () => {
  test('the school admin adds a kind and a date with its sites and levels @UJ-17.S142 @phone', async ({
    page,
    server,
    shot,
  }) => {
    await useSession(page, 'karin');
    await setUpPlaces(page, server);
    await page.goto('/');
    await openDates(page);

    await page.getByTestId('dates.kinds').click();
    await expect(page.getByTestId('kind.name')).toHaveText([
      'Schulanfang',
      'Elternabend',
      'Elterngespräche',
      'Weiterbildung für Eltern',
      'Aufführung',
      'Abschlussfest',
      'Landschulwoche/Lager',
      'Ferien',
      'schulfreier Tag',
      'Spezialdatum',
    ]);
    await page.getByTestId('kinds.add').click();
    await page.getByTestId('kinds.save').click();
    await expect(page.getByRole('alert')).toHaveText('Der Name fehlt.');
    await page.getByTestId('kinds.name').fill('Papiersammlung');
    await page.getByTestId('kinds.description').fill('Die Kinder sammeln Altpapier.');
    await page.getByTestId('kinds.save').click();
    await expect(page.getByTestId('kinds.saved')).toHaveText('«Papiersammlung» gespeichert.');
    await expect(page.getByTestId('kind').last()).toContainText('Die Kinder sammeln Altpapier.');
    await shot('UJ-17.S142', 'DateKinds');
    await page.getByTestId('kinds.back').click();

    await page.getByTestId('dates.add').click();
    await form(page, 'save').click();
    await expect(page.getByTestId('date.form').getByRole('alert')).toHaveText([
      'Wähle eine Terminart.',
      'Der Titel fehlt.',
      'Bitte als TT.MM.JJJJ eingeben.',
    ]);
    // The kind brings its name as the title and says what it is for.
    await form(page, 'kind').selectOption({ label: 'Elternabend' });
    await expect(form(page, 'title')).toHaveValue('Elternabend');
    await expect(page.getByTestId('date.form')).toContainText('Abend für die Eltern, mit oder ohne Thema.');
    await form(page, 'title').fill('Elternabend Medienkonsum');
    await form(page, 'from').fill('18.02.2027');
    await form(page, 'start').fill('19:00');
    await form(page, 'end').fill('21:00');
    await form(page, 'place').fill('Aula');
    await form(page, 'note').fill('Mit Fragen aus der Runde');
    // Another level at each site.
    await page.getByTestId('places.all').uncheck();
    await form(page, 'save').click();
    await expect(page.getByTestId('places.wrong')).toHaveText('Wähle mindestens einen Standort oder eine Stufe.');
    await level(page, LERNWIL, 'Oberstufe').check();
    await level(page, LERNWIL, 'Mittelstufe').check();
    await level(page, SPIELHAUSEN, 'Mittelstufe').check();
    await expect(form(page, 'everyone')).toBeChecked();
    await shot('UJ-17.S142', 'DateForm');
    await form(page, 'save').click();

    // The school year has begun: a new date tells whom it is for (S156).
    await expect(page.getByTestId('dates.saved')).toContainText('«Elternabend Medienkonsum» gespeichert.');
    const card = dateCard(page, 'Elternabend Medienkonsum');
    await expect(card.getByTestId('date.days')).toHaveText('Do, 18.02.2027');
    await expect(card.getByTestId('date.when')).toHaveText('19:00–21:00 · Aula');
    await expect(card.getByTestId('date.note')).toHaveText('Mit Fragen aus der Runde');
    await expect(card.getByTestId('date.where')).toHaveText(
      `${LERNWIL}: Mittelstufe, Oberstufe · ${SPIELHAUSEN}: Mittelstufe`,
    );
    await expect(card.getByTestId('date.kind')).toHaveText('Elternabend');
    // A second evening like it, for the team alone, on several days.
    await card.getByTestId('date.another').click();
    await form(page, 'title').fill('Vorbereitung');
    await form(page, 'from').fill('01.02.2027');
    await form(page, 'to').fill('03.02.2027');
    await form(page, 'team').check();
    await form(page, 'save').click();
    await expect(dateCard(page, 'Vorbereitung').getByTestId('date.days')).toHaveText('Mo, 01.02. – Mi, 03.02.2027');
    await expect(dateCard(page, 'Vorbereitung').getByTestId('date.team')).toHaveText('Nur Team');
    // In the order of time, with the holidays between them; narrowed to a site and a level.
    await expect(titles(page)).toHaveText(['Vorbereitung', 'Elternabend Medienkonsum']);
    await expect(page.getByTestId('date.title').filter({ hasText: 'Sportferien' })).toBeVisible();
    await page.getByTestId('lists.filter.site').selectOption({ label: SPIELHAUSEN });
    await page.getByTestId('lists.filter.level').selectOption({ label: 'Oberstufe' });
    await expect(titles(page)).toHaveCount(0);
    await page.getByTestId('lists.filter.level').selectOption({ label: 'Mittelstufe' });
    await expect(titles(page)).toHaveCount(2);
    await shot('UJ-17.S142', 'Dates');
  });

  test('a teacher sees the dates of the places where she works, a family those of its children @UJ-17.S143 @phone', async ({
    page,
    newPage,
    server,
    mail,
    shot,
  }) => {
    const admin = await newPage();
    await useSession(admin, 'karin');
    await setUpPlaces(admin, server);
    await writeDates(admin, server, [
      { kind: 'Abschlussfest', title: 'Abschlussfest', on: '2027-06-25', time: ['17:00', '22:00'] },
      { kind: 'Elternabend', title: 'Abend Mitte', on: '2027-02-02', where: [MIDDLE] },
      { kind: 'Elternabend', title: 'Abend Oben', on: '2027-02-03', where: [UPPER] },
      { kind: 'Spezialdatum', title: 'Teamtag Mitte', on: '2027-02-06', where: [MIDDLE], team: true },
      { kind: 'Spezialdatum', title: 'Teamtag Oben', on: '2027-02-13', where: [UPPER], team: true },
      { kind: 'Aufführung', title: 'Theater', on: '2027-03-19', draft: true },
    ]);

    // Nothing is entered where Petra works: she sees every date, but no draft.
    const petra = await newPage();
    await signIn(petra, server, mail, PETRA.email);
    await openDates(petra);
    await expect(titles(petra)).toHaveText([
      'Abend Mitte',
      'Abend Oben',
      'Teamtag Mitte',
      'Teamtag Oben',
      'Abschlussfest',
    ]);
    await expect(petra.getByTestId('dates.add')).toHaveCount(0);
    await expect(petra.getByTestId('date.edit')).toHaveCount(0);

    // The school admin enters her site and level on her page; the list of Petra follows live.
    await admin.goto(`/people/${await withRpc(admin, server, (rpc) => staffId(rpc, PETRA.name))}`);
    const card = admin.getByTestId('staffPlaces');
    await expect(card.getByTestId('staffPlaces.text')).toHaveText('Überall: sieht alle Termine');
    await card.getByTestId('staffPlaces.edit').click();
    await card.getByTestId('places.all').uncheck();
    await level(admin, LERNWIL, 'Oberstufe').check();
    await card.getByTestId('staffPlaces.save').click();
    await expect(card.getByTestId('staffPlaces.text')).toHaveText(`${LERNWIL}: Oberstufe`);
    await expect(card.getByTestId('staffPlaces.saved')).toHaveText('Gespeichert.');
    await shot('UJ-17.S143', 'PersonDetail', admin);
    await expect(titles(petra)).toHaveText(['Abend Oben', 'Teamtag Oben', 'Abschlussfest']);

    // Mirjam has Leo in Spielhausen and Nora in Lernwil: what is for the team is not there, and each date names whose it is.
    await signIn(page, server, mail, mirjam.email);
    await openDates(page);
    await expect(titles(page)).toHaveText(['Abend Mitte', 'Abend Oben', 'Abschlussfest']);
    await expect(dateCard(page, 'Abend Mitte').getByTestId('date.where')).toHaveText('Für Leo');
    await expect(dateCard(page, 'Abend Oben').getByTestId('date.where')).toHaveText('Für Norah');
    await expect(dateCard(page, 'Abschlussfest').getByTestId('date.where')).toHaveText('Für Leo, Norah');
    await expect(page.getByTestId('lists.filter.site')).toHaveCount(0);
    await expect(page.getByTestId('dates.office')).toHaveCount(0);
    await shot('UJ-17.S143', 'Dates');

    // The secretary sees everything, also the draft, and changes nothing.
    const andrea = await newPage();
    await useSession(andrea, 'andrea');
    await openDates(andrea);
    await expect(titles(andrea)).toHaveCount(6);
    await expect(dateCard(andrea, 'Theater').getByTestId('date.draft')).toHaveText('Entwurf');
    await expect(andrea.getByTestId('date.edit')).toHaveCount(0);
  });

  test('a date that moves or is cancelled tells the families and the team it is for, with the old and the new day @UJ-17.S145 @phone', async ({
    page,
    newPage,
    server,
    mail,
    shot,
  }) => {
    await useSession(page, 'karin');
    await setUpPlaces(page, server);
    await writeDates(page, server, [
      { kind: 'Elternabend', title: 'Elternabend', on: '2027-03-04', time: ['19:00', '21:00'], where: [MIDDLE] },
    ]);
    const [mother, sandra] = [await newPage(), await newPage()];
    await signIn(mother, server, mail, mirjam.email);
    await signIn(sandra, server, mail, SANDRA_EMAIL);
    await openDates(mother);
    await expect(titles(mother)).toHaveText(['Elternabend']);

    await openDates(page);
    await dateCard(page, 'Elternabend').getByTestId('date.edit').click();
    await expect(form(page, 'tells')).toContainText('eine Mitteilung mit dem alten und dem neuen Datum');
    await form(page, 'from').fill('11.03.2027');
    await form(page, 'place').fill('Aula');
    await form(page, 'save').click();
    await expect(page.getByTestId('dates.saved')).toContainText('Personen erhalten eine Mitteilung.');
    await shot('UJ-17.S145', 'Dates');
    // Live on the open page, and as a notice; the email names neither the date nor a child.
    await expect(dateCard(mother, 'Elternabend').getByTestId('date.days')).toHaveText('Do, 11.03.2027');
    await server.quiesce();
    const moved = 'Elternabend: neu 11.03.2027, 19:00–21:00, Aula (bisher 04.03.2027, 19:00–21:00)';
    const fresh = 'Neuer Termin: Elternabend, 04.03.2027, 19:00–21:00';
    for (const who of [mother, sandra]) expect(await noticeTexts(who)).toEqual([moved, fresh]);
    const mails = await notices(mail, mirjam.email);
    expect(mails).toHaveLength(2);
    expect(JSON.stringify(mails)).toContain('Termine der Schule');
    for (const word of ['Elternabend', 'Leo', '11.03.']) expect(JSON.stringify(mails)).not.toContain(word);

    // From now on for Lernwil: Sandra's child is in Spielhausen; Mirjam has Nora there, and hears nothing.
    await dateCard(page, 'Elternabend').getByTestId('date.edit').click();
    await level(page, SPIELHAUSEN, 'Mittelstufe').uncheck();
    await level(page, LERNWIL, 'Oberstufe').check();
    await form(page, 'save').click();
    await expect(page.getByTestId('dates.saved')).toContainText('gespeichert');
    const cancelled = 'Elternabend vom 11.03.2027, 19:00–21:00, Aula ist für dich abgesagt';
    expect(await noticeTexts(sandra)).toEqual([cancelled, moved, fresh]);
    expect(await noticeTexts(mother)).toEqual([moved, fresh]);

    // Cancelled: asked first, and gone everywhere.
    await dateCard(page, 'Elternabend').getByTestId('date.remove').click();
    await expect(page.getByTestId('date.removing')).toContainText('alle, für die er gilt, erhalten eine Mitteilung');
    await page.getByTestId('date.remove.cancel').click();
    await dateCard(page, 'Elternabend').getByTestId('date.remove').click();
    await page.getByTestId('date.remove.go').click();
    await expect(page.getByTestId('dates.saved')).toContainText('«Elternabend» gelöscht.');
    await expect(titles(page)).toHaveCount(0);
    expect(await noticeTexts(mother)).toEqual([cancelled, moved, fresh]);
    await openDates(mother);
    await expect(titles(mother)).toHaveCount(0);
  });

  test('a day off entered here stands in the school year of the settings, and one entered there stands here @UJ-17.S146 @phone', async ({
    page,
    newPage,
    server,
    mail,
    shot,
  }) => {
    const mother = await newPage();
    await signIn(mother, server, mail, mirjam.email);
    await openDates(mother);
    await expect(mother.getByTestId('date.title')).toHaveText(
      seed.calendar.holidays.filter((h) => h.lastDay >= '2027-01-11').map((h) => h.name),
    );
    await useSession(page, 'karin');
    await page.goto('/');
    await openDates(page);
    await page.getByTestId('dates.add').click();
    await form(page, 'kind').selectOption({ label: 'schulfreier Tag' });
    await expect(form(page, 'dayOff')).toContainText('Gilt für die ganze Schule');
    for (const id of ['start', 'place', 'team', 'draft']) await expect(form(page, id)).toHaveCount(0);
    await form(page, 'title').fill('Weiterbildung des Teams');
    await form(page, 'from').fill('12.03.2027');
    await shot('UJ-17.S146', 'DateForm');
    await form(page, 'save').click();
    await expect(mother.getByTestId('date.title').filter({ hasText: 'Weiterbildung des Teams' })).toBeVisible();

    // The same day in the settings; moved there, it moves here and tells the families.
    await page.goto('/settings');
    const card = page.getByTestId('settings.calendar');
    const named = (name: string) => card.getByTestId('settings.calendar.holiday.name').getByText(name, { exact: true });
    await expect(named('Weiterbildung des Teams')).toBeVisible();
    await card.getByTestId('settings.calendar.edit').click();
    const row = card.getByRole('group', { name: 'Weiterbildung des Teams' });
    await row.getByTestId('settings.holiday.from').fill('19.03.2027');
    await row.getByTestId('settings.holiday.to').fill('19.03.2027');
    await card.getByTestId('settings.calendar.save').click();
    await expect(named('Weiterbildung des Teams')).toBeVisible();
    await expect(dateCard(mother, 'Weiterbildung des Teams').getByTestId('date.days')).toHaveText('Fr, 19.03.2027');
    await card.getByTestId('settings.allDates').click();
    await expect(dateCard(page, 'Weiterbildung des Teams').getByTestId('date.kind')).toHaveText('schulfreier Tag');
    expect(await noticeTexts(mother)).toEqual([
      'Weiterbildung des Teams: neu 19.03.2027 (bisher 12.03.2027)',
      'Neuer Termin: Weiterbildung des Teams, 12.03.2027',
    ]);
  });

  test('all dates go into the next school year on the same weekday, as drafts the families see once they are released @UJ-17.S147 @phone', async ({
    page,
    newPage,
    server,
    mail,
    shot,
  }) => {
    await useSession(page, 'karin');
    await setUpPlaces(page, server);
    await writeDates(page, server, [
      { kind: 'Elternabend', title: 'Elternabend', on: '2027-02-04', time: ['19:00', '21:00'], where: [MIDDLE] },
      { kind: 'Landschulwoche/Lager', title: 'Lager', on: '2027-05-24', to: '2027-05-28' },
    ]);
    await createNextYear(page, server);
    const petra = await newPage();
    await signIn(petra, server, mail, PETRA.email);
    await openDates(petra);
    await petra.getByTestId('dates.year').selectOption({ label: '2027/28' });
    await expect(petra.getByTestId('dates.empty')).toBeVisible();

    await page.goto('/');
    await openDates(page);
    // One date first, then all: what has a copy is not copied again.
    await dateCard(page, 'Elternabend').getByTestId('date.copy').click();
    await expect(page.getByTestId('dates.saved')).toContainText('1 Termin als Entwurf in 2027/28 kopiert');
    await page.getByTestId('dates.copyAll').click();
    await expect(page.getByTestId('dates.saved')).toContainText('1 Termin als Entwurf in 2027/28 kopiert');
    await expect(page.getByTestId('dates.year').locator('option:checked')).toHaveText('2027/28');
    // 4 February 2027 and 3 February 2028 are Thursdays; no holiday came along.
    await expect(page.getByTestId('date.title')).toHaveText(['Elternabend', 'Lager']);
    await expect(page.getByTestId('date.days')).toHaveText(['Do, 03.02.2028', 'Mo, 22.05. – Fr, 26.05.2028']);
    await expect(dateCard(page, 'Elternabend').getByTestId('date.where')).toHaveText(`${SPIELHAUSEN}: Mittelstufe`);
    await expect(page.getByTestId('dates.drafts')).toContainText(
      '2 Entwürfe. Nur Schulleitung und Sekretariat sehen sie.',
    );
    await shot('UJ-17.S147', 'Dates');
    await expect(petra.getByTestId('dates.empty')).toBeVisible();

    // A draft can still move, and that tells nobody; then all of them are released.
    await dateCard(page, 'Elternabend').getByTestId('date.edit').click();
    await expect(form(page, 'draft')).toBeChecked();
    await form(page, 'from').fill('10.02.2028');
    await form(page, 'save').click();
    await expect(page.getByTestId('dates.saved')).toHaveText('«Elternabend» gespeichert.');
    await page.getByTestId('dates.releaseAll').click();
    await expect(page.getByTestId('dates.saved')).toHaveText(
      '2 Termine freigegeben. Die Familien und das Team sehen sie jetzt.',
    );
    await expect(petra.getByTestId('date.title')).toHaveText(['Elternabend', 'Lager']);
    await expect(petra.getByTestId('date.days').first()).toHaveText('Do, 10.02.2028');
    await expect(page.getByTestId('dates.drafts')).toHaveCount(0);
    await server.quiesce();
    // Only the two dates of the running year told her, none of the release.
    expect(await notices(mail, PETRA.email)).toHaveLength(2);
    // The common release is over: a date that comes now tells whom it is for.
    await page.getByTestId('dates.add').click();
    await form(page, 'kind').selectOption({ label: 'Aufführung' });
    await form(page, 'from').fill('17.03.2028');
    await expect(form(page, 'announces')).toBeVisible();
    await form(page, 'save').click();
    await expect(titles(petra)).toHaveText(['Elternabend', 'Aufführung', 'Lager']);
    expect((await noticeTexts(petra))[0]).toBe('Neuer Termin: Aufführung, 17.03.2028');
  });

  test('the office ticks the families that have the letter, and nobody is forgotten @UJ-17.S148 @phone', async ({
    page,
    server,
    shot,
  }) => {
    await useSession(page, 'andrea');
    await page.goto('/');
    await openDates(page);
    await page.getByTestId('dates.letters').click();
    const family = (name: string) =>
      page.getByTestId('letter').filter({ has: page.getByTestId('letter.child').filter({ hasText: name }) });
    const count = page.getByTestId('letters.open');
    const before = Number(/\((\d+)\)/.exec((await count.textContent())!)![1]);
    // Brother and sister are one family.
    await expect(family('Leo Keller').getByTestId('letter.child')).toHaveText([
      'Leo Keller · 3./4. Klasse',
      'Norah Keller · OS 7/8',
    ]);
    await expect(family('Leo Keller').getByTestId('letter.guardians')).toHaveText(mirjam.name);
    // Mael's parents have no home in common: a letter each.
    await expect(family('Mael Wyss').getByTestId('letter.guardians')).toHaveText(['Reto Wyss', 'Sandra Wyss']);
    await page.getByTestId('letters.day').fill('12.01.2027');
    await family('Leo Keller').getByTestId('letter.tick').click();
    await expect(page.getByRole('alert')).toHaveText('Bitte als TT.MM.JJJJ, spätestens heute.');
    await page.getByTestId('letters.day').fill('08.01.2027');
    await family('Leo Keller').getByTestId('letter.tick').click();
    await expect(family('Leo Keller')).toHaveCount(0);
    await expect(count).toHaveText(`Noch nicht erhalten (${before - 1})`);
    await shot('UJ-17.S148', 'DateLetters');
    await page.getByTestId('letters.done').click();
    await expect(page.getByTestId('letter')).toHaveCount(1);
    await expect(family('Leo Keller').getByTestId('letter.on')).toHaveText('Erhalten am 08.01.2027');
    await family('Leo Keller').getByTestId('letter.tick').click();
    await expect(page.getByTestId('letters.empty')).toHaveText('Noch keine Familie hat den Brief erhalten.');
    await page.getByTestId('letters.open').click();
    await expect(family('Leo Keller')).toBeVisible();
    // The next school year has a list of its own.
    await withRpc(page, server, async (rpc) => {
      const { years, yearId } = await firstValueFrom(
        rpc.transport.request(dates, dates.methods.listDateLetters, { yearId: '' }),
      );
      expect(years.map((y) => y.id)).toEqual([yearId]);
    });
  });

  test('two at once, and the calls of those who may not @UJ-17.E144', async ({
    page,
    newPage,
    newTab,
    server,
    mail,
    shot,
  }) => {
    await useSession(page, 'karin');
    const [id] = await writeDates(page, server, [{ kind: 'Elternabend', title: 'Elternabend', on: '2027-03-04' }]);
    await page.goto('/dates');
    const other = await newTab();
    await other.goto('/dates');
    for (const tab of [page, other]) await dateCard(tab, 'Elternabend').getByTestId('date.edit').click();
    await form(other, 'title').fill('Elternabend mit Film');
    await form(other, 'save').click();
    await expect(other.getByTestId('dates.saved')).toHaveText('«Elternabend mit Film» gespeichert.');
    // What she typed stays until she loads the new state.
    await form(page, 'title').fill('Elternabend ohne Film');
    await form(page, 'save').click();
    await expect(form(page, 'refused')).toContainText('Inzwischen');
    await expect(form(page, 'title')).toHaveValue('Elternabend ohne Film');
    await shot('UJ-17.E144', 'DateForm');
    await form(page, 'refused.reload').click();
    await expect(form(page, 'title')).toHaveValue('Elternabend mit Film');

    // The secretary reads and keeps the letters; a teacher and a mother change nothing, whatever their browser sends.
    const [andrea, lukas, mother] = [await newPage(), await newPage(), await newPage()];
    await useSession(andrea, 'andrea');
    await useSession(lukas, 'lukas');
    await signIn(mother, server, mail, mirjam.email);
    await andrea.goto('/dates/kinds');
    await expect(andrea).toHaveURL('/overview');
    for (const who of [andrea, lukas, mother])
      await withRpc(who, server, async (rpc) => {
        const { yearId, dates: list, kinds } = await listDates(rpc);
        const idempotencyKey = crypto.randomUUID();
        const date = { ...list.find((d) => d.id === id)!, firstDay: localDate('2027-03-05') };
        const m = dates.methods;
        const call = <T>(x: Promise<T>) => codeOf(x);
        const send = rpc.transport;
        const kind = { ...kinds[0]!, name: 'x' };
        expect([
          await call(
            firstValueFrom(send.request(dates, m.saveSchoolDate, { idempotencyKey, yearId, date, correction: false })),
          ),
          await call(
            firstValueFrom(send.request(dates, m.removeSchoolDate, { idempotencyKey, id: id!, rowVersion: 2n })),
          ),
          await call(firstValueFrom(send.request(dates, m.copySchoolDates, { idempotencyKey, yearId, dateId: '' }))),
          await call(
            firstValueFrom(
              send.request(dates, m.releaseSchoolDates, { idempotencyKey, yearId, dateIds: [id!], overwriteIds: [] }),
            ),
          ),
          await call(firstValueFrom(send.request(dates, m.saveDateKind, { idempotencyKey, kind }))),
        ]).toEqual(Array(5).fill(GrpcStatus.PERMISSION_DENIED));
        const letters = await call(firstValueFrom(send.request(dates, m.listDateLetters, { yearId })));
        expect(letters).toBe(who === andrea ? 'answered' : GrpcStatus.PERMISSION_DENIED);
      });
  });
});
