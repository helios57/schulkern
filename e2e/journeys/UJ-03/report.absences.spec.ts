import { GrpcStatus } from 'nggorpc';
import { firstValueFrom } from 'rxjs';
import {
  AbsenceHalf,
  CancelAbsenceRequest,
  ChangeAbsenceRequest,
  PreviewAbsenceRequest,
  ReportAbsenceRequest,
} from '../../../frontend/src/gen/schulkern/absences/v1/absences';
import { expect, test } from '../../fixtures';
import { absences, reportAbsent } from '../../fixtures/absences';
import { withRpc } from '../../fixtures/catalog';
import { signIn, signInByLink, useSession } from '../../fixtures/login';
import { decideRaw, requestsOf } from '../../fixtures/requests';
import { seed } from '../../fixtures/seed';
import { guardianAccepts } from '../../fixtures/week';

// UJ-03, a guardian reports an absence with only core and `absences` on (slice 6C.1; REQ-CUST-OPS-001, -002, REQ-CUST-SAFE-012; boards
// AbsenceReport, Requests, Notifications). The clock stands on Monday 2027-01-11, 08:00.

const { mirjam, lukas } = seed.people;
const lara = seed.roster.students.find((x) => x.name === 'Lara Wenger')!;
const reto = seed.roster.guardians.find((g) => g.name === 'Reto Wyss')!;
const SANDRA = 'sandra@example.ch';
const day = (date: number) => ({ year: 2027, month: 1, day: date });

test.describe('UJ-03 a guardian reports an absence', () => {
  test('over a weekend, seen and shortened by the other household, then withdrawn @UJ-03.S73 @phone', async ({
    page,
    newPage,
    server,
    mail,
    shot,
  }) => {
    // Reto is invited; the school admin sends the invitation and he accepts it.
    const karin = await newPage();
    await useSession(karin, 'karin');
    await guardianAccepts(karin, page, server, mail, reto);
    const told = (await mail.to(SANDRA)).length;
    await page.getByTestId('shell.nav.daily').click();
    await expect(page).toHaveURL('/absences');
    const form = page.getByTestId('absences.form');
    // One child: the page asks for no name.
    await expect(form.getByTestId('absences.child')).toHaveCount(0);
    await expect(form.getByTestId('absences.first')).toHaveValue('11.01.2027');
    await form.getByTestId('absences.span.range').click();
    await form.getByTestId('absences.first').fill('16.01.2027');
    await form.getByTestId('absences.last').fill('17.01.2027');
    await expect(form).toContainText('In dieser Zeit ist keine Schule.');
    await form.getByTestId('absences.first').fill('15.01.2027');
    await form.getByTestId('absences.last').fill('18.01.2027');
    await expect(form.getByTestId('absences.counts')).toHaveText(
      'Zählt für 2 Schultage: Fr, 15.01.2027 · Mo, 18.01.2027. Wochenenden und schulfreie Tage zählen nicht.',
    );
    await expect(form.getByTestId('absences.informed')).toHaveText(
      'Sandra Wyss wird informiert, ohne Grund und ohne Notiz.',
    );
    await form.getByTestId('absences.note').fill('38.8 °C Fieber');
    await expect(form).toContainText(
      'Grund und Notiz lesen nur die Lehrpersonen, das Sekretariat und die Schulleitung.',
    );
    await shot('UJ-03.S73', 'AbsenceReport');
    await form.getByTestId('absences.send').click();
    await expect(page.getByTestId('absences.saved')).toHaveText(
      'Mael ist abgemeldet: Fr, 15.01.2027 bis Mo, 18.01.2027.',
    );
    const mine = page.getByTestId('absences.item');
    await expect(mine.getByTestId('absences.item.facts')).toHaveText('Ganzer Tag · Krankheit');
    await expect(mine.getByTestId('absences.item.note')).toHaveText('«38.8 °C Fieber»');

    // Sandra is told the days, not why; her email names neither the child nor the days.
    await server.quiesce();
    const mails = await mail.to(SANDRA);
    expect(mails).toHaveLength(told + 1);
    expect(mails[0]!.subject + mails[0]!.text).not.toMatch(/Mael|Fieber|Krankheit|15\.01/);
    const sandra = await newPage();
    await signInByLink(sandra, server, mail, SANDRA);
    await sandra.goto('/notifications');
    await expect(sandra.getByTestId('notifications.entry.what').first()).toHaveText(
      'Mael ist abgemeldet: Fr 15.01.2027 bis Mo 18.01.2027.',
    );
    await shot('UJ-03.S73', 'Notifications', sandra);
    await sandra.goto('/absences');
    // She reports Friday, which is reported already: nothing changes and nobody is told again.
    const hers = sandra.getByTestId('absences.form');
    await hers.getByTestId('absences.first').fill('15.01.2027');
    await expect(hers.getByTestId('absences.reported')).toHaveText(
      'Mael ist für diese Tage schon abgemeldet: Fr, 15.01.2027',
    );
    await hers.getByTestId('absences.send').click();
    await expect(sandra.getByTestId('absences.saved')).toHaveText(
      'Mael war für diese Tage schon abgemeldet. Es ändert sich nichts.',
    );
    const shared = sandra.getByTestId('absences.item');
    await expect(shared.getByTestId('absences.item.facts')).toHaveText('Ganzer Tag · gemeldet von Reto Wyss');
    await expect(shared.getByTestId('absences.item.note')).toHaveCount(0);

    // Reto has a new report open; Sandra shortens the first one, and his list follows without touching what he typed.
    await page.getByTestId('absences.new').click();
    await form.getByTestId('absences.note').fill('Zahnarzt');
    await shared.getByTestId('absences.item.change').click();
    const change = sandra.getByTestId('absences.change.form');
    // Nothing is chosen for her, so a save without a choice changes nothing.
    await change.getByTestId('absences.change.save').click();
    await expect(change.getByTestId('absences.change.kindError')).toHaveText('Bitte wählen, was sich ändert.');
    await change.getByTestId('absences.change.back').click();
    await change.getByTestId('absences.change.day').fill('18.01.2027');
    await change.getByTestId('absences.change.afternoon').check();
    await shot('UJ-03.S73', 'AbsenceReport', sandra);
    await change.getByTestId('absences.change.save').click();
    await expect(sandra.getByTestId('absences.saved')).toHaveText(
      'Mael Wyss wird wieder erwartet: Mo, 18.01.2027, Nachmittag.',
    );
    await expect(mine.getByTestId('absences.item.title')).toHaveText([
      'Mael Wyss · Mo, 18.01.2027',
      'Mael Wyss · Fr, 15.01.2027',
    ]);
    await expect(mine.first().getByTestId('absences.item.facts')).toHaveText('Vormittag · Krankheit');
    await expect(form.getByTestId('absences.note')).toHaveValue('Zahnarzt');

    // Mael is well again: Reto withdraws the rest; the open report stays as he typed it.
    for (const [title, days] of [
      ['Mo, 18.01.2027', 'Mo, 18.01.2027, Vormittag'],
      ['Fr, 15.01.2027', 'Fr, 15.01.2027'],
    ] as const) {
      const item = mine.filter({ hasText: title });
      await item.getByTestId('absences.item.change').click();
      await page.getByTestId('absences.change.withdraw').click();
      await page.getByTestId('absences.change.save').click();
      await expect(page.getByTestId('absences.saved')).toHaveText(`Mael Wyss wird wieder erwartet: ${days}.`);
      await expect(item).toHaveCount(0);
    }
    await expect(page.getByTestId('absences.none')).toBeVisible();
    await expect(form.getByTestId('absences.note')).toHaveValue('Zahnarzt');
    await sandra.goto('/notifications');
    await expect(sandra.getByTestId('notifications.entry.what').first()).toHaveText(
      'Mael wird wieder erwartet: Fr 15.01.2027.',
    );
    await page.goto('/notifications');
    await expect(page.getByTestId('notifications.entry.what').first()).toHaveText(
      'Mael wird wieder erwartet: Mo 18.01.2027, Nachmittag. Weiterhin abgemeldet: Fr 15.01.2027; Mo 18.01.2027, Vormittag.',
    );
  });

  test('for days that are over goes to the secretary, who confirms one and declines one @UJ-03.E8 @phone', async ({
    page,
    newPage,
    server,
    mail,
    shot,
  }) => {
    await signIn(page, server, mail, mirjam.email);
    await page.goto('/absences');
    const form = page.getByTestId('absences.form');
    const past = async (date: string, note: string) => {
      await form.getByTestId('absences.child').filter({ hasText: 'Leo' }).click();
      await form.getByTestId('absences.span.pm').click();
      await form.getByTestId('absences.first').fill(date);
      await expect(form.getByTestId('absences.past')).toContainText('Das Datum liegt in der Vergangenheit.');
      await form.getByTestId('absences.note').fill(note);
    };
    await past('08.01.2027', 'Bauchweh');
    await expect(form.getByTestId('absences.send')).toHaveText('Trotzdem melden');
    await shot('UJ-03.E8', 'AbsenceReport');
    await form.getByTestId('absences.send').click();
    await expect(page.getByTestId('absences.saved')).toHaveText(
      'Die vergangenen Tage sind als Gesuch beim Sekretariat.',
    );
    await page.getByTestId('absences.new').click();
    await past('07.01.2027', '');
    await form.getByTestId('absences.send').click();
    const items = page.getByTestId('absences.item');
    await expect(items.getByTestId('absences.item.state')).toHaveText(['Beim Sekretariat', 'Beim Sekretariat']);
    // The page offers the same days for the other child; she reports another day of Leo instead, by mistake, and takes it back.
    await expect(page.getByTestId('absences.also')).toHaveText('Auch Norah abmelden');
    await page.getByTestId('absences.new').click();
    await past('06.01.2027', '');
    await form.getByTestId('absences.send').click();
    const mistake = items.filter({ hasText: '06.01.2027' });
    await mistake.getByTestId('absences.item.takeBack').click();
    await expect(page.getByTestId('absences.saved')).toHaveText('Das Gesuch ist zurückgezogen.');
    await expect(mistake).toHaveCount(0);

    // The secretary finds both from her overview; the family's words stand there and in no notice.
    const andrea = await newPage();
    await useSession(andrea, 'andrea');
    await andrea.goto('/overview');
    await expect(andrea.getByTestId('people.dashboard.requests.title')).toHaveText('2 offene Anfragen');
    await expect(andrea.getByTestId('people.dashboard.requests.hint')).toHaveText(
      'die älteste wartet bei Sekretariat (Andrea Brunner)',
    );
    await andrea.getByTestId('people.dashboard.requests').click();
    await expect(andrea).toHaveURL('/requests');
    const row = (date: string) => andrea.getByTestId('requests.row').filter({ hasText: date });
    await expect(andrea.getByTestId('requests.row')).toHaveCount(2);
    await row('08.01.2027').click();
    const card = andrea.getByTestId('request.card');
    await expect(card.getByTestId('request.what')).toHaveText(
      `${mirjam.name} meldet Leo Keller nachträglich ab: Fr, 08.01.2027, Nachmittag.`,
    );
    await expect(card.getByTestId('request.facts')).toHaveText('Grund und Notiz der Familie: Krankheit · «Bauchweh»');
    await expect(card.getByTestId('request.warning')).toHaveText('Datum in der Vergangenheit');
    // Both answers need a reason, and a teacher who does not own the request decides nothing.
    for (const answer of ['request.decline', 'request.approve']) {
      await card.getByTestId(answer).click();
      await expect(card.getByTestId('request.reason.error')).toHaveText(
        'Bitte eine Begründung angeben, auch beim Zurückweisen.',
      );
    }
    const teacher = await newPage();
    await useSession(teacher, 'lukas');
    const [first] = await requestsOf(andrea, server);
    expect(await requestsOf(teacher, server)).toEqual([]);
    expect(await decideRaw(teacher, server, first!.id, true, 'Ja')).toBe(`${GrpcStatus.PERMISSION_DENIED}:owner`);
    await card.getByTestId('request.reason').fill('Mit der Klassenlehrperson geklärt');
    await shot('UJ-03.E8', 'Requests', andrea);
    await card.getByTestId('request.approve').click();
    const confirmed = items.filter({ hasText: '08.01.2027' });
    await expect(confirmed.getByTestId('absences.item.state')).toHaveText('Bestätigt');
    await expect(confirmed.getByTestId('absences.item.decision')).toHaveText(
      'Bestätigt von Andrea Brunner: «Mit der Klassenlehrperson geklärt»',
    );
    await row('07.01.2027').click();
    await card.getByTestId('request.reason').fill('Leo war an diesem Tag im Unterricht');
    await card.getByTestId('request.decline').click();
    const declined = items.filter({ hasText: '07.01.2027' });
    await expect(declined.getByTestId('absences.item.state')).toHaveText('Abgelehnt');
    await expect(declined.getByTestId('absences.item.decision')).toHaveText(
      'Abgelehnt von Andrea Brunner: «Leo war an diesem Tag im Unterricht»',
    );
    await shot('UJ-03.E8', 'AbsenceReport');
    await andrea.getByTestId('requests.tab.decided').click();
    await expect(andrea.getByTestId('requests.row')).toHaveCount(2);
    await expect(row('08.01.2027').getByTestId('requests.row.result')).toHaveText('Angenommen');
    await expect(row('07.01.2027').getByTestId('requests.row.result')).toHaveText('Zurückgewiesen');
    expect(await decideRaw(andrea, server, first!.id, false, 'Doch nicht')).toBe(
      `${GrpcStatus.FAILED_PRECONDITION}:decided`,
    );
    await andrea.getByTestId('requests.tab.open').click();
    await page.goto('/notifications');
    await expect(page.getByTestId('notifications.entry.what').first()).toContainText(
      'Begründung: «Leo war an diesem Tag im Unterricht»',
    );
    await expect(page.getByTestId('shell.main')).not.toContainText('Bauchweh');

    // Both households report the same Friday for Mael: two requests, each decided on its own.
    const karin = await newPage();
    await useSession(karin, 'karin');
    const father = await newPage();
    await guardianAccepts(karin, father, server, mail, reto);
    const mother = await newPage();
    await signInByLink(mother, server, mail, SANDRA);
    const friday = { firstName: 'Mael', first: day(8), sendRequest: true };
    await reportAbsent(father, server, friday);
    await reportAbsent(mother, server, { ...friday, half: AbsenceHalf.ABSENCE_HALF_AFTERNOON });
    const rows = andrea.getByTestId('requests.row');
    await expect(rows.getByTestId('requests.row.same')).toHaveText(Array(2).fill('2 Meldungen für dieselben Tage'));
    // On a phone the list and the card take turns.
    const open = async (who: string) => {
      const row = rows.filter({ hasText: `${who} meldet` });
      if (!(await row.isVisible())) await andrea.getByTestId('requests.back').click();
      await row.click();
      // The card of the request before stays until the new one is drawn: what is typed belongs to the one that is shown.
      await expect(card.getByTestId('request.what')).toContainText(`${who} meldet`);
    };
    await open('Reto Wyss');
    await expect(andrea.getByTestId('requests.same')).toContainText(
      'Sandra Wyss meldet Mael Wyss nachträglich ab: Fr, 08.01.2027, Nachmittag.',
    );
    // What was typed for one request never stands under another.
    await card.getByTestId('request.reason').fill('Telefon mit Reto Wyss');
    await open('Sandra Wyss');
    await expect(card.getByTestId('request.what')).toContainText('Sandra Wyss');
    await expect(card.getByTestId('request.reason')).toHaveValue('');
    await open('Reto Wyss');
    await card.getByTestId('request.reason').fill('Telefon mit Reto Wyss');
    await shot('UJ-03.E8', 'Requests', andrea);
    await card.getByTestId('request.approve').click();
    const left = andrea.getByTestId('requests.left');
    await expect(left).toContainText('Für dasselbe Kind wartet noch:');
    await left.getByTestId('requests.left.open').click();
    await expect(card.getByTestId('request.absent')).toContainText(
      'An diesen Tagen ist Mael Wyss schon abgemeldet: Fr, 08.01.2027, Nachmittag.',
    );
    await expect(andrea.getByTestId('requests.same')).toHaveCount(0);
  });

  test('nobody but a guardian of the child reports or changes, and nobody learns more @UJ-03.E73', async ({
    page,
    newPage,
    server,
    mail,
    shot,
  }) => {
    await signInByLink(page, server, mail, SANDRA);
    const told = (await mail.to(SANDRA)).length;
    const saved = await reportAbsent(page, server, { firstName: 'Mael', first: day(12), note: '38.8 °C Fieber' });
    const { id, studentId, version } = saved.absence!;
    const days = { firstDay: day(13), lastDay: day(13), half: AbsenceHalf.ABSENCE_HALF_DAY };
    const m = absences.methods;
    const denied = { code: GrpcStatus.PERMISSION_DENIED };
    const change = ChangeAbsenceRequest.fromPartial({
      idempotencyKey: crypto.randomUUID(),
      absenceId: id,
      version,
      backDay: day(12),
      backAfternoon: true,
    });
    const cancel = CancelAbsenceRequest.fromPartial({ idempotencyKey: crypto.randomUUID(), absenceId: id, version });
    const report = ReportAbsenceRequest.fromPartial({
      idempotencyKey: crypto.randomUUID(),
      studentId,
      days,
      categoryId: saved.absence!.category!.id,
    });

    // The teacher of the class, a student and the mother of another family.
    const teacher = await newPage();
    await useSession(teacher, 'lukas');
    const student = await newPage();
    await signInByLink(student, server, mail, lara.email);
    const other = await newPage();
    await signIn(other, server, mail, mirjam.email);
    for (const who of [teacher, student, other])
      await withRpc(who, server, async ({ transport }) => {
        const refused = (call: Promise<unknown>) => expect(call).rejects.toMatchObject(denied);
        const preview = PreviewAbsenceRequest.fromPartial({ studentId, days });
        await refused(firstValueFrom(transport.request(absences, m.previewAbsence, preview)));
        await refused(firstValueFrom(transport.request(absences, m.reportAbsence, report)));
        await refused(firstValueFrom(transport.request(absences, m.changeAbsence, change)));
        await refused(firstValueFrom(transport.request(absences, m.cancelAbsence, cancel)));
      });
    for (const who of [student, other])
      await withRpc(who, server, async ({ transport }) => {
        const list = transport.request(absences, m.listAbsences, { day: day(12), classId: '' });
        await expect(firstValueFrom(list)).rejects.toMatchObject(denied);
      });
    await withRpc(teacher, server, async ({ transport }) => {
      await expect(firstValueFrom(transport.request(absences, m.getFamilyAbsences, {}))).rejects.toMatchObject(denied);
    });
    // The other family's page holds nothing of Mael; the student has no such page, and nobody was told anything.
    await other.goto('/absences');
    await expect(other.getByTestId('absences.none')).toBeVisible();
    await shot('UJ-03.E73', 'AbsenceReport', other);
    await student.goto('/absences');
    await expect(student).toHaveURL('/');
    await server.quiesce();
    expect(await mail.to(lukas.email)).toHaveLength(0);
    expect(await mail.to(SANDRA)).toHaveLength(told);
  });
});
