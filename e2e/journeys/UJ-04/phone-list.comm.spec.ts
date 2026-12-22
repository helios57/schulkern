import { CLASS, LEO, MAEL, SANDRA, at, call, key, personId, phones, refusal, rights } from '../../fixtures/comm';
import { expect, test } from '../../fixtures';
import { signInByLink, useSession } from '../../fixtures/login';
import { seed } from '../../fixtures/seed';
import { PhoneListServiceDefinition } from '../../../frontend/src/gen/schulkern/comm/v1/phone_list';
import { PersonKind, PhoneKind } from '../../../frontend/src/gen/schulkern/core/v1/people';

// UJ-04.S12, E11 and E53 (slice 8A.10): the phone list of a class holds the numbers whose owners agreed, for the guardians of the class alone.
// Boards Account, PhoneList and SettingsSchool.

const { mirjam } = seed.people;
const NORAH = seed.roster.students.find((s) => s.lastName === LEO.lastName && s.name !== LEO.name)!;
const MOBILE = '079 000 11 22';

test.describe('UJ-04 class phone list', () => {
  test('a guardian shares her number with the class and withdraws it @UJ-04.S12 @phone', async ({
    page,
    server,
    mail,
    newPage,
    shot,
  }) => {
    await at(server, '2026-09-21T10:12:00+02:00');
    const office = await newPage();
    await useSession(office, 'andrea');
    await phones(office, server, mirjam.name, { mobile: MOBILE, home: '044 000 33 44' });
    await phones(office, server, SANDRA.name, { mobile: '079 000 22 11' });
    const sandra = await newPage();
    await signInByLink(sandra, server, mail, SANDRA.email);
    await sandra.goto('/post');
    await sandra.getByTestId('comm.tab.phones').click();
    await expect(sandra.getByTestId('phones.empty')).toContainText('Noch niemand teilt eine Nummer.');

    // In her account Mirjam chooses the number, reads what the list shows, and agrees for Leo's class alone.
    await signInByLink(page, server, mail, mirjam.email);
    await page.goto('/account');
    const child = (name: string) => page.getByTestId('account.phones.child').filter({ hasText: name });
    const share = child(LEO.name);
    await expect(share.getByRole('checkbox')).not.toBeChecked();
    const which = page.getByTestId('account.phones.which');
    await expect(which.locator('option')).toHaveText(['Handy +41 79 000 11 22', 'Privat +41 44 000 33 44']);
    await which.selectOption({ label: 'Privat +41 44 000 33 44' });
    await which.selectOption({ label: 'Handy +41 79 000 11 22' });
    await expect(page.getByTestId('account.phones.text')).toContainText('dein Name, der ganze Name deines Kindes');
    await share.click();
    await expect(share.getByRole('checkbox')).toBeChecked();
    await expect(share.getByTestId('account.phones.state')).toHaveText('Auf der Liste mit +41 79 000 11 22');
    await expect(child(NORAH.name).getByRole('checkbox')).not.toBeChecked();
    await expect(page.getByTestId('account.phones.said')).toHaveText(
      `Gespeichert: Deine Nummer steht auf der Liste der Klasse von ${LEO.firstName}.`,
    );
    await shot('UJ-04.S12', 'Account');
    const entry = sandra.getByTestId('phones.entry');
    await expect(entry).toHaveCount(1);
    await expect(entry).toContainText(mirjam.name);
    await expect(entry).toContainText(LEO.name);
    await expect(entry.getByTestId('phones.call')).toHaveText('+41 79 000 11 22');
    await expect(entry.getByTestId('phones.call')).toHaveAttribute('href', 'tel:+41790001122');

    // The list of Leo's class: Mirjam, and nothing of Sandra; no address, no email.
    await page.goto('/post/phones');
    await page.getByTestId('phones.class').filter({ hasText: CLASS }).click();
    await expect(page.getByTestId('phones.entry')).toHaveText(new RegExp(`${mirjam.name} \\(du\\)`));
    await expect(page.getByTestId('phones.own')).toContainText('Du bist auf der Liste');
    await expect(page.getByTestId('phones.title')).toBeVisible();
    await expect(page.locator('main')).not.toContainText(SANDRA.name);
    await expect(page.locator('main')).not.toContainText('@');
    await shot('UJ-04.S12', 'PhoneList');

    // She withdraws it: her row goes from the open list at once.
    await page.goto('/account');
    await share.click();
    await expect(page.getByTestId('account.phones.said')).toHaveText(
      `Deine Nummer steht nicht mehr auf der Liste der Klasse von ${LEO.firstName}.`,
    );
    await expect(entry).toHaveCount(0);
    await expect(sandra.getByTestId('phones.empty')).toBeVisible();
  });

  test('nobody else reads the list of a class @UJ-04.E11', async ({ page, server, mail, newPage, shot }) => {
    await at(server, '2026-09-21T10:12:00+02:00');
    const office = await newPage();
    await useSession(office, 'andrea');
    await phones(office, server, SANDRA.name, { mobile: '079 000 22 11' });
    const admin = await newPage();
    await useSession(admin, 'karin');
    const service = PhoneListServiceDefinition;
    await signInByLink(page, server, mail, mirjam.email);
    const mine = await call(page, server, service, 'getPhoneList', {});
    const classId = mine.classes.find((c) => c.class!.name === CLASS)!.class!.id;
    expect(mine.offered).toBe(true);

    const teacher = await newPage();
    await useSession(teacher, 'lukas');
    expect(await refusal(call(teacher, server, service, 'getPhoneList', { classId }))).toMatch(/^7:/);
    expect(await refusal(call(admin, server, service, 'getPhoneList', { classId }))).toMatch(/^7:/);

    // A guardian of the class reads it until she has the information alone; one of another class never does.
    const sandra = await newPage();
    await signInByLink(sandra, server, mail, SANDRA.email);
    expect((await call(sandra, server, service, 'getPhoneList', { classId })).offered).toBe(true);
    const other = mine.classes.find((c) => c.class!.name !== CLASS)!.class!.id;
    expect(await refusal(call(sandra, server, service, 'getPhoneList', { classId: other }))).toBe('7:class');
    const studentId = await personId(admin, server, PersonKind.PERSON_KIND_STUDENT, MAEL.name);
    const request = {
      idempotencyKey: key(),
      studentId,
      kind: PhoneKind.PHONE_KIND_MOBILE,
      number: '+41790002211',
      textVersion: 1,
    };
    await call(sandra, server, service, 'setPhoneShare', request);
    await page.goto('/post/phones');
    await page.getByTestId('phones.class').filter({ hasText: CLASS }).click();
    await expect(page.getByTestId('phones.entry')).toContainText(SANDRA.name);
    await rights(admin, server, SANDRA.name, MAEL.name, { infoOnly: true });
    // Her row leaves the open list of the others at once.
    await expect(page.getByTestId('phones.empty')).toBeVisible();
    expect(await refusal(call(sandra, server, service, 'getPhoneList', { classId }))).toBe('7:class');
    const again = { ...request, idempotencyKey: key() };
    expect(await refusal(call(sandra, server, service, 'setPhoneShare', again))).toBe('7:phone_list');
    // The page itself, opened by its address, says so and shows no class, name or number.
    await sandra.goto('/post/phones');
    await expect(sandra.getByTestId('phones.nobody')).toContainText('Für dich gibt es keine Telefonliste.');
    await expect(sandra.getByTestId('phones.class')).toHaveCount(0);
    await expect(sandra.getByTestId('phones.entry')).toHaveCount(0);
    await expect(sandra.getByTestId('comm.tab.phones')).toHaveCount(0);
    await shot('UJ-04.E11', 'PhoneList', sandra);
  });

  test('a consent ends for good with the number and with the lists of the school @UJ-04.E53', async ({
    page,
    server,
    mail,
    newPage,
    newTab,
    shot,
  }) => {
    await at(server, '2026-09-21T10:12:00+02:00');
    const office = await newPage();
    await useSession(office, 'andrea');
    await phones(office, server, mirjam.name, { mobile: MOBILE });
    await signInByLink(page, server, mail, mirjam.email);
    await page.goto('/account');
    await expect(page.getByTestId('account.phones.number')).toHaveText('Deine Nummer: Handy +41 79 000 11 22');
    const share = page.getByTestId('account.phones.child').filter({ hasText: LEO.name });
    const state = share.getByTestId('account.phones.state');
    await share.click();
    await expect(state).toHaveText('Auf der Liste mit +41 79 000 11 22');
    const list = await newTab();
    await list.goto('/post/phones');
    await list.getByTestId('phones.class').filter({ hasText: CLASS }).click();
    await expect(list.getByTestId('phones.entry')).toHaveCount(1);

    // The office enters another number: nobody sees one of hers until she agrees to it.
    await phones(office, server, mirjam.name, { mobile: '079 000 99 88' });
    await expect(state).toHaveText('Nicht auf der Liste');
    await expect(page.getByTestId('account.phones.number')).toHaveText('Deine Nummer: Handy +41 79 000 99 88');
    await expect(list.getByTestId('phones.empty')).toBeVisible();
    await share.click();
    await expect(list.getByTestId('phones.call')).toHaveText('+41 79 000 99 88');

    // The school stops its lists and starts them again.
    const admin = await newPage();
    await useSession(admin, 'karin');
    await admin.goto('/settings');
    const offer = async (now: string) => {
      await admin.getByTestId('settings.comm.edit').click();
      await admin.locator('label', { has: admin.getByTestId('settings.comm.phones') }).click();
      await admin.getByTestId('settings.comm.save').click();
      await expect(admin.getByTestId('settings.comm.phones.value')).toHaveText(now);
    };
    await offer('Nein');
    await shot('UJ-04.E53', 'SettingsSchool', admin);
    await expect(list.getByTestId('phones.off')).toHaveText('Die Schule bietet keine Telefonliste an.');
    await expect(page.getByTestId('account.phones')).toHaveCount(0);
    await shot('UJ-04.E53', 'PhoneList', list);
    await offer('Ja');
    await expect(state).toHaveText('Nicht auf der Liste');
    await expect(list.getByTestId('phones.empty')).toBeVisible();

    // Sandra has no number.
    const sandra = await newPage();
    await signInByLink(sandra, server, mail, SANDRA.email);
    await sandra.goto('/account');
    await expect(sandra.getByTestId('account.phones.none')).toHaveText(
      'Die Schule hat noch keine Telefonnummer von dir. Das Sekretariat trägt sie ein.',
    );
    await expect(sandra.getByTestId('account.phones.share')).toHaveCount(0);
    await shot('UJ-04.E53', 'Account', sandra);
  });
});
