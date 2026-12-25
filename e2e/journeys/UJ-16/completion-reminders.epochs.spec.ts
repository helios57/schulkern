import type { Page } from '@playwright/test';
import { expect, test } from '../../fixtures';
import { DONE, entry, record } from '../../fixtures/completions';
import {
  FINN,
  FIRST_REMINDER,
  SECOND_REMINDER,
  THIRD_REMINDER,
  TIM,
  finnsWorld,
  onTheDay,
  signedIn,
} from '../../fixtures/evaluation';
import { useSession } from '../../fixtures/login';
import { seed } from '../../fixtures/seed';
import { noticeList } from '../../fixtures/unlock';
import { PETRA } from '../../fixtures/weekplans';

// UJ-16.S52 (slice 2F.10, feature epochs, boards Notifications and TeacherWeek; REQ-CUST-ACAD-018): after the closing week of Epoch 2
// Lukas Meier has left Finn Gerber and Tim Aebi open in Holzwerkstatt II. He is reminded 7 days after it, 7 days before Epoch 3 (which
// comes first here because of the Christmas break) and 14 days after the first; nobody else is.

const reminders = (texts: string[]) => texts.filter((t) => t.includes('offen:'));

test.describe('UJ-16 reminders of open completions', () => {
  test('two completions open in Holzwerkstatt II: Lukas is reminded on 25.12., 28.12. and 08.01. with the count, the to-do stays, Petra Lang and Tim are not reminded @UJ-16.S52 @phone', async ({
    server,
    mail,
    page,
    newPage,
    shot,
  }) => {
    const w = await finnsWorld(server, page);
    const [finn, tim] = [w.ids.get(FINN.name)!, w.ids.get(TIM.name)!];
    await onTheDay(server, '2026-12-16T09:00:00+01:00');
    const office = await newPage();
    await useSession(office, 'karin');
    for (const o of [w.rat, w.recht]) await record(office, server, o, [entry(finn, DONE), entry(tim, DONE)]);

    /** Lukas on the day of the clock. */
    const lukasNow = async (): Promise<Page> => {
      const lukas = await newPage();
      await useSession(lukas, 'lukas');
      return lukas;
    };
    await onTheDay(server, FIRST_REMINDER);
    let lukas = await lukasNow();
    expect(reminders(await noticeList(lukas))).toEqual(['2 Abschlüsse offen: Holzwerkstatt II (Epoche 2)']);
    await shot('UJ-16.S52', 'Notifications', lukas);
    // The email is neutral: no module, no child, no result.
    const [letter] = await mail.to(seed.people.lukas.email);
    const written = `${letter!.subject}\n${letter!.text}`;
    expect(written).toContain('Erinnerung an offene Abschlüsse');
    for (const word of ['Holzwerkstatt', 'Finn', 'Tim', 'Epoche 2']) expect(written).not.toContain(word);
    // The entry leads to *Abschluss*, where the two are open; the start page keeps the to-do, without Lernzeit and Klassenrat.
    await lukas.getByTestId('notifications.entry').filter({ hasText: '2 Abschlüsse offen' }).click();
    await lukas.getByTestId('notice.go').click();
    await expect(lukas.getByTestId('cmp.progress')).toHaveText('0 von 2 eingetragen');
    await lukas.goto('/');
    const todo = lukas.getByTestId('week.todo.completions');
    await expect(todo.getByTestId('week.todo.sub')).toHaveText('Holzwerkstatt II: 2 offen');
    await shot('UJ-16.S52', 'TeacherWeek', lukas);

    await onTheDay(server, THIRD_REMINDER);
    lukas = await lukasNow();
    expect(reminders(await noticeList(lukas))).toHaveLength(2);

    await onTheDay(server, '2027-01-06T09:00:00+01:00');
    lukas = await lukasNow();
    await record(lukas, server, w.holz, [entry(finn, DONE)]);
    await onTheDay(server, SECOND_REMINDER);
    lukas = await lukasNow();
    const texts = await noticeList(lukas);
    expect(reminders(texts)).toEqual([
      '1 Abschluss offen: Holzwerkstatt II (Epoche 2)',
      '2 Abschlüsse offen: Holzwerkstatt II (Epoche 2)',
      '2 Abschlüsse offen: Holzwerkstatt II (Epoche 2)',
    ]);
    // The first day of Epoch 3 told him as the coach of both (UJ-15.E32).
    expect(texts.filter((t) => t === 'Die Abschlüsse der Epoche 2 sind eingetragen, 1 ist noch offen.')).toHaveLength(
      2,
    );
    await lukas.goto('/');
    await expect(lukas.getByTestId('week.todo.completions').getByTestId('week.todo.sub')).toHaveText(
      'Holzwerkstatt II: 1 offen',
    );

    // Petra Lang recorded all of hers, and a student is never reminded.
    const petra = await signedIn(newPage, server, mail, PETRA.email);
    expect(reminders(await noticeList(petra))).toEqual([]);
    const pupil = await signedIn(newPage, server, mail, TIM.email);
    expect(reminders(await noticeList(pupil))).toEqual([]);
  });
});
