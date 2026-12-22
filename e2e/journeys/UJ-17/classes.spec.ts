import type { Page } from '@playwright/test';
import { firstValueFrom } from 'rxjs';
import { MasterDataServiceDefinition } from '../../../frontend/src/gen/schulkern/core/v1/people';
import { SettingsServiceDefinition } from '../../../frontend/src/gen/schulkern/core/v1/settings';
import { expect, test } from '../../fixtures';
import { useSession } from '../../fixtures/login';
import { rawRpc } from '../../fixtures/rpc';
import { seed } from '../../fixtures/seed';

// UJ-17: classes and coaches (slice 1A.8). The office sees the classes and every coach's coachees,
// moves coachees to another coach, and everyone concerned is told: the notices are rows of the
// notification list (its page is slice 1A.9; the Go tests assert the rows) and one neutral email per
// person, which Mailpit holds here.

const roster = seed.roster;
const lukas = seed.people.lukas;
const nora = roster.students.find((s) => s.persona === seed.people.nora.persona)!;
const lara = roster.students.find((s) => s.externalId === roster.cast.lara)!;
const tim = roster.students.find((s) => s.externalId === roster.cast.tim)!;
const petra = roster.staff.find((s) => s.name === 'Petra Lang')!;
const byName = new Intl.Collator('de-CH');
const sortByName = <T extends { firstName: string; lastName: string }>(xs: T[]) =>
  [...xs].sort((a, b) => byName.compare(a.lastName, b.lastName) || byName.compare(a.firstName, b.firstName));
/** The teachers, by last name: every class teacher and every coach of the roster. */
const teachers = [
  ...new Set(roster.students.map((s) => s.coach).concat(roster.classes.map((c) => c.classTeacher))),
].sort((a, b) => byName.compare(a.split(' ').pop()!, b.split(' ').pop()!));
const coacheesOf = (coach: string) => sortByName(roster.students.filter((s) => s.coach === coach));
/** A grade as the pages show it (HarmoS 1–2 Kindergarten, 3–8 "n. Klasse", 9–11 "OS n"). */
const gradeText = (g: number) => (g <= 2 ? 'Kindergarten' : g <= 8 ? `${g - 2}. Klasse` : `OS ${g - 2}`);
const coachCount = (n: number) => (n === 1 ? '1 Coachee' : `${n} Coachees`);

/** Opens Klassen und Coaches from the people list. */
async function openClasses(page: Page): Promise<void> {
  await page.getByTestId('shell.nav.people').click();
  await expect(page).toHaveURL('/people');
  await page.getByTestId('people.tab.classes').click();
  await expect(page).toHaveURL('/people/classes');
}

/** The coach card of a teacher. */
const coachCard = (page: Page, name: string) =>
  page.getByTestId('people.classes.coach').filter({ has: page.getByText(name, { exact: true }) });

test.describe('UJ-17 classes and coaches', () => {
  test('the classes, the coaches and a coach’s coachees; the filter Standort from two sites on @UJ-17.S17 @phone', async ({
    page,
    server,
    shot,
  }) => {
    await useSession(page, 'karin');
    await openClasses(page);
    await expect(page.getByTestId('people.classes.counts')).toHaveText(
      `${roster.classes.length} Klassen · ${teachers.length} Lehrpersonen · ${roster.students.length} Schülerinnen und Schüler`,
    );
    // The classes with grades, class teacher and size, from the import.
    const classes = [...roster.classes].sort((a, b) => byName.compare(a.name, b.name));
    await expect(page.getByTestId('people.classes.class.name')).toHaveText(classes.map((c) => c.name));
    await expect(page.getByTestId('people.classes.class.teacher')).toHaveText(classes.map((c) => c.classTeacher));
    await expect(page.getByTestId('people.classes.class.size')).toHaveText(
      classes.map((c) => String(roster.students.filter((s) => s.class === c.name).length)),
    );
    const os78 = roster.students.filter((s) => s.class === 'OS 7/8').map((s) => s.grade);
    await expect(
      page.getByTestId('people.classes.class').filter({ hasText: 'OS 7/8' }).getByTestId('people.classes.class.grades'),
    ).toHaveText(`${gradeText(Math.min(...os78))} und ${gradeText(Math.max(...os78))}`);
    // One card per teacher with the number of coachees; the numbers sum to 55.
    await expect(page.getByTestId('people.classes.coach.name')).toHaveText(teachers);
    await expect(page.getByTestId('people.classes.coach.count')).toHaveText(
      teachers.map((t) => coachCount(coacheesOf(t).length)),
    );
    expect(teachers.reduce((sum, t) => sum + coacheesOf(t).length, 0)).toBe(roster.students.length);
    const classless = teachers.find((t) => !roster.classes.some((c) => c.classTeacher === t))!;
    await expect(coachCard(page, classless).getByTestId('people.classes.coach.sub')).toHaveText('ohne eigene Klasse');
    await expect(coachCard(page, lukas.name).getByTestId('people.classes.coach.sub')).toHaveText(
      `Klassenlehrperson ${roster.classes.find((c) => c.classTeacher === lukas.name)!.name}`,
    );

    // Lukas Meier: his coachees with grade and class; without an own assignment the class teacher
    // is the coach (his own class 3./4. Klasse).
    await coachCard(page, lukas.name).click();
    await expect(coachCard(page, lukas.name)).toHaveAttribute('aria-pressed', 'true');
    const his = coacheesOf(lukas.name);
    await expect(page.getByTestId('people.classes.coachees.title')).toHaveText(`Coachees von ${lukas.name}`);
    await expect(page.getByTestId('people.classes.coachee.name')).toHaveText(his.map((s) => s.name));
    await expect(page.getByTestId('people.classes.coachee.sub')).toHaveText(
      his.map((s) => `${gradeText(s.grade)} · Klasse ${s.class}`),
    );
    expect(his.some((s) => s.classTeacher === lukas.name)).toBe(true);
    // With a single site the page shows nothing about sites.
    await expect(page.getByTestId('people.classes.site')).toHaveCount(0);
    await shot('UJ-17.S17', 'Classes');

    // A teacher's person page leads here with Coachees ansehen, a student's with Coach wechseln.
    await page.getByTestId('shell.nav.people').click();
    await page.getByTestId('people.list.group.staff').click();
    await page.getByTestId('people.list.search').fill(lukas.lastName);
    await page.getByTestId('people.list.name').filter({ hasText: lukas.name }).click();
    await page.getByTestId('people.person.coachees').click();
    await expect(page).toHaveURL(/\/people\/classes\?coach=/);
    await expect(coachCard(page, lukas.name)).toHaveAttribute('aria-pressed', 'true');
    await page.getByTestId('shell.nav.people').click();
    await page.getByTestId('people.list.search').fill(nora.lastName);
    await page.getByTestId('people.list.name').filter({ hasText: nora.name }).click();
    await page.getByTestId('people.person.changeCoach').click();
    await expect(coachCard(page, nora.coach)).toHaveAttribute('aria-pressed', 'true');
    await expect(
      page
        .getByTestId('people.classes.coachee')
        .filter({ hasText: nora.name })
        .getByTestId('people.classes.coachee.select'),
    ).toBeChecked();
    await expect(page.getByTestId('people.classes.move')).toHaveText('Verschieben (1)');

    // From two sites on (UJ-17.S62): Basisstufe at Spielhausen, and the filter Standort.
    const rpc = await rawRpc(page.request, server.url);
    try {
      const settings = SettingsServiceDefinition;
      const people = MasterDataServiceDefinition;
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
    } finally {
      rpc.close();
    }
    await page.reload();
    const site = page.getByTestId('people.classes.site');
    await expect(site.locator('option')).toHaveText(['Alle Standorte', 'Lernwil', 'Spielhausen']);
    await site.selectOption({ label: 'Spielhausen' });
    const basisstufe = roster.students.filter((s) => s.class === 'Basisstufe');
    await expect(page.getByTestId('people.classes.class.name')).toHaveText(['Basisstufe']);
    await expect(page.getByTestId('people.classes.counts')).toHaveText(
      `1 Klasse · ${teachers.length} Lehrpersonen · ${basisstufe.length} Schülerinnen und Schüler`,
    );
    await shot('UJ-17.S17', 'Classes');
  });

  test('Lara and Tim move to Petra Lang; everyone concerned is told @UJ-17.S18', async ({
    page,
    server,
    mail,
    shot,
  }) => {
    const message = 'Petra Lang begleitet neu die OS 7.';
    await useSession(page, 'karin');
    await openClasses(page);
    await coachCard(page, lukas.name).click();
    const his = coacheesOf(lukas.name);
    const hers = coacheesOf(petra.name);
    for (const s of [lara, tim])
      await page
        .getByTestId('people.classes.coachee')
        .filter({ hasText: s.name })
        .getByTestId('people.classes.coachee.select')
        .check();
    await page.getByTestId('people.classes.target').selectOption({ label: petra.name });
    await page.getByTestId('people.classes.message').fill(message);
    // Before saving, the form names who will be told (in the order of the list).
    await expect(page.getByTestId('people.classes.effect')).toHaveText(
      `${tim.firstName}, ${lara.firstName}, ihre Eltern und beide Coaches werden informiert.`,
    );
    await shot('UJ-17.S18', 'Classes');
    await page.getByTestId('people.classes.move').click();
    await expect(page.getByTestId('people.classes.outcome')).toHaveText(
      `2 Coachees zu ${petra.name} verschoben. Die Änderung steht im Protokoll.`,
    );
    // The counts change by 2.
    await expect(coachCard(page, lukas.name).getByTestId('people.classes.coach.count')).toHaveText(
      coachCount(his.length - 2),
    );
    await expect(coachCard(page, petra.name).getByTestId('people.classes.coach.count')).toHaveText(
      coachCount(hers.length + 2),
    );
    await expect(page.getByTestId('people.classes.coachee.name')).toHaveText(
      his.filter((s) => s !== lara && s !== tim).map((s) => s.name),
    );
    // Two audit rows, before → after; newest first (the students move in the order the roster added them).
    await expect(page.getByTestId('people.classes.log.what')).toHaveText(
      [tim, lara].map((s) => `Coach von ${s.name}: ${lukas.name} → ${petra.name}`),
    );
    await expect(page.getByTestId('people.classes.log.who')).toHaveText([
      seed.people.karin.name,
      seed.people.karin.name,
    ]);
    await shot('UJ-17.S18', 'Classes');

    // Both person pages show the new coach.
    for (const s of [lara, tim]) {
      await page.getByTestId('shell.nav.people').click();
      await page.getByTestId('people.list.search').fill(s.lastName);
      await page.getByTestId('people.list.name').filter({ hasText: s.name }).click();
      await expect(page.getByTestId('people.person.coach')).toHaveText(`${petra.name} (Klassenlehrperson)`);
      await shot('UJ-17.S18', 'PersonDetail');
    }

    // Lara, Tim, their guardians, Lukas Meier and Petra Lang each get a notice; the active accounts
    // one neutral email each (a topic and a link: no child and no coach named). The school admin
    // who moved them gets none.
    await server.quiesce();
    const guardians = roster.guardians.filter((g) =>
      g.children.split(', ').some((c) => c === lara.name || c === tim.name),
    );
    const told = [
      lara.email,
      tim.email,
      lukas.email,
      petra.email,
      ...guardians.filter((g) => g.status === 'ACTIVE').map((g) => g.email),
    ];
    for (const address of told) {
      const got = await mail.to(address);
      expect(got, address).toHaveLength(1);
      expect(got[0]!.subject).toBe(`Neue Mitteilung von ${seed.school.name}`);
      expect(got[0]!.text).toContain('Mitteilung für dich: Coach-Wechsel.');
      // The greeting names the recipient by her first name; no child's or coach's name follows.
      for (const name of [lara.lastName, tim.lastName, lukas.lastName, petra.name.split(' ').pop()!, message])
        expect(got[0]!.text).not.toContain(name);
    }
    for (const g of guardians.filter((x) => x.status !== 'ACTIVE')) expect(await mail.to(g.email)).toEqual([]);
    expect(await mail.to(seed.people.karin.email)).toEqual([]);
  });

  test('nobody ticked, no target, the current coach: nothing changes @UJ-17.E8', async ({
    page,
    server,
    mail,
    shot,
  }) => {
    await useSession(page, 'karin');
    await openClasses(page);
    await coachCard(page, lukas.name).click();
    const outcome = page.getByTestId('people.classes.outcome');
    await page.getByTestId('people.classes.move').click();
    await expect(outcome).toHaveText('Zuerst Coachees auswählen.');
    await page
      .getByTestId('people.classes.coachee')
      .filter({ hasText: lara.name })
      .getByTestId('people.classes.coachee.select')
      .check();
    await page.getByTestId('people.classes.move').click();
    await expect(outcome).toHaveText('Zuerst den neuen Coach wählen.');
    await page.getByTestId('people.classes.target').selectOption({ label: lukas.name });
    await page.getByTestId('people.classes.move').click();
    await expect(outcome).toHaveText(`Die Auswahl ist bereits bei ${lukas.name}.`);
    await shot('UJ-17.E8', 'Classes');
    // Nothing changes, no audit row.
    await page.reload();
    await coachCard(page, lukas.name).click();
    await expect(page.getByTestId('people.classes.coachee.name')).toHaveText(coacheesOf(lukas.name).map((s) => s.name));
    await expect(page.getByTestId('people.classes.log.row')).toHaveCount(0);
    await expect(page.getByTestId('people.classes.log.empty')).toHaveText('Noch keine Änderungen an Coaches.');
    await server.quiesce();
    expect(await mail.to(lara.email)).toEqual([]);
  });
});
