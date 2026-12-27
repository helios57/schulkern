import type { Page } from '@playwright/test';
import { GrpcStatus } from 'nggorpc';
import { firstValueFrom } from 'rxjs';
import { MasterDataServiceDefinition } from '../../../frontend/src/gen/schulkern/core/v1/people';
import { SettingsServiceDefinition } from '../../../frontend/src/gen/schulkern/core/v1/settings';
import { expect, test } from '../../fixtures';
import type { Server } from '../../fixtures/harness';
import { signIn, useSession } from '../../fixtures/login';
import type { Mail } from '../../fixtures/mail';
import {
  change,
  choose,
  commitShown,
  dryRun,
  gradePick,
  openImport,
  openPerson,
  rosterFiles,
} from '../../fixtures/roster';
import { type RawRpc, rawRpc } from '../../fixtures/rpc';
import { seed } from '../../fixtures/seed';

// UJ-17: the school's classes as a setting (slice 1D.17, REQ-CUST-GOV-029, ADR-24; boards SettingsSchool,
// Classes, RosterImport, People, PersonEdit, PersonDetail, Notifications). The school admin keeps the classes in
// the settings: a name, a site and a class teacher. A rename of an imported class and a class teacher set by
// hand are local corrections that every sync keeps. The staff the setup project signed in use their sessions
// (useSession); a class teacher who reads her notice signs in for real.

const roster = seed.roster;
const karin = seed.people.karin;
const people = MasterDataServiceDefinition;
const settings = SettingsServiceDefinition;
const staff = (name: string) => roster.staff.find((s) => s.name === name)!;
const RUTH = staff('Ruth Ammann');
const SIMON = staff('Simon Hunziker');
const PETRA = staff('Petra Lang');
const LUKAS = staff('Lukas Meier');
const nora = roster.students.find((s) => s.persona === seed.people.nora.persona)!;
const byName = new Intl.Collator('de-CH');
const classNames = roster.classes.map((c) => c.name).sort(byName.compare);
/** The students of OS 8/9 whose coach is the class teacher: they have no own assignment (UJ-17.E48). */
const followers = roster.students.filter((s) => s.class === 'OS 8/9' && s.coach === SIMON.name);
const MILA = { first: 'Mila', last: 'Gerster', grade: 1 };

/** The level of a grade under the school's default levels. */
const level = (grade: number) =>
  grade === 0 ? 'Spielgruppe' : grade <= 2 ? 'Kindergarten' : grade <= 8 ? 'Primarschule' : 'Orientierungsschule';

async function openSettings(page: Page): Promise<void> {
  await page.getByTestId('shell.nav.settings').click();
  await expect(page).toHaveURL('/settings');
  await expect(page.getByTestId('settings.classes')).toBeVisible();
}

/** Klassen und Coaches from the people list. */
async function openClasses(page: Page): Promise<void> {
  await page.getByTestId('shell.nav.people').click();
  await expect(page).toHaveURL('/people');
  await page.getByTestId('people.tab.classes').click();
  await expect(page).toHaveURL('/people/classes');
}

/** The card of a class in the settings. */
const classItem = (page: Page, name: string) =>
  page
    .getByTestId('settings.classes.item')
    .filter({ has: page.getByTestId('settings.classes.item.name').getByText(name, { exact: true }) });

const form = (page: Page) => page.getByTestId('settings.class.form');

/** Opens the form of a class (or of a new one) and sets what the test names; the form stays open. */
async function fillClass(
  page: Page,
  what: { name?: string; site?: string; teacher?: string },
  existing?: string,
): Promise<void> {
  if (existing) await classItem(page, existing).getByTestId('settings.classes.item.edit').click();
  else await page.getByTestId('settings.classes.add').click();
  const f = form(page);
  await expect(f).toBeVisible();
  if (what.name !== undefined) await f.getByTestId('settings.class.name').fill(what.name);
  if (what.site) await f.getByTestId('settings.class.site').selectOption({ label: what.site });
  if (what.teacher !== undefined) {
    if (what.teacher === '') await f.getByTestId('settings.class.teacher').selectOption({ value: '' });
    else await f.getByTestId('settings.class.teacher').selectOption({ label: what.teacher });
  }
}

/** The audit rows of the school admin's dashboard that name a class, newest first. */
async function classAudit(page: Page): Promise<string[]> {
  await page.getByTestId('shell.nav.overview').click();
  await expect(page).toHaveURL('/overview');
  await expect(page.getByTestId('people.dashboard.audit')).toBeVisible();
  return (await page.getByTestId('people.dashboard.audit.what').allTextContents()).filter(
    (t) => /Klasse/.test(t) && !/Standort/.test(t),
  );
}

/** The class teacher rows of the audit trail (/audit), newest first: one per change, apart from the coach changes. */
async function teacherAudit(page: Page): Promise<string[]> {
  await page.goto('/audit');
  await expect(page.getByTestId('audit.row').first()).toBeVisible();
  return (await page.getByTestId('audit.change').allTextContents())
    .map((t) => t.trim())
    .filter((t) => t.startsWith('Klassenlehrperson von'));
}

/** The two sites of UJ-17.S62, with Basisstufe at Spielhausen, through the school admin's own raw client. */
async function twoSites(page: Page, server: Server): Promise<void> {
  await raw(page, server, async (rpc) => {
    const opened = await firstValueFrom(rpc.transport.request(settings, settings.methods.getSchoolSettings, {}));
    const saved = await firstValueFrom(
      rpc.transport.request(settings, settings.methods.saveSchoolSettings, {
        idempotencyKey: crypto.randomUUID(),
        expectedVersion: opened.settings!.version,
        section: {
          $case: 'sites',
          sites: {
            sites: ['Lernwil', 'Spielhausen'].map((name) => ({ id: '', name, inUse: false })),
            classes: [],
            rooms: [],
            travel: [],
          },
        },
      }),
    );
    const spielhausen = saved.settings!.sites.find((x) => x.name === 'Spielhausen')!;
    const basis = (await firstValueFrom(rpc.transport.request(people, people.methods.listClasses, {}))).classes.find(
      (c) => c.name === 'Basisstufe',
    )!;
    await firstValueFrom(
      rpc.transport.request(settings, settings.methods.saveSchoolSettings, {
        idempotencyKey: crypto.randomUUID(),
        expectedVersion: saved.settings!.version,
        section: {
          $case: 'sites',
          sites: {
            sites: saved.settings!.sites,
            classes: [{ id: basis.id, siteId: spielhausen.id, fromSiteId: '' }],
            rooms: [],
            travel: [],
          },
        },
      }),
    );
  });
}

/** A raw client of the page's person for one call: the set-up of a step, and the refusals of the others. */
async function raw<T>(page: Page, server: Server, call: (rpc: RawRpc) => Promise<T>): Promise<T> {
  const rpc = await rawRpc(page.request, server.url);
  try {
    return await call(rpc);
  } finally {
    rpc.close();
  }
}

const listed = (page: Page, server: Server) =>
  raw(page, server, (rpc) => firstValueFrom(rpc.transport.request(people, people.methods.listClasses, {})));

const teacherId = async (page: Page, server: Server, name: string) =>
  (await listed(page, server)).teachers.find((t) => t.name === name)!.id;

interface SaveClass {
  classId?: string;
  name: string;
  siteId?: string;
  classTeacherId?: string;
  confirmNoCoach?: boolean;
}

const saveClassRaw = (page: Page, server: Server, req: SaveClass) =>
  raw(page, server, (rpc) =>
    firstValueFrom(
      rpc.transport.request(people, people.methods.saveClass, {
        idempotencyKey: crypto.randomUUID(),
        opened: undefined,
        classId: '',
        siteId: '',
        classTeacherId: '',
        confirmNoCoach: false,
        ...req,
      }),
    ),
  );

/** OS 8/9 renamed to Oberstufe 2, keeping Simon Hunziker: the starting point of UJ-17.E48 and E49. */
async function renamed(page: Page, server: Server): Promise<void> {
  const os89 = (await listed(page, server)).classes.find((c) => c.name === 'OS 8/9')!;
  await saveClassRaw(page, server, { classId: os89.id, name: 'Oberstufe 2', classTeacherId: os89.classTeacherId });
}

/** The status code of a raw call: OK, or the server's refusal. */
const statusOf = (call: Promise<unknown>) =>
  call.then(
    () => GrpcStatus.OK,
    (error: { code?: GrpcStatus }) => error.code,
  );

/** The texts of the notices a signed-in person reads. */
async function notices(page: Page): Promise<string[]> {
  await page.goto('/notifications');
  await expect(page.getByTestId('notifications.entry').first()).toBeVisible();
  return page.getByTestId('notifications.entry.what').allTextContents();
}

/** After every job ran: the neutral email of a notice reached exactly these people. */
async function onlyTold(server: Server, mail: Mail, told: string[]): Promise<void> {
  await server.quiesce();
  const everyone = [karin.email, seed.people.andrea.email, ...roster.staff.map((s) => s.email)];
  for (const address of everyone) {
    const got = (await mail.to(address)).filter((m) => m.text.includes('Mitteilung für dich'));
    if (told.includes(address)) expect(got.length, address).toBeGreaterThan(0);
    else expect(got, address).toHaveLength(0);
  }
}

test.describe('UJ-17 the school keeps its classes in the settings', () => {
  test('Basisstufe B is created and Ruth Ammann is told; Mila Gerster joins it @UJ-17.S72 @phone', async ({
    page,
    newPage,
    server,
    mail,
    shot,
  }) => {
    await useSession(page, 'karin');
    await twoSites(page, server);
    const andrea = await newPage();
    await useSession(andrea, 'andrea');
    await andrea.goto('/people');
    await openClasses(andrea);
    await expect(andrea.getByTestId('people.classes.counts')).toContainText('5 Klassen');

    // Klassen und Coaches leads to the section Klassen, with the five classes of the year.
    await openClasses(page);
    await expect(page.getByTestId('people.classes.edit')).toHaveText('Klassen bearbeiten');
    await shot('UJ-17.S72', 'Classes');
    await page.getByTestId('people.classes.edit').click();
    await expect(page).toHaveURL('/settings#classes');
    const items = page.getByTestId('settings.classes.item');
    await expect(items.getByTestId('settings.classes.item.name')).toHaveText(classNames);
    await expect(items.getByTestId('settings.classes.item.meta')).toHaveText(
      classNames.map((name) => {
        const c = roster.classes.find((x) => x.name === name)!;
        const mine = roster.students.filter((s) => s.class === name);
        const levels = [...new Set([...new Set(mine.map((s) => s.grade))].sort((a, b) => a - b).map(level))].join(', ');
        const site = name === 'Basisstufe' ? 'Spielhausen' : 'Lernwil';
        return `${site} · ${c.classTeacher} · ${mine.length} · ${levels}`;
      }),
    );
    await expect(classItem(page, 'OS 7/8').getByTestId('settings.classes.item.meta')).toHaveText(
      `Lernwil · Petra Lang · ${roster.students.filter((s) => s.class === 'OS 7/8').length} · Orientierungsschule`,
    );
    await shot('UJ-17.S72', 'SettingsSchool');
    // The secretary has no Klassen bearbeiten.
    await expect(andrea.getByTestId('people.classes.edit')).toHaveCount(0);

    // Klasse hinzufügen: Basisstufe B at Spielhausen with Ruth Ammann as class teacher.
    await fillClass(page, { name: 'Basisstufe B', site: 'Spielhausen', teacher: RUTH.name });
    await shot('UJ-17.S72', 'SettingsSchool');
    await form(page).getByTestId('settings.class.save').click();
    await expect(form(page)).toHaveCount(0);
    await expect(classItem(page, 'Basisstufe B').getByTestId('settings.classes.item.meta')).toHaveText(
      'Spielhausen · Ruth Ammann · 0',
    );
    await expect(page.getByTestId('settings.classes.item')).toHaveCount(6);

    // Live: the secretary's Klassen und Coaches counts six classes; the filter and the form offer the new one.
    const six = [...classNames, 'Basisstufe B'].sort(byName.compare);
    await expect(andrea.getByTestId('people.classes.counts')).toContainText('6 Klassen');
    await expect(andrea.getByTestId('people.classes.class.name')).toHaveText(six);
    await andrea.getByTestId('shell.nav.people').click();
    await expect(andrea.getByTestId('people.list.class').locator('option')).toHaveText(['Alle Klassen', ...six]);
    await shot('UJ-17.S72', 'People', andrea);

    // The secretary adds Mila Gerster by hand to Basisstufe B, with the coach left at the class teacher.
    await andrea.getByTestId('people.list.add').click();
    await expect(andrea).toHaveURL('/people/new');
    await andrea.getByTestId('people.new.firstName').fill(MILA.first);
    await andrea.getByTestId('people.new.lastName').fill(MILA.last);
    await andrea.getByTestId('people.new.grade').selectOption({ label: gradePick(MILA.grade) });
    await andrea.getByTestId('people.new.class').selectOption({ label: 'Basisstufe B' });
    await expect(andrea.getByTestId('people.new.coach').locator('option:checked')).toHaveText(
      `Klassenlehrperson (Standard): ${RUTH.name}`,
    );
    await shot('UJ-17.S72', 'PersonEdit', andrea);
    await andrea.getByTestId('people.new.save').click();
    await expect(andrea.getByTestId('people.person.name')).toHaveText(`${MILA.first} ${MILA.last}`);
    await expect(andrea.getByTestId('people.person.coach')).toHaveText(`${RUTH.name} (Klassenlehrperson)`);

    // The filter Standort Spielhausen lists her.
    await andrea.getByTestId('shell.nav.people').click();
    await andrea.getByTestId('people.list.site').selectOption({ label: 'Spielhausen' });
    await andrea.getByTestId('people.list.search').fill(MILA.last);
    await expect(andrea.getByTestId('people.list.name')).toHaveCount(1);
    await expect(andrea.getByTestId('people.list.name')).toContainText(`${MILA.first} ${MILA.last}`);

    // One audit row; Ruth Ammann reads one notice with the person who set it, and nobody else is told.
    expect(await classAudit(page)).toEqual(['Klasse «Basisstufe B» angelegt']);
    const ruth = await newPage();
    await signIn(ruth, server, mail, RUTH.email);
    expect(await notices(ruth)).toEqual(['Klassenlehrperson von «Basisstufe B»: Ruth Ammann']);
    await expect(ruth.getByTestId('notifications.entry.by')).toHaveText([`${karin.name} (Schulleitung)`]);
    await shot('UJ-17.S72', 'Notifications', ruth);
    await onlyTold(server, mail, [RUTH.email]);
  });

  test('OS 8/9 is renamed, the sync keeps the name, and the old name comes back @UJ-17.S73 @phone', async ({
    page,
    newPage,
    server,
    mail,
    shot,
  }) => {
    await useSession(page, 'karin');
    const andrea = await newPage();
    await useSession(andrea, 'andrea');
    await andrea.goto('/people');
    await openClasses(andrea);

    await openSettings(page);
    await fillClass(page, { name: 'Oberstufe 2' }, 'OS 8/9');
    await form(page).getByTestId('settings.class.save').click();
    await expect(form(page)).toHaveCount(0);
    const card = classItem(page, 'Oberstufe 2');
    await expect(card.getByTestId('settings.classes.item.import')).toHaveText('Im Import: OS 8/9');
    await expect(card.getByTestId('settings.classes.item.meta')).toContainText(SIMON.name);
    await shot('UJ-17.S73', 'SettingsSchool');
    // Live: the class list names Oberstufe 2; nobody is told.
    await expect(andrea.getByTestId('people.classes.class.name')).toHaveText(
      roster.classes.map((c) => (c.name === 'OS 8/9' ? 'Oberstufe 2' : c.name)).sort(byName.compare),
    );
    await shot('UJ-17.S73', 'Classes', andrea);
    expect(await classAudit(page)).toEqual(['Klasse «OS 8/9» heisst jetzt «Oberstufe 2»']);
    await server.quiesce();
    expect(await mail.recipients()).toEqual([]);

    // The sync with the files that still say OS 8/9: Nora's class change reads Oberstufe 2, and the name stays.
    await openImport(page);
    await dryRun(page);
    expect(await page.getByTestId('people.import.count.n').allTextContents()).toEqual(['0', '3', '57', '1', '1']);
    const cls = change(page, nora.name, 'Klasse');
    await expect(cls.getByTestId('people.import.change.before')).toHaveText('OS 7/8');
    await expect(cls.getByTestId('people.import.change.after')).toHaveText('Oberstufe 2');
    await expect(cls.getByTestId('people.import.change.result')).toHaveText('Wird übernommen');
    const kept = page
      .getByTestId('people.import.change')
      .filter({ has: page.getByTestId('people.import.change.classText') });
    await expect(kept.getByTestId('people.import.change.classText')).toHaveText(
      'Klasse «OS 8/9» heisst hier «Oberstufe 2»',
    );
    await expect(kept.getByTestId('people.import.change.result')).toHaveText('Ausnahme bleibt');
    await shot('UJ-17.S73', 'RosterImport');
    await commitShown(page);
    await expect(page.getByTestId('people.import.summary.kept')).toHaveText('1 Feld');
    await shot('UJ-17.S73', 'RosterImport');

    // After the commit: Nora's page shows Oberstufe 2, and there are still five classes.
    await openPerson(page, nora.name);
    await expect(page.getByTestId('people.person.class')).toContainText('Oberstufe 2');
    await shot('UJ-17.S73', 'PersonDetail');
    await openSettings(page);
    await expect(page.getByTestId('settings.classes.item')).toHaveCount(5);
    await expect(classItem(page, 'Oberstufe 2').getByTestId('settings.classes.item.import')).toHaveText(
      'Im Import: OS 8/9',
    );

    // Renamed back: no line "Im Import", and the correction is gone.
    await fillClass(page, { name: 'OS 8/9' }, 'Oberstufe 2');
    await form(page).getByTestId('settings.class.save').click();
    await expect(form(page)).toHaveCount(0);
    await expect(classItem(page, 'OS 8/9')).toBeVisible();
    await expect(page.getByTestId('settings.classes.item.import')).toHaveCount(0);
    expect(await classAudit(page)).toEqual([
      'Klasse «Oberstufe 2» heisst jetzt «OS 8/9»',
      'Klasse «OS 8/9» heisst jetzt «Oberstufe 2»',
    ]);
    await server.quiesce();
    expect(await mail.recipients()).toEqual([]);
  });

  test('a class with students stays; an empty one is archived and restored @UJ-17.E47', async ({
    page,
    newPage,
    server,
    mail,
    shot,
  }) => {
    await useSession(page, 'karin');
    await saveClassRaw(page, server, {
      name: 'Basisstufe B',
      classTeacherId: await teacherId(page, server, RUTH.name),
    });
    const andrea = await newPage();
    await useSession(andrea, 'andrea');
    await andrea.goto('/people');
    await openClasses(andrea);
    await expect(andrea.getByTestId('people.classes.counts')).toContainText('6 Klassen');

    await openSettings(page);
    await classItem(page, 'OS 7/8').getByTestId('settings.classes.item.archive').click();
    const students = roster.students.filter((s) => s.class === 'OS 7/8').length;
    await expect(classItem(page, 'OS 7/8').getByTestId('settings.classes.item.error')).toHaveText(
      `Die Klasse «OS 7/8» hat noch ${students} Schülerinnen und Schüler. Teile sie zuerst einer anderen Klasse zu.`,
    );
    await shot('UJ-17.E47', 'SettingsSchool');

    // Werkgruppe has no students: archived at once, gone from the count, the filter and the form.
    await fillClass(page, { name: 'Werkgruppe' });
    await form(page).getByTestId('settings.class.save').click();
    await expect(classItem(page, 'Werkgruppe')).toBeVisible();
    await expect(andrea.getByTestId('people.classes.counts')).toContainText('7 Klassen');
    await classItem(page, 'Werkgruppe').getByTestId('settings.classes.item.archive').click();
    await expect(page.getByTestId('settings.classes.item').filter({ hasText: 'Werkgruppe' })).toHaveCount(0);
    const archived = page.getByTestId('settings.classes.archived');
    await expect(archived.getByTestId('settings.classes.archived.title')).toHaveText('Archiviert (1)');
    await archived.getByTestId('settings.classes.archived.title').click();
    await expect(archived.getByTestId('settings.classes.archived.item.name')).toHaveText(['Werkgruppe']);
    await shot('UJ-17.E47', 'SettingsSchool');
    await expect(andrea.getByTestId('people.classes.counts')).toContainText('6 Klassen');
    await shot('UJ-17.E47', 'Classes', andrea);
    await andrea.getByTestId('shell.nav.people').click();
    await expect(andrea.getByTestId('people.list.class').locator('option')).toHaveCount(7);
    await expect(
      andrea.getByTestId('people.list.class').locator('option').filter({ hasText: 'Werkgruppe' }),
    ).toHaveCount(0);
    await andrea.goto('/people/new');
    await expect(
      andrea.getByTestId('people.new.class').locator('option').filter({ hasText: 'Werkgruppe' }),
    ).toHaveCount(0);

    // Wiederherstellen brings it back to all three.
    await archived.getByTestId('settings.classes.archived.item.restore').click();
    await expect(classItem(page, 'Werkgruppe')).toBeVisible();
    await expect(page.getByTestId('settings.classes.archived')).toHaveCount(0);
    await andrea.goto('/people/new');
    await expect(
      andrea.getByTestId('people.new.class').locator('option').filter({ hasText: 'Werkgruppe' }),
    ).toHaveCount(1);
    await andrea.getByTestId('shell.nav.people').click();
    await expect(
      andrea.getByTestId('people.list.class').locator('option').filter({ hasText: 'Werkgruppe' }),
    ).toHaveCount(1);
    await openClasses(andrea);
    await expect(andrea.getByTestId('people.classes.counts')).toContainText('7 Klassen');
    await shot('UJ-17.E47', 'People', andrea);
    expect(await classAudit(page)).toEqual([
      'Klasse «Werkgruppe» wiederhergestellt',
      'Klasse «Werkgruppe» archiviert',
      'Klasse «Werkgruppe» angelegt',
      'Klasse «Basisstufe B» angelegt',
    ]);
    await server.quiesce();
    await onlyTold(server, mail, [RUTH.email]);
  });

  test('another class teacher: both are told, the coach follows for nine students, the sync keeps her @UJ-17.E48', async ({
    page,
    newPage,
    server,
    mail,
    shot,
  }) => {
    expect(followers).toHaveLength(9);
    await useSession(page, 'karin');
    await renamed(page, server);
    const andrea = await newPage();
    await useSession(andrea, 'andrea');
    await andrea.goto('/people');
    await openClasses(andrea);
    const count = (who: string) =>
      andrea
        .getByTestId('people.classes.coach')
        .filter({ has: andrea.getByText(who, { exact: true }) })
        .getByTestId('people.classes.coach.count');
    const coachees = (who: string) => roster.students.filter((s) => s.coach === who).length;
    const coachCount = (n: number) => (n === 1 ? '1 Coachee' : `${n} Coachees`);
    await expect(count(SIMON.name)).toHaveText(coachCount(coachees(SIMON.name)));

    await openSettings(page);
    await fillClass(page, { teacher: PETRA.name }, 'Oberstufe 2');
    await expect(form(page).getByTestId('settings.class.told')).toContainText(
      'Damit wechselt bei 9 Kindern der Coach. Die Eltern,',
    );
    await shot('UJ-17.E48', 'SettingsSchool');
    await form(page).getByTestId('settings.class.save').click();
    await expect(form(page)).toHaveCount(0);
    await expect(classItem(page, 'Oberstufe 2').getByTestId('settings.classes.item.meta')).toContainText(PETRA.name);

    // The coach cards: Simon Hunziker nine fewer, Petra Lang nine more; those with an own coach keep her.
    await expect(count(SIMON.name)).toHaveText(coachCount(coachees(SIMON.name) - 9));
    await expect(count(PETRA.name)).toHaveText(coachCount(coachees(PETRA.name) + 9));
    await expect(count(LUKAS.name)).toHaveText(coachCount(coachees(LUKAS.name)));
    await shot('UJ-17.E48', 'Classes', andrea);
    expect(await teacherAudit(page)).toEqual(['Klassenlehrperson von «Oberstufe 2»: Simon Hunziker → Petra Lang']);

    // Both read the notice and the coach change of the nine; the families got the neutral email.
    const notice = 'Klassenlehrperson von «Oberstufe 2»: Simon Hunziker → Petra Lang';
    const coachChange = /^Coach von .*: Simon Hunziker → Petra Lang$/;
    const simon = await newPage();
    await signIn(simon, server, mail, SIMON.email);
    const simonSees = await notices(simon);
    expect(simonSees.filter((t) => t === notice)).toHaveLength(1);
    expect(simonSees.filter((t) => coachChange.test(t))).toHaveLength(9);
    await shot('UJ-17.E48', 'Notifications', simon);
    const petra = await newPage();
    await signIn(petra, server, mail, PETRA.email);
    const petraSees = await notices(petra);
    expect(petraSees.filter((t) => t === notice)).toHaveLength(1);
    expect(petraSees.filter((t) => coachChange.test(t))).toHaveLength(9);
    await server.quiesce();
    const family = roster.guardians.filter(
      (g) => g.status === 'ACTIVE' && g.children.split(', ').some((c) => followers.some((f) => f.name === c)),
    );
    expect(family.length).toBeGreaterThan(0);
    for (const g of family.slice(0, 3)) {
      const got = (await mail.to(g.email)).filter((m) => m.text.includes('Coach-Wechsel'));
      expect(got, g.email).toHaveLength(1);
    }

    // The sync names Simon Hunziker for OS 8/9 again: the dry run lists the exception, the commit keeps Petra Lang.
    await openImport(page);
    await dryRun(page);
    const kept = page.getByTestId('people.import.change').filter({
      has: page.getByTestId('people.import.change.classText').filter({ hasText: 'Klassenlehrperson' }),
    });
    await expect(kept.getByTestId('people.import.change.classText')).toHaveText(
      'Klassenlehrperson von «Oberstufe 2»: Simon Hunziker im Import, Petra Lang hier',
    );
    await expect(kept.getByTestId('people.import.change.result')).toHaveText('Ausnahme bleibt');
    await shot('UJ-17.E48', 'RosterImport');
    await commitShown(page);
    await openSettings(page);
    const meta = classItem(page, 'Oberstufe 2').getByTestId('settings.classes.item.meta');
    await expect(meta).toContainText(PETRA.name);
    await expect(meta).not.toContainText(SIMON.name);
  });

  test('a name the school or the import has, and no name, are refused; the secretary cannot @UJ-17.E49', async ({
    page,
    newPage,
    server,
    mail,
    shot,
  }) => {
    await useSession(page, 'karin');
    await renamed(page, server);
    const andrea = await newPage();
    await useSession(andrea, 'andrea');
    await andrea.goto('/people');
    await openClasses(andrea);
    await expect(andrea.getByTestId('people.classes.edit')).toHaveCount(0);
    await shot('UJ-17.E49', 'Classes', andrea);

    await openSettings(page);
    await page.getByTestId('settings.classes.add').click();
    const f = form(page);
    const name = f.getByTestId('settings.class.name');
    await name.fill('Basisstufe');
    await f.getByTestId('settings.class.save').click();
    await expect(f.locator('sk-field').getByRole('alert')).toHaveText('Diese Klasse gibt es schon.');
    await name.fill('OS 8/9');
    await f.getByTestId('settings.class.save').click();
    await expect(f.locator('sk-field').getByRole('alert')).toHaveText(
      'Unter diesem Namen führt der Import die Klasse «Oberstufe 2».',
    );
    await shot('UJ-17.E49', 'SettingsSchool');
    await name.fill('');
    await f.getByTestId('settings.class.save').click();
    await expect(f.locator('sk-field').getByRole('alert')).toHaveText('Bitte einen Namen eingeben.');
    await f.getByTestId('settings.class.cancel').click();
    await expect(page.getByTestId('settings.classes.item')).toHaveCount(5);

    // The secretary's and the teacher's raw calls are refused, and nothing changes.
    const lukas = await newPage();
    await useSession(lukas, 'lukas');
    for (const who of [andrea, lukas]) {
      const status = await raw(who, server, (rpc) =>
        statusOf(
          firstValueFrom(
            rpc.transport.request(people, people.methods.saveClass, {
              idempotencyKey: crypto.randomUUID(),
              opened: undefined,
              classId: '',
              name: 'Werkgruppe',
              siteId: '',
              classTeacherId: '',
              confirmNoCoach: false,
            }),
          ),
        ),
      );
      expect(status).toBe(GrpcStatus.PERMISSION_DENIED);
    }
    await page.reload();
    await expect(page.getByTestId('settings.classes.item')).toHaveCount(5);
    expect(await classAudit(page)).toEqual(['Klasse «OS 8/9» heisst jetzt «Oberstufe 2»']);
    await server.quiesce();
    expect(await mail.recipients()).toEqual([]);
  });

  test('no class teacher left: the students without a coach are named; Trotzdem speichern saves @UJ-17.E53', async ({
    page,
    server,
    mail,
    newPage,
    shot,
  }) => {
    await useSession(page, 'karin');
    const made = await saveClassRaw(page, server, {
      name: 'Basisstufe B',
      classTeacherId: await teacherId(page, server, RUTH.name),
    });
    await raw(page, server, (rpc) =>
      firstValueFrom(
        rpc.transport.request(people, people.methods.createStudent, {
          idempotencyKey: crypto.randomUUID(),
          birthDate: undefined,
          enteredOn: undefined,
          firstName: MILA.first,
          lastName: MILA.last,
          locale: 'de-CH',
          email: '',
          grade: MILA.grade,
          classId: made.class!.id,
          coachUserId: '',
          guardians: [],
        }),
      ),
    );
    await openSettings(page);

    // Clearing the class teacher names Mila; Abbrechen keeps Ruth Ammann.
    await fillClass(page, { teacher: '' }, 'Basisstufe B');
    await form(page).getByTestId('settings.class.save').click();
    const sheet = page.getByTestId('settings.class.noCoach');
    await expect(sheet.getByTestId('settings.class.noCoach.text')).toHaveText(
      '1 Schülerin oder Schüler hat dann keinen Coach: Mila Gerster.',
    );
    await shot('UJ-17.E53', 'SettingsSchool');
    await sheet.getByTestId('settings.class.noCoach.cancel').click();
    await expect(form(page)).toHaveCount(0);
    await expect(classItem(page, 'Basisstufe B').getByTestId('settings.classes.item.meta')).toContainText(RUTH.name);

    // Trotzdem speichern: no reason asked, no class teacher, no coach for Mila.
    await fillClass(page, { teacher: '' }, 'Basisstufe B');
    await form(page).getByTestId('settings.class.save').click();
    await sheet.getByTestId('settings.class.noCoach.confirm').click();
    await expect(form(page)).toHaveCount(0);
    await expect(classItem(page, 'Basisstufe B').getByTestId('settings.classes.item.meta')).toHaveText(
      'keine Klassenlehrperson · 1 · Kindergarten',
    );
    await openPerson(page, `${MILA.first} ${MILA.last}`);
    await expect(page.getByTestId('people.person.coach')).toHaveText('kein Coach');
    await shot('UJ-17.E53', 'PersonDetail');
    expect(await teacherAudit(page)).toEqual(['Klassenlehrperson von «Basisstufe B»: Ruth Ammann → keine']);

    // Ruth Ammann reads both notices; Mila has no guardians and no login, so nobody else is told.
    const ruth = await newPage();
    await signIn(ruth, server, mail, RUTH.email);
    const sees = await notices(ruth);
    expect(sees).toContain('Klassenlehrperson von «Basisstufe B»: Ruth Ammann → keine');
    expect(sees).toContain(`Coach von ${MILA.first} ${MILA.last}: ${RUTH.name} → niemand`);
    await onlyTold(server, mail, [RUTH.email]);
  });

  test('an archived class stays archived for staff.csv alone; students.csv restores it @UJ-17.E51', async ({
    page,
    newPage,
    server,
    mail,
    shot,
  }) => {
    const tim = roster.students.find((s) => s.name === 'Tim Aebi')!;
    const CLASS_COLUMN = 5;
    /** The students file with the class of one student changed. */
    const studentsWith = (externalId: string, className: string) =>
      rosterFiles.students
        .toString()
        .split('\n')
        .map((line) => {
          const cells = line.split(';');
          if (cells[0] !== externalId) return line;
          cells[CLASS_COLUMN] = className;
          return cells.join(';');
        })
        .join('\n');
    /** The staff file with a class for one teacher (her column is empty in the roster). */
    const staffWith = rosterFiles.staff
      .toString()
      .split('\n')
      .map((line) => (line.split(';')[3] === RUTH.email ? `${line.replace(/;$/, '')};Werkgruppe` : line))
      .join('\n');
    expect(staffWith).not.toBe(rosterFiles.staff.toString());
    const classText = (page: Page) => page.getByTestId('people.import.change.classText');

    // After UJ-17.E47 the school admin has archived Werkgruppe.
    await useSession(page, 'karin');
    await openSettings(page);
    await fillClass(page, { name: 'Werkgruppe' });
    await form(page).getByTestId('settings.class.save').click();
    await classItem(page, 'Werkgruppe').getByTestId('settings.classes.item.archive').click();
    const archived = page.getByTestId('settings.classes.archived');
    await expect(archived.getByTestId('settings.classes.archived.title')).toHaveText('Archiviert (1)');
    const andrea = await newPage();
    await useSession(andrea, 'andrea');
    await andrea.goto('/people');
    await openClasses(andrea);
    await expect(andrea.getByTestId('people.classes.counts')).toContainText(`${roster.classes.length} Klassen`);

    // Only staff.csv names it: the dry run says so, the commit leaves it archived and without a class teacher.
    await openImport(page);
    await choose(page, 'students.csv');
    await choose(page, 'staff.csv', staffWith);
    await page.getByTestId('people.import.run').click();
    await expect(page.getByTestId('people.import.check')).toBeVisible();
    await expect(classText(page)).toHaveText(
      'Klasse «Werkgruppe» ist archiviert: nur staff.csv nennt sie, sie bleibt archiviert.',
    );
    await shot('UJ-17.E51', 'RosterImport');
    await commitShown(page);
    await expect(page.getByTestId('people.import.summary.classNote')).toHaveText([
      'Klasse «Werkgruppe» ist archiviert: nur staff.csv nennt sie, sie bleibt archiviert.',
    ]);
    await openSettings(page);
    await expect(archived.getByTestId('settings.classes.archived.title')).toHaveText('Archiviert (1)');
    await archived.getByTestId('settings.classes.archived.title').click();
    await expect(archived.getByTestId('settings.classes.archived.item.name')).toHaveText(['Werkgruppe']);
    await expect(archived.getByTestId('settings.classes.archived.item')).not.toContainText(RUTH.name);
    await shot('UJ-17.E51', 'SettingsSchool');

    // students.csv puts Tim Aebi into it: the dry run lists his class change, the restore and the notice.
    await openImport(page);
    await choose(page, 'students.csv', studentsWith(tim.externalId, 'Werkgruppe'));
    await choose(page, 'staff.csv', staffWith);
    await page.getByTestId('people.import.run').click();
    await expect(page.getByTestId('people.import.check')).toBeVisible();
    const moved = change(page, tim.name, 'Klasse');
    await expect(moved.getByTestId('people.import.change.before')).toHaveText(tim.class);
    await expect(moved.getByTestId('people.import.change.after')).toHaveText('Werkgruppe');
    await expect(moved.getByTestId('people.import.change.result')).toHaveText('Wird übernommen');
    await expect(classText(page)).toHaveText([
      'Klasse «Werkgruppe» wird wiederhergestellt',
      'Klasse «Werkgruppe» wird wiederhergestellt: die Klassenlehrperson aus staff.csv wird nicht übernommen.',
    ]);
    await shot('UJ-17.E51', 'RosterImport');
    await commitShown(page);
    await expect(page.getByTestId('people.import.summary.classNote')).toHaveText([
      'Klasse «Werkgruppe» wird wiederhergestellt',
      'Klasse «Werkgruppe» wird wiederhergestellt: die Klassenlehrperson aus staff.csv wird nicht übernommen.',
    ]);

    // Active again with the one student and without a class teacher; Klassen und Coaches counts it.
    await openSettings(page);
    await expect(page.getByTestId('settings.classes.archived')).toHaveCount(0);
    await expect(classItem(page, 'Werkgruppe').getByTestId('settings.classes.item.meta')).toHaveText(
      `keine Klassenlehrperson · 1 · ${level(tim.grade)}`,
    );
    await shot('UJ-17.E51', 'SettingsSchool');
    await expect(andrea.getByTestId('people.classes.counts')).toContainText(`${roster.classes.length + 1} Klassen`);
    await shot('UJ-17.E51', 'Classes', andrea);

    // A sync tells nobody and writes no audit row: only the two changes of the school admin stand.
    expect(await classAudit(page)).toEqual(['Klasse «Werkgruppe» archiviert', 'Klasse «Werkgruppe» angelegt']);
    await server.quiesce();
    await onlyTold(server, mail, []);
  });
});
