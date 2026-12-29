import { expect, test } from '../../fixtures';
import { cell } from '../../fixtures/behalf';
import { NORA, coachWorld } from '../../fixtures/coach';
import { card, enrolWithNote, waiting } from '../../fixtures/decide';
import { signIn, simonEmail } from '../../fixtures/login';
import { withRpc } from '../../fixtures/catalog';
import { clickIfNarrow } from '../../fixtures/viewport';
import { moduleId, setRules } from '../../fixtures/warnings';

// UJ-15.E3: withdrawing a pending enrolment (slice 2C.10, feature epochs, boards OfferingInfo, Browse and CoachPlans), also after the window.
// Nora (19 WS) enrolled in Mathematik: Gleichungen (Mon W5, rule *Nur nach Absprache*), which waits for a
// decision of her coach Lukas Meier and of the teacher Simon Hunziker; both have a page. The day is the journey's.

test.describe('UJ-15 withdrawing a pending enrolment', () => {
  test('Einschreibung zurückziehen: the enrolment is gone, Mon W5 is free, it leaves both lists live; after the window she still withdraws, on the page and in the search @UJ-15.E3 @phone', async ({
    server,
    mail,
    newPage,
    shot,
  }) => {
    const w = await coachWorld(server, mail, newPage, { search: true });
    const gleichungen = w.world.offerings['gleichungen']!;
    const simon = await newPage();
    await signIn(simon, server, mail, simonEmail());
    await enrolWithNote(w.nora, server, gleichungen, 'Ich habe mit Herrn Hunziker gesprochen.');
    await w.lukas.goto('/coachees');
    const row = w.lukas.getByTestId('coach.row').filter({ hasText: NORA.name });
    await expect(row.getByTestId('coach.row.decisions')).toHaveText('1 Entscheid offen');
    await row.click();
    await expect(card(w.lukas, NORA.name)).toHaveCount(1);
    await expect(card(simon, NORA.name)).toHaveCount(1);
    await w.nora.goto(`/plan/offerings/${gleichungen}`);
    await expect(w.nora.getByTestId('info.state')).toHaveText('Wartet auf Entscheid');
    await shot('UJ-15.E3', 'OfferingInfo', w.nora);

    // She takes it back.
    await expect(w.nora.getByTestId('info.remove')).toHaveText('Einschreibung zurückziehen');
    await w.nora.getByTestId('info.remove').click();
    await expect(w.nora.getByTestId('info.state')).toHaveCount(0);
    await expect(w.nora.getByTestId('info.act')).toBeVisible();
    await expect(w.nora.getByTestId('info.warnings')).toBeVisible();
    await expect(w.nora.getByTestId('info.rules.hint')).toBeVisible();

    // Mon W5 is free again in her planner.
    await w.nora.goto('/plan');
    const day = w.nora.getByTestId('plan.day').nth(0);
    await clickIfNarrow(day);
    await expect(cell(w.nora, 1, 5).getByTestId('plan.free')).toHaveAttribute('aria-checked', 'true');
    await expect(w.nora.getByTestId('plan.ws')).toHaveText('19');

    // The enrolment leaves both lists live.
    await expect(card(w.lukas, NORA.name)).toHaveCount(0);
    await expect(row.getByTestId('coach.row.decisions')).toHaveCount(0);
    await shot('UJ-15.E3', 'CoachPlans', w.lukas);
    await expect(card(simon, NORA.name)).toHaveCount(0);
    expect(await waiting(simon, server)).toEqual([]);
    expect(await waiting(w.lukas, server)).toEqual([]);

    // Two enrolments wait when the window closes. She withdraws them without a request, and no page offers to enrol again.
    const lesetagebuch = w.world.offerings['lesetagebuch']!;
    await withRpc(w.office, server, async (admin) =>
      setRules(admin, await moduleId(admin, 'Lesetagebuch'), [{ agreement: true }]),
    );
    await enrolWithNote(w.nora, server, gleichungen, 'Ich möchte doch.');
    await enrolWithNote(w.nora, server, lesetagebuch, 'Ich lese gern.');
    await server.clock.set('2026-10-09T18:01:00+02:00');
    await server.quiesce();
    const ask =
      'Die Einschreibefrist ist vorbei. Für eine Änderung sprich mit Lukas Meier (Coach) oder der Schuladministration.';
    await w.nora.goto(`/plan/offerings/${gleichungen}`);
    await expect(w.nora.getByTestId('plan.closed')).toHaveText(ask);
    await expect(w.nora.getByTestId('info.remove')).toHaveText('Einschreibung zurückziehen');
    await w.nora.getByTestId('info.remove').click();
    await expect(w.nora.getByTestId('info.state')).toHaveCount(0);
    await expect(w.nora.getByTestId('plan.removed')).toHaveText('Mathematik: Gleichungen entfernt');
    for (const id of ['info.act', 'info.warnings', 'info.rules.hint'])
      await expect(w.nora.getByTestId(id)).toHaveCount(0);
    await shot('UJ-15.E3', 'OfferingInfo', w.nora);

    await w.nora.goto('/plan/search');
    await expect(w.nora.getByTestId('plan.closed')).toHaveText(ask);
    const found = w.nora
      .getByTestId('browse.card')
      .filter({ has: w.nora.getByTestId('browse.card.title').getByText('Lesetagebuch', { exact: true }) });
    await expect(found.getByTestId('browse.card.state')).toHaveText('Wartet auf Entscheid');
    await found.getByTestId('browse.card.remove').click();
    await expect(found.getByTestId('browse.card.state')).toHaveCount(0);
    await expect(w.nora.getByTestId('plan.removed')).toHaveText('Lesetagebuch entfernt');
    await expect(found.getByTestId('browse.card.act')).toHaveCount(0);
    await shot('UJ-15.E3', 'Browse', w.nora);
    expect(await waiting(w.lukas, server)).toEqual([]);
  });
});
