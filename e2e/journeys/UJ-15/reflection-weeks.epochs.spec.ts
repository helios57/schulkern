import { expect, test } from '../../fixtures';
import { coachWorld } from '../../fixtures/coach';
import { noticeTexts } from '../../fixtures/decide';
import { signIn } from '../../fixtures/login';
import { seed } from '../../fixtures/seed';
import { epochIdOf } from '../../fixtures/warnings';

// UJ-15.S32 (slice 2F.4, feature epochs, boards SelfReflection and CoachPlans; REQ-CUST-ACAD-024): Nora answers the three questions of
// a school week, an earlier empty week is filled in later, then the three questions of the epoch; her coach sees the entries read-only
// and live in her plan under *Coachees* with "1 von 8 Wochen"; her mother reads them read-only; nobody gets a notice; after the epoch
// both entries are read-only for her.

const WEEK = '2026-11-09';
const EARLIER = '2026-10-26';

test.describe('UJ-15 the weekly and epoch reflection', () => {
  test('Nora answers a week and the epoch, Lukas sees "1 von 8 Wochen" live, Mirjam reads, nobody is told, and after the epoch it is read-only @UJ-15.S32 @phone', async ({
    server,
    mail,
    newPage,
    shot,
  }) => {
    const w = await coachWorld(server, mail, newPage, { mirjam: true });
    // The clock jumps by weeks: a person signs in again after each jump.
    const back = async (email: string) => {
      const page = await newPage();
      await signIn(page, server, mail, email);
      return page;
    };
    const noticesBefore = await noticeTexts(w.lukas);

    // Friday 2026-11-13: Lukas has Nora's plan open before she types.
    await server.clock.set('2026-11-13T09:00:00+01:00');
    await server.quiesce();
    await w.lukas.goto(`/coachees?student=${w.studentIds.nora}&epoch=${await epochIdOf(w.office, server, 2)}`);
    await expect(w.lukas.getByTestId('coach.notes.weeks')).toHaveText('0 von 8 Wochen');

    let nora = await back(seed.people.nora.email);

    // *Selbstreflexion* opens on the week that holds today: the eight weeks are listed, each *leer*.
    await nora.goto('/plan/reflections');
    await expect(nora.getByTestId('nt.title')).toHaveText('Selbstreflexion');
    await expect(nora.getByTestId('nt.week')).toHaveCount(8);
    await expect(nora.getByTestId('nt.week.state')).toHaveText(Array(8).fill('leer'));
    await expect(nora.getByTestId('nt.week.card')).toContainText('09.–13.11.');
    await expect(nora.getByTestId('nt.status')).toHaveText('Jede Änderung wird sofort gespeichert.');

    // Every answer is saved as she types.
    await nora.getByTestId('nt.answer.1').fill('Das Gehäuse gebaut.');
    await expect(nora.getByTestId('nt.status')).toHaveText('Gespeichert.');
    await nora.getByTestId('nt.answer.2').fill('Das Löten.');
    await nora.getByTestId('nt.answer.3').fill('Die Messwerte aufschreiben.');
    await expect(nora.getByTestId('nt.status')).toHaveText('Gespeichert.');
    await expect(nora.locator(`[data-e2e="nt.week"][data-week="${WEEK}"] [data-e2e="nt.week.state"]`)).toHaveText(
      'ausgefüllt',
    );
    await shot('UJ-15.S32', 'SelfReflection', nora);

    // Lukas sees it live, without a reload, read-only, in her plan: "1 von 8 Wochen".
    await expect(w.lukas.getByTestId('coach.notes.weeks')).toHaveText('1 von 8 Wochen');
    await w.lukas.getByTestId('coach.notes.details').locator('summary').click();
    await expect(w.lukas.getByTestId('coach.notes.week')).toContainText('Das Gehäuse gebaut.');
    await expect(w.lukas.getByTestId('coach.detail.notes').locator('textarea, input')).toHaveCount(0);
    await shot('UJ-15.S32', 'CoachPlans', w.lukas);

    // An earlier empty week can still be filled in.
    await nora.locator(`[data-e2e="nt.week"][data-week="${EARLIER}"]`).click();
    await expect(nora.getByTestId('nt.week.card')).toContainText('26.–30.10.');
    await nora.getByTestId('nt.answer.1').fill('Die Planung gemacht.');
    await expect(nora.getByTestId('nt.status')).toHaveText('Gespeichert.');
    await expect(w.lukas.getByTestId('coach.notes.weeks')).toHaveText('2 von 8 Wochen');

    // Friday 2026-12-18, the last day of the epoch: the three questions of the epoch.
    await server.clock.set('2026-12-18T09:00:00+01:00');
    await server.quiesce();
    nora = await back(seed.people.nora.email);
    await nora.goto('/plan/reflections');
    await nora.getByTestId('nt.tab.epoch').click();
    await nora.getByTestId('nt.epoch.answer.1').fill('Die Zusammenarbeit.');
    await nora.getByTestId('nt.epoch.answer.2').fill('Mittel.');
    await nora.getByTestId('nt.epoch.answer.3').fill('Früher anfangen.');
    await expect(nora.getByTestId('nt.status')).toHaveText('Gespeichert.');
    await shot('UJ-15.S32', 'SelfReflection', nora);
    await expect(w.lukas.getByTestId('coach.notes.epoch')).toHaveText('ausgefüllt');

    // Her mother reads the entries read-only.
    const mirjam = await back(seed.people.mirjam.email);
    await mirjam.goto(`/plan/reflections?student=${w.studentIds.nora}`);
    await expect(mirjam.getByTestId('nt.status')).toHaveText('Nur lesen.');
    await expect(mirjam.locator('textarea')).toHaveCount(0);
    await mirjam.getByTestId('nt.tab.epoch').click();
    await expect(mirjam.getByTestId('nt.epoch.answer.1')).toHaveText('Die Zusammenarbeit.');
    await shot('UJ-15.S32', 'SelfReflection', mirjam);

    // Monday 2027-01-04: Epoch 3 runs; Epoch 2 shows both entries and they are read-only for her.
    await server.clock.set('2027-01-04T09:00:00+01:00');
    await server.quiesce();
    nora = await back(seed.people.nora.email);
    await nora.goto('/plan/reflections');
    await nora.getByTestId('nt.epoch.2').click();
    await expect(nora.getByTestId('nt.chip')).toHaveText('Die Epoche ist zu Ende');
    await expect(nora.getByTestId('nt.status')).toHaveText('Die Epoche ist zu Ende: nur lesen.');
    await expect(nora.locator('textarea')).toHaveCount(0);
    await nora.getByTestId('nt.tab.epoch').click();
    await expect(nora.getByTestId('nt.epoch.answer.2')).toHaveText('Mittel.');
    await nora.getByTestId('nt.tab.weeks').click();
    await nora.locator(`[data-e2e="nt.week"][data-week="${WEEK}"]`).click();
    await expect(nora.getByTestId('nt.answer.1')).toHaveText('Das Gehäuse gebaut.');
    await shot('UJ-15.S32', 'SelfReflection', nora);

    // Nobody got a notice: Lukas's list is what it was.
    expect(await noticeTexts(w.lukas)).toEqual(noticesBefore);
  });
});
