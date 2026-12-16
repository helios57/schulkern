import { firstValueFrom } from 'rxjs';
import { PlanServiceDefinition } from '../../../frontend/src/gen/schulkern/epochs/v1/plans';
import { expect, test } from '../../fixtures';
import { withRpc } from '../../fixtures/catalog';
import { signIn, simonEmail, useSession } from '../../fixtures/login';
import { noraAccepts } from '../../fixtures/planner';
import { linkSeries, seriesAudit, seriesOf, seriesWorld } from '../../fixtures/series';
import { noticeList } from '../../fixtures/unlock';
import { danielEmail, heldIn, wholeYearWorld } from '../../fixtures/whole-year';
import { setDay, setYearPlanning } from '../../fixtures/year-planning';

// UJ-14.S29, E29: a teacher marks a series *Nur für alle Epochen* before anyone is enrolled, and cannot after (slice 2D.23,
// feature epochs, board OfferingEdit; REQ-CUST-ACAD-047, ADR-27). Marking is live and notifies nobody.

const plans = PlanServiceDefinition;

test.describe('UJ-14 a whole-year series', () => {
  test('on 2026-08-10 Daniel Ryser links Theater of Epochs 2–5 to Epoch 1 and switches on Nur für alle Epochen: five offerings read the mark, one audit row, live, nobody is told @UJ-14.S29 @phone', async ({
    server,
    mail,
    newPage,
    shot,
  }) => {
    await setDay(server, '2026-08-10');
    const office = await newPage();
    await useSession(office, 'karin');
    const world = await withRpc(office, server, (admin) => wholeYearWorld(admin, false));
    await server.quiesce();
    const daniel = await newPage();
    await signIn(daniel, server, mail, danielEmail());
    const danielNotices = await noticeList(daniel);
    const sent = (await mail.recipients()).length;

    // The office has the Epoch 3 offering open in its own context: it shows the series live.
    await office.goto(`/modules/${world.module}/offer?offering=${world.theater[3]}`);
    await office.getByTestId('offeringEdit.reopen').click();
    await expect(office.getByTestId('offeringEdit.series')).toBeVisible();
    await expect(office.getByTestId('offeringEdit.series.line')).toHaveCount(0);

    await daniel.goto(`/modules/${world.module}/offer?offering=${world.theater[1]}`);
    await daniel.getByTestId('offeringEdit.reopen').click();
    await daniel.getByTestId('offeringEdit.series.open').click();
    await expect(daniel.getByTestId('offeringEdit.series.choice')).toHaveCount(4);
    await expect(daniel.getByTestId('offeringEdit.series.whole')).not.toBeChecked();
    for (let i = 0; i < 4; i++) await daniel.getByTestId('offeringEdit.series.choice').nth(i).check();
    await daniel.getByTestId('offeringEdit.series.whole').check();
    await expect(daniel.getByTestId('offeringEdit.series.whole.help')).toHaveText(
      'Wer sich einschreibt, ist in allen Epochen der Reihe eingeschrieben; abmelden können nur der Coach, die Lehrpersonen des Angebots und die Schulleitung, mit Begründung.',
    );
    await shot('UJ-14.S29', 'OfferingEdit', daniel);
    await daniel.getByTestId('offeringEdit.series.save').click();
    await expect(daniel.getByTestId('offeringEdit.series.status')).toHaveText(
      'Die Reihe ist gespeichert: Epoche 1 – 5.',
    );
    await expect(daniel.getByTestId('offeringEdit.series.line')).toHaveText(
      'Reihe: Epoche 1 – 5 · Nur für alle Epochen',
    );

    // The five offerings read the mark; one audit row; the open form of the office follows.
    await withRpc(office, server, async (admin) => {
      for (const n of [1, 2, 3, 4, 5]) expect(await seriesOf(admin, world.theater[n]!)).toBe('1–5 ganzjährig');
    });
    expect(await seriesAudit(office, server)).toEqual([' → 1–5*']);
    await expect(office.getByTestId('offeringEdit.series.line')).toHaveText(
      'Reihe: Epoche 1 – 5 · Nur für alle Epochen',
    );

    // Nobody is told.
    await server.quiesce();
    expect(await noticeList(daniel)).toEqual(danielNotices);
    expect((await mail.recipients()).length).toBe(sent);
  });

  test('on 2026-08-24 Simon Hunziker cannot mark the Schulgarten series, in which Nora is enrolled: series_has_enrolments, nothing changes, nobody is told @UJ-14.E29', async ({
    page,
    server,
    mail,
    newPage,
    shot,
  }) => {
    await setDay(server, '2026-08-20');
    const office = await newPage();
    await useSession(office, 'karin');
    const world = await withRpc(office, server, async (admin) => {
      await setYearPlanning(admin, '2026-08-17');
      const made = await seriesWorld(admin);
      await linkSeries(admin, made.garten[2]!, [made.garten[3]!, made.garten[4]!, made.garten[5]!]);
      return made;
    });
    await noraAccepts(office, page, server, mail);
    // UJ-15.S41: Nora enrols from Epoch 3 on.
    await withRpc(page, server, (rpc) =>
      firstValueFrom(
        rpc.transport.request(plans, plans.methods.enrolSeries, {
          idempotencyKey: crypto.randomUUID(),
          studentId: '',
          offeringId: world.garten[3]!,
          fromEpochNumber: 3,
        }),
      ),
    );
    await setDay(server, '2026-08-24');
    await server.quiesce();
    const simon = await newPage();
    await signIn(simon, server, mail, simonEmail());
    const noraNotices = await noticeList(page);
    const simonNotices = await noticeList(simon);
    const sent = (await mail.recipients()).length;

    await simon.goto(`/modules/${world.module}/offer?offering=${world.garten[2]}`);
    await simon.getByTestId('offeringEdit.reopen').click();
    await simon.getByTestId('offeringEdit.series.open').click();
    await simon.getByTestId('offeringEdit.series.whole').check();
    await simon.getByTestId('offeringEdit.series.save').click();
    await expect(simon.getByTestId('offeringEdit.series.failed')).toHaveText(
      'Die Reihe hat schon Einschreibungen. «Nur für alle Epochen» geht nur, bevor sich jemand einschreibt; bilde sonst eine neue Reihe aus Angeboten ohne Einschreibungen.',
    );
    await shot('UJ-14.E29', 'OfferingEdit', simon);

    // Nothing changed: the four offerings read Epochs 2–5, Nora still holds three epochs and nobody is told.
    await withRpc(office, server, async (admin) => {
      for (const n of [2, 3, 4, 5]) expect(await seriesOf(admin, world.garten[n]!)).toBe('2–5');
    });
    expect(await seriesAudit(office, server)).toEqual([' → 2–5']);
    expect((await heldIn(page, server, world.epochs[4]!)).length).toBe(1);
    await server.quiesce();
    expect(await noticeList(page)).toEqual(noraNotices);
    expect(await noticeList(simon)).toEqual(simonNotices);
    expect((await mail.recipients()).length).toBe(sent);
  });
});
