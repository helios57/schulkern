import type { Page } from '@playwright/test';
import { firstValueFrom } from 'rxjs';
import { MasterDataServiceDefinition } from '../../../frontend/src/gen/schulkern/core/v1/people';
import { expect, test } from '../../fixtures';
import { withRpc } from '../../fixtures/catalog';
import { JONAS, NORA } from '../../fixtures/coach';
import {
  APPOINT_DAY,
  DENIED,
  IN_PERIOD,
  PETRA,
  SHORTENED_OVER,
  SIMON,
  appointPetra,
  appointed,
  appointedFor,
  confirmPlan,
  deputiesOf,
  noticeWhat,
  pickLukas,
  setDeputy,
  staffAccount,
  staffId,
  toldBy,
} from '../../fixtures/deputy';
import { signIn, signInByLink, useSession } from '../../fixtures/login';
import { seed } from '../../fixtures/seed';
import { unlockAudit } from '../../fixtures/unlock';
import { studentIds } from '../../fixtures/week';

// UJ-17.S81, E59, E60, E61: the office appoints, refuses, shortens and removes a deputy for a coach (slice 2D.19, feature
// epochs for the coach's side, boards Classes and CoachPlans; REQ-CUST-GOV-030). Lukas Meier coaches ten students, among
// them Leo and Nora (Mirjam Keller, UP-01) and Mael (Sandra Wyss, UP-02); Petra Lang stands in from 02.11. to 13.11.2026.

/** The pages of the secretary and of the people the notices go to. */
async function office(newPage: () => Promise<Page>) {
  const [andrea, petra, lukas, mirjam, sandra, simon] = await Promise.all([
    newPage(),
    newPage(),
    newPage(),
    newPage(),
    newPage(),
    newPage(),
  ]);
  return { andrea, petra, lukas, mirjam, sandra, simon };
}

test.describe('UJ-17 a deputy for a coach', () => {
  test('Petra Lang for Lukas Meier from 02.11. to 13.11.2026: the row, the notices, one audit row @UJ-17.S81 @phone', async ({
    server,
    mail,
    newPage,
    shot,
  }) => {
    await server.clock.set(APPOINT_DAY);
    await server.quiesce();
    const p = await office(newPage);
    await Promise.all([
      useSession(p.andrea, 'andrea'),
      useSession(p.lukas, 'lukas'),
      signIn(p.petra, server, mail, PETRA.email),
      signIn(p.mirjam, server, mail, seed.people.mirjam.email),
      signInByLink(p.sandra, server, mail, 'sandra@example.ch'),
      signIn(p.simon, server, mail, SIMON.email),
    ]);
    const simonBefore = await noticeWhat(p.simon);
    // Petra Lang has Coachees open: only her own coachees.
    await p.petra.goto('/coachees');
    await expect(p.petra.getByTestId('coach.row').first()).toBeVisible();
    await expect(p.petra.getByTestId('coach.deputy')).toHaveCount(0);

    // Stellvertretung eintragen under Lukas Meier: the picker lists the other active teachers, not him.
    await pickLukas(p.andrea);
    await expect(p.andrea.getByTestId('people.classes.deputy.row')).toHaveCount(0);
    await p.andrea.getByTestId('people.classes.deputy.add').click();
    const who = p.andrea.getByTestId('people.classes.deputy.who');
    await expect(who.locator('option', { hasText: 'Petra Lang' })).toHaveCount(1);
    const options = await who.locator('option').allTextContents();
    expect(options).toContain('Petra Lang');
    expect(options).toContain('Simon Hunziker');
    expect(options).not.toContain('Lukas Meier');
    expect(options).not.toContain('Andrea Brunner');
    await p.andrea.getByTestId('people.classes.deputy.who').selectOption({ label: 'Petra Lang' });
    await p.andrea.getByTestId('people.classes.deputy.first').fill('02.11.2026');
    await p.andrea.getByTestId('people.classes.deputy.last').fill('13.11.2026');
    await p.andrea.getByTestId('people.classes.deputy.families').check();
    await shot('UJ-17.S81', 'Classes', p.andrea);
    await p.andrea.getByTestId('people.classes.deputy.save').click();

    // The row reads the deputy with Ändern and Entfernen; his ten coachees stay with him.
    const row = p.andrea.getByTestId('people.classes.deputy.row');
    await expect(row.getByTestId('people.classes.deputy.line')).toHaveText(
      'Stellvertretung: Petra Lang · 02.11.–13.11.2026',
    );
    await expect(row.getByTestId('people.classes.deputy.change')).toBeVisible();
    await expect(row.getByTestId('people.classes.deputy.remove')).toBeVisible();
    await expect(
      p.andrea
        .getByTestId('people.classes.coach')
        .filter({ hasText: 'Lukas Meier' })
        .getByTestId('people.classes.coach.deputy'),
    ).toHaveText('Stellvertretung: Petra Lang · 02.11.–13.11.2026');
    await expect(p.andrea.getByTestId('people.classes.coachee')).toHaveCount(10);
    await shot('UJ-17.S81', 'Classes', p.andrea);

    // Petra Lang's Coachees still lists only her own: the period starts on 02.11.
    await server.quiesce();
    await p.petra.reload();
    await expect(p.petra.getByTestId('coach.row').first()).toBeVisible();
    await expect(p.petra.getByTestId('coach.deputy')).toHaveCount(0);
    await shot('UJ-17.S81', 'CoachPlans', p.petra);

    // The deputy and the coach (by Andrea Brunner); each family once per child; nobody else.
    expect(await noticeWhat(p.petra)).toContain(appointed);
    await expect(p.petra.getByTestId('notifications.entry.by').first()).toContainText('Andrea Brunner');
    expect(await noticeWhat(p.lukas)).toContain(appointed);
    const mirjam = (await noticeWhat(p.mirjam)).filter((t) => t.startsWith('Vom 02.11. bis 13.11.2026 vertritt'));
    expect(mirjam).toHaveLength(2);
    expect(mirjam).toContain(appointedFor('Leo'));
    expect(mirjam).toContain(appointedFor(NORA.firstName));
    expect(await noticeWhat(p.sandra)).toContain(appointedFor('Mael'));
    expect(await noticeWhat(p.simon)).toEqual(simonBefore);

    // One audit row.
    const karin = await newPage();
    await useSession(karin, 'karin');
    expect(await unlockAudit(karin, server, 'COACH_DEPUTY_SET')).toEqual([' → Petra Lang · 2026-11-02|2026-11-13']);
  });

  test('a second deputy on the same days, a period backwards, a wrong or locked deputy and teachers: refused, nothing saved @UJ-17.E59', async ({
    server,
    mail,
    newPage,
    shot,
  }) => {
    await server.clock.set(APPOINT_DAY);
    await server.quiesce();
    const [andrea, karin, lukas, petra, simon] = await Promise.all([
      newPage(),
      newPage(),
      newPage(),
      newPage(),
      newPage(),
    ]);
    await Promise.all([
      useSession(andrea, 'andrea'),
      useSession(karin, 'karin'),
      useSession(lukas, 'lukas'),
      signIn(petra, server, mail, PETRA.email),
      signIn(simon, server, mail, SIMON.email),
    ]);
    const ids = await withRpc(andrea, server, async (rpc) => {
      await appointPetra(rpc);
      return {
        lukas: await staffId(rpc, 'Lukas Meier'),
        daniel: await staffId(rpc, 'Daniel Ryser'),
        miriam: await staffId(rpc, 'Miriam Hofer'),
        ruth: await staffId(rpc, 'Ruth Ammann'),
        andrea: await staffAccount(rpc, 'Andrea', 'Brunner'),
      };
    });
    // The setup locks Ruth Ammann's account.
    await withRpc(karin, server, async (rpc) => {
      const people = MasterDataServiceDefinition;
      await firstValueFrom(
        rpc.transport.request(people, people.methods.lockAccount, {
          idempotencyKey: crypto.randomUUID(),
          id: ids.ruth,
        }),
      );
    });
    await server.quiesce();
    const simonBefore = await noticeWhat(simon);
    const petraBefore = await noticeWhat(petra);

    // A second deputy for Lukas Meier on days the first holds: named next to the fields.
    await pickLukas(andrea);
    await andrea.getByTestId('people.classes.deputy.add').click();
    await andrea.getByTestId('people.classes.deputy.who').selectOption({ label: 'Simon Hunziker' });
    await andrea.getByTestId('people.classes.deputy.first').fill('10.11.2026');
    await andrea.getByTestId('people.classes.deputy.last').fill('20.11.2026');
    await andrea.getByTestId('people.classes.deputy.save').click();
    await expect(andrea.getByTestId('people.classes.deputy.error')).toHaveText(
      'Lukas Meier hat vom 02.11. bis 13.11.2026 schon eine Stellvertretung: Petra Lang.',
    );
    await shot('UJ-17.E59', 'Classes', andrea);

    // Daniel Ryser with Miriam Hofer from 13.11. to 12.11.: the last day before the first.
    await andrea.getByTestId('people.classes.coach').filter({ hasText: 'Daniel Ryser' }).click();
    await andrea.getByTestId('people.classes.deputy.add').click();
    await andrea.getByTestId('people.classes.deputy.who').selectOption({ label: 'Miriam Hofer' });
    await andrea.getByTestId('people.classes.deputy.first').fill('13.11.2026');
    await andrea.getByTestId('people.classes.deputy.last').fill('12.11.2026');
    await andrea.getByTestId('people.classes.deputy.save').click();
    await expect(andrea.getByTestId('people.classes.deputy.error')).toHaveText('Der letzte Tag liegt vor dem ersten.');
    await expect(andrea.getByTestId('people.classes.deputy.row')).toHaveCount(0);

    // Through the raw RPC: himself, the secretary, the locked teacher, a past period, and two teachers.
    const later = { first: { year: 2026, month: 11, day: 16 }, last: { year: 2026, month: 11, day: 20 } };
    await withRpc(andrea, server, async (rpc) => {
      expect(await setDeputy(rpc, { coach: ids.lukas, deputy: ids.lukas, ...later })).toBe('3:deputy_invalid');
      expect(await setDeputy(rpc, { coach: ids.lukas, deputy: ids.andrea, ...later })).toBe('3:deputy_invalid');
      expect(await setDeputy(rpc, { coach: ids.lukas, deputy: ids.ruth, ...later })).toBe('9:teacher_locked');
      expect(
        await setDeputy(rpc, {
          coach: ids.daniel,
          deputy: ids.miriam,
          first: { year: 2026, month: 10, day: 26 },
          last: { year: 2026, month: 10, day: 29 },
        }),
      ).toBe('3:period');
    });
    // A teacher enters her own deputy alone (issue #519): neither a colleague's nor the one she is herself.
    for (const [teacher, coach] of [
      [lukas, ids.miriam],
      [petra, ids.lukas],
    ] as const) {
      await withRpc(teacher, server, async (rpc) => {
        expect(await setDeputy(rpc, { coach, deputy: ids.daniel, ...later })).toBe('7:coach');
      });
    }

    // Nothing saved, nobody told.
    await withRpc(andrea, server, async (rpc) => {
      expect((await deputiesOf(rpc, 'Lukas Meier')).map((d) => d.name)).toEqual(['Petra Lang']);
      expect(await deputiesOf(rpc, 'Daniel Ryser')).toEqual([]);
    });
    await server.quiesce();
    expect(await noticeWhat(simon)).toEqual(simonBefore);
    expect(await noticeWhat(petra)).toEqual(petraBefore);
    expect(await unlockAudit(karin, server, 'COACH_DEPUTY_SET')).toHaveLength(1);
  });

  test('on 05.11. the last day moves to 06.11.: the row, the notices; on 09.11. Petra Lang has no section and no right @UJ-17.E60', async ({
    server,
    mail,
    newPage,
    shot,
  }) => {
    await server.clock.set(APPOINT_DAY);
    await server.quiesce();
    const [andrea, petra, lukas, mirjam, karin] = await Promise.all([
      newPage(),
      newPage(),
      newPage(),
      newPage(),
      newPage(),
    ]);
    await Promise.all([
      useSession(andrea, 'andrea'),
      useSession(lukas, 'lukas'),
      useSession(karin, 'karin'),
      signIn(petra, server, mail, PETRA.email),
      signIn(mirjam, server, mail, seed.people.mirjam.email),
    ]);
    const jonas = await withRpc(andrea, server, async (rpc) => {
      await appointPetra(rpc);
      return (await studentIds(rpc)).get(JONAS.name)!;
    });
    await server.clock.set(IN_PERIOD);
    await server.quiesce();
    const mirjamBefore = (await noticeWhat(mirjam)).length;

    await pickLukas(andrea);
    // Who a move would tell today: his deputy by name, unless the coachees go to her.
    const effect = andrea.getByTestId('people.classes.effect');
    await expect(effect).toHaveText(
      'Die ausgewählten Coachees, ihre Eltern, beide Coaches und die Stellvertretung Petra Lang werden informiert.',
    );
    await andrea
      .getByTestId('people.classes.coachee')
      .filter({ hasText: JONAS.name })
      .getByTestId('people.classes.coachee.select')
      .check();
    await expect(effect).toHaveText(
      'Jonas, ihre Eltern, beide Coaches und die Stellvertretung Petra Lang werden informiert.',
    );
    await andrea.getByTestId('people.classes.target').selectOption({ label: 'Petra Lang' });
    await expect(effect).toHaveText('Jonas, ihre Eltern und beide Coaches werden informiert.');
    await andrea.getByTestId('people.classes.deputy.change').click();
    await expect(andrea.getByTestId('people.classes.deputy.first')).toHaveValue('02.11.2026');
    await andrea.getByTestId('people.classes.deputy.last').fill('06.11.2026');
    // Whether the families hear of this change is asked again.
    await expect(andrea.getByTestId('people.classes.deputy.families')).not.toBeChecked();
    await andrea.getByTestId('people.classes.deputy.families').check();
    await andrea.getByTestId('people.classes.deputy.save').click();
    await expect(andrea.getByTestId('people.classes.deputy.line')).toHaveText(
      'Stellvertretung: Petra Lang · 02.11.–06.11.2026',
    );
    await shot('UJ-17.E60', 'Classes', andrea);

    const changed =
      'Die Stellvertretung von Petra Lang für Lukas Meier gilt neu vom 02.11. bis 06.11.2026 (bisher bis 13.11.2026).';
    expect(await noticeWhat(petra)).toContain(changed);
    expect(await noticeWhat(lukas)).toContain(changed);
    await toldBy(lukas, changed, 'Andrea Brunner');
    const told = await noticeWhat(mirjam);
    expect(told).toHaveLength(mirjamBefore + 2);
    const leo = 'Vom 02.11. bis 06.11.2026 vertritt Petra Lang Lukas Meier als Coach von Leo.';
    expect(told).toContain(leo);
    await toldBy(mirjam, leo, 'Andrea Brunner');
    // One audit row for the change, with the days before and after.
    expect(await unlockAudit(karin, server, 'COACH_DEPUTY_SET')).toEqual([
      ' → Petra Lang · 2026-11-02|2026-11-13',
      'Petra Lang · 2026-11-02|2026-11-13 → Petra Lang · 2026-11-02|2026-11-06',
    ]);

    // On Monday 09.11. the period is over: no section, no right.
    await server.clock.set(SHORTENED_OVER);
    await server.quiesce();
    // Her sign-in of 30.10. has expired.
    await signIn(petra, server, mail, PETRA.email);
    await petra.goto('/coachees');
    await expect(petra.getByTestId('coach.row').first()).toBeVisible();
    await expect(petra.getByTestId('coach.deputy')).toHaveCount(0);
    await shot('UJ-17.E60', 'CoachPlans', petra);
    await withRpc(petra, server, async (rpc) => {
      expect(await confirmPlan(rpc, jonas)).toBe(DENIED);
    });
  });

  test('on 05.11. the office removes the deputy: the section leaves Petra Lang live, her right ends, both are told @UJ-17.E61', async ({
    server,
    mail,
    newPage,
    shot,
  }) => {
    await server.clock.set(APPOINT_DAY);
    await server.quiesce();
    const [andrea, petra, lukas, sandra, karin] = await Promise.all([
      newPage(),
      newPage(),
      newPage(),
      newPage(),
      newPage(),
    ]);
    await Promise.all([
      useSession(andrea, 'andrea'),
      useSession(lukas, 'lukas'),
      useSession(karin, 'karin'),
      signIn(petra, server, mail, PETRA.email),
      signInByLink(sandra, server, mail, 'sandra@example.ch'),
    ]);
    const jonas = await withRpc(andrea, server, async (rpc) => (await studentIds(rpc)).get(JONAS.name)!);
    await server.clock.set(IN_PERIOD);
    await server.quiesce();

    // Petra Lang has Coachees open; the office appoints her (as in UJ-17.S81) and the section appears live.
    await petra.goto('/coachees');
    await expect(petra.getByTestId('coach.row').first()).toBeVisible();
    await expect(petra.getByTestId('coach.deputy')).toHaveCount(0);
    await withRpc(andrea, server, appointPetra);
    await expect(petra.getByTestId('coach.deputy.title')).toHaveText(
      'In Stellvertretung für Lukas Meier · bis 13.11.2026',
    );
    await expect(petra.getByTestId('coach.deputy').getByTestId('coach.row')).toHaveCount(10);
    await shot('UJ-17.E61', 'CoachPlans', petra);

    await pickLukas(andrea);
    await andrea.getByTestId('people.classes.deputy.remove').click();
    await expect(andrea.getByTestId('people.classes.deputy.confirm')).toBeVisible();
    await andrea.getByTestId('people.classes.deputy.confirm.yes').click();
    await expect(andrea.getByTestId('people.classes.deputy.row')).toHaveCount(0);
    await expect(andrea.getByTestId('people.classes.deputy.add')).toBeVisible();
    await shot('UJ-17.E61', 'Classes', andrea);

    // Live, without a reload, the section leaves her Coachees; her call is refused.
    await expect(petra.getByTestId('coach.deputy')).toHaveCount(0);
    await withRpc(petra, server, async (rpc) => {
      expect(await confirmPlan(rpc, jonas)).toBe(DENIED);
    });

    const ended = 'Die Stellvertretung von Petra Lang für Lukas Meier ist beendet. Coach ist wieder Lukas Meier.';
    expect(await noticeWhat(lukas)).toContain(ended);
    await toldBy(lukas, ended, 'Andrea Brunner');
    // The removal tells no family.
    expect(await noticeWhat(sandra)).toEqual([appointedFor('Mael')]);
    expect(await noticeWhat(petra)).toContain(ended);
    // One audit row for the removal.
    expect(await unlockAudit(karin, server, 'COACH_DEPUTY_SET')).toEqual([
      ' → Petra Lang · 2026-11-02|2026-11-13',
      'Petra Lang · 2026-11-02|2026-11-13 → ',
    ]);
    await withRpc(andrea, server, async (rpc) => {
      expect(await deputiesOf(rpc, 'Lukas Meier')).toEqual([]);
    });
  });
});
