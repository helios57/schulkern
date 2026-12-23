import type { Page } from '@playwright/test';
import { firstValueFrom } from 'rxjs';
import { EnrolmentAdminServiceDefinition } from '../../../frontend/src/gen/schulkern/epochs/v1/enrolments';
import { EnrolmentRuleServiceDefinition } from '../../../frontend/src/gen/schulkern/epochs/v1/enrolment_rules';
import { PriorityRule } from '../../../frontend/src/gen/schulkern/epochs/v1/offerings';
import { expect, test } from '../../fixtures';
import { withRpc } from '../../fixtures/catalog';
import type { Server } from '../../fixtures/harness';
import { signIn, signInByLink, useSession } from '../../fixtures/login';
import { JOURNEY_DAY } from '../../fixtures/planner';
import { byGrades, call11H, changePlaces } from '../../fixtures/priority';
import { outcome } from '../../fixtures/requests';
import { seed } from '../../fixtures/seed';
import { noticeList } from '../../fixtures/unlock';
import { epochOf, moduleId, moveWindow, offer } from '../../fixtures/warnings';
import { enrolFor, studentIds } from '../../fixtures/week';

// UJ-02.S116, S117, E108 (wish #441, feature epochs, boards Epochs, OfferingEdit, OfferingInfo, OfferingDetail and Notifications;
// REQ-CUST-ACAD-090): grades that get the places of a limited offering first.

const TITLE = 'Holzwerkstatt III';
const rules = EnrolmentRuleServiceDefinition;
const NOTICE = `«${TITLE}»: Die Plätze gingen zuerst an die Klassenstufe 11H. Du bist auf der Warteliste.`;

interface World {
  epoch: string;
  module: string;
  offering: string;
  ids: Map<string, string>;
}

/** 2026-10-06, the window of Epoch 2 is open: Lukas Meier offers Holzwerkstatt III with 2 places; the grade 11 is called 11H. */
async function world(server: Server, office: Page): Promise<World> {
  await server.clock.set(JOURNEY_DAY);
  await server.quiesce();
  await useSession(office, 'karin');
  return withRpc(office, server, async (rpc) => {
    await call11H(rpc);
    const epoch = (await epochOf(rpc, 2)).id;
    const module = await moduleId(rpc, TITLE);
    const offering = await offer(rpc, module, 'Lukas Meier', {
      epochId: epoch,
      weekday: 3,
      firstWindow: 1,
      lastWindow: 1,
      maxParticipants: 2,
    });
    // Saving the epoch queues the draw for the closing of its window (Fri 09.10., 18:00).
    await moveWindow(rpc, 2, '2026-09-28', '2026-10-09');
    return { epoch, module, offering, ids: await studentIds(rpc) };
  });
}

async function draw(server: Server): Promise<void> {
  await server.clock.set('2026-10-09T18:00:00+02:00');
  await server.quiesce();
}

test.describe('UJ-02 grades with priority', () => {
  test('Karin sets the default of the school, Lukas another one for his offering, and the students see it @UJ-02.S116 @phone', async ({
    page,
    server,
    mail,
    newPage,
    shot,
  }) => {
    const office = await newPage();
    const w = await world(server, office);
    const lara = await newPage();
    await signInByLink(lara, server, mail, 'lara.wenger@example.ch');
    await withRpc(office, server, (rpc) => enrolFor(rpc, w.ids.get('Lara Wenger')!, w.offering));
    const info = `/plan/offerings/${w.offering}`;
    await lara.goto(info);
    await expect(lara.getByTestId('info.places')).toBeVisible();
    await expect(lara.getByTestId('info.priority')).toHaveCount(0);

    // The default of the school: nobody until it says otherwise; the last grade of each level, or chosen ones.
    await office.goto('/modules/epochs');
    const setting = office.getByTestId('placePriority');
    await expect(setting.getByTestId('priority.rule').locator('option:checked')).toHaveText('Niemand');
    await setting.getByTestId('priority.rule').selectOption({ label: 'Immer die letzte Klassenstufe einer Stufe' });
    await expect(setting.getByTestId('placePriority.status')).toHaveText('Gespeichert.');
    await setting.getByTestId('priority.rule').selectOption({ label: 'Klassenstufen wählen' });
    await expect(setting.getByTestId('priority.missing')).toBeVisible();
    await setting.getByTestId('priority.grade.10').check();
    await expect(lara.getByTestId('info.priority')).toHaveText('Vortritt: OS 8');
    await shot('UJ-02.S116', 'Epochs', office);

    // Lukas sees the default in his form and chooses 11H for this offering; Lara, who asked for a place, is told.
    await useSession(page, 'lukas');
    await page.goto(`/modules/${w.module}/offer?offering=${w.offering}`);
    const field = page.getByTestId('offeringEdit.priority');
    await expect(field.getByTestId('priority.rule').locator('option:checked')).toHaveText(
      'Wie in den Einstellungen (OS 8)',
    );
    await field.getByTestId('priority.rule').selectOption({ label: 'Klassenstufen wählen' });
    // Chosen grades need one: with the last one unticked nothing is saved.
    await field.getByTestId('priority.grade.9').check();
    await field.getByTestId('priority.grade.9').uncheck();
    await expect(field.getByTestId('priority.missing')).toBeVisible();
    await page.getByTestId('offeringEdit.saveChange').click();
    await expect(page.getByTestId('offeringEdit.informed')).toHaveCount(0);
    await expect(lara.getByTestId('info.priority')).toHaveText('Vortritt: OS 8');
    await field.getByTestId('priority.grade.11').check();
    await expect(page.getByTestId('offeringEdit.effect')).toContainText('informiert');
    await shot('UJ-02.S116', 'OfferingEdit');
    await page.getByTestId('offeringEdit.saveChange').click();
    await expect(page.getByTestId('offeringEdit.informed')).toBeVisible();
    await expect(lara.getByTestId('info.priority')).toHaveText('Vortritt: 11H');
    await shot('UJ-02.S116', 'OfferingInfo', lara);
    await server.quiesce();
    expect(await noticeList(lara)).toContain(`«${TITLE}» wurde geändert: Vortritt für Klassenstufen: OS 8 → 11H`);

    // Nobody, whatever the school says.
    await field.getByTestId('priority.rule').selectOption({ label: 'Niemand' });
    await page.getByTestId('offeringEdit.saveChange').click();
    await expect(page.getByTestId('offeringEdit.informed')).toBeVisible();
    await lara.goto(info);
    await expect(lara.getByTestId('info.places')).toBeVisible();
    await expect(lara.getByTestId('info.priority')).toHaveCount(0);
  });

  test('the draw gives 11H the first place, the others share the rest, and a freed place goes to 11H first @UJ-02.S117 @phone', async ({
    page,
    server,
    mail,
    newPage,
    shot,
  }) => {
    const office = await newPage();
    const w = await world(server, office);
    const TENTH = ['Finn Gerber', 'David Gashi', 'Selina Liechti'];
    await withRpc(office, server, async (rpc) => {
      await changePlaces(rpc, w.offering, { priority: byGrades(11) });
      for (const name of [...TENTH, 'Mia Roth']) await enrolFor(rpc, w.ids.get(name)!, w.offering);
    });
    await draw(server);
    await office.goto(`/modules/offerings/${w.offering}`);
    await expect(office.getByTestId('offeringDetail.priority')).toHaveText('Vortritt: 11H');
    const waiting = office.getByTestId('offeringDetail.waitlist.name');
    const confirmed = office.getByTestId('offeringDetail.participant.name');
    await expect(waiting).toHaveCount(2);
    await expect(confirmed).toHaveCount(2);
    await expect(confirmed.filter({ hasText: 'Mia Roth' })).toHaveCount(1);
    const listed = (await waiting.allInnerTexts()).map((t) => TENTH.find((n) => t.includes(n))!);

    // Who is on the waitlist reads why.
    const loser = seed.roster.students.find((s) => s.name === listed[0])!;
    await signInByLink(page, server, mail, loser.email);
    expect(await noticeList(page)).toContain(NOTICE);
    await shot('UJ-02.S117', 'Notifications');

    // Sofia of the 11H comes later: she stands on top, and the next place is hers.
    await withRpc(office, server, (rpc) =>
      firstValueFrom(
        rpc.transport.request(EnrolmentAdminServiceDefinition, EnrolmentAdminServiceDefinition.methods.addToWaitlist, {
          idempotencyKey: crypto.randomUUID(),
          offeringId: w.offering,
          studentId: w.ids.get('Sofia Berisha')!,
        }),
      ),
    );
    await expect(waiting).toContainText(['Sofia Berisha', ...listed]);
    await shot('UJ-02.S117', 'OfferingDetail', office);
    await withRpc(office, server, (rpc) => changePlaces(rpc, w.offering, { maxParticipants: 3 }));
    await expect(confirmed.filter({ hasText: 'Sofia Berisha' })).toHaveCount(1);
    await expect(waiting).toContainText(listed);
  });

  test('only the school admin sets the default, only its teachers the one of an offering, and nobody after the draw @UJ-02.E108', async ({
    page,
    server,
    mail,
    newPage,
    shot,
  }) => {
    const office = await newPage();
    const w = await world(server, office);
    await useSession(page, 'lukas');
    const petra = await newPage();
    await signIn(petra, server, mail, seed.roster.staff.find((s) => s.name === 'Petra Lang')!.email);
    const setDefault = (who: Page) =>
      withRpc(who, server, (rpc) =>
        outcome(
          firstValueFrom(
            rpc.transport.request(rules, rules.methods.savePlacePriority, {
              idempotencyKey: crypto.randomUUID(),
              priority: { rule: PriorityRule.PRIORITY_RULE_LAST_OF_LEVEL, grades: [] },
            }),
          ),
        ),
      );
    const setHere = (who: Page, grade: number) =>
      withRpc(who, server, (rpc) => outcome(changePlaces(rpc, w.offering, { priority: byGrades(grade) })));
    expect(await setDefault(page)).toBe('7:permission denied');
    expect(await setHere(petra, 9)).toBe('7:not_teacher');
    expect(await setHere(page, 13)).toBe('3:priority');
    expect(await setHere(page, 11)).toBe('OK');

    await withRpc(office, server, async (rpc) => {
      for (const name of ['Finn Gerber', 'David Gashi', 'Mia Roth']) await enrolFor(rpc, w.ids.get(name)!, w.offering);
    });
    await draw(server);
    expect(await setHere(page, 9)).toBe('9:drawn');
    expect(await setDefault(office)).toBe('OK');
    await page.goto(`/modules/${w.module}/offer?offering=${w.offering}`);
    await expect(page.getByTestId('offeringEdit.priority').getByTestId('priority.rule')).toBeDisabled();
    await expect(page.getByTestId('offeringEdit.priority.help')).toHaveText(
      'Die Auslosung ist vorbei. Der Vortritt bleibt, wie er war.',
    );
    await shot('UJ-02.E108', 'OfferingEdit');
    await office.goto(`/modules/offerings/${w.offering}`);
    await expect(office.getByTestId('offeringDetail.priority')).toHaveText('Vortritt: 11H');
  });
});
