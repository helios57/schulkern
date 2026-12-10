import type { Page } from '@playwright/test';
import { expect, test } from '../../fixtures';
import { BEN, STEFAN, student } from '../../fixtures/behalf';
import { withRpc, writeOfferings } from '../../fixtures/catalog';
import { ELIN } from '../../fixtures/decide';
import { signIn, signInByLink, useSession } from '../../fixtures/login';
import { JOURNEY_DAY } from '../../fixtures/planner';
import { seed } from '../../fixtures/seed';
import { moveWindow } from '../../fixtures/warnings';
import { enrolFor, showEpoch2, studentIds, weekCell } from '../../fixtures/week';

// UJ-17.S47 and S55: the school admin changes what is released (slice 2D.2, feature epochs, boards
// OfferingDetail, OfferingEdit, Modules, Epochs and Browse). The day is the journey's, 2026-10-06. Karin uses
// the session the setup project signed in for real; the others have a page each, signed in before they are told
// anything (a notice must not disturb a sign-in link).

const staff = (name: string) => seed.roster.staff.find((s) => s.name === name)!;
const LARA = student('Lara Wenger');

/** The texts of a person's notices that contain a word. */
async function notices(page: Page, word: string): Promise<string[]> {
  await page.goto('/notifications');
  await expect(page.getByTestId('notifications.entry').first()).toBeVisible();
  return (await page.getByTestId('notifications.entry.what').allTextContents()).filter((t) => t.includes(word));
}

test.describe('UJ-17 the office changes what is released', () => {
  test('Töpfern gets Zimmer 5 and Petra Lang: 3 enrolments, their families, coaches and both teachers told once, one audit row @UJ-17.S47', async ({
    page,
    server,
    mail,
    newPage,
    shot,
  }) => {
    await server.clock.set(JOURNEY_DAY);
    await server.quiesce();
    const [elin, stefan, ruth, petra, lukas] = await Promise.all([
      newPage(),
      newPage(),
      newPage(),
      newPage(),
      newPage(),
    ]);
    await Promise.all([
      signInByLink(elin, server, mail, ELIN.email),
      signInByLink(stefan, server, mail, STEFAN.email),
      signIn(ruth, server, mail, staff('Ruth Ammann').email),
      signIn(petra, server, mail, staff('Petra Lang').email),
      useSession(lukas, 'lukas'),
      useSession(page, 'karin'),
    ]);
    // Töpfern (Tue W4, Ruth Ammann) has three enrolments: Elin and Lara (coach Lukas Meier) and Ben.
    let offeringId = '';
    await withRpc(page, server, async (admin) => {
      [offeringId] = await writeOfferings(admin, 2, [{ title: 'Töpfern', weekday: 2, first: 4 }]);
      const ids = await studentIds(admin);
      for (const s of [ELIN, LARA, BEN]) expect(await enrolFor(admin, ids.get(s.name)!, offeringId)).toBe(3);
    });
    await server.quiesce();
    await elin.goto('/');
    await showEpoch2(elin);
    await expect(weekCell(elin, 2, 4).getByTestId('week.cell.meta')).toContainText('Aula · Ruth Ammann');

    // The form: the new room and the new teacher; it names the 3 enrolments that are informed; no reason is asked.
    await page.goto(`/modules/offerings/${offeringId}`);
    await expect(page.getByTestId('offeringDetail.participant')).toHaveCount(3);
    await shot('UJ-17.S47', 'OfferingDetail');
    await page.getByTestId('offeringDetail.edit').click();
    await page.getByTestId('offeringEdit.reopen').click();
    await page.getByTestId('offeringEdit.room').selectOption({ label: 'Zimmer 5' });
    await page.getByTestId('offeringEdit.handOver').selectOption({ label: 'Petra Lang' });
    await expect(page.getByTestId('offeringEdit.effect.text')).toHaveText('3 Einschreibungen: Alle werden informiert.');
    await expect(page.getByTestId('offeringEdit.capacity')).toHaveCount(0);
    await shot('UJ-17.S47', 'OfferingEdit');
    await page.getByTestId('offeringEdit.saveChange').click();
    await expect(page.getByTestId('offeringEdit.status')).toHaveText('Gespeichert.');
    await expect(page.getByTestId('offeringEdit.informed')).toContainText('3 Einschreibungen');
    // Elin's Meine Woche, open since before the change, shows the new room and teacher live, without a reload.
    await expect(weekCell(elin, 2, 4).getByTestId('week.cell.meta')).toContainText('Zimmer 5 · Petra Lang');

    // The 3 students, their guardians and their coaches get one notice with the old and the new room and teacher.
    const text = '«Töpfern» wurde geändert: Raum Aula → Zimmer 5; Lehrperson Ruth Ammann → Petra Lang';
    expect(await notices(elin, 'wurde geändert')).toEqual([text]);
    expect(await notices(stefan, 'wurde geändert')).toEqual([text]);
    // Lukas coaches two of the three students and is told once.
    expect(await notices(lukas, 'wurde geändert')).toEqual([text]);
    // Both teachers are told of their own part (neither coaches one of the three); the person who made it gets none.
    expect(await notices(ruth, 'unterrichtest')).toEqual(['Du unterrichtest «Töpfern» nicht mehr.']);
    expect(await notices(petra, 'unterrichtest')).toEqual(['Du unterrichtest jetzt «Töpfern».']);
    await page.goto('/notifications');
    await expect(page.getByTestId('notifications.entry.what').filter({ hasText: 'wurde geändert' })).toHaveCount(0);
    await server.quiesce();
    for (const email of [ELIN.email, STEFAN.email, seed.people.lukas.email]) {
      expect(
        (await mail.to(email)).filter((m) => m.text.includes('Plan geändert')),
        email,
      ).toHaveLength(1);
    }

    // The offering leaves Ruth's Meine Module and appears in Petra's; Meine Woche shows the new room live (above).
    const card = (p: Page) =>
      p
        .getByTestId('modules.card')
        .filter({ has: p.getByTestId('modules.card.title').getByText('Töpfern', { exact: true }) });
    await ruth.goto('/modules');
    await expect(card(ruth).getByTestId('modules.card.offering')).toHaveCount(0);
    await petra.goto('/modules');
    await expect(card(petra).getByTestId('modules.card.place')).toContainText('Zimmer 5');
    await shot('UJ-17.S47', 'Modules', petra);

    // One audit row: before and after.
    await page.goto('/audit');
    const rows = page.getByTestId('audit.row').filter({ hasText: '«Töpfern» geändert' });
    await expect(rows).toHaveCount(1);
    await expect(rows.getByTestId('audit.actor')).toHaveText(seed.people.karin.name);
    await expect(rows.getByTestId('audit.change')).toHaveText(
      '«Töpfern» geändert: Raum Aula, Lehrpersonen Ruth Ammann → Raum Zimmer 5, Lehrpersonen Petra Lang',
    );
  });

  test('the Epoch 3 window starts earlier and later again: students, guardians and teachers told with the message; Epoch 5 tells nobody @UJ-17.S55', async ({
    page,
    server,
    mail,
    newPage,
    shot,
  }) => {
    await server.clock.set(JOURNEY_DAY);
    await server.quiesce();
    const [elin, stefan, lukas] = await Promise.all([newPage(), newPage(), newPage()]);
    await Promise.all([
      signInByLink(elin, server, mail, ELIN.email),
      signInByLink(stefan, server, mail, STEFAN.email),
      useSession(lukas, 'lukas'),
      useSession(page, 'karin'),
    ]);
    // Epoch 3 has its window from 2026-11-30 and a released offering of Lukas's; Epoch 5 has none.
    let epoch3 = '';
    await withRpc(page, server, async (admin) => {
      epoch3 = await moveWindow(admin, 3, '2026-11-30', '2026-12-11');
      await writeOfferings(admin, 3, [{ title: 'Holzwerkstatt I', weekday: 4, first: 2 }]);
    });
    await server.quiesce();
    const holz = (p: Page) =>
      p
        .getByTestId('browse.card')
        .filter({ has: p.getByTestId('browse.card.title').getByText('Holzwerkstatt I', { exact: true }) });
    await elin.goto(`/plan/search?epoch=${epoch3}&q=holzwerkstatt`);
    await expect(holz(elin).getByTestId('browse.card.opens')).toHaveText('Einschreibung ab 30.11.2026');

    // The form says who is told and offers the message field; the window starts on 05.10.2026.
    await page.goto('/modules/epochs');
    await page.getByRole('button', { name: 'Epoche 3 bearbeiten' }).click();
    await expect(page.getByTestId('epochs.notice')).toHaveText(
      'Epoche 3 hat freigegebene Angebote: Schülerinnen und Schüler, Eltern und Lehrpersonen werden informiert.',
    );
    await expect(page.getByTestId('epochs.enFrom')).toHaveValue('30.11.2026');
    await page.getByTestId('epochs.enFrom').fill('05.10.2026');
    await page.getByTestId('epochs.message').fill('Die Einschreibung beginnt früher.');
    await shot('UJ-17.S55', 'Epochs');
    await page.getByTestId('epochs.save').click();
    await expect(page.getByTestId('epochs.status')).toContainText('Gespeichert');
    const three = page
      .getByTestId('epochs.row')
      .filter({ has: page.getByTestId('epochs.row.name').getByText('Epoche 3') });
    await expect(three.getByTestId('epochs.row.state')).toHaveText('Einschreibung offen');

    // Students can enrol now.
    await elin.reload();
    await expect(holz(elin).getByTestId('browse.card.act')).toHaveText('Einschreiben');
    await expect(holz(elin).getByTestId('browse.card.opens')).toHaveCount(0);
    await shot('UJ-17.S55', 'Browse', elin);

    // Elin, her guardian and Lukas (teacher of the offering) each got one notice with the old and the new window.
    const earlier =
      'Epoche 3: Einschreibung 30.11.2026–11.12.2026 18:00 → 05.10.2026–11.12.2026 18:00 «Die Einschreibung beginnt früher.»';
    for (const p of [elin, stefan, lukas]) expect(await notices(p, 'Epoche 3:'), 'earlier').toEqual([earlier]);

    // Set back: the message is optional; they are told again and the epoch is planned again.
    await page.goto('/modules/epochs');
    await page.getByRole('button', { name: 'Epoche 3 bearbeiten' }).click();
    await expect(page.getByTestId('epochs.enFrom')).toHaveValue('05.10.2026');
    await page.getByTestId('epochs.enFrom').fill('30.11.2026');
    await page.getByTestId('epochs.save').click();
    await expect(three.getByTestId('epochs.row.state')).toHaveText('Geplant');
    const back = 'Epoche 3: Einschreibung 05.10.2026–11.12.2026 18:00 → 30.11.2026–11.12.2026 18:00';
    for (const p of [elin, stefan, lukas]) expect(await notices(p, 'Epoche 3:'), 'back').toEqual([back, earlier]);
    await server.quiesce();
    for (const email of [ELIN.email, STEFAN.email]) {
      expect(
        (await mail.to(email)).filter((m) => m.text.includes('Plan geändert')),
        email,
      ).toHaveLength(2);
    }

    // Epoch 5 has no released offering: no notice line, and nobody is told.
    await page.goto('/modules/epochs');
    await page.getByRole('button', { name: 'Epoche 5 bearbeiten' }).click();
    await expect(page.getByTestId('epochs.notice')).toHaveCount(0);
    await expect(page.getByTestId('epochs.message')).toHaveCount(0);
    await expect(page.getByTestId('epochs.enTime')).toHaveValue('18:00');
    await page.getByTestId('epochs.enTime').fill('17:00');
    await page.getByTestId('epochs.save').click();
    await expect(page.getByTestId('epochs.status')).toContainText('Gespeichert');
    for (const p of [elin, stefan, lukas]) expect(await notices(p, 'Epoche 5:')).toEqual([]);
    await server.quiesce();
    for (const email of [ELIN.email, STEFAN.email]) {
      expect(
        (await mail.to(email)).filter((m) => m.text.includes('Plan geändert')),
        email,
      ).toHaveLength(2);
    }
  });
});
