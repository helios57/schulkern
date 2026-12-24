import { signal } from '@angular/core';
import { TestBed } from '@angular/core/testing';
import { SaveScheduleSettingsRequest, ScheduleSettings } from '../../../gen/schulkern/schedules/v1/schedules';
import { I18n } from '../../core/i18n/i18n';
import { settingsDictionary } from '../../core/settings/settings.i18n';
import { HalfDaysCard } from './half-days-card';
import { SchedulesApi } from './schedules.api';

// UJ-02.S36: the rules for half-days in the settings.

describe('the card of the rules for half-days', () => {
  it('sends only the levels that have a mandatory half-day, also after the last one is taken off', async () => {
    const saved: Partial<SaveScheduleSettingsRequest>[] = [];
    const settings = ScheduleSettings.fromPartial({
      minHalfDays: 5,
      version: 3n,
      levels: [
        { levelId: 'k', name: 'Kindergarten', mandatory: '0000000000' },
        { levelId: 'p', name: 'Primarschule', mandatory: '0000000010' },
        { levelId: 'o', name: 'Orientierungsschule', mandatory: '1000000000' },
      ],
    });
    TestBed.overrideComponent(HalfDaysCard, {
      set: {
        providers: [
          {
            provide: SchedulesApi,
            useValue: {
              changes: signal(0),
              settings: () => Promise.resolve(settings),
              saveSettings: (r: Partial<SaveScheduleSettingsRequest>) => {
                saved.push(r);
                return Promise.resolve({ settings, savedAt: undefined });
              },
            },
          },
        ],
      },
    });
    const i18n = TestBed.inject(I18n);
    await i18n.use('de-CH');
    await i18n.register('settings', settingsDictionary);
    const fixture = TestBed.createComponent(HalfDaysCard);
    const el: HTMLElement = fixture.nativeElement;
    const at = (id: string) => el.querySelector<HTMLElement>(`[data-e2e="settings.halfDays.${id}"]`);
    await vi.waitFor(() => {
      fixture.detectChanges();
      expect(at('edit')).not.toBeNull();
    });
    at('edit')!.click();
    fixture.detectChanges();
    // Monday morning of the Orientierungsschule is no longer mandatory.
    const levels = el.querySelectorAll<HTMLElement>('[data-e2e="settings.halfDays.level"]');
    levels[2]!.querySelector<HTMLElement>('[data-index="0"]')!.click();
    fixture.detectChanges();
    at('save')!.click();
    await vi.waitFor(() => expect(saved).toHaveLength(1));
    expect(saved[0]!.levels!.map((l) => [l.levelId, l.mandatory])).toEqual([['p', '0000000010']]);
  });
});
