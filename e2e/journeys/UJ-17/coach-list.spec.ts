import type { Page } from '@playwright/test';
import { GrpcStatus } from 'nggorpc';
import { firstValueFrom, toArray } from 'rxjs';
import { ContactListServiceDefinition } from '../../../frontend/src/gen/schulkern/core/v1/lists';
import { MasterDataServiceDefinition as master } from '../../../frontend/src/gen/schulkern/core/v1/people';
import { expect, test } from '../../fixtures';
import { pdfText } from '../../fixtures/exports';
import { confirmFactor, withRpc } from '../../fixtures/health';
import { acceptInvitation, invite } from '../../fixtures/invitation';
import { NORAH, childId, download, openPhones, setUpPlaces } from '../../fixtures/lists';
import { signIn, useSession } from '../../fixtures/login';
import { openEntry } from '../../fixtures/nav';
import { openPerson } from '../../fixtures/roster';
import type { RawRpc } from '../../fixtures/rpc';
import { seed } from '../../fixtures/seed';
import { noticeList } from '../../fixtures/unlock';

// UJ-17.S128, S129, E128, E129: the coach list with the change in the row (slice 9B.7; REQ-CUST-GOV-065, boards CoachList, CoachListPdf, Classes,
// PersonDetail). Who is told, two changes at the same moment, the minute and the order of the file: Go tests of core/people and core/lists.

const SPIELHAUSEN = seed.grids.sites[1]!.name;
const lists = ContactListServiceDefinition;
const LUKAS = seed.people.lukas.name;
const LEO = 'Leo Keller';
const staff = (name: string) => seed.roster.staff.find((s) => s.name === name)!;
const [MIRIAM, PETRA, DANIEL] = [staff('Miriam Hofer'), staff('Petra Lang'), staff('Daniel Ryser')];
/** The class whose teacher, Daniel Ryser, goes, so its children have no coach (UJ-17.E128). */
const LEFT_CLASS = '5./6. Klasse';
const at = (page: Page, id: string) => page.getByTestId(`lists.${id}`);
const group = (page: Page, heading: string) =>
  at(page, 'coach').filter({ has: at(page, 'coach.name').getByText(heading, { exact: true }) });
const row = (page: Page, name: string) =>
  at(page, 'coachee').filter({ has: at(page, 'coachee.name').getByText(name, { exact: true }) });
const pick = (page: Page, name: string) => row(page, name).getByTestId('lists.coachee.coach');
const count = async (page: Page, heading: string) =>
  Number.parseInt(await group(page, heading).getByTestId('lists.coach.count').innerText());

async function openCoaches(page: Page): Promise<void> {
  await openPhones(page);
  await page.getByTestId('people.tab.coaches').click();
  await expect(page.getByRole('heading', { level: 1 })).toHaveText('Mein Coach ist:');
  await expect(at(page, 'coach').first()).toBeVisible();
}

const refusal = (call: Promise<unknown>) =>
  call.then(
    () => 'answered',
    (e: { code?: GrpcStatus }) => GrpcStatus[e.code ?? 0],
  );

const move = async (rpc: RawRpc, coach: string) => {
  const { coaches } = await firstValueFrom(rpc.transport.request(master, master.methods.getCoaching, { siteId: '' }));
  await firstValueFrom(
    rpc.transport.request(master, master.methods.moveCoachees, {
      idempotencyKey: crypto.randomUUID(),
      studentIds: [await childId(rpc, LEO)],
      coachUserId: coaches.find((c) => c.name === coach)!.userId,
      message: '',
      undoable: false,
    }),
  );
};

test.describe('UJ-17 the coach list', () => {
  test('a coach changed in the row, undone, changed again and told after the minute @UJ-17.S128 @phone', async ({
    page,
    newPage,
    server,
    mail,
    shot,
  }) => {
    const [admin, lukas, mirjam] = [await newPage(), await newPage(), await newPage()];
    await useSession(admin, 'karin');
    await setUpPlaces(admin, server);
    await useSession(lukas, 'lukas');
    await signIn(mirjam, server, mail, seed.people.mirjam.email);
    await useSession(page, 'andrea');
    await openCoaches(page);
    await at(page, 'filter.site').selectOption({ label: SPIELHAUSEN });
    await at(page, 'filter.level').selectOption({ label: 'Mittelstufe' });
    await expect(group(page, 'Lukas')).toBeVisible();
    await expect(row(page, 'Leo K.')).toHaveCount(1);
    await expect(row(page, 'Leo K.').getByTestId('lists.coachee.class')).toHaveText('3./4. Klasse');
    const all = await at(page, 'coachee').count();
    const lukasHad = await count(page, 'Lukas');
    // The coaches of his site, not the one who works at the other.
    await expect(pick(page, 'Leo K.')).toContainText(MIRIAM.name);
    await expect(pick(page, 'Leo K.')).not.toContainText(PETRA.name);
    await shot('UJ-17.S128', 'CoachList');

    // A colleague has the list open.
    await openCoaches(lukas);
    await expect(group(lukas, 'Lukas').getByTestId('lists.coachee.name').getByText('Leo K.')).toBeVisible();

    await pick(page, 'Leo K.').selectOption({ label: MIRIAM.name });
    const under = (p: Page, heading: string) => group(p, heading).getByTestId('lists.coachee.name').getByText('Leo K.');
    await expect(under(page, 'Miriam')).toBeVisible();
    await expect(under(lukas, 'Miriam')).toBeVisible();
    expect(await at(page, 'coachee').count()).toBe(all);
    if (lukasHad > 1) expect(await count(page, 'Lukas')).toBe(lukasHad - 1);
    await expect(at(page, 'coaches.note')).toHaveText(`Leo K.: ${LUKAS} → ${MIRIAM.name}`);
    await shot('UJ-17.S128', 'CoachList');
    await at(page, 'coaches.undo').click();
    await expect(under(page, 'Lukas')).toBeVisible();
    await expect(at(page, 'coaches.note')).toHaveText(`Leo K. hat wieder den Coach ${LUKAS}. Niemand wird informiert.`);
    expect(await count(page, 'Lukas')).toBe(lukasHad);

    await expect(at(page, 'coaches.told')).toContainText(
      'die Eltern, das Kind mit eigenem Konto, beide Coaches und die heutige Stellvertretung des bisherigen Coachs',
    );
    await at(page, 'coaches.message').fill('Ab heute bei Miriam.');
    await pick(page, 'Leo K.').selectOption({ label: MIRIAM.name });
    await expect(under(page, 'Miriam')).toBeVisible();
    // Within the minute nobody has a notice; after it everybody concerned has one.
    await server.clock.advance('50s');
    await server.quiesce();
    const told = (list: string[]) => list.filter((t) => t.includes(MIRIAM.name));
    expect(told(await noticeList(mirjam))).toEqual([]);
    await server.clock.advance('10s');
    await server.quiesce();
    const miriam = await newPage();
    await signIn(miriam, server, mail, MIRIAM.email);
    for (const who of [mirjam, lukas, miriam]) expect(told(await noticeList(who))).toHaveLength(1);
    await expect(mirjam.getByTestId('notifications.list')).toContainText('Ab heute bei Miriam.');
    await expect(mirjam.getByTestId('notifications.list')).toContainText(LUKAS);
    await shot('UJ-17.S128', 'Notifications', mirjam);

    await admin.goto('/overview');
    await openEntry(admin, 'people');
    await openPerson(admin, LEO);
    await expect(admin.getByTestId('people.person.coach')).toContainText(MIRIAM.name);
    await admin.getByTestId('people.person.coachHistory').locator('summary').click();
    await expect(admin.getByTestId('people.person.coachHistory.row')).toHaveText([
      `ab 11.01.2027: ${MIRIAM.name}, geändert von ${seed.people.andrea.name}`,
      `zuerst ${LUKAS}`,
    ]);
    await shot('UJ-17.S128', 'PersonDetail', admin);
  });

  test('the list on the wall, each coach on a page of her own @UJ-17.S129', async ({ page, newPage, server, shot }) => {
    const admin = await newPage();
    await useSession(admin, 'karin');
    await setUpPlaces(admin, server);
    await useSession(page, 'andrea');
    await openCoaches(page);
    await at(page, 'filter.site').selectOption({ label: SPIELHAUSEN });
    await expect(group(page, 'Petra')).toHaveCount(0);
    const headings = await at(page, 'coach.name').allInnerTexts();
    const children = await at(page, 'coachee').count();
    expect(headings.length).toBeGreaterThan(1);
    const pages = (data: Buffer) => pdfText(data).match(/Seite 1 von (\d+)/)?.[1];
    const first = await download(page, 'lists.coaches.pdf');
    expect(first.name).toBe('mein-coach-ist-2026-27.pdf');
    const text = pdfText(first.data);
    for (const part of ['Mein Coach ist:', ...headings, 'Leo K.', '3./4. Klasse']) expect(text).toContain(part);
    for (const part of ['Meier', LEO, 'Petra', 'Noch ohne Coach']) expect(text).not.toContain(part);
    expect(pages(first.data)).toBe('1');

    await at(page, 'coaches.paged').check();
    await shot('UJ-17.S129', 'CoachList');
    expect(pages((await download(page, 'lists.coaches.pdf')).data)).toBe(String(headings.length));
    await at(page, 'coaches.coach').selectOption({ label: LUKAS });
    await expect(at(page, 'coach')).toHaveCount(1);
    const one = await download(page, 'lists.coaches.pdf');
    expect(pages(one.data)).toBe('1');
    expect(pdfText(one.data)).not.toContain('Miriam');

    // The browser prints no choice.
    await page.emulateMedia({ media: 'print' });
    await expect(pick(page, 'Leo K.')).toBeHidden();
    await expect(row(page, 'Leo K.')).toBeVisible();

    await admin.goto('/audit');
    const trail = admin.getByTestId('audit.row').filter({ hasText: 'Coach-Liste als PDF' });
    await expect(trail).toHaveCount(3);
    await expect(trail.nth(2).getByTestId('audit.change')).toHaveText(
      `Coach-Liste als PDF: ${SPIELHAUSEN} · 2026/27 · ${children} Kinder`,
    );
    await shot('UJ-17.S129', 'AuditTrail', admin);
  });

  test('only people with the role Coach can be chosen, and whoever loses it keeps her children @UJ-17.E128', async ({
    page,
    newPage,
    server,
    shot,
  }) => {
    const admin = await newPage();
    await useSession(admin, 'karin');
    await setUpPlaces(admin, server);
    // The class loses its class teacher: the children who had no other coach have none.
    await withRpc(admin, server, async (rpc) => {
      const { classes } = await firstValueFrom(rpc.transport.request(master, master.methods.listClasses, {}));
      await firstValueFrom(
        rpc.transport.request(master, master.methods.saveClass, {
          idempotencyKey: crypto.randomUUID(),
          opened: undefined,
          classId: classes.find((c) => c.name === LEFT_CLASS)!.id,
          name: LEFT_CLASS,
          siteId: '',
          classTeacherId: '',
          confirmNoCoach: true,
        }),
      );
    });
    await admin.goto('/people/classes');
    await expect(admin.getByTestId('people.coachSetting.teachers')).toBeChecked();
    await server.clock.advance('25m');
    await server.quiesce();
    await admin.getByTestId('people.coachSetting.role').check();
    await admin.getByTestId('people.coachSetting.save').click();
    await confirmFactor(admin, server, seed.people.karin.email, 'karin');
    await expect(admin.getByTestId('people.coachSetting.saved')).toHaveText('Gespeichert');
    await shot('UJ-17.E128', 'Classes', admin);

    const role = admin.getByTestId('people.person.coachRole');
    const openStaff = async (name: string) => {
      await admin.getByTestId('shell.nav.people').click();
      await admin.getByTestId('people.list.group.staff').click();
      await admin.getByTestId('people.list.search').fill(name);
      await expect(admin.getByTestId('people.list.row')).toHaveCount(1);
      await admin.getByTestId('people.list.name').click();
      await expect(admin.getByTestId('people.person.name')).toHaveText(name);
    };
    await openStaff(LUKAS);
    await expect(role.getByTestId('people.coachRole.state')).toHaveText('Zugewiesen');
    await role.getByTestId('people.coachRole.change').click();
    const his = seed.roster.students.filter((s) => s.coach === LUKAS && s.class !== LEFT_CLASS).length;
    await expect(role.getByTestId('people.coachRole.ask')).toContainText(
      `Lukas ist Coach von ${his} Kindern. Sie behalten diesen Coach, bis jemand ihn wechselt.`,
    );
    await shot('UJ-17.E128', 'PersonDetail', admin);
    await role.getByTestId('people.coachRole.take').click();
    await expect(role.getByTestId('people.coachRole.state')).toHaveText('Nicht zugewiesen');

    await useSession(page, 'andrea');
    await openCoaches(page);
    await expect(at(page, 'coach.name').last()).toHaveText('Noch ohne Coach');
    const without = at(page, 'coach').last().getByTestId('lists.coachee.coach').first();
    await expect(without.locator('option:checked')).toHaveText('Coach wählen');
    await expect(without).not.toContainText(LUKAS);
    await expect(without).toContainText(PETRA.name);
    await expect(pick(page, 'Leo K.').locator('option:checked')).toHaveText(LUKAS);
    await expect(pick(page, 'Leo K.')).toContainText(MIRIAM.name);
    await shot('UJ-17.E128', 'CoachList');

    // Daniel had no other children than those of his class: the switch gave him no role.
    await expect(without).not.toContainText(DANIEL.name);
    await openStaff(DANIEL.name);
    const given = role.getByTestId('people.coachRole.state');
    await expect(given).toHaveText('Nicht zugewiesen');
    await role.getByTestId('people.coachRole.change').click();
    await expect(given).toHaveText('Zugewiesen');
    await expect(without).toContainText(DANIEL.name);
    // The form for a new child offers the same people.
    await page.goto('/people/new');
    const coach = page.getByTestId('people.new.coach');
    await expect(coach).toContainText(DANIEL.name);
    await expect(coach).toContainText(PETRA.name);
    await expect(coach).not.toContainText(LUKAS);
    await shot('UJ-17.E128', 'PersonEdit');
  });

  test('who has no such list, who only reads it, and two changes of one child @UJ-17.E129', async ({
    page,
    newPage,
    server,
    mail,
    shot,
  }) => {
    const admin = await newPage();
    await useSession(admin, 'karin');
    const { mirjam, nora, elena, beat, claudia, thomas, marc } = seed.people;
    const leo = await withRpc(admin, server, async (rpc) => {
      await invite(rpc, [await childId(rpc, NORAH.name)]);
      return childId(rpc, LEO);
    });
    const read = (rpc: RawRpc) =>
      refusal(firstValueFrom(rpc.transport.request(lists, lists.methods.getCoachList, { yearId: '' }).pipe(toArray())));
    const change = (rpc: RawRpc) => refusal(move(rpc, PETRA.name));
    for (const person of [mirjam, nora, elena, beat, thomas, marc]) {
      const who = await newPage();
      if (person === nora) await acceptInvitation(who, server, mail, nora.email);
      else await signIn(who, server, mail, person.email);
      const request = { yearId: '', siteId: '', levelId: '', coachUserId: '', pagePerCoach: false };
      const answers = await withRpc(who, server, async (rpc) => [
        await read(rpc),
        await refusal(
          firstValueFrom(rpc.transport.request(lists, lists.methods.exportCoachListPdf, request).pipe(toArray())),
        ),
      ]);
      expect(answers, person.name).toEqual(['PERMISSION_DENIED', 'PERMISSION_DENIED']);
    }
    // A teacher and the care staff read it, without a choice.
    const lukas = await newPage();
    await useSession(lukas, 'lukas');
    await openCoaches(lukas);
    await expect(row(lukas, 'Leo K.')).toBeVisible();
    await expect(at(lukas, 'coachee.coach')).toHaveCount(0);
    const care = await newPage();
    await signIn(care, server, mail, claudia.email);
    await openEntry(care, 'lists');
    await expect(care.getByRole('heading', { level: 1 })).toHaveText('Mein Coach ist:');
    await expect(row(care, 'Leo K.')).toBeVisible();
    await expect(at(care, 'coachee.coach')).toHaveCount(0);
    await expect(care.locator('[data-e2e^="people.tab."]')).toHaveText(['Coaches', 'Was ist erlaubt', 'Eigene Listen']);
    await shot('UJ-17.E129', 'CoachList', care);
    for (const who of [lukas, care]) {
      const answers = await withRpc(who, server, async (rpc) => [
        await read(rpc),
        await change(rpc),
        await refusal(
          firstValueFrom(
            rpc.transport.request(master, master.methods.undoCoachMove, {
              idempotencyKey: crypto.randomUUID(),
              studentId: leo,
              moveId: crypto.randomUUID(),
              coachUserId: leo,
            }),
          ),
        ),
      ]);
      expect(answers).toEqual(['answered', 'PERMISSION_DENIED', 'PERMISSION_DENIED']);
    }

    await useSession(page, 'andrea');
    await openCoaches(page);
    // The second of two changes is undone: the first one stands and is still to be told.
    await pick(page, 'Leo K.').selectOption({ label: MIRIAM.name });
    await expect(at(page, 'coaches.note')).toHaveText(`Leo K.: ${LUKAS} → ${MIRIAM.name}`);
    await pick(page, 'Leo K.').selectOption({ label: PETRA.name });
    await expect(at(page, 'coaches.note')).toHaveText(`Leo K.: ${MIRIAM.name} → ${PETRA.name}`);
    await at(page, 'coaches.undo').click();
    await expect(at(page, 'coaches.note')).toHaveText(
      `Leo K. hat wieder den Coach ${MIRIAM.name}. Der Wechsel zu diesem Coach gilt weiter, in einer Minute werden alle darüber informiert.`,
    );
    await pick(page, 'Leo K.').selectOption({ label: LUKAS });
    await expect(at(page, 'coaches.undo')).toBeVisible();
    await withRpc(admin, server, (rpc) => move(rpc, PETRA.name));
    await expect(group(page, 'Petra').getByTestId('lists.coachee.name').getByText('Leo K.')).toBeVisible();
    await at(page, 'coaches.undo').click();
    await expect(at(page, 'coaches.failed')).toHaveText('Der Coach wurde inzwischen nochmals gewechselt.');
    await expect(group(page, 'Petra').getByTestId('lists.coachee.name').getByText('Leo K.')).toBeVisible();
    await shot('UJ-17.E129', 'CoachList');
  });
});
