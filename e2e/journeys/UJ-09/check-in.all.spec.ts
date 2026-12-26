import { expect, test } from '../../fixtures';
import { plannedAtLernwil } from '../../fixtures/alarm';
import { reportAbsent, withdrawOne } from '../../fixtures/absences';
import { withRpc } from '../../fixtures/catalog';
import { phones } from '../../fixtures/comm';
import { DIABETES, writeImportant } from '../../fixtures/emergency-list';
import { childId } from '../../fixtures/half-days';
import { PETRA } from '../../fixtures/lists';
import { signIn, signInByLink, useSession } from '../../fixtures/login';
import { level, mondayAt, noticesOf, openLevel, row, setRules, visitNotices } from '../../fixtures/roll-call';
import { seed } from '../../fixtures/seed';

// UJ-09.S98, S99: the check-in where every child is ticked, and the window on a name (#521 with 7A.1; REQ-CUST-SAFE-001, -002, boards RollCall, Dashboard).
// They need the features safety and absences, or safety and health. The day is Monday 2027-01-11; Petra Lang works at Lernwil in the upper school, Claudia
// Schmid of the care for the whole site.

const LEVEL = 'Orientierungsschule';
const MONDAY = { year: 2027, month: 1, day: 11 };

test.describe('UJ-09 the check-in of a team', () => {
  test('Petra and Claudia tick the upper school together; Tim is missing, and the team decides when his parents hear of it @UJ-09.S98 @phone', async ({
    page: petra,
    server,
    mail,
    newPage,
    shot,
  }) => {
    const [claudia, karin, family, erika] = [await newPage(), await newPage(), await newPage(), await newPage()];
    await useSession(karin, 'karin');
    await plannedAtLernwil(karin, server);
    await setRules(karin, server, { ticking: true, parentsWait: true });
    await signInByLink(erika, server, mail, 'erika.stucki@example.ch');
    await reportAbsent(erika, server, { firstName: 'Noah', first: MONDAY });
    await signInByLink(family, server, mail, 'ursula.aebi@example.ch');
    await server.clock.set(mondayAt('08:10'));
    await signIn(petra, server, mail, PETRA.email);
    await signIn(claudia, server, mail, seed.people.claudia.email);

    // Her own level at her own site is open, the others are folded; Noah has an *e* in place of the box.
    await petra.goto('/attendance');
    await expect(petra.getByRole('heading', { level: 1 })).toContainText('Lernwil');
    const list = level(petra, LEVEL);
    await expect(list).toHaveAttribute('open', '');
    await expect(level(petra, 'Primarschule')).not.toHaveAttribute('open');
    await expect(list.locator('li').filter({ hasText: 'Noah S.' }).getByTestId('roll.excused')).toHaveText('e');
    await expect(list.getByTestId('roll.status')).toHaveText(/0 von \d+ da/);
    await claudia.goto('/attendance');
    await openLevel(claudia, LEVEL);

    // Both tick at once, and each sees whom the other has ticked.
    await row(petra, 'Lara W.').getByTestId('roll.tick').click();
    await row(claudia, 'Elin B.').getByTestId('roll.tick').click();
    for (const p of [petra, claudia]) {
      await expect(row(p, 'Lara W.').getByTestId('roll.meta')).toHaveText('Petra Lang, 08:10');
      await expect(row(p, 'Elin B.').getByTestId('roll.meta')).toHaveText('Claudia Schmid, 08:10');
      await expect(level(p, LEVEL).getByTestId('roll.status')).toHaveText(/2 von \d+ da/);
    }
    await shot('UJ-09.S98', 'RollCall', petra);
    // She goes down the list: everybody but Tim.
    const open = list.locator('[role="checkbox"][aria-checked="false"]:not([aria-label="Tim A. ist da"])');
    for (let left = await open.count(); left > 0; left--) {
      await open.first().click();
      await expect(open).toHaveCount(left - 1);
    }
    await list.getByTestId('roll.finish').click();
    await expect(list.getByTestId('roll.ask.names')).toHaveText('Tim A.');
    await expect(list.getByTestId('roll.ask.told')).toContainText('Die Eltern erfahren es erst, wenn jemand');
    await list.getByTestId('roll.ask.yes').click();

    // The team and the school admin have it in red; his mother knows nothing yet.
    await expect(row(petra, 'Tim A.').getByTestId('roll.parentsWait')).toHaveText('Die Eltern wissen es noch nicht.');
    for (const p of [petra, claudia, karin]) {
      await expect(p.getByTestId('missing.card.title')).toHaveText(
        'Tim Aebi, OS 7/8, fehlt: Die Eltern wissen es noch nicht',
      );
      await expect(p.getByTestId('missing.tell')).toBeVisible();
    }
    await shot('UJ-09.S98', 'Dashboard', karin);
    await expect(family.getByTestId('missing.card')).toHaveCount(0);
    // Nobody decides: they are reminded.
    await server.clock.set(mondayAt('08:16'));
    await server.quiesce();
    await claudia.goto('/notifications');
    await expect(claudia.getByTestId('shell.main')).toContainText(
      'Tim Aebi fehlt seit 08:10, und die Eltern wissen es noch nicht. Bitte entscheide jetzt.',
    );
    await petra.getByTestId('missing.tell').click();
    await family.goto('/');
    await expect(family.getByTestId('missing.card')).toContainText('Tim fehlt. Ist Tim bei dir?');
    await expect(claudia.getByTestId('missing.card.title')).toHaveText('Tim Aebi, OS 7/8, fehlt');

    // Noah comes after all, and his mother takes the absence back: on the finished list nobody has ticked him, so the team hears of it at once.
    const waited = 'Jemand sollte jetzt da sein und ist noch nicht abgehakt.';
    expect(await noticesOf(petra, server)).not.toContain(waited);
    await visitNotices(erika);
    await withdrawOne(erika, server);
    expect(await noticesOf(petra, server)).toContain(waited);
    // He is not there, though: Petra says so beside his name, and the team has his case.
    await petra.goto('/attendance');
    await openLevel(petra, LEVEL);
    const noah = level(petra, LEVEL).locator('li').filter({ hasText: 'Noah S.' });
    await noah.getByTestId('roll.lacks').click();
    await expect(noah.getByTestId('roll.lacks.ask')).toContainText('Die Eltern erfahren es erst, wenn jemand');
    await shot('UJ-09.S98', 'RollCall', petra);
    await noah.getByTestId('roll.lacks.yes').click();
    await expect(noah.getByTestId('roll.missing')).toHaveText('fehlt');
    await expect(noah.getByTestId('roll.case')).toBeVisible();
    await expect(claudia.getByTestId('missing.group.case').filter({ hasText: 'Noah Stucki' })).toBeVisible();
  });

  test('a tap on the name shows whom to call, who may fetch Noah and what to know about him, only to whoever may read it @UJ-09.S99 @phone', async ({
    page: petra,
    server,
    mail,
    newPage,
    shot,
  }) => {
    const [claudia, karin] = [await newPage(), await newPage()];
    await useSession(karin, 'karin');
    await plannedAtLernwil(karin, server);
    await phones(karin, server, 'Erika Stucki', { mobile: '079 000 11 22' });
    await withRpc(karin, server, async (rpc) => writeImportant(rpc, await childId(rpc, 'Noah Stucki'), DIABETES));
    await signIn(petra, server, mail, PETRA.email);
    await signIn(claudia, server, mail, seed.people.claudia.email);
    await petra.goto('/attendance');
    await row(petra, 'Noah S.').getByTestId('roll.name').click();
    const window = petra.getByTestId('roll.child');
    await expect(window.getByTestId('roll.child.name')).toHaveText('Noah Stucki');
    const erika = window.getByTestId('roll.child.person').filter({ hasText: 'Erika Stucki' });
    await expect(erika).toContainText('+41 79 000 11 22');
    await expect(erika.getByTestId('roll.child.fetch')).toHaveText('darf abholen');
    await expect(window).not.toContainText('Diabetes');
    await window.getByTestId('roll.child.info.open').click();
    await expect(window.getByTestId('roll.child.info')).toHaveText(DIABETES);
    await shot('UJ-09.S99', 'RollCall', petra);
    await window.getByTestId('roll.child.page').click();
    await expect(petra).toHaveURL(/\/student\//);
    await expect(petra.getByRole('heading', { level: 1 })).toContainText('Noah Stucki');

    // The care sees whom to call and who may fetch him, and not what only his coach and the office read.
    await claudia.goto('/attendance');
    await openLevel(claudia, LEVEL);
    await row(claudia, 'Noah S.').getByTestId('roll.name').click();
    await expect(claudia.getByTestId('roll.child.person').filter({ hasText: 'Erika Stucki' })).toContainText(
      '+41 79 000 11 22',
    );
    await expect(claudia.getByTestId('roll.child.info.open')).toHaveCount(0);
    await claudia.keyboard.press('Escape');
    await expect(claudia.getByTestId('roll.child')).toHaveCount(0);
  });
});
