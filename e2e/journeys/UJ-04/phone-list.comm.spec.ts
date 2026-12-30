import type { Page } from '@playwright/test';
import { firstValueFrom } from 'rxjs';
import { PhoneListPer, PhoneListServiceDefinition } from '../../../frontend/src/gen/schulkern/comm/v1/phone_list';
import { PersonKind } from '../../../frontend/src/gen/schulkern/core/v1/people';
import { expect, test } from '../../fixtures';
import { LEO, MAEL, RETO, SANDRA, at, call, guardianOf, key, personId, refusal, rights } from '../../fixtures/comm';
import { pdfText } from '../../fixtures/exports';
import { acceptInvitation, invite } from '../../fixtures/invitation';
import { withRpc } from '../../fixtures/health';
import { NORAH, download, setUpPlaces } from '../../fixtures/lists';
import { signIn, signInByLink, useSession } from '../../fixtures/login';
import { seed } from '../../fixtures/seed';
import { noticeList } from '../../fixtures/unlock';

// UJ-04.S12, S64, E11, E53 and E61 (slices 8A.10 and 9B.8): *Telefonnummern zum Abmachen*, the numbers that parents release so the children can arrange to
// meet, a list for each level at a site. Boards Account, PhoneList, SchoolPhoneList, PhoneListPdf and SettingsSchool. To whom a child is not handed over, another
// level and a child who leaves: Go tests of the feature comm.

const service = PhoneListServiceDefinition;
const { mirjam } = seed.people;
const NOW = '2026-09-21T10:12:00+02:00';
const MOBILE = '079 000 11 22';
const LEVEL = 'Mittelstufe';
const SITE = seed.grids.sites[1]!.name;
const EMPTY = 'Noch niemand hat eine Nummer freigegeben.';

/** The entries of one of her own children, or in the office the ones that are open. */
const own = (page: Page, child: string) =>
  page
    .getByTestId('phones.child')
    .filter({ has: page.getByTestId('phones.child.name').getByText(child, { exact: true }) });

/** Types a label and a number for a child and leaves the form open. */
async function type(page: Page, child: string, label: string, number: string): Promise<void> {
  await own(page, child).getByTestId('phones.add').click();
  await own(page, child).getByTestId('phones.form.label').fill(label);
  await own(page, child).getByTestId('phones.form.number').fill(number);
}

async function release(page: Page, child: string, label: string, number: string): Promise<void> {
  await type(page, child, label, number);
  await own(page, child).getByTestId('phones.form.save').click();
  await expect(own(page, child).getByTestId('phones.form')).toHaveCount(0);
}

/** "Mami +41 79 000 11 22" for each number on the open list, below the name of the child. */
const listed = (page: Page, name: string) =>
  page
    .getByTestId('phones.pupil')
    .filter({ has: page.getByTestId('phones.pupil.name').getByText(name, { exact: true }) })
    .getByTestId('phones.call');

test.describe('UJ-04 phone numbers to arrange to meet', () => {
  test('a parent releases a number after reading who sees it, calls another one and withdraws hers @UJ-04.S12 @phone', async ({
    page,
    server,
    mail,
    newPage,
    shot,
  }) => {
    await at(server, NOW);
    const admin = await newPage();
    await useSession(admin, 'karin');
    await setUpPlaces(admin, server);
    // Sandra has a child in the same level and the list open.
    const sandra = await newPage();
    await signInByLink(sandra, server, mail, SANDRA.email);
    await sandra.goto('/post');
    await sandra.getByTestId('comm.tab.phones').click();
    await expect(sandra.getByTestId('phones.title')).toHaveText(
      `Telefonnummern zum Abmachen – Standort ${SITE}, ${LEVEL}`,
    );
    await expect(sandra.getByTestId('phones.empty')).toContainText(EMPTY);

    await signInByLink(page, server, mail, mirjam.email);
    await page.goto('/account');
    await shot('UJ-04.S12', 'Account');
    await page.getByTestId('account.phones').click();
    await expect(page.getByTestId('phones.group')).toHaveText([/Mittelstufe \(Leo\)/, /Oberstufe \(\S+\)/]);
    await type(page, LEO.name, 'Mami', MOBILE);
    const text = own(page, LEO.name).getByTestId('phones.form.text').getByRole('listitem');
    await expect(text).toHaveText([
      'Auf der Liste stehen Vorname und Name des Kindes, die Bezeichnung und die Nummer. Sonst nichts.',
      `Die Liste sehen die Eltern der Stufe ${LEVEL} am Standort ${SITE}, die Lehrpersonen, die Schulleitung und das Sekretariat.`,
      'Die Freigabe lässt sich jederzeit zurückziehen. Die Nummer verschwindet dann sofort.',
    ]);
    await expect(sandra.getByTestId('phones.empty')).toBeVisible();
    await shot('UJ-04.S12', 'PhoneList');
    await own(page, LEO.name).getByTestId('phones.form.save').click();
    await expect(own(page, LEO.name).getByTestId('phones.said')).toHaveText('Gespeichert: Leo steht auf der Liste.');
    await release(page, LEO.name, 'Ruth', '+41 44 000 33 44');

    // Sandra has them without a reload, each to call; nothing else of the family stands there.
    await expect(listed(sandra, LEO.name)).toHaveText(['Mami +41 79 000 11 22', 'Ruth +41 44 000 33 44']);
    await expect(listed(sandra, LEO.name).first()).toHaveAttribute('href', 'tel:+41790001122');
    await expect(sandra.locator('main')).not.toContainText(mirjam.name);
    await expect(sandra.locator('main')).not.toContainText('@');
    await release(sandra, MAEL.name, 'Sandra', '079 000 22 11');
    await expect(sandra.getByTestId('phones.count')).toHaveText('2 Kinder');
    await expect(sandra.getByTestId('phones.pupil.name')).toHaveText([LEO.name, MAEL.name]);
    await sandra.getByTestId('phones.search').fill('wyss');
    await expect(sandra.getByTestId('phones.pupil.name')).toHaveText([MAEL.name]);
    await sandra.getByTestId('phones.search').fill('');
    await shot('UJ-04.S12', 'PhoneList', sandra);

    // The other list of hers has nobody; Leo's loses him with his last number.
    await page.getByTestId('phones.group').nth(1).click();
    await expect(page.getByTestId('phones.empty')).toContainText(EMPTY);
    for (const label of ['Mami', 'Ruth'])
      await own(page, LEO.name)
        .getByRole('button', { name: `${label} zurückziehen` })
        .click();
    await expect(own(page, LEO.name).getByTestId('phones.child.none')).toHaveText('Leo steht nicht auf der Liste.');
    await expect(sandra.getByTestId('phones.pupil.name')).toHaveText([MAEL.name]);
  });

  test('the office enters a number, the team reads every list, and the parents hear of it @UJ-04.S64 @phone', async ({
    page,
    server,
    mail,
    newPage,
    shot,
  }) => {
    await at(server, NOW);
    const admin = await newPage();
    await useSession(admin, 'karin');
    await setUpPlaces(admin, server);
    const sandra = await newPage();
    await signInByLink(sandra, server, mail, SANDRA.email);
    await sandra.goto('/post/phones');
    await release(sandra, MAEL.name, 'Sandra', '079 000 22 11');
    const ben = seed.roster.students.find((s) => s.name === 'Ben Aeschlimann')!;
    const marco = await newPage();
    await signInByLink(marco, server, mail, guardianOf(ben.name).email);
    await marco.goto('/post/phones');
    await release(marco, ben.name, 'Papi', '079 000 33 55');

    await useSession(page, 'andrea');
    await page.goto('/post/phones');
    await page.getByTestId('lists.filter.site').selectOption({ label: SITE });
    await page.getByTestId('lists.filter.level').selectOption({ label: LEVEL });
    await expect(page.getByTestId('phones.section.name')).toHaveText([LEVEL]);
    await page.getByTestId('phones.office.child').selectOption({ label: `${LEO.name} · ${LEO.class}` });
    await type(page, LEO.name, 'Mami', MOBILE);
    await own(page, LEO.name).getByTestId('phones.form.save').click();
    await expect(page.getByTestId('phones.form.notAgreed')).toHaveText(
      'Trage die Nummer nur ein, wenn die Eltern zugestimmt haben.',
    );
    await page.getByTestId('phones.form.agreed').check();
    await shot('UJ-04.S64', 'SchoolPhoneList');
    await own(page, LEO.name).getByTestId('phones.form.save').click();
    await expect(listed(page, LEO.name)).toHaveText(['Mami +41 79 000 11 22']);
    await expect(own(page, LEO.name).getByTestId('phones.own.by')).toContainText(
      `eingetragen vom Sekretariat (${seed.people.andrea.name})`,
    );
    await expect(sandra.getByTestId('phones.pupil.name')).toHaveText([LEO.name, MAEL.name]);

    // The list with the day as a PDF, one row in the trail.
    const file = await download(page, 'phones.pdf');
    expect(file.name).toBe('telefonnummern-zum-abmachen-2026-09-21.pdf');
    const paper = pdfText(file.data);
    for (const part of ['Telefonnummern zum Abmachen', SITE, LEVEL, 'Stand: 21.09.2026', LEO.name, 'Mami'])
      expect(paper).toContain(part);
    expect(paper).not.toContain('Aeschlimann');
    await admin.goto('/audit');
    await expect(admin.getByTestId('audit.change').first()).toHaveText(
      `Telefonnummern zum Abmachen als PDF: ${SITE} · ${LEVEL} · 2 Kinder`,
    );

    // A teacher reads every list by level; his choice is kept.
    const lukas = await newPage();
    await useSession(lukas, 'lukas');
    await lukas.goto('/post/phones');
    await lukas.getByTestId('lists.filter.site').selectOption({ label: 'Alle Standorte' });
    await lukas.getByTestId('lists.filter.level').selectOption({ label: 'Alle Stufen' });
    await expect(lukas.getByTestId('phones.pupil.name')).toHaveText([ben.name, LEO.name, MAEL.name]);
    await expect(lukas.getByTestId('phones.section')).toHaveCount(2);
    await expect(lukas.getByTestId('phones.office')).toHaveCount(0);
    await expect(lukas.locator('[data-kept=" "]')).toHaveCount(1);
    await lukas.reload();
    await expect(lukas.getByTestId('phones.pupil.name')).toHaveCount(3);
    await shot('UJ-04.S64', 'SchoolPhoneList', lukas);

    // Mirjam: a notice, and the three points on whatever page she opens, until she confirms.
    await server.quiesce();
    const parent = await newPage();
    await signInByLink(parent, server, mail, mirjam.email);
    await parent.goto('/');
    await expect(parent.getByTestId('phones.hint.child')).toHaveText(`${LEO.name}: Mami +41 79 000 11 22`);
    await expect(parent.getByTestId('phones.hint')).toContainText('Die Freigabe lässt sich jederzeit zurückziehen.');
    await shot('UJ-04.S64', 'Home', parent);
    expect(await noticeList(parent)).toEqual([
      'Für Leo steht eine neue Telefonnummer auf der Liste zum Abmachen. Du kannst sie jederzeit zurückziehen.',
    ]);
    await parent.getByTestId('phones.hint.ok').click();
    await expect(parent.getByTestId('phones.hint')).toHaveCount(0);
    await parent.goto('/post/phones');
    await own(parent, LEO.name).getByTestId('phones.own.withdraw').click();
    await expect(listed(page, LEO.name)).toHaveCount(0);
  });

  test('nobody else reads a list, and whoever has the information alone makes no entry @UJ-04.E11', async ({
    page,
    server,
    mail,
    newPage,
    shot,
  }) => {
    await at(server, NOW);
    const admin = await newPage();
    await useSession(admin, 'karin');
    await withRpc(admin, server, async (rpc) => {
      await invite(rpc, [await personId(admin, server, PersonKind.PERSON_KIND_STUDENT, NORAH.name)]);
    });
    await signInByLink(page, server, mail, mirjam.email);
    const mine = await call(page, server, service, 'getPhoneList', {});
    const mael = await personId(admin, server, PersonKind.PERSON_KIND_STUDENT, MAEL.name);
    const entry = {
      studentId: mael,
      label: 'Papi',
      number: '+41790002211',
      textVersion: 2,
      per: PhoneListPer.PHONE_LIST_PER_LEVEL,
    };

    // A guardian of another level by the ID of the list; a teacher reads the lists of the school, and is no guardian of one.
    const other = await newPage();
    await signInByLink(other, server, mail, guardianOf('Ben Aeschlimann').email);
    expect(await refusal(call(other, server, service, 'getPhoneList', { listId: mine.listId }))).toBe('7:list');
    expect(await refusal(call(other, server, service, 'exportPhoneListPdf', { listId: mine.listId }))).toBe('7:list');
    expect(await refusal(call(other, server, service, 'savePhoneEntry', { ...entry, idempotencyKey: key() }))).toBe(
      '7:student',
    );
    const { nora, elena, beat, claudia, thomas, marc } = seed.people;
    for (const person of [nora, elena, beat, claudia, thomas, marc]) {
      const who = await newPage();
      if (person === nora) await acceptInvitation(who, server, mail, nora.email);
      else await signIn(who, server, mail, person.email);
      const answers = await withRpc(who, server, async ({ transport }) => {
        const m = service.methods;
        const denied = (method: keyof typeof m, request: object) =>
          refusal(
            firstValueFrom(
              transport.request(
                service,
                m[method] as never,
                m[method].requestType.fromPartial(request as never) as never,
              ),
            ),
          );
        return [
          await denied('getPhoneList', { listId: mine.listId }),
          await denied('getSchoolPhoneList', {}),
          await denied('exportPhoneListPdf', {}),
          await denied('getPhoneEntries', { studentId: mael }),
          await denied('savePhoneEntry', { ...entry, idempotencyKey: key() }),
        ];
      });
      expect(
        answers.filter((a) => a.startsWith('7:')),
        person.name,
      ).toHaveLength(5);
    }
    const lukas = await newPage();
    await useSession(lukas, 'lukas');
    expect(await refusal(call(lukas, server, service, 'getPhoneEntries', { studentId: mael }))).toMatch(/^7:/);
    expect(await refusal(call(lukas, server, service, 'savePhoneEntry', { ...entry, idempotencyKey: key() }))).toMatch(
      /^7:/,
    );

    // Sandra has a number on the list; with the information alone it goes, she reads on and makes no entry.
    const sandra = await newPage();
    await signInByLink(sandra, server, mail, SANDRA.email);
    await sandra.goto('/post/phones');
    await release(sandra, MAEL.name, 'Sandra', '079 000 22 11');
    await page.goto('/post/phones');
    await release(page, LEO.name, 'Mami', MOBILE);
    await expect(page.getByTestId('phones.pupil.name')).toHaveText([LEO.name, MAEL.name]);
    await rights(admin, server, SANDRA.name, MAEL.name, { infoOnly: true });
    await expect(page.getByTestId('phones.pupil.name')).toHaveText([LEO.name]);
    await sandra.reload();
    await expect(listed(sandra, LEO.name)).toHaveText(['Mami +41 79 000 11 22']);
    await expect(sandra.getByTestId('phones.mine')).toHaveCount(0);
    expect(await refusal(call(sandra, server, service, 'savePhoneEntry', { ...entry, idempotencyKey: key() }))).toBe(
      '7:student',
    );
    await shot('UJ-04.E11', 'PhoneList', sandra);
  });

  test('another circle of readers or no list ends every release, and the parents are told @UJ-04.E53', async ({
    page,
    server,
    mail,
    newPage,
    shot,
  }) => {
    await at(server, NOW);
    await signInByLink(page, server, mail, mirjam.email);
    await page.goto('/post/phones');
    await release(page, LEO.name, 'Mami', MOBILE);
    const admin = await newPage();
    await useSession(admin, 'karin');
    await admin.goto('/settings');
    const now = admin.getByTestId('settings.comm.phones.value');
    await expect(now).toHaveText('Ja, für eine Stufe an einem Standort, pro Kind höchstens 3');
    const ends = admin.getByTestId('settings.comm.phones.ends');

    // Another number of entries ends nothing; a list for a class does.
    await admin.getByTestId('settings.comm.edit').click();
    await admin.getByTestId('settings.comm.phones.entries').selectOption('1');
    await expect(ends).toHaveCount(0);
    await admin.getByTestId('settings.comm.save').click();
    await expect(now).toHaveText('Ja, für eine Stufe an einem Standort, pro Kind höchstens 1');
    await expect(own(page, LEO.name).getByTestId('phones.full')).toBeVisible();
    await admin.getByTestId('settings.comm.edit').click();
    await admin.getByTestId('settings.comm.phones.per').selectOption({ label: 'eine Klasse' });
    await expect(ends).toContainText('Mit dieser Änderung enden alle freigegebenen Nummern');
    await shot('UJ-04.E53', 'SettingsSchool', admin);
    await admin.getByTestId('settings.comm.save').click();
    await expect(now).toHaveText('Ja, für eine Klasse, pro Kind höchstens 1');
    await expect(page.getByTestId('phones.empty')).toBeVisible();
    await expect(page.getByTestId('phones.title')).toHaveText(`Telefonnummern zum Abmachen – ${LEO.class}`);
    await own(page, LEO.name).getByTestId('phones.add').click();
    await expect(own(page, LEO.name).getByTestId('phones.form.text')).toContainText(
      `die Eltern der Klasse ${LEO.class}`,
    );
    await own(page, LEO.name).getByTestId('phones.form.cancel').click();
    await release(page, LEO.name, 'Mami', MOBILE);

    // Without a list there is none for the team either.
    await admin.getByTestId('settings.comm.edit').click();
    await admin.locator('label', { has: admin.getByTestId('settings.comm.phones') }).click();
    await admin.getByTestId('settings.comm.save').click();
    await expect(now).toHaveText('Nein');
    await expect(page.getByTestId('phones.off')).toHaveText('Die Schule bietet diese Liste nicht an.');
    await expect(page.getByTestId('phones.mine')).toHaveCount(0);
    await shot('UJ-04.E53', 'PhoneList');
    await server.quiesce();
    expect(
      (await noticeList(page)).filter((t) => t.startsWith('Die Schule hat die Liste zum Abmachen geändert.')),
    ).toHaveLength(2);
  });

  test('what is not a number, a fourth one and a change of somebody else are refused with a way on @UJ-04.E61', async ({
    page,
    server,
    mail,
    newPage,
    newTab,
    shot,
  }) => {
    await at(server, NOW);
    // Reto has custody too and gets his account first.
    const [admin, reto] = [await newPage(), await newPage()];
    await useSession(admin, 'karin');
    const id = await personId(admin, server, PersonKind.PERSON_KIND_GUARDIAN, RETO.name);
    await withRpc(admin, server, (rpc) => invite(rpc, [id]));
    await acceptInvitation(reto, server, mail, RETO.email);
    await signInByLink(page, server, mail, SANDRA.email);
    await page.goto('/post/phones');
    const mael = own(page, MAEL.name);
    const problem = mael.getByTestId('phones.problem');
    await type(page, MAEL.name, 'Sandra', 'morgen');
    await mael.getByTestId('phones.form.save').click();
    await expect(problem).toHaveText('Bitte eine Telefonnummer eingeben, zum Beispiel 079 000 00 00.');
    await expect(mael.getByTestId('phones.form.label')).toHaveValue('Sandra');
    await mael.getByTestId('phones.form.number').fill('079 000 22 11');
    await mael.getByTestId('phones.form.save').click();
    await expect(mael.getByTestId('phones.own.label')).toHaveText(['Sandra']);
    await type(page, MAEL.name, 'Mami', '0041 79 000 22 11');
    await mael.getByTestId('phones.form.save').click();
    await expect(problem).toHaveText('Diese Nummer steht für dieses Kind schon da.');
    await shot('UJ-04.E61', 'PhoneList');
    await mael.getByTestId('phones.form.cancel').click();

    // Reto changes her entry while she has it open, and hears what she does.
    await mael.getByTestId('phones.own.change').click();
    await mael.getByTestId('phones.form.label').fill('Sandra Natel');
    await reto.goto('/post/phones');
    await own(reto, MAEL.name).getByTestId('phones.own.change').click();
    await own(reto, MAEL.name).getByTestId('phones.form.label').fill('Mami');
    await own(reto, MAEL.name).getByTestId('phones.form.save').click();
    await expect(mael.getByTestId('phones.own.label')).toHaveText(['Mami']);
    await mael.getByTestId('phones.form.save').click();
    await expect(problem).toHaveText('Das hat sich inzwischen geändert. Bitte prüfe es und speichere nochmals.');
    await expect(mael.getByTestId('phones.form.label')).toHaveValue('Sandra Natel');
    await mael.getByTestId('phones.form.save').click();
    await expect(mael.getByTestId('phones.own.label')).toHaveText(['Sandra Natel']);

    // Three numbers are the most: two tabs that enter the third at once end with one.
    await release(page, MAEL.name, 'Reto', '079 000 43 41');
    const second = await newTab();
    await second.goto('/post/phones');
    await type(second, MAEL.name, 'Grossmutter', '033 000 43 50');
    await release(page, MAEL.name, 'Grossvater', '033 000 43 51');
    await expect(mael.getByTestId('phones.full')).toHaveText(
      'Mehr Nummern sind nicht möglich: Die Schule erlaubt 3 pro Kind.',
    );
    await own(second, MAEL.name).getByTestId('phones.form.save').click();
    await expect(own(second, MAEL.name).getByTestId('phones.problem')).toHaveText(
      'Mehr als 3 Nummern pro Kind sind nicht möglich.',
    );
    await server.quiesce();
    expect(await noticeList(reto)).toHaveLength(4);
  });
});
