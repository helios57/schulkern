import { firstValueFrom } from 'rxjs';
import { expect, test } from '../../fixtures';
import { withRpc } from '../../fixtures/catalog';
import { lostConnection } from '../../fixtures/slow-answers';
import {
  CLAUDIA,
  KARIN,
  RYSER,
  WRITING_DAY,
  createTemplate,
  enter,
  fieldOf,
  getTemplate,
  onDay,
  openBlock,
  openReport,
  reportWorld,
  saveField,
  sectionOf,
  templates,
} from '../../fixtures/year-report';

// What stands beside the steps of slice 6B.2 (REQ-CUST-ACAD-069, -071): taking a part of a template out and bringing it back with its texts,
// a refused change that says so and goes back, deleting a template, and care staff with one field.

test.describe('UJ-02 the parts of a template', () => {
  test('a block is added, taken out with its texts in a report and brought back, so is its section; a template goes while no report uses it', async ({
    page,
    server,
    mail,
  }) => {
    await onDay(server, WRITING_DAY);
    await enter(page, server, mail, KARIN);
    const w = await reportWorld(server, page);
    const spare = await withRpc(page, server, async (rpc) => {
      await saveField(rpc, w.julia, 'Persönlicher Schlusssatz', { $case: 'text', text: 'Gut gemacht, Julia.' });
      return createTemplate(rpc, 'Oberstufe', 'Lernwil');
    });
    await page.goto(`/year-reports/templates/${w.template}`);
    const last = sectionOf(page, 'Zum Schluss');
    await last.getByTestId('yr.block.add').click();
    await last.getByTestId('yr.block.new.name').fill('Ausblick');
    await last.getByTestId('yr.block.new.save').click();
    await expect(page.getByTestId('yr.panel.title')).toHaveText('Ausblick');
    await expect(page.getByTestId('yr.panel.title')).toBeInViewport();
    // A number the block cannot have is said beside it, and a choice the server refuses goes back.
    await page.getByTestId('yr.panel.length').fill('5');
    await page.getByTestId('yr.panel.length').blur();
    await expect(page.getByTestId('yr.panel.error')).toHaveText('Bitte eine Zahl zwischen 100 und 4000 eingeben.');

    await openBlock(page, 'Zum Schluss', 'Persönlicher Schlusssatz');
    await page.getByTestId('yr.panel.remove').click();
    await expect(page.getByTestId('yr.remove.text')).toContainText('In 1 Bericht steht hier schon Text.');
    await expect(page.getByTestId('yr.remove.cancel')).toBeFocused();
    await page.getByTestId('yr.remove.yes').click();
    const gone = page.getByTestId('yr.block.archived').filter({ hasText: 'Persönlicher Schlusssatz' });
    await expect(gone.getByTestId('yr.block.restore')).toBeFocused();
    await gone.getByTestId('yr.block.restore').click();
    await expect(page.getByTestId('yr.panel.title')).toHaveText('Persönlicher Schlusssatz');

    // The section goes once its blocks are out, and comes back with them.
    await withRpc(page, server, async (rpc) => {
      const t = await getTemplate(rpc, w.template);
      for (const b of t.sections.find((s) => s.title === 'Zum Schluss')!.blocks)
        await firstValueFrom(
          rpc.transport.request(templates, templates.methods.archiveYearReportPart, {
            idempotencyKey: crypto.randomUUID(),
            templateId: w.template,
            part: 2,
            id: b.blockId,
          }),
        );
    });
    await page.goto(`/year-reports/templates/${w.template}`);
    await last.getByTestId('yr.section.edit').click();
    await last.getByTestId('yr.section.remove').click();
    await expect(last).toHaveCount(0);
    await page
      .getByTestId('yr.section.archived')
      .filter({ hasText: 'Zum Schluss' })
      .getByTestId('yr.section.restore')
      .click();
    await expect(page.getByTestId('yr.section.title').last()).toHaveText('Zum Schluss');
    await gone.getByTestId('yr.block.restore').click();
    // It is saved before the page is left: a page that goes takes a request that is still on its way with it.
    await expect(gone).toHaveCount(0);
    await openReport(page, w.julia, 'Julia Widmer');
    await expect((await fieldOf(page, 'Persönlicher Schlusssatz')).getByTestId('yr.field.text')).toHaveValue(
      'Gut gemacht, Julia.',
    );

    // One with a report stays and says why, the other one goes.
    await page.goto(`/year-reports/templates/${w.template}`);
    await expect(page.getByTestId('yr.template.used')).toContainText('1 Bericht ist mit dieser Vorlage begonnen.');
    await page.goto(`/year-reports/templates/${spare}`);
    await page.getByTestId('yr.template.delete').click();
    await page.getByTestId('yr.delete.yes').click();
    await expect(page).toHaveURL('/year-reports/templates');
    await expect(page.getByTestId('yr.templates.row')).toHaveCount(1);
  });

  test('Claudia Schmid, care staff named for one field, finds the reports in her menu and writes there; a save that fails keeps her words', async ({
    page,
    server,
    mail,
    newPage,
  }) => {
    await onDay(server, WRITING_DAY);
    const karin = await enter(await newPage(), server, mail, KARIN);
    const w = await reportWorld(server, karin);
    await withRpc(karin, server, async (rpc) => {
      const t = await getTemplate(rpc, w.template);
      const b = t.sections.flatMap((s) => s.blocks).find((x) => x.name === 'Beobachtungen aus dem Schulalltag')!;
      const people = await firstValueFrom(
        rpc.transport.request(templates, templates.methods.getYearReportPeople, { templateId: w.template }),
      );
      await firstValueFrom(
        rpc.transport.request(templates, templates.methods.saveYearReportBlock, {
          idempotencyKey: crypto.randomUUID(),
          blockId: b.blockId,
          sectionId: '',
          kind: 0,
          rowVersion: b.rowVersion,
          people: { userIds: [people.people.find((p) => p.name === 'Claudia Schmid')!.userId] },
          moduleSettings: undefined,
        }),
      );
    });
    const line = await lostConnection(page);
    await enter(page, server, mail, CLAUDIA);
    await page.goto('/');
    await page.getByTestId('shell.nav.reports').click();
    const row = page.getByTestId('yr.row').filter({ hasText: 'Julia Widmer' });
    await expect(row.getByTestId('yr.row.progress')).toHaveText('0 von 1 Teilen');
    await row.getByTestId('yr.row.open').click();
    const field = await fieldOf(page, 'Beobachtungen aus dem Schulalltag');
    await expect(page.getByTestId('yr.field')).toHaveCount(1);
    await expect(page.getByTestId('yr.facts')).toHaveCount(0);

    // The connection is gone: the save fails, she reads so, and her words are saved by themselves once it is back.
    await line.drop();
    await field.getByTestId('yr.field.text').fill('Julia baute eine Hütte.');
    await field.getByTestId('yr.field.text').blur();
    await expect(field.getByTestId('yr.field.text.status')).toHaveText(
      'Noch nicht gespeichert. Der Text bleibt hier stehen.',
    );
    await expect(field.getByTestId('yr.field.text')).toHaveValue('Julia baute eine Hütte.');
    line.restore();
    await expect(field.getByTestId('yr.field.text.status')).toHaveText('Gespeichert um 14:02');
    await openReport(karin, w.julia, 'Julia Widmer');
    await expect((await fieldOf(karin, 'Beobachtungen aus dem Schulalltag')).getByTestId('yr.field.text')).toHaveValue(
      'Julia baute eine Hütte.',
    );
  });

  test('Daniel Ryser loses the connection: an action says so instead of waiting, and words he lets go never reach the report', async ({
    page,
    server,
    mail,
    newPage,
  }) => {
    await onDay(server, WRITING_DAY);
    const karin = await enter(await newPage(), server, mail, KARIN);
    const w = await reportWorld(server, karin);
    const line = await lostConnection(page);
    await enter(page, server, mail, RYSER);
    await page.goto('/year-reports');
    const open = page.getByTestId('yr.row').filter({ hasText: 'Julia Widmer' }).getByTestId('yr.row.open');
    await open.click();
    const field = await fieldOf(page, 'Persönlicher Schlusssatz');
    const text = field.getByTestId('yr.field.text');
    const status = field.getByTestId('yr.field.text.status');
    await text.fill('Weiter so.');
    await text.blur();
    await expect(status).toHaveText('Gespeichert um 14:02');

    // His device has no network: the text says so, an action does not wait for it, and the words are saved once it is back.
    await page.context().setOffline(true);
    await text.fill('Weiter so, Julia.');
    await text.blur();
    await expect(status).toHaveText('Noch nicht gespeichert. Der Text bleibt hier stehen.');
    await field.getByTestId('yr.field.omit').click();
    await expect(field.getByTestId('yr.field.error')).toHaveText(
      'Gerade keine Verbindung. Bitte noch einmal versuchen, sobald sie wieder da ist.',
    );
    await page.context().setOffline(false);
    await expect(status).toHaveText('Gespeichert um 14:02');
    await expect(field.getByTestId('yr.field.error')).toHaveCount(0);

    // Only the live connection is gone: he leaves without saving.
    await line.drop();
    await text.fill('Lieber nicht.');
    await text.blur();
    await expect(status).toHaveText('Noch nicht gespeichert. Der Text bleibt hier stehen.');
    await page.getByTestId('yr.report.back').click();
    await page.getByTestId('yr.leave.go').click();
    await expect(page).toHaveURL('/year-reports');

    // It is back: what he let go does not arrive, what he saves now does.
    line.restore();
    await open.click();
    await expect(text).toHaveValue('Weiter so, Julia.');
    await text.fill('Weiter so, Julia!');
    await text.blur();
    await expect(status).toHaveText('Gespeichert um 14:02');
    await openReport(karin, w.julia, 'Julia Widmer');
    await expect((await fieldOf(karin, 'Persönlicher Schlusssatz')).getByTestId('yr.field.text')).toHaveValue(
      'Weiter so, Julia!',
    );
  });
});
