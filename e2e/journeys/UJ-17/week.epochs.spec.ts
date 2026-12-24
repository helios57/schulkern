import type { Page } from '@playwright/test';
import { GrpcStatus } from 'nggorpc';
import { firstValueFrom } from 'rxjs';
import { SettingsServiceDefinition } from '../../../frontend/src/gen/schulkern/core/v1/settings';
import { PlanServiceDefinition } from '../../../frontend/src/gen/schulkern/epochs/v1/plans';
import { expect, test } from '../../fixtures';
import { BEN, NICOLE, STEFAN, offerAll } from '../../fixtures/behalf';
import { ELIN } from '../../fixtures/decide';
import { signInByLink, useSession } from '../../fixtures/login';
import { JOURNEY_DAY, enrolAll, noraAccepts } from '../../fixtures/planner';
import { rawRpc } from '../../fixtures/rpc';
import { enrolAllFor, enrolFor, showEpoch2, studentIds, weekCell } from '../../fixtures/week';
import { proposeSelf } from '../../fixtures/self';
import { epochOf, moduleId, offer } from '../../fixtures/warnings';

// UJ-17: *Meine Woche* follows what the office changes (slice 2C.4, feature epochs, boards MyWeek,
// PersonEdit and TimeWindows). The day is the journey's, 2026-10-06: Epoch 1 runs, so the family opens
// Epoch 2 with the switcher. The office enrols students on their behalf through the domain services.

const plans = PlanServiceDefinition;
const settings = SettingsServiceDefinition;

/** Opens a student's person page from the people list. */
async function openStudent(page: Page, name: string): Promise<void> {
  await page.getByTestId('shell.nav.people').click();
  await expect(page).toHaveURL('/people');
  await page.getByTestId('people.list.search').fill(name);
  await expect(page.getByTestId('people.list.row')).toHaveCount(1);
  await page.getByTestId('people.list.name').click();
  await expect(page.getByTestId('people.person.name')).toHaveText(name);
}

test.describe('UJ-17 my week follows the office', () => {
  test('Nicole has Ben’s week open; her rights become Nur Information: the planner actions and tabs go, Enrol is PERMISSION_DENIED @UJ-17.S54', async ({
    page,
    server,
    mail,
    newPage,
    shot,
  }) => {
    await server.clock.set(JOURNEY_DAY);
    await server.quiesce();
    await useSession(page, 'karin');
    const admin = await rawRpc(page.request, server.url);
    let chor: string, zeichnen: string, sport: string, ben: string;
    try {
      const made = await offerAll(admin, [
        { title: 'Chor', teacher: 'Miriam Hofer', weekday: 3, window: 2, tenths: 10 },
        { title: 'Zeichnen', teacher: 'Miriam Hofer', weekday: 4, window: 2, tenths: 10 },
        { title: 'Sport', teacher: 'Miriam Hofer', weekday: 5, window: 2, tenths: 10 },
      ]);
      chor = made['Chor']!;
      zeichnen = made['Zeichnen']!;
      sport = made['Sport']!;
      ben = (await studentIds(admin)).get(BEN.name)!;
      expect(await enrolFor(admin, ben, chor)).toBe(3);
    } finally {
      admin.close();
    }

    await server.quiesce();

    // Nicole's start page is Ben's week (a child without a login): his Chor in Wed W2, the tabs and the planner actions.
    const nicole = await newPage();
    await signInByLink(nicole, server, mail, NICOLE.email);
    await nicole.goto('/');
    await expect(nicole.getByTestId('week.title')).toHaveText('Woche von Ben');
    await expect(nicole.getByTestId('week.next')).toBeVisible();
    await showEpoch2(nicole);
    await expect(nicole.getByTestId('week.next')).toHaveCount(0);
    await expect(weekCell(nicole, 3, 2).getByTestId('week.cell.title')).toHaveText('Chor');
    await expect(nicole.getByTestId('week.tabs')).toBeVisible();
    await expect(nicole.getByTestId('week.tab.week')).toHaveText('Woche');
    await expect(nicole.getByTestId('week.act.plan')).toHaveText('Zum Wochenplaner');
    await expect(nicole.getByTestId('week.readonly')).toHaveCount(0);
    await shot('UJ-17.S54', 'MyWeek', nicole);

    const enrol = (rpc: Awaited<ReturnType<typeof rawRpc>>, offeringId: string) =>
      firstValueFrom(
        rpc.transport.request(plans, plans.methods.enrol, {
          idempotencyKey: crypto.randomUUID(),
          studentId: ben,
          offeringId,
          replaceEnrolmentId: '',
          studentNote: '',
          alternativeOfferingId: '',
          trial: false,
        }),
      ).then(
        () => GrpcStatus.OK,
        (error: { code?: GrpcStatus }) => error.code,
      );
    // With full rights a raw Enrol for Ben succeeds.
    const rpc = await rawRpc(nicole.request, server.url);
    expect(await enrol(rpc, zeichnen)).toBe(GrpcStatus.OK);

    // The office reduces her rights to Nur Information (UJ-17.S8).
    await openStudent(page, BEN.name);
    const box = page.getByTestId('people.person.guardian').filter({ hasText: NICOLE.name });
    await box.getByTestId('people.person.guardian.edit').click();
    await page.getByRole('checkbox', { name: 'Sorgerecht' }).uncheck();
    await page.getByRole('checkbox', { name: 'Schulisches' }).uncheck();
    await page.getByRole('checkbox', { name: 'Nur Information' }).check();
    await page.getByTestId('people.rights.reason').fill('Auf Wunsch der Familie');
    await shot('UJ-17.S54', 'PersonEdit');
    await page.getByTestId('people.rights.save').click();
    await expect(box.getByTestId('people.person.guardian.right')).toHaveText(['Nur Information']);

    // Live: Ben's week is read-only, the actions and the tabs are gone, the week itself stays.
    await expect(nicole.getByTestId('week.readonly')).toHaveText(
      'Du siehst den Plan von Ben. Mit einem Zugang nur zur Information kannst du ihn nicht ändern.',
    );
    await expect(nicole.getByTestId('week.tabs')).toHaveCount(0);
    await expect(nicole.getByTestId('week.actions')).toHaveCount(0);
    await expect(weekCell(nicole, 3, 2).getByTestId('week.cell.title')).toHaveText('Chor');
    await shot('UJ-17.S54', 'MyWeek', nicole);

    // A raw Enrol for Ben: allowed with full rights (before the change), PERMISSION_DENIED after it.
    try {
      expect(await enrol(rpc, sport)).toBe(GrpcStatus.PERMISSION_DENIED);
    } finally {
      rpc.close();
    }
  });

  test('a time window in use gets new times: the banner, the reason, the families, coaches and teachers told once @UJ-17.S27', async ({
    page,
    server,
    mail,
    newPage,
    shot,
  }) => {
    await server.clock.set(JOURNEY_DAY);
    await server.quiesce();
    await useSession(page, 'karin');
    const admin = await rawRpc(page.request, server.url);
    let elinId: string;
    try {
      // Five offerings on Monday's fourth and fifth window; the 55 students of the school are enrolled in them
      // on their behalf: Elin is in the first of the fourth window.
      const teachers = ['Lukas Meier', 'Ruth Ammann', 'Simon Hunziker', 'Petra Lang', 'Daniel Ryser'];
      const made = await offerAll(
        admin,
        ['Atelier A', 'Atelier B', 'Atelier C', 'Atelier D', 'Atelier E'].map((title, i) => ({
          title,
          teacher: teachers[i]!,
          weekday: 1,
          window: i < 3 ? 4 : 5,
          tenths: 10,
        })),
      );
      const ids = await studentIds(admin);
      const names = [ELIN.name, ...[...ids.keys()].filter((n) => n !== ELIN.name)];
      expect(names).toHaveLength(55);
      const sizes: [string, number][] = [
        ['Atelier A', 12],
        ['Atelier B', 11],
        ['Atelier C', 11],
        ['Atelier D', 11],
        ['Atelier E', 10],
      ];
      const pairs: (readonly [string, string])[] = [];
      let next = 0;
      for (const [title, n] of sizes) for (let i = 0; i < n; i++) pairs.push([ids.get(names[next++]!)!, made[title]!]);
      await enrolAllFor(admin, pairs);
      elinId = ids.get(ELIN.name)!;
    } finally {
      admin.close();
    }

    await server.quiesce();

    // Elin and her guardian Stefan have the week open, Lukas his notifications.
    const [elin, nicole, lukas] = await Promise.all([newPage(), newPage(), newPage()]);
    await Promise.all([
      signInByLink(elin, server, mail, ELIN.email),
      signInByLink(nicole, server, mail, STEFAN.email),
      useSession(lukas, 'lukas'),
    ]);
    await Promise.all([elin.goto('/'), nicole.goto('/')]);
    await showEpoch2(elin);
    await expect(weekCell(elin, 1, 4).getByTestId('week.cell.time')).toContainText('13:30–14:30');
    await expect(weekCell(elin, 1, 4).getByTestId('week.cell.title')).toHaveText('Atelier A');

    // The office moves Monday's fourth window to 13:45–14:45 and the fifth to 15:00–16:00.
    await page.getByTestId('shell.nav.settings').click();
    await page.getByTestId('settings.timeWindows').click();
    const rows = page.getByTestId('tw.row');
    await expect(rows.getByTestId('tw.row.use')).toHaveText([
      'Noch nicht genutzt',
      'Noch nicht genutzt',
      'Noch nicht genutzt',
      '3 Angebote',
      '2 Angebote',
    ]);
    await rows.nth(3).getByTestId('tw.row.start').fill('13:45');
    await rows.nth(3).getByTestId('tw.row.end').fill('14:45');
    await rows.nth(4).getByTestId('tw.row.start').fill('15:00');
    await rows.nth(4).getByTestId('tw.row.end').fill('16:00');
    await expect(rows.getByTestId('tw.row.changed')).toHaveText(['Geändert', 'Geändert']);
    await expect(page.getByTestId('tw.inuse.title')).toHaveText('2 genutzte Zeitfenster ändern sich.');
    await expect(page.getByTestId('tw.inuse.change')).toHaveText([
      'Montag, Zeitfenster 4: 13:30–14:30 → 13:45–14:45',
      'Montag, Zeitfenster 5: 14:45–15:45 → 15:00–16:00',
    ]);
    await expect(page.getByTestId('tw.inuse.uses')).toHaveText([
      '3 Angebote mit 34 Einschreibungen',
      '2 Angebote mit 21 Einschreibungen',
    ]);
    await expect(page.getByTestId('tw.save')).toHaveCount(0);
    await shot('UJ-17.S27', 'TimeWindows');
    // Meanwhile Elin's self module for Monday's fifth window is proposed: its change reaches her family too.
    await proposeSelf(page, server, { title: 'Kurzfilm', window: '1-5' }, elinId);

    // Without a reason nothing is saved; with it the grid is.
    await page.getByTestId('tw.override').click();
    await expect(page.getByTestId('tw.reason.error')).toHaveText('Bitte eine Begründung angeben.');
    const reason = 'Längere Mittagspause am Montag';
    await page.getByTestId('tw.reason').fill(reason);
    await page.getByTestId('tw.override').click();
    await expect(page.getByTestId('tw.note')).toHaveText('Gespeichert um 09:00. Die Begründung steht im Protokoll.');
    await expect(page.getByTestId('tw.inuse')).toHaveCount(0);

    // Live in Elin's week, no enrolment changed.
    await expect(weekCell(elin, 1, 4).getByTestId('week.cell.time')).toContainText('13:45–14:45');
    await expect(weekCell(elin, 1, 4).getByTestId('week.cell.title')).toHaveText('Atelier A');
    await shot('UJ-17.S27', 'MyWeek', elin);

    // The audit row holds the reason.
    await page.goto('/audit');
    await expect(page.getByTestId('audit.row').first().getByTestId('audit.reason')).toHaveText(reason);

    // Elin, her guardian and Lukas (coach of some and teacher of Atelier A) each got one notice, and the neutral
    // email; Elin's family reads both windows: the fourth of Atelier A and the fifth her self module holds.
    const told = (p: Page) => p.getByTestId('notifications.entry.what').filter({ hasText: 'Zeiten geändert' });
    for (const who of [elin, nicole, lukas]) await who.goto('/notifications');
    const both = 'Zeiten geändert: Mo 13:30–14:30 → 13:45–14:45; Mo 14:45–15:45 → 15:00–16:00';
    await expect(told(elin)).toHaveText([both]);
    await expect(told(nicole)).toHaveText([both]);
    await expect(told(lukas)).toHaveCount(1);
    await server.quiesce();
    for (const email of [ELIN.email, STEFAN.email]) {
      expect((await mail.to(email)).filter((m) => m.text.includes('Plan geändert'))).toHaveLength(1);
    }
  });

  test('the Werkraum is renamed Holzwerkstatt while Nora has her week open: the block shows it live @UJ-17.E38', async ({
    page,
    server,
    mail,
    newPage,
    shot,
  }) => {
    await server.clock.set(JOURNEY_DAY);
    await server.quiesce();
    await useSession(page, 'karin');
    const admin = await rawRpc(page.request, server.url);
    let holz: string;
    try {
      const rooms = (await firstValueFrom(admin.transport.request(settings, settings.methods.getSchoolSettings, {})))
        .settings!.rooms;
      holz = await offer(admin, await moduleId(admin, 'Holzwerkstatt I'), 'Lukas Meier', {
        epochId: (await epochOf(admin, 2)).id,
        weekday: 2,
        firstWindow: 4,
        lastWindow: 4,
        groupLabel: 'G2',
        roomId: rooms.find((r) => r.name === 'Werkraum')!.id,
      });
    } finally {
      admin.close();
    }
    const nora = await newPage();
    await noraAccepts(page, nora, server, mail);
    await enrolAll(nora, server, [holz]);
    await nora.goto('/');
    await showEpoch2(nora);
    const block = weekCell(nora, 2, 4);
    await expect(block.getByTestId('week.cell.title')).toHaveText('Holzwerkstatt I · G2');
    await expect(block.getByTestId('week.cell.meta')).toHaveText('Werkraum · Lukas Meier');
    await shot('UJ-17.E38', 'MyWeek', nora);

    // The school admin renames the room (UJ-17.E28): Nora's block shows it within 2 s without a reload.
    const rpc = await rawRpc(page.request, server.url);
    try {
      const now = (await firstValueFrom(rpc.transport.request(settings, settings.methods.getSchoolSettings, {})))
        .settings!;
      await firstValueFrom(
        rpc.transport.request(settings, settings.methods.saveSchoolSettings, {
          idempotencyKey: crypto.randomUUID(),
          expectedVersion: now.version,
          section: {
            $case: 'rooms',
            rooms: {
              rooms: now.rooms.map((r) => (r.name === 'Werkraum' ? { ...r, name: 'Holzwerkstatt' } : r)),
            },
          },
        }),
      );
    } finally {
      rpc.close();
    }
    await expect(block.getByTestId('week.cell.meta')).toHaveText('Holzwerkstatt · Lukas Meier');
    await shot('UJ-17.E38', 'MyWeek', nora);
  });
});
