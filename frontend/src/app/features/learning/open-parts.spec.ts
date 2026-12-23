import { Component, input } from '@angular/core';
import { TestBed } from '@angular/core/testing';
import { provideRouter } from '@angular/router';
import { GrpcError, GrpcStatus } from 'nggorpc';
import { afterEach, describe, expect, it } from 'vitest';
import { YearReportCoachee } from '../../../gen/schulkern/learning/v1/year_report';
import {
  SaveYearReportTimelineRequest,
  YearReportTemplate,
} from '../../../gen/schulkern/learning/v1/year_report_template';
import { I18n } from '../../core/i18n/i18n';
import { CoacheeList } from './coachee-list';
import { Held } from './held';
import { LearningApi } from './learning.api';
import { learningDictionary } from './learning.i18n';
import { StagesForm } from './stages-form';

// *Noch offen* of a coach and the timeline of a template (slice 6B.7; REQ-CUST-ACAD-073; UJ-02.S89, S90): what is missing in words, one reminder per
// field, and a day that is out of order stays in its field with the reason.

@Component({
  imports: [CoacheeList, StagesForm],
  template: `
    @if (coachees(); as c) {
      <sk-yr-coachees [coachees]="c" />
    }
    @if (held(); as h) {
      <sk-yr-stages [held]="h" [template]="h.value()!" />
    }
  `,
})
class Host {
  readonly coachees = input<YearReportCoachee[]>();
  readonly held = input<Held<YearReportTemplate>>();
}

async function render(api: object, inputs: Record<string, unknown>) {
  TestBed.configureTestingModule({ providers: [provideRouter([]), { provide: LearningApi, useValue: api }] });
  const i18n = TestBed.inject(I18n);
  await i18n.use('de-CH');
  await i18n.register('learning', learningDictionary);
  const fixture = TestBed.createComponent(Host);
  for (const [k, v] of Object.entries(inputs)) fixture.componentRef.setInput(k, v);
  const settle = async () => {
    for (let round = 0; round < 6; round++) {
      fixture.detectChanges();
      for (let i = 0; i < 20; i++) await Promise.resolve();
    }
  };
  await settle();
  const el: HTMLElement = fixture.nativeElement;
  const all = <E extends HTMLElement>(id: string) => [...el.querySelectorAll<E>(`[data-e2e="${id}"]`)];
  const type = async (field: HTMLInputElement, text: string) => {
    field.value = text;
    field.dispatchEvent(new Event('input'));
    field.dispatchEvent(new Event('change'));
    await settle();
  };
  return { settle, all, at: (id: string) => all(id)[0], type };
}

afterEach(() => TestBed.resetTestingModule());

describe('the coachees on Noch offen', () => {
  const due = { year: 2027, month: 5, day: 31 };
  const coachee = YearReportCoachee.fromPartial({
    studentId: 'julia',
    name: 'Julia Widmer',
    done: 9,
    total: 12,
    overdue: true,
    academicYearId: 'y1',
    missing: [
      { key: { blockId: 'b1' }, name: 'Deutsch', responsible: ['Petra Lang'], due, overdue: true },
      { key: { blockId: 'b2', itemId: 'm1' }, name: 'Kochen', responsible: ['Ruth Ammann'], due },
      { key: { blockId: 'b2', itemId: 'm1', part: 3 }, name: 'Kochen', responsible: ['Ruth Ammann'], reminded: true },
      { key: { blockId: 'b3' }, name: 'Planen', responsible: ['Daniel Ryser'], mine: true, due },
      { key: { blockId: 'b4' }, name: 'Waldmorgen', responsible: ['Daniel Ryser'], mine: true, feedback: true },
      { key: { blockId: 'b5' }, name: 'Rest' },
    ],
  });

  it('says what is missing, from whom and by when, each field of others once', async () => {
    const page = await render(
      {},
      { coachees: [coachee, YearReportCoachee.fromPartial({ studentId: 'x', name: 'X' })] },
    );
    expect(page.all('yo.mine.missing').map((x) => x.textContent.trim())).toEqual([
      'Es fehlen: Deutsch (Petra Lang), Kochen (Ruth Ammann), Rest, 2 Teile von dir',
      'Alles geschrieben',
    ]);
    expect(page.all('yo.mine.who').map((x) => x.textContent.trim())).toEqual([
      'Petra Lang · fällig 31.05.2027',
      'Ruth Ammann · bis 31.05.2027',
      'Ruth Ammann',
      'du · bis 31.05.2027',
      'du',
      'niemand zuständig',
    ]);
    // One is reminded already, her own ones are written, and nobody is there to be reminded of the last.
    expect([page.all('yo.mine.remind').length, page.all('yo.mine.write').length]).toEqual([2, 2]);
    expect(page.at('yo.mine.write')!.getAttribute('href')).toBe('/year-reports/julia?field=b3');
  });

  it('reminds of a field, and says when it did not work', async () => {
    let answer: Promise<void> = Promise.resolve();
    const sent: unknown[] = [];
    const api = {
      remind: (...args: unknown[]) => {
        sent.push(args);
        return answer;
      },
    };
    const page = await render(api, { coachees: [coachee] });
    page.at('yo.mine.remind')!.click();
    await page.settle();
    expect(sent).toEqual([['julia', 'y1', coachee.missing[0]!.key]]);
    answer = Promise.reject(new GrpcError(GrpcStatus.FAILED_PRECONDITION, 'already_reminded'));
    page.at('yo.mine.remind')!.click();
    await page.settle();
    expect(page.at('yo.mine.error')).toBeUndefined();
    answer = Promise.reject(new GrpcError(GrpcStatus.UNAVAILABLE, ''));
    page.at('yo.mine.remind')!.click();
    await page.settle();
    expect(page.at('yo.mine.error')).toBeDefined();
  });
});

describe('the timeline of a template', () => {
  async function timeline(save: (r: SaveYearReportTimelineRequest) => Promise<unknown>) {
    let now = YearReportTemplate.fromPartial({
      templateId: 't1',
      remindDays: 7,
      opensOn: { year: 2027, month: 5, day: 3 },
      stages: [
        { stage: 1, used: true, dueOn: { year: 2027, month: 5, day: 31 } },
        { stage: 2, used: true },
        { stage: 3, used: false, name: 'Zweitlesen' },
        { stage: 4, used: true },
      ],
    });
    const sent: SaveYearReportTimelineRequest[] = [];
    const held = new Held<YearReportTemplate>(() => Promise.resolve(now));
    await held.reload();
    const saveTimeline = async (r: SaveYearReportTimelineRequest) => {
      sent.push(r);
      await save(r);
      now = { ...now, opensOn: r.opensOn, stages: r.stages, remindDays: r.remindDays };
    };
    const page = await render({ saveTimeline }, { held });
    return { ...page, sent, due: () => page.all<HTMLInputElement>('yr.timeline.due') };
  }

  it('keeps a day out of order in its field, beside the reason, and saves the next one', async () => {
    let refuse = true;
    const page = await timeline(() =>
      refuse ? Promise.reject(new GrpcError(GrpcStatus.INVALID_ARGUMENT, 'order:2:1')) : Promise.resolve(),
    );
    expect(page.due().length).toBe(3); // a stage that is switched off has no day
    await page.type(page.due()[1]!, '20.05.2027');
    expect(page.at('yr.timeline.due.error')!.textContent).toContain('«Verfassen» endet nicht vor «Rückmeldungen».');
    expect(page.due()[1]!.value).toBe('20.05.2027');
    refuse = false;
    await page.type(page.due()[1]!, '14.06.2027');
    expect(page.at('yr.timeline.due.error')).toBeUndefined();
    expect(page.sent.at(-1)!.stages[1]!.dueOn).toEqual({ year: 2027, month: 6, day: 14 });
    expect(page.at('yr.timeline.stages.status')!.textContent).toContain('Gespeichert');
  });

  it('asks nobody about a day or a number that cannot be read, and saves a name and a switch', async () => {
    const page = await timeline(() => Promise.resolve());
    await page.type(page.due()[0]!, 'bald');
    await page.type(page.at('yr.timeline.days') as HTMLInputElement, '31');
    await page.type(page.at('yr.timeline.open') as HTMLInputElement, '');
    expect(page.sent).toEqual([]);
    expect(page.at('yr.timeline.open.error')).toBeDefined();
    await page.type(page.all<HTMLInputElement>('yr.timeline.name')[1]!, 'Texte schreiben');
    // The name in the reader's language is none of the school's own.
    await page.type(page.all<HTMLInputElement>('yr.timeline.name')[0]!, 'Rückmeldungen');
    expect(page.sent.at(-1)!.stages.map((s) => s.name)).toEqual(['', 'Texte schreiben', 'Zweitlesen', '']);
    page.all<HTMLInputElement>('yr.timeline.used')[1]!.click();
    await page.settle();
    expect(page.sent.at(-1)!.stages[2]!.used).toBe(true);
  });
});
