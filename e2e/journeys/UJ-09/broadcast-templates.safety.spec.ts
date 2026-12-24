import { GrpcStatus } from 'nggorpc';
import { firstValueFrom } from 'rxjs';
import { BroadcastTemplateServiceDefinition } from '../../../frontend/src/gen/schulkern/safety/v1/templates';
import { expect, test } from '../../fixtures';
import { withRpc } from '../../fixtures/catalog';
import { useSession } from '../../fixtures/login';

// UJ-09, the prepared urgent messages (slice 6C.0; REQ-CUST-SAFE-007; board BroadcastTemplates): the school admin keeps them; sending is
// slice 7A.6.

const templates = BroadcastTemplateServiceDefinition;

test.describe('UJ-09 the templates for urgent messages', () => {
  test('a new school has one template, and the school admin writes her own in four languages @UJ-09.S70 @phone', async ({
    page,
    shot,
  }) => {
    await useSession(page, 'karin');
    await page.getByTestId('shell.nav.settings').click();
    await page.getByTestId('settings.broadcasts').click();
    await expect(page).toHaveURL('/settings/broadcasts');
    await expect(page.getByTestId('safety.template.title')).toHaveText(['Schule geschlossen']);
    await expect(page.getByTestId('safety.template.missing')).toHaveCount(0);

    await page.getByTestId('safety.template.add').click();
    const form = page.getByTestId('safety.template.form');
    await expect(form.getByTestId('safety.push')).toContainText('Nenne kein Kind');
    await form.getByTestId('safety.template.name').fill('Sturmwarnung');
    const write = async (locale: string, title: string, body: string) => {
      await form.getByTestId(`safety.template.${locale}.title`).fill(title);
      await form.getByTestId(`safety.template.${locale}.body`).fill(body);
    };
    await write('de-CH', 'Schule geschlossen – Sturmwarnung', 'Bus, Mittagstisch und Hort fallen aus.');
    await write('fr-CH', 'École fermée – alerte tempête', 'Le bus, le repas et l’accueil sont supprimés.');
    await expect(form.getByTestId('safety.template.gaps')).toHaveText(
      'Ohne Text: Italiano, English. Diese Familien lesen die Meldung auf Deutsch.',
    );
    await shot('UJ-09.S70', 'BroadcastTemplates');
    await form.getByTestId('safety.template.save').click();
    await expect(page.getByTestId('safety.saved')).toHaveText('Die Vorlage ist gespeichert.');
    const storm = page.getByTestId('safety.template').nth(1);
    await expect(storm.getByTestId('safety.template.text')).toContainText('Bus, Mittagstisch und Hort fallen aus.');
    await expect(storm.getByTestId('safety.template.missing')).toHaveText('Ohne Text: Italiano, English');
    await shot('UJ-09.S70', 'BroadcastTemplates');

    await storm.getByTestId('safety.template.edit').click();
    await write('it-CH', 'Scuola chiusa – allerta tempesta', 'Bus, mensa e doposcuola non hanno luogo.');
    await write('en', 'School closed – storm warning', 'No bus, lunch or after-school care.');
    await form.getByTestId('safety.template.save').click();
    await expect(storm).toBeVisible();
    await expect(page.getByTestId('safety.template.missing')).toHaveCount(0);

    await page.getByTestId('safety.template').nth(0).getByTestId('safety.template.edit').click();
    await form.getByTestId('safety.template.remove').click();
    await form.getByTestId('safety.template.remove.confirm').click();
    await expect(page.getByTestId('safety.saved')).toHaveText('Die Vorlage ist entfernt.');
    await expect(page.getByTestId('safety.template.title')).toHaveText(['Sturmwarnung']);
  });

  test('half a text and an old form save nothing, and nobody else reads the templates @UJ-09.E70', async ({
    page,
    newTab,
    newPage,
    server,
    shot,
  }) => {
    await useSession(page, 'karin');
    const second = await newTab();
    for (const tab of [page, second]) {
      await tab.goto('/settings/broadcasts');
      await tab.getByTestId('safety.template.edit').click();
    }
    const form = page.getByTestId('safety.template.form');
    await form.getByTestId('safety.template.de-CH.title').fill('');
    await form.getByTestId('safety.template.en.body').fill('');
    await form.getByTestId('safety.template.save').click();
    await expect(form.getByTestId('safety.template.de-CH')).toContainText('Bitte einen Titel angeben.');
    await expect(form.getByTestId('safety.template.en')).toContainText('Bitte einen Text angeben.');
    await shot('UJ-09.E70', 'BroadcastTemplates');
    await form.getByTestId('safety.template.de-CH.title').fill('Heute keine Schule');
    await form.getByTestId('safety.template.en.title').fill('');
    await form.getByTestId('safety.template.save').click();
    await expect(page.getByTestId('safety.template.text')).toContainText('Heute keine Schule');

    const old = second.getByTestId('safety.template.form');
    await old.getByTestId('safety.template.name').fill('Schule zu');
    await old.getByTestId('safety.template.save').click();
    await expect(old.getByTestId('safety.template.failed')).toContainText(
      'Inzwischen hat jemand anderes hier gespeichert',
    );
    await expect(old.getByTestId('safety.template.name')).toHaveValue('Schule zu');
    await old.getByTestId('safety.template.failed.reload').click();
    await expect(old.getByTestId('safety.template.de-CH.title')).toHaveValue('Heute keine Schule');

    const andrea = await newPage();
    await useSession(andrea, 'andrea');
    await withRpc(andrea, server, async (rpc) => {
      await expect(
        firstValueFrom(rpc.transport.request(templates, templates.methods.listBroadcastTemplates, {})),
      ).rejects.toMatchObject({ code: GrpcStatus.PERMISSION_DENIED });
    });
  });
});
