import { expect, test } from '../../fixtures';
import { NORA, coachWorld } from '../../fixtures/coach';
import { withRpc } from '../../fixtures/catalog';
import { card, noticeTexts } from '../../fixtures/decide';
import { cell, option, showDay } from '../../fixtures/behalf';
import { myPlan } from '../../fixtures/warnings';

// UJ-15.E1: a window that is already taken (slice 2C.9, feature epochs, boards Browse, OfferingInfo and
// CoachPlans). Nora (19 WS, Holzwerkstatt II in Tue W4) enrols in Robotik-Labor (Tue W4, max. 8) with *Nur freie
// Zeitfenster* off; her coach Lukas Meier accepts. Her mother Mirjam has a page. The day is the journey's.

test.describe('UJ-15 a window already taken', () => {
  test('the clash warning before the tap, PENDING, accepted as REQUESTED with the badge, the family is told @UJ-15.E1', async ({
    server,
    mail,
    newPage,
    shot,
  }) => {
    const w = await coachWorld(server, mail, newPage, { search: true, mirjam: true });
    const mirjam = w.mirjam!;
    await w.lukas.goto('/');
    await mirjam.goto('/plan');
    await mirjam.getByTestId('plan.child').filter({ hasText: 'Nora' }).click();

    // The search list with the filter off: the card warns before the tap.
    await w.nora.goto('/plan/search?q=robotik&free=0');
    const robotik = w.nora.getByTestId('browse.card').filter({ hasText: 'Robotik-Labor' });
    await expect(robotik.getByTestId('browse.card.clash')).toHaveText('Zeitfenster schon belegt: Holzwerkstatt II');
    await shot('UJ-15.E1', 'Browse', w.nora);
    await robotik.getByTestId('browse.card.title').click();
    await expect(w.nora.getByTestId('info.warning')).toHaveText([
      'Zeitfenster schon belegt: Holzwerkstatt II (Di 13:30–15:45)',
    ]);
    await expect(w.nora.getByTestId('info.act')).toHaveText('Trotzdem einschreiben');
    await shot('UJ-15.E1', 'OfferingInfo', w.nora);
    await w.nora.getByTestId('info.act').click();
    await w.nora.getByTestId('plan.sheet.confirm').click();

    // Saved as PENDING with CLASH.
    await expect(w.nora.getByTestId('info.state')).toHaveText('Wartet auf Entscheid');
    const saved = await withRpc(w.nora, server, (rpc) => myPlan(rpc));
    const pending = saved.enrolments.find((e) => e.offeringId === w.world.offerings['robotik']!)!;
    expect(pending.status).toBe(1);
    expect(pending.warnings).toEqual(['CLASH']);

    // Her coach decides on her plan: accepted with a comment, the draw is ahead (limited offering).
    await w.lukas.goto('/coachees');
    await w.lukas.getByTestId('coach.row').filter({ hasText: NORA.name }).click();
    const decision = card(w.lukas, NORA.name);
    await expect(decision.getByTestId('decide.title')).toContainText('Einschreibung in Robotik-Labor');
    await decision.getByTestId('decide.comment').fill('Robotik nur jede zweite Woche');
    await shot('UJ-15.E1', 'CoachPlans', w.lukas);
    await decision.getByTestId('decide.accept').click();
    await expect(decision.getByTestId('decide.state')).toHaveText('Platz angefragt');
    await expect(decision.getByTestId('decide.by')).toHaveText('Lukas Meier: «Robotik nur jede zweite Woche»');

    // Both modules stand in Tue W4, the badge names the decider and the comment, live for Nora and her mother.
    await w.nora.goto('/plan');
    await showDay(w.nora, 2);
    await expect(cell(w.nora, 2, 4).locator('[aria-checked="true"]')).toHaveCount(2);
    const asked = option(w.nora, 2, 4, 'Robotik-Labor');
    await expect(asked.getByTestId('plan.option.chip')).toHaveText('Platz angefragt');
    await expect(asked.getByTestId('plan.option.decided')).toHaveText(
      'Angenommen von Lukas Meier: «Robotik nur jede zweite Woche»',
    );
    await showDay(mirjam, 2);
    await expect(option(mirjam, 2, 4, 'Robotik-Labor').getByTestId('plan.option.decided')).toHaveText(
      'Angenommen von Lukas Meier: «Robotik nur jede zweite Woche»',
    );
    await expect(option(w.nora, 2, 4, 'Holzwerkstatt II')).toHaveAttribute('aria-checked', 'true');

    // Nora and her mother have the notice with the decision.
    const text = `Einschreibung angenommen: ${NORA.firstName} in «Robotik-Labor». «Robotik nur jede zweite Woche»`;
    expect(await noticeTexts(w.nora)).toContain(text);
    expect(await noticeTexts(mirjam)).toContain(text);

    // One audit row.
    await w.office.goto('/audit');
    const row = w.office
      .getByTestId('audit.row')
      .filter({ has: w.office.getByTestId('audit.action.chip').getByText('Einschreibung angenommen') });
    await expect(row).toHaveCount(1);
    await expect(row.getByTestId('audit.actor')).toHaveText('Lukas Meier');
    await expect(row.getByTestId('audit.reason')).toHaveText('Robotik nur jede zweite Woche');
  });
});
