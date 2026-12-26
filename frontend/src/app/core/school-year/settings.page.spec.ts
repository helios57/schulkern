import { signal } from '@angular/core';
import { TestBed } from '@angular/core/testing';
import { provideRouter } from '@angular/router';
import { GrpcError, GrpcStatus } from 'nggorpc';
import { YearCoachRule, YearPreparation, YearSettings } from '../../../gen/schulkern/core/v1/school_year';
import { I18n } from '../i18n/i18n';
import { OfficeTodos } from '../people/office-todos';
import { peopleDictionary } from '../people/people.i18n';
import { SchoolYearApi } from './school-year.api';
import { schoolYearDictionary } from './school-year.i18n';
import { YearSettingsPage } from './settings.page';
import { YearTodo } from './todo.row';

// REQ-CUST-GOV-063, REQ-CUST-ACAD-082; UJ-07.S24, S34.

async function texts() {
  const i18n = TestBed.inject(I18n);
  await i18n.use('de-CH');
  await i18n.register('schoolyear', schoolYearDictionary);
  await i18n.register('people', peopleDictionary);
}

describe('the settings of the preparation', () => {
  async function render(wait = 30) {
    const changes = signal(0);
    let settings: YearSettings = {
      lastGrade: 11,
      coachOnLevelChange: YearCoachRule.YEAR_COACH_RULE_KEEP,
      checkWeeks: true,
      releaseWaitMinutes: wait,
    };
    const finish = [55, 55, 55, 51, 48, 45, 40, 36, 31, 27, 18, 9, 1];
    const saveSettings = vi.fn((now: YearSettings, was: YearSettings) => {
      if (JSON.stringify(was) !== JSON.stringify(settings))
        return Promise.reject(new GrpcError(GrpcStatus.ABORTED, 'stale'));
      settings = now;
      return Promise.resolve();
    });
    const api = { changes, settings: () => Promise.resolve({ settings, finish }), saveSettings };
    TestBed.configureTestingModule({ providers: [provideRouter([]), { provide: SchoolYearApi, useValue: api }] });
    await texts();
    const fixture = TestBed.createComponent(YearSettingsPage);
    const el: HTMLElement = fixture.nativeElement;
    await fixture.whenStable();
    const at = (id: string) => el.querySelector<HTMLElement>(`[data-e2e="schoolyear.settings.${id}"]`)!;
    const text = (id: string) => at(id).textContent!.replace(/\s+/g, ' ').trim();
    const pick = async (id: string, value: number) => {
      (at(id) as HTMLSelectElement).value = String(value);
      at(id).dispatchEvent(new Event('change'));
      await fixture.whenStable();
    };
    const press = async (id: string) => {
      at(id).click();
      await fixture.whenStable();
    };
    const other = async (change: Partial<YearSettings>) => {
      settings = { ...settings, ...change };
      changes.update((n) => n + 1);
      await fixture.whenStable();
    };
    return { at, text, pick, press, other, saveSettings };
  }

  it('says what a last grade means before it is saved, and saves only a change', async () => {
    const p = await render();
    expect((p.at('save') as HTMLButtonElement).disabled).toBe(true);
    expect(p.text('finish')).toBe('Damit schliessen 9 Kinder die Schule ab.');
    await p.pick('lastGrade', 12);
    expect(p.text('finish')).toBe('Damit schliesst 1 Kind die Schule ab.');
    await p.pick('lastGrade', 8);
    expect(p.text('finish')).toBe('Damit schliessen 31 Kinder die Schule ab.');
    await p.pick('coach', YearCoachRule.YEAR_COACH_RULE_OPEN);
    await p.press('weeks');
    await p.press('save');
    expect(p.saveSettings.mock.calls[0]![0]).toEqual({
      lastGrade: 8,
      coachOnLevelChange: YearCoachRule.YEAR_COACH_RULE_OPEN,
      checkWeeks: false,
      releaseWaitMinutes: 30,
    });
    expect(p.text('saved')).toContain('Gespeichert.');
    expect((p.at('save') as HTMLButtonElement).disabled).toBe(true);
  });

  it('keeps what she typed when somebody else saves, and saves nothing over it', async () => {
    vi.spyOn(console, 'warn').mockImplementation(() => undefined);
    const p = await render(45);
    expect((p.at('wait') as HTMLSelectElement).selectedOptions[0]!.text.trim()).toBe('45 Minuten');
    await p.pick('wait', 0);
    await p.other({ lastGrade: 9 });
    expect((p.at('wait') as HTMLSelectElement).value).toBe('0');
    await p.press('save');
    expect(p.text('failed')).not.toBe('');
    expect((p.at('wait') as HTMLSelectElement).value).toBe('0');
  });
});

describe('the year in preparation on the overview', () => {
  it('is there while something is open, and counts it', async () => {
    const changes = signal(0);
    let open = 2;
    const year = () =>
      YearPreparation.fromPartial({
        name: '2027/28',
        firstDay: { year: 2027, month: 8, day: 16 },
        open: Array.from({ length: open }, (_, i) => ({ id: String(i) })),
      });
    TestBed.overrideComponent(YearTodo, { remove: { providers: [SchoolYearApi] } });
    TestBed.configureTestingModule({
      providers: [
        provideRouter([]),
        OfficeTodos,
        { provide: SchoolYearApi, useValue: { changes, preparation: () => Promise.resolve(year()) } },
      ],
    });
    await texts();
    const fixture = TestBed.createComponent(YearTodo);
    const text = () => (fixture.nativeElement as HTMLElement).textContent!.replace(/\s+/g, ' ').trim();
    await vi.waitFor(() => expect(text()).toContain('Schuljahr 2027/28 freigeben'));
    expect(text()).toContain('In Vorbereitung · 2 Punkte offen · erster Schultag 16.08.2027');
    open = 1;
    changes.set(1);
    await vi.waitFor(() => expect(text()).toContain('1 Punkt offen'));
    open = 0;
    changes.set(2);
    await vi.waitFor(() => expect(text()).toBe(''));
  });
});
