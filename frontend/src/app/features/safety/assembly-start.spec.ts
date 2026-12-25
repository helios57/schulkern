import { signal } from '@angular/core';
import { TestBed } from '@angular/core/testing';
import { ActivatedRoute, convertToParamMap, provideRouter } from '@angular/router';
import { of } from 'rxjs';
import { EvacuationKind } from '../../../gen/schulkern/safety/v1/evacuation';
import { MissingCase } from '../../../gen/schulkern/safety/v1/missing';
import { I18n } from '../../core/i18n/i18n';
import { AlarmApi } from './alarm.api';
import { AlarmDesk } from './alarm-desk';
import { alarmDictionary } from './alarm.i18n';
import { AssemblyStartPage } from './assembly-start.page';
import { attendanceDictionary } from './attendance.i18n';
import { CaseCard } from './case-card';
import { MissingApi } from './missing.api';
import { missingDictionary } from './missing.i18n';

describe('the pages of an alarm when something is not known', () => {
  const texts = async () => {
    const i18n = TestBed.inject(I18n);
    await i18n.use('de-CH');
    await Promise.all([
      i18n.register('alarm', alarmDictionary),
      i18n.register('attendance', attendanceDictionary),
      i18n.register('missing', missingDictionary),
    ]);
  };

  it('starts an emergency at a known site at once, and anywhere once the lists have failed, with a word', async () => {
    for (const site of ['lernwil', '']) {
      TestBed.resetTestingModule();
      let fail: (error: Error) => void = () => undefined;
      const started: string[] = [];
      const desk = {
        connected: signal(true),
        lists: signal(undefined),
        all: signal([]),
        attach: () => undefined,
        start: async (kind: EvacuationKind, siteId: string) => {
          started.push(`${kind} ${siteId}`);
          return { id: 'a', emergencyRuns: false };
        },
      };
      const api = {
        changes: signal(0),
        running: () => Promise.resolve({ running: [], open: [] }),
        lists: () => new Promise((_, reject) => (fail = reject)),
      };
      TestBed.configureTestingModule({
        providers: [
          provideRouter([{ path: '**', children: [] }]),
          { provide: ActivatedRoute, useValue: { queryParamMap: of(convertToParamMap(site ? { site } : {})) } },
          { provide: AlarmApi, useValue: api },
          { provide: AlarmDesk, useValue: desk },
        ],
      });
      await texts();
      const fixture = TestBed.createComponent(AssemblyStartPage);
      const at = (id: string) =>
        (fixture.nativeElement as HTMLElement).querySelector<HTMLButtonElement>(`[data-e2e="${id}"]`);
      await fixture.whenStable();
      expect(at('alarm.start.emergency')!.disabled).toBe(site === '');
      fail(new Error('gone'));
      await vi.waitFor(() => expect(at('alarm.start.unread')).not.toBeNull());
      expect(at('alarm.start.unread')!.textContent).toContain('Du kannst trotzdem starten.');
      at('alarm.start.emergency')!.click();
      expect(started).toEqual([`${EvacuationKind.EVACUATION_KIND_EMERGENCY} ${site}`]);
    }
  });

  it('says that nobody of the parents could be reached, and never that they know', async () => {
    TestBed.configureTestingModule({
      providers: [provideRouter([]), { provide: MissingApi, useValue: { changes: signal(0) } }],
    });
    await texts();
    const fixture = TestBed.createComponent(CaseCard);
    const missing = { id: 'c', fullName: 'Julia Widmer', className: '5./6. Klasse', since: '14:21', drill: true };
    fixture.componentRef.setInput(
      'case',
      MissingCase.fromPartial({ ...missing, parentsWait: true, nobodyReached: true, mayTell: true }),
    );
    await fixture.whenStable();
    const { textContent } = fixture.nativeElement as HTMLElement;
    expect(textContent).toContain('Julia Widmer: Niemand von den Eltern konnte benachrichtigt werden');
    expect(textContent).toContain('Ruf die Eltern jetzt an.');
    expect(textContent).not.toContain('wissen es noch nicht');
  });
});
