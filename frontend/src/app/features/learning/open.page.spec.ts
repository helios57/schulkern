import { signal } from '@angular/core';
import { TestBed } from '@angular/core/testing';
import { provideRouter } from '@angular/router';
import { afterEach, describe, expect, it } from 'vitest';
import { Role } from '../../../gen/schulkern/core/v1/session';
import { ListOpenFieldsResponse } from '../../../gen/schulkern/learning/v1/year_report';
import { YearReportBlockKind } from '../../../gen/schulkern/learning/v1/year_report_template';
import { I18n } from '../../core/i18n/i18n';
import { peopleDictionary } from '../../core/people/people.i18n';
import { SessionStore } from '../../core/rpc/session.store';
import { LearningApi } from './learning.api';
import { learningDictionary } from './learning.i18n';
import { Leaving } from './leave';
import { OpenFieldsPage } from './open.page';

// *Noch offen* with the search of every list with people (UJ-17.S172; REQ-CUST-GOV-078): it hides whom it does not find, never whom she writes about.

describe('the open fields of a teacher', () => {
  afterEach(() => TestBed.inject(LearningApi) && document.body.replaceChildren());

  it('keeps the child she writes about in its place whatever she searches for, and counts only whom the search finds', async () => {
    const child = (name: string) => ({
      studentId: name,
      name,
      className: '5./6. Klasse',
      field: {
        key: { blockId: 'b' },
        kind: YearReportBlockKind.YEAR_REPORT_BLOCK_KIND_FREE_TEXT,
        name: 'Text',
        maxLength: 60,
      },
    });
    const answer = ListOpenFieldsResponse.fromPartial({
      academicYearId: 'y1',
      open: 2,
      coachees: [{ studentId: 'Julia', name: 'Julia', className: '5./6. Klasse' }],
      groups: [{ title: 'Deutsch', due: { year: 2027, month: 5, day: 31 }, children: [child('Julia'), child('Nora')] }],
    });
    TestBed.configureTestingModule({
      providers: [
        provideRouter([]),
        Leaving,
        {
          provide: LearningApi,
          useValue: {
            changes: signal(0),
            reports: signal(0),
            modules: signal(0),
            connects: signal(0),
            connected: signal(true),
            openFields: () => Promise.resolve(answer),
          },
        },
        { provide: SessionStore, useValue: { me: signal({ userId: 'daniel' }), view: signal(Role.ROLE_TEACHER) } },
      ],
    });
    const i18n = TestBed.inject(I18n);
    await i18n.use('de-CH');
    await i18n.register('learning', learningDictionary);
    await i18n.register('people', peopleDictionary);
    const fixture = TestBed.createComponent(OpenFieldsPage);
    const el: HTMLElement = fixture.nativeElement;
    document.body.append(el);
    const settle = async () => {
      for (let round = 0; round < 8; round++) {
        fixture.detectChanges();
        for (let i = 0; i < 16; i++) await Promise.resolve();
      }
    };
    const set = async (box: HTMLInputElement | HTMLTextAreaElement, text: string) => {
      box.focus();
      box.value = text;
      box.dispatchEvent(new Event('input'));
      await settle();
    };
    const shown = () =>
      [...el.querySelectorAll<HTMLElement>('[data-e2e="yo.child"]')]
        .filter((c) => c.style.display !== 'none')
        .map((c) => c.dataset['name']);
    await settle();
    expect(shown()).toEqual(['Julia', 'Nora']);
    // issue 549: the class stands apart from the name; the day has a line of its own, and her coachees come first.
    const heading = el.querySelector('[data-e2e="yo.child"] h3')!;
    expect(heading.textContent.replace(/\s+/g, ' ').trim()).toBe('Julia · 5./6. Klasse');
    expect(el.querySelector('[data-e2e="yo.due"]')!.textContent).toContain('Deine Felder bis 31.05.2027');
    expect(el.querySelector('[data-e2e="yo.sub"]')!.textContent).not.toContain('Deine Felder');
    const [mine, group] = ['yo.coachees', 'yo.child'].map((id) => el.querySelector(`[data-e2e="${id}"]`)!);
    expect(mine!.compareDocumentPosition(group!) & Node.DOCUMENT_POSITION_FOLLOWING).toBeTruthy();
    await set(el.querySelector<HTMLTextAreaElement>('[data-name="Julia"] textarea')!, 'x'.repeat(61)); // too long to be saved
    await set(el.querySelector<HTMLInputElement>('[data-e2e="search"]')!, 'nora');
    expect(shown()).toEqual(['Julia', 'Nora']);
    expect(el.querySelector('[data-e2e="search.found"]')!.textContent.trim()).toBe('1 von 2');
  });
});
