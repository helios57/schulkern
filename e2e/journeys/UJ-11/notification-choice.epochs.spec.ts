import type { Page } from '@playwright/test';
import { ModuleKind } from '../../../frontend/src/gen/schulkern/epochs/v1/modules';
import { expect, test } from '../../fixtures';
import { NORA, coachWorld } from '../../fixtures/coach';
import { card, enrolWithNote, notices, werken } from '../../fixtures/decide';
import { rawRpc } from '../../fixtures/rpc';
import { seed } from '../../fixtures/seed';
import { createModule, epochOf, offer, setRules } from '../../fixtures/warnings';

// UJ-11.S10 and UJ-11.E10: the choice how a topic is mailed (slice 2E.3, feature epochs, board Account). Mirjam Keller (UP-01)
// is Nora's mother; Lukas Meier (UP-04) is Nora's coach. The day is the journey's, 2026-10-06; the clock moves through the
// control listener and every move is followed by quiesce.

const TOPIC = 'Module und Einschreibung';

/** The section *Benachrichtigungen* of the account page of the person of the page. */
const section = (page: Page) => page.getByTestId('account.notify');
const topics = (page: Page) => section(page).getByTestId('account.notify.topic');
const topic = (page: Page) => topics(page).filter({ hasText: TOPIC });

/** Mirjam sets the choice of the one topic on her account page; returns when the confirmation reads it. */
async function choose(page: Page, code: 'IMMEDIATE' | 'DAILY' | 'PORTAL', saved: string): Promise<void> {
  await page.goto('/account');
  await expect(section(page).getByRole('heading', { name: 'Benachrichtigungen' })).toBeVisible();
  await topic(page).getByTestId(`account.notify.choice.${code}`).click();
  await expect(section(page).getByTestId('account.notify.status')).toHaveText(`Gespeichert: ${TOPIC} · ${saved}`);
  await expect(topic(page).getByTestId(`account.notify.choice.${code}`)).toHaveAttribute('aria-pressed', 'true');
}

test.describe('UJ-11 the choice how a topic is mailed', () => {
  test('Mirjam chooses Portal for Module und Einschreibung: Plan bestätigt comes live, no email for her, Nora still gets hers @UJ-11.S10 @phone', async ({
    server,
    mail,
    newPage,
    shot,
  }) => {
    const w = await coachWorld(server, mail, newPage, { mirjam: true });
    const mirjam = w.mirjam!;

    // The topics of the core, the dates of the school, the form of the families, the permissions and the documents, and the one of the enabled feature are listed, and the way it comes by default is *Sofort*.
    await mirjam.goto('/account');
    await expect(topics(mirjam).getByTestId('account.notify.topic.label')).toHaveText([
      'Termine der Schule',
      'Formular «Organisatorisches»',
      'Einwilligungen',
      'Dokumente',
      TOPIC,
    ]);
    await expect(topic(mirjam).getByTestId('account.notify.choice.IMMEDIATE')).toHaveAttribute('aria-pressed', 'true');
    await expect(topic(mirjam).getByTestId('account.notify.choice.PORTAL')).toHaveAttribute('aria-pressed', 'false');
    await shot('UJ-11.S10', 'Account', mirjam);

    await choose(mirjam, 'PORTAL', 'Nur im Portal');
    await shot('UJ-11.S10', 'Account', mirjam);
    // The choice is stored: a fresh load of the page shows it.
    await mirjam.reload();
    await expect(topic(mirjam).getByTestId('account.notify.choice.PORTAL')).toHaveAttribute('aria-pressed', 'true');
    await expect(topic(mirjam).getByTestId('account.notify.choice.IMMEDIATE')).toHaveAttribute('aria-pressed', 'false');

    // The coach confirms Nora's plan; Mirjam has her list open. What the set-up told her has been mailed by now.
    await server.quiesce();
    await mirjam.goto('/notifications');
    const before = {
      mirjam: (await mail.to(seed.people.mirjam.email)).length,
      nora: (await notices(mail, seed.people.nora.email)).length,
    };
    await w.lukas.goto('/coachees');
    await w.lukas.getByTestId('coach.row').filter({ hasText: NORA.name }).click();
    const note = 'Gut geplant. Magst du am Dienstag um 11:00 noch Lernzeit nehmen?';
    await w.lukas.getByTestId('coach.note').fill(note);
    await w.lukas.getByTestId('coach.confirm').click();
    await expect(w.lukas.getByTestId('coach.detail.state')).toHaveText('Bestätigt');

    // The portal shows Plan bestätigt at once, live, with the note.
    await expect(mirjam.getByTestId('notifications.entry.what').first()).toHaveText(
      `Plan bestätigt: ${NORA.firstName}, Epoche 2. «${note}»`,
    );
    await shot('UJ-11.S10', 'Notifications', mirjam);

    // After quiesce: no email of any kind for Mirjam; Nora, still *Sofort*, got the neutral one.
    await server.quiesce();
    expect(await mail.to(seed.people.mirjam.email)).toHaveLength(before.mirjam);
    const noraNotices = await notices(mail, seed.people.nora.email);
    expect(noraNotices).toHaveLength(before.nora + 1);
    expect(noraNotices[0]!.text).toContain('Epochenplan');
    expect(noraNotices[0]!.text).not.toContain(note);
    expect(noraNotices[0]!.text).not.toContain('Holzwerkstatt II');
  });

  test('Täglich: two decisions at 10:00 and 14:00 send nothing, one summary at 18:00 lists both without a child or a module @UJ-11.E10', async ({
    server,
    mail,
    newPage,
    shot,
  }) => {
    const w = await coachWorld(server, mail, newPage, { mirjam: true });
    const mirjam = w.mirjam!;
    // Two enrolments of Nora wait for Lukas: both modules are for grades 1–6, she is in OS.
    const admin = await rawRpc(w.office.request, server.url);
    let werkenOffering: string;
    let topfernOffering: string;
    try {
      werkenOffering = await werken(admin);
      const epoch = (await epochOf(admin, 2)).id;
      const topfern = await createModule(admin, 'Töpfern', 'Werken', ModuleKind.MODULE_KIND_GUIDED, 10);
      await setRules(admin, topfern, [{ grade: [1, 6] }]);
      topfernOffering = await offer(admin, topfern, 'Lukas Meier', {
        epochId: epoch,
        weekday: 4,
        firstWindow: 3,
        lastWindow: 3,
      });
    } finally {
      admin.close();
    }
    await choose(mirjam, 'DAILY', 'Täglich');
    await shot('UJ-11.E10', 'Account', mirjam);
    await enrolWithNote(w.nora, server, werkenOffering, '');
    await enrolWithNote(w.nora, server, topfernOffering, '');
    await server.quiesce();
    await mirjam.goto('/notifications');
    const entries = mirjam.getByTestId('notifications.entry.what').filter({ hasText: 'Einschreibung angenommen' });
    const baseline = (await mail.to(seed.people.mirjam.email)).length;

    // 10:00: the first decision. Mirjam's list shows it live; no email.
    await server.clock.set('2026-10-06T10:00:00+02:00');
    await server.quiesce();
    await w.lukas.goto('/');
    const werkenCard = card(w.lukas, NORA.name).filter({ hasText: 'Werken' });
    await werkenCard.getByTestId('decide.comment').fill('Gerne');
    await werkenCard.getByTestId('decide.accept').click();
    await expect(werkenCard.getByTestId('decide.state')).toHaveText('Angenommen');
    const first = `Einschreibung angenommen: ${NORA.firstName} in «Werken». «Gerne»`;
    await expect(entries).toHaveText([first]);

    // 14:00: the second decision, live too.
    await server.clock.set('2026-10-06T14:00:00+02:00');
    await server.quiesce();
    await w.lukas.goto('/');
    const topfernCard = card(w.lukas, NORA.name).filter({ hasText: 'Töpfern' });
    await topfernCard.getByTestId('decide.comment').fill('Gerne');
    await topfernCard.getByTestId('decide.accept').click();
    await expect(topfernCard.getByTestId('decide.state')).toHaveText('Angenommen');
    const second = `Einschreibung angenommen: ${NORA.firstName} in «Töpfern». «Gerne»`;
    await expect(entries).toHaveText([second, first]);
    await shot('UJ-11.E10', 'Notifications', mirjam);

    // Until 18:00 nothing is mailed to her, while Nora, who chose nothing, got her two at once.
    await server.quiesce();
    expect(await mail.to(seed.people.mirjam.email)).toHaveLength(baseline);
    await server.clock.set('2026-10-06T17:59:00+02:00');
    await server.quiesce();
    expect(await mail.to(seed.people.mirjam.email)).toHaveLength(baseline);
    expect((await notices(mail, seed.people.nora.email)).length).toBeGreaterThanOrEqual(2);

    // 18:00: exactly one summary with both, neutral; later nothing more.
    await server.clock.set('2026-10-06T18:00:00+02:00');
    await server.quiesce();
    const all = await mail.to(seed.people.mirjam.email);
    expect(all).toHaveLength(baseline + 1);
    const summary = all[0]!;
    expect(summary.subject).toBe(`Zusammenfassung von ${seed.school.name}`);
    expect(summary.text).toContain('Mitteilungen für dich (2):');
    expect(summary.text.split(/\r?\n/).filter((line) => line === '- Einschreibung')).toHaveLength(2);
    for (const secret of [NORA.firstName, NORA.name, 'Werken', 'Töpfern', 'Gerne']) {
      expect(summary.text).not.toContain(secret);
    }
    await server.clock.advance('3h');
    await server.quiesce();
    expect(await mail.to(seed.people.mirjam.email)).toHaveLength(baseline + 1);
  });
});
