import type { Page } from '@playwright/test';
import { firstValueFrom } from 'rxjs';
import { CatalogServiceDefinition } from '../../../frontend/src/gen/schulkern/epochs/v1/catalog';
import { expect, test } from '../../fixtures';
import { withRpc } from '../../fixtures/catalog';
import { openCoachee } from '../../fixtures/coaching-appointments';
import { onTheDay, signedIn } from '../../fixtures/evaluation';
import { signInByLink, storedFactor, useSession } from '../../fixtures/login';
import { EPOCH3_DAY, bandsWorld, planOf, setTarget } from '../../fixtures/level-bands';
import { createNextYear, importRoster } from '../../fixtures/next-school-year';
import { seed } from '../../fixtures/seed';
import { noticeList } from '../../fixtures/unlock';
import { epochIdOf } from '../../fixtures/warnings';
import { YARA, noticeCount, yaraWorld } from '../../fixtures/weekplans';

// UJ-16.S89, S90, E83 (slice 2F.31, wish #475, feature epochs, board CoachPlans; REQ-CUST-ACAD-048): the target a coach sets holds from
// that epoch to the end of the school year, an epoch that is over keeps its own, and in the new school year he is reminded.

const catalog = CatalogServiceDefinition;
const MAEL = 'Mael Wyss';

const day = (iso: string) => {
  const [year, month, d] = iso.split('-').map(Number);
  return { year: year!, month: month!, day: d! };
};

/** *Eigene Vorgabe* of the plan on the page. */
async function own(lukas: Page, from: string, to: string): Promise<void> {
  await lukas.getByTestId('coach.band.own').click();
  await lukas.getByTestId('coach.own.from').fill(from);
  await lukas.getByTestId('coach.own.to').fill(to);
  await lukas.getByTestId('coach.own.save').click();
}

test.describe('UJ-16 a target from an epoch on', () => {
  test('12–14 from Epoch 3 on: Epoch 2 keeps 16–18, a later plan has it too, and the parents get one notice @UJ-16.S89 @phone', async ({
    page,
    newPage,
    server,
    mail,
    shot,
  }) => {
    await onTheDay(server, EPOCH3_DAY);
    await useSession(page, 'karin');
    const w = await withRpc(page, server, async (admin) => {
      const made = await bandsWorld(admin, { plans: false, mittel: false, mael: true });
      expect(await setTarget(admin, made.mael, made.epoch2, { band: 1 })).toBeUndefined();
      return made;
    });
    const epoch4 = await epochIdOf(page, server, 4);
    const sandra = await newPage();
    await signInByLink(sandra, server, mail, 'sandra@example.ch');
    const before = (await noticeList(sandra)).length;
    const lukas = await newPage();
    await useSession(lukas, 'lukas');
    await openCoachee(lukas, MAEL, 3);
    await expect(lukas.getByTestId('coach.band.note')).toHaveText(
      'Ein neues Ziel gilt ab Epoche 3 für den Rest des Schuljahres; Mael und die Eltern werden informiert.',
    );
    await own(lukas, '12', '14');
    await expect(lukas.getByTestId('coach.hint.text')).toContainText('12–14 (eigene Vorgabe)');
    await shot('UJ-16.S89', 'CoachPlans', lukas);
    await openCoachee(lukas, MAEL, 2);
    await expect(lukas.getByTestId('coach.band').first()).toHaveAttribute('aria-pressed', 'true');
    // Epoch 4 has no plan yet; it begins with the target.
    await openCoachee(lukas, MAEL, 4);
    await withRpc(lukas, server, async (rpc) => {
      expect(await planOf(rpc, w.mael, w.epoch2)).toMatchObject({ target: '160-180', individual: false });
      expect(await planOf(rpc, w.mael, w.epoch3)).toMatchObject({ target: '120-140', individual: true });
      expect(await planOf(rpc, w.mael, epoch4)).toMatchObject({ target: '120-140', individual: true });
    });
    await server.quiesce();
    const told = await noticeList(sandra);
    expect(told).toHaveLength(before + 1);
    expect(told[0]).toBe('Ziel von Mael ab Epoche 3: 16–18 → 12–14 WS (eigene Vorgabe).');
    await shot('UJ-16.S89', 'Notifications', sandra);
  });

  test('in 2027/28 Mael has a band again, the coach reads last year’s 12–14 and takes it over with one click @UJ-16.S90 @phone', async ({
    page,
    newPage,
    server,
    mail,
    shot,
  }) => {
    await onTheDay(server, EPOCH3_DAY);
    await useSession(page, 'karin');
    const w = await withRpc(page, server, async (admin) => {
      const made = await bandsWorld(admin, { plans: false, mittel: false, mael: true });
      expect(await setTarget(admin, made.mael, made.epoch3, { from: 120, to: 140 })).toBeUndefined();
      return made;
    });
    await createNextYear(page, server);
    const next = await withRpc(page, server, async (admin) => {
      const list = (yearId: string) =>
        firstValueFrom(admin.transport.request(catalog, catalog.methods.listEpochs, { yearId }));
      const yearId = (await list('')).years.find((y) => y.next)!.id;
      await firstValueFrom(
        admin.transport.request(catalog, catalog.methods.saveEpoch, {
          idempotencyKey: crypto.randomUUID(),
          id: '',
          yearId,
          overrideReason: '',
          message: '',
          dates: {
            firstDay: day('2027-08-16'),
            lastDay: day('2027-10-08'),
            enrolmentFirstDay: day('2027-07-05'),
            enrolmentLastDay: day('2027-08-27'),
            enrolmentClosesAt: '18:00',
            closingFirstDay: day('2027-10-04'),
            closingLastDay: day('2027-10-08'),
          },
        }),
      );
      return (await list(yearId)).epochs[0]!.id;
    });
    await onTheDay(server, '2027-08-23T09:00:00+02:00');
    for (const who of ['karin', 'lukas'] as const) storedFactor(server, who, seed.people[who].email);
    const office = await signedIn(newPage, server, mail, seed.people.karin.email);
    await importRoster(office);
    await server.quiesce();
    const lukas = await signedIn(newPage, server, mail, seed.people.lukas.email);
    await openCoachee(lukas, MAEL);
    await expect(lukas.getByTestId('coach.band').first()).toHaveAttribute('aria-pressed', 'true');
    await expect(lukas.getByTestId('coach.band.last')).toContainText(
      'Im letzten Schuljahr hatte Mael eine eigene Vorgabe (12–14 WS).',
    );
    await shot('UJ-16.S90', 'CoachPlans', lukas);
    await lukas.getByTestId('coach.band.last.take').click();
    await expect(lukas.getByTestId('coach.band.own')).toHaveAttribute('aria-pressed', 'true');
    await expect(lukas.getByTestId('coach.band.last')).toHaveCount(0);
    await withRpc(lukas, server, async (rpc) => {
      expect(await planOf(rpc, w.mael, next)).toMatchObject({ target: '120-140', individual: true });
    });
    await shot('UJ-16.S90', 'CoachPlans', lukas);
  });

  test('Epoch 1 is over: no choice of a target, and the raw call is refused @UJ-16.E83', async ({
    server,
    mail,
    newPage,
    shot,
  }) => {
    const { lukas, yaraId, epoch1 } = await yaraWorld(server, mail, newPage);
    await openCoachee(lukas, YARA.name, 1);
    await expect(lukas.getByTestId('coach.band.over')).toHaveText('Diese Epoche ist vorbei und behält ihr Ziel.');
    const band = await lukas.getByTestId('coach.detail.band').textContent();
    await expect(lukas.getByTestId('coach.bands')).toHaveCount(0);
    await shot('UJ-16.E83', 'CoachPlans', lukas);
    const told = await noticeCount(lukas, server);
    const refused = await withRpc(lukas, server, (rpc) => setTarget(rpc, yaraId, epoch1, { from: 120, to: 140 }));
    expect(refused).toBe('9:epoch_over');
    await server.quiesce();
    expect(await noticeCount(lukas, server)).toBe(told);
    await openCoachee(lukas, YARA.name, 1);
    await expect(lukas.getByTestId('coach.detail.band')).toHaveText(band!);
  });
});
