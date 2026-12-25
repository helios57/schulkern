import { signal } from '@angular/core';
import { TestBed } from '@angular/core/testing';
import { provideRouter } from '@angular/router';
import { LevelEvaluationMode, OfferingFeedback, YearSummary } from '../../../../gen/schulkern/epochs/v1/evaluation';
import { I18n } from '../../../core/i18n/i18n';
import { epochsDictionary } from '../epochs.i18n';
import { EvaluationApi } from '../evaluation/evaluation.api';
import { FeedbackPanel } from './feedback.panel';

// REQ-CUST-GOV-078: a search never takes away a row in which something is not saved.
it('keeps the row with sentences that are too long to save, and the one with an open year summary', async () => {
  const api = {
    changes: signal(0),
    connects: signal(0),
    follow: () => signal(0),
    summary: () => Promise.resolve(YearSummary.fromPartial({})),
  };
  TestBed.configureTestingModule({ providers: [provideRouter([]), { provide: EvaluationApi, useValue: api }] });
  const i18n = TestBed.inject(I18n);
  await i18n.use('de-CH');
  await i18n.register('epochs', epochsDictionary);
  const fixture = TestBed.createComponent(FeedbackPanel);
  const mode = LevelEvaluationMode.LEVEL_EVALUATION_MODE_FEEDBACK_YEAR_REPORT;
  fixture.componentRef.setInput(
    'feedback',
    OfferingFeedback.fromPartial({
      offeringId: 'o',
      canWrite: true,
      rows: ['Lara Wenger', 'Leo Keller', 'Mia Roth'].map((name) => ({ studentId: name, name, mode })),
    }),
  );
  const el = fixture.nativeElement as HTMLElement;
  const all = <T extends HTMLElement>(id: string) => [...el.querySelectorAll<T>(`[data-e2e="${id}"]`)];
  const names = () => all('fb.row.name').map((e) => e.textContent);
  const type = async (id: string, text: string) => {
    const field = all<HTMLInputElement>(id)[0]!;
    field.value = text;
    field.dispatchEvent(new Event('input'));
    await fixture.whenStable();
  };
  await fixture.whenStable();
  await type('search', 'keller');
  expect(names()).toEqual(['Leo Keller']);
  await type('search', '');
  await type('fb.row.text', 'a'.repeat(401));
  all('fb.summary')[2]!.click();
  await fixture.whenStable();
  await type('search', 'keller');
  expect(names()).toEqual(['Lara Wenger', 'Leo Keller', 'Mia Roth']);
  expect(all<HTMLTextAreaElement>('fb.row.text')[0]!.value).toHaveLength(401);
  expect(all('search.found')[0]!.textContent).toBe('1 von 3');
});
