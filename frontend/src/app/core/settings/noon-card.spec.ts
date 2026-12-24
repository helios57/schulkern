import { signal } from '@angular/core';
import { TestBed } from '@angular/core/testing';
import { SchoolSettings } from '../../../gen/schulkern/core/v1/settings';
import { I18n } from '../i18n/i18n';
import { NoonCard, crossing } from './noon-card';
import { SettingsApi } from './settings.api';
import { settingsDictionary } from './settings.i18n';

describe('NoonCard', () => {
  it('keeps a time that is typed while another one is saved, for the next save', async () => {
    const settings = signal(SchoolSettings.fromPartial({ noon: '12:00' }));
    const sent: string[] = [];
    let answer: () => void = () => undefined;
    const save = (r: { section: { noon: string } }) => {
      sent.push(r.section.noon);
      return new Promise((resolve) => {
        answer = () => {
          settings.update((s) => ({ ...s, noon: r.section.noon }));
          resolve({ savedAt: new Date('2027-01-11T08:00:00Z') });
        };
      });
    };
    TestBed.configureTestingModule({
      providers: [{ provide: SettingsApi, useValue: { settings, save, load: () => Promise.resolve() } }],
    });
    const i18n = TestBed.inject(I18n);
    await i18n.use('de-CH');
    await i18n.register('settings', settingsDictionary);
    const fixture = TestBed.createComponent(NoonCard);
    fixture.autoDetectChanges();
    const el: HTMLElement = fixture.nativeElement;
    const at = (id: string) => el.querySelector<HTMLInputElement>(`[data-e2e="tw.noon.${id}"]`);
    const settle = async () => {
      for (let i = 0; i < 4; i++) await fixture.whenStable();
    };
    const type = async (text: string) => {
      at('at')!.value = text;
      at('at')!.dispatchEvent(new Event('input'));
      await settle();
    };
    await settle();
    at('edit')!.click();
    await settle();
    await type('12:10');
    at('save')!.click();
    await settle();
    expect(at('at')!.closest('[inert]')).toBeNull();
    await type('12:20');
    answer();
    await settle();
    expect(at('at')!.value).toBe('12:20');
    at('save')!.click();
    await settle();
    answer();
    await settle();
    expect(sent).toEqual(['12:10', '12:20']);
    expect(at('value')!.textContent).toBe('12:20');
  });
});

describe('the lessons over noon', () => {
  const day = (n: number) => ['', 'Mo', 'Di', 'Mi'][n]!;
  const window = (gridId: string, weekday: number, startsAt: string, endsAt: string) => ({
    gridId,
    weekday,
    startsAt,
    endsAt,
  });
  const windows = [
    window('a', 1, '10:20', '12:00'),
    window('a', 1, '12:00', '13:30'),
    window('a', 2, '11:20', '12:10'),
    window('a', 3, '11:30', '12:30'),
    window('b', 2, '11:55', '12:45'),
  ];

  it('names those that begin before it and end after it, by grid from two on', () => {
    const one = SchoolSettings.fromPartial({
      timeGrids: [{ id: 'a', name: 'Standard' }],
      timeWindows: windows.slice(0, 4),
    });
    expect(crossing(one, '12:00', day)).toEqual(['Di 11:20–12:10, Mi 11:30–12:30']);
    expect(crossing(one, '11:20', day)).toEqual(['Mo 10:20–12:00']);
    const two = SchoolSettings.fromPartial({
      timeGrids: [
        { id: 'a', name: 'Standard' },
        { id: 'b', name: 'Oberstufe' },
      ],
      timeWindows: windows,
    });
    expect(crossing(two, '12:00', day)).toEqual([
      'Standard: Di 11:20–12:10, Mi 11:30–12:30',
      'Oberstufe: Di 11:55–12:45',
    ]);
    expect(crossing(two, '', day)).toEqual([]);
  });
});
