import { signal } from '@angular/core';
import { TestBed } from '@angular/core/testing';
import { GrpcError, GrpcStatus } from 'nggorpc';
import { beforeEach, describe, expect, it, vi } from 'vitest';
import type { FormattedText } from '../../../../gen/schulkern/common/v1/types';
import { OverviewSettings } from '../../../../gen/schulkern/epochs/v1/reports';
import { I18n } from '../../../core/i18n/i18n';
import { epochsDictionary } from '../epochs.i18n';
import { OverviewSettingsApi } from './overview-settings.api';
import { OverviewSettingsPanel } from './overview-settings-panel';

// *Modulabschluss-Übersicht* in the settings (slice 9B.52; UJ-17.S215, E217): the preview follows what is typed, and nothing typed is lost.

const standard = { title: 'Erklärungen', body: 'An der {Schule}.' };

describe('the settings of the module overview', () => {
  let held: OverviewSettings;
  let api: {
    changes: ReturnType<typeof signal<number>>;
    read: () => Promise<unknown>;
    preview: (s: OverviewSettings) => Promise<FormattedText | undefined>;
    save: (key: string, s: OverviewSettings) => Promise<unknown>;
  };
  const shown = (s: OverviewSettings): FormattedText | undefined => {
    const unknown = /\{(?!Schule|Mindestprozent)([^}]*)\}/.exec(s.body);
    if (unknown) throw new GrpcError(GrpcStatus.INVALID_ARGUMENT, `placeholder:${unknown[1]}`);
    const text = s.body.replace('{Schule}', 'Spiel-Schule').replace('{Mindestprozent}', String(s.passPercent));
    return text ? { title: s.title, blocks: [{ bullet: false, runs: [{ text, bold: false }] }] } : undefined;
  };

  beforeEach(() => {
    held = { ...standard, passPercent: 60, rowVersion: 0n };
    api = {
      changes: signal(0),
      read: () =>
        Promise.resolve({
          settings: held,
          standardTitle: standard.title,
          standardBody: standard.body,
          placeholders: ['Schule', 'Mindestprozent'],
          shown: shown(held),
        }),
      preview: async (s) => shown(s),
      save: async (_, s) => {
        const text = shown(s);
        if (s.rowVersion !== held.rowVersion) throw new GrpcError(GrpcStatus.ABORTED, 'stale');
        held = { ...s, rowVersion: s.rowVersion + 1n };
        return { settings: held, shown: text };
      },
    };
  });

  async function open() {
    TestBed.overrideComponent(OverviewSettingsPanel, {
      set: { providers: [{ provide: OverviewSettingsApi, useValue: api }] },
    });
    const i18n = TestBed.inject(I18n);
    await i18n.use('de-CH');
    await i18n.register('epochs', epochsDictionary);
    // The texts are there: the panel does not load them a second time.
    vi.spyOn(i18n, 'register').mockResolvedValue();
    const fixture = TestBed.createComponent(OverviewSettingsPanel);
    const at = (id: string) =>
      (fixture.nativeElement as HTMLElement).querySelector<HTMLElement>(`[data-e2e="settings.overview${id}"]`);
    const settle = async () => {
      for (let round = 0; round < 8; round++) {
        fixture.detectChanges();
        await fixture.whenStable();
        for (let tick = 0; tick < 5; tick++) await Promise.resolve();
      }
      fixture.detectChanges();
    };
    const type = async (id: string, text: string) => {
      const field = at(id) as HTMLInputElement;
      field.value = text;
      field.dispatchEvent(new Event('input'));
      await settle();
    };
    const click = async (id: string) => {
      at(id)!.click();
      await settle();
    };
    await settle();
    return { at, type, click, settle, host: fixture.nativeElement as HTMLElement };
  }

  it('previews what is typed, names an unknown placeholder and saves', async () => {
    const { at, type, click, host } = await open();
    expect(host.textContent).toContain('An der Spiel-Schule.');
    expect(at('.percent')!.textContent).toBe('60 %');
    await click('.edit');
    expect(at('.standard')).toBeNull();
    await type('.text', 'Im {Kanton}');
    expect(at('.form')!.textContent).toContain('{Kanton} gibt es nicht. Möglich sind: {Schule}, {Mindestprozent}');
    await click('.save');
    expect(held.rowVersion).toBe(0n);
    await type('.text', 'Ab {Mindestprozent} %');
    await type('.percent.input', '101');
    await click('.save');
    expect(at('.form')!.textContent).toContain('Eine ganze Zahl von 1 bis 100');
    await type('.percent.input', '70');
    expect(at('.preview')!.textContent).toContain('Ab 70 %');
    const area = at('.text') as HTMLTextAreaElement;
    area.setSelectionRange(0, 0);
    await click('.placeholder');
    expect(area.value).toBe('{Schule}Ab {Mindestprozent} %');
    await click('.save');
    expect(held).toMatchObject({ body: '{Schule}Ab {Mindestprozent} %', passPercent: 70, rowVersion: 1n });
    expect(at('.form')).toBeNull();
    expect(at('.saved')!.textContent).toContain('Gespeichert');
    await click('.edit');
    await click('.standard');
    expect((at('.text') as HTMLTextAreaElement).value).toBe(standard.body);
    await type('.text', '');
    expect(at('.preview')!.textContent).toContain('kein Kasten');
    await type('.heading', 'x'.repeat(121));
    await click('.save');
    expect(held.rowVersion).toBe(1n);
    await click('.cancel');
    expect(at('.form')).toBeNull();
  });

  it('is refused over a newer state, shows it and replaces it with the next save', async () => {
    const { at, type, click, settle } = await open();
    await click('.edit');
    await type('.text', 'Meins');
    held = { ...held, body: 'Von jemand anderem', rowVersion: 1n };
    api.changes.set(1);
    await settle();
    await click('.save');
    expect(at('.failed')!.textContent).toContain('Inzwischen hat jemand anders');
    expect(at('.now')!.textContent).toContain('Von jemand anderem');
    expect((at('.text') as HTMLTextAreaElement).value).toBe('Meins');
    await click('.save');
    expect(held).toMatchObject({ body: 'Meins', rowVersion: 2n });
  });

  it('says when nothing loads and when a save fails', async () => {
    const read = api.read;
    api.read = () => Promise.reject(new Error('away'));
    const { at, click, settle } = await open();
    expect(at('.loadFailed')).not.toBeNull();
    api.read = read;
    api.changes.set(1);
    await settle();
    expect(at('.loadFailed')).toBeNull();
    await click('.edit');
    api.save = () => Promise.reject(new Error('away'));
    await click('.save');
    expect(at('.failed')!.textContent).toContain('Bitte noch einmal versuchen');
    expect(at('.now')).toBeNull();
  });
});
