import { Component, input, signal } from '@angular/core';
import { TestBed } from '@angular/core/testing';
import { provideRouter } from '@angular/router';
import { GrpcError, GrpcStatus } from 'nggorpc';
import { afterEach, describe, expect, it } from 'vitest';
import {
  ListYearReportsResponse,
  YearReport,
  YearReportCoachee,
  YearReportReading,
} from '../../../gen/schulkern/learning/v1/year_report';
import {
  SaveYearReportTimelineRequest,
  YearReportTemplate,
} from '../../../gen/schulkern/learning/v1/year_report_template';
import { I18n } from '../../core/i18n/i18n';
import { SessionStore } from '../../core/rpc/session.store';
import { Role } from '../../../gen/schulkern/core/v1/session';
import { CoacheeList } from './coachee-list';
import { Held } from './held';
import { LearningApi } from './learning.api';
import { Leaving } from './leave';
import { PairsCard } from './pairs-card';
import { ReadingPanel } from './reading-panel';
import { YearReportsPage } from './reports.page';
import { SectionNotes } from './section-notes';
import { learningDictionary } from './learning.i18n';
import { StagesForm } from './stages-form';

// *Noch offen* of a coach, the timeline of a template and the second reading (slices 6B.7, 6B.8; REQ-CUST-ACAD-073, -074; UJ-02.S89-S91, E85): what is missing in words, one reminder per
// field, and a day that is out of order stays in its field with the reason.

@Component({
  imports: [CoacheeList, PairsCard, ReadingPanel, SectionNotes, StagesForm, YearReportsPage],
  template: `
    @if (coachees(); as c) {
      <sk-yr-coachees [coachees]="c" />
    }
    @if (report(); as r) {
      <sk-yr-reading [held]="r" [report]="r.value()!" />
      <sk-yr-notes [held]="r" [report]="r.value()!" sectionId="s1" />
      <sk-yr-notes [held]="r" [report]="r.value()!" />
    }
    @if (pairs(); as p) {
      <sk-yr-pairs [held]="p" [template]="p.value()!" />
    }
    @if (overview()) {
      <sk-yr-reports-page />
    }
    @if (held(); as h) {
      <sk-yr-stages [held]="h" [template]="h.value()!" />
    }
  `,
})
class Host {
  readonly coachees = input<YearReportCoachee[]>();
  readonly held = input<Held<YearReportTemplate>>();
  readonly pairs = input<Held<YearReportTemplate>>();
  readonly report = input<Held<YearReport>>();
  readonly overview = input(false);
}

async function render(api: object, inputs: Record<string, unknown>) {
  TestBed.configureTestingModule({
    providers: [
      provideRouter([]),
      { provide: LearningApi, useValue: api },
      { provide: SessionStore, useValue: { view: signal(Role.ROLE_SCHOOL_ADMIN) } },
      { provide: Leaving, useValue: { mayLeave: () => Promise.resolve(true) } },
    ],
  });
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
      // As the server: the day goes with a stage that is not used.
      const stages = r.stages.map((s) => (s.used ? s : { ...s, dueOn: undefined }));
      now = { ...now, opensOn: r.opensOn, stages, remindDays: r.remindDays };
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
    // The date of the reports is a day or a month (slice 9B.51).
    const dated = page.at('yr.timeline.dated') as HTMLInputElement;
    await page.type(dated, 'im Sommer');
    expect(page.at('yr.timeline.dated.error')).toBeDefined();
    await page.type(dated, '7.2027');
    expect(page.sent.at(-1)!.dated).toEqual({ day: { year: 2027, month: 7, day: 1 }, monthOnly: true });
    page.all<HTMLInputElement>('yr.timeline.used')[1]!.click();
    await page.settle();
    expect(page.sent.at(-1)!.stages[2]!.used).toBe(true);
    // Off and on again: the first stage asks for a new day, also instead of one that was typed and refused.
    await page.type(page.due()[0]!, 'bald');
    const first = () => page.all<HTMLInputElement>('yr.timeline.used')[0]!;
    first().click();
    await page.settle();
    first().click();
    await page.settle();
    expect(page.due()[0]!.value).toBe('');
    expect(page.at('yr.timeline.due.error')).toBeUndefined();
  });
});

describe('the second reading of a report', () => {
  async function report(reading: Partial<YearReportReading>, canFinish: boolean, fails: boolean | Error = false) {
    const sent: unknown[][] = [];
    const api = Object.fromEntries(
      ['handOn', 'closeReading', 'reopenReading', 'saveNote', 'tickNote'].map((name) => [
        name,
        (...args: unknown[]) => {
          sent.push([name, ...args]);
          return fails ? Promise.reject(fails === true ? new Error('no connection') : fails) : Promise.resolve();
        },
      ]),
    );
    const held = new Held<YearReport>(() =>
      Promise.resolve(
        YearReport.fromPartial({
          studentId: 'julia',
          academicYearId: 'y1',
          coachName: 'Daniel Ryser',
          canFinish,
          sections: [{ sectionId: 's1', title: 'Lernen' }, { sectionId: 's2' }],
          reading: { readerName: 'Petra Lang', due: { year: 2027, month: 6, day: 21 }, ...reading },
        }),
      ),
    );
    await held.reload();
    return { ...(await render(api, { report: held })), sent };
  }
  const notes = [
    {
      noteId: 'n1',
      sectionId: 's1',
      text: 'Ein Beispiel?',
      byName: 'Petra Lang',
      done: false,
      mine: true,
      sectionTitle: 'Lernen',
    },
    {
      noteId: 'n2',
      sectionId: 'gone',
      text: 'Kürzer.',
      byName: 'Petra Lang',
      done: true,
      mine: false,
      sectionTitle: 'Schluss',
    },
  ];

  it('is handed on by the coach, who ticks the notes afterwards, also one whose section is gone', async () => {
    const page = await report({}, true);
    expect(page.at('yr.reading.next')!.textContent).toContain('Petra Lang liest deine Berichte, bis 21.06.2027.');
    page.at('yr.reading.give')!.click();
    await page.settle();
    expect(page.sent).toEqual([['handOn', 'julia', 'y1', 0]]);
    TestBed.resetTestingModule();

    const read = await report({ readOn: { year: 2027, month: 6, day: 15 }, notes }, true);
    expect(read.at('yr.reading.read')!.textContent).toContain(
      'Petra Lang hat am 15.06.2027 gegengelesen. 2 Bemerkungen.',
    );
    expect(read.all('yr.note.shown').map((x) => x.textContent)).toEqual(['Ein Beispiel?', 'Kürzer.']);
    read.at('yr.note.done')!.click();
    await read.settle();
    expect(read.sent).toEqual([['tickNote', 'julia', 'y1', 'n1', true]]);
  });

  it('lets the reader write a note and close, and keeps her words when that fails', async () => {
    const page = await report({ mine: true, withReader: true, notes }, false, true);
    // The other one is of the reader before her: she cannot take it out.
    expect([page.all('yr.note').length, page.all('yr.note.remove').length]).toEqual([2, 1]);
    expect((page.at('yr.note.done') as HTMLInputElement).disabled).toBe(true);
    const text = page.at('yr.note.text') as HTMLTextAreaElement;
    text.value = 'x'.repeat(1001);
    text.dispatchEvent(new Event('input'));
    await page.settle();
    expect((page.at('yr.note.save') as HTMLButtonElement).disabled).toBe(true);
    text.value = 'Mehr dazu.';
    text.dispatchEvent(new Event('input'));
    await page.settle();
    page.at('yr.note.save')!.click();
    await page.settle();
    expect(page.sent[0]![1]).toMatchObject({ noteId: '', sectionId: 's1', text: 'Mehr dazu.' });
    expect(text.value).toBe('Mehr dazu.');
    expect(page.at('yr.reading.error')).toBeDefined();
    page.at('yr.note.remove')!.click();
    page.at('yr.reading.done')!.click();
    await page.settle();
    page.at('yr.reading.ask.go')!.click();
    await page.settle();
    expect(page.sent.slice(1).map((s) => s[0])).toEqual(['saveNote', 'closeReading']);
    expect(text.value).toBe('Mehr dazu.');
  });

  it('asks before the reading ends: who is told, and that a note is not saved', async () => {
    const page = await report({ mine: true, withReader: true, tells: ['Daniel Ryser'] }, false);
    const primary = (id: string) => page.at(id)!.classList.contains('sk-btn--primary');
    expect([primary('yr.note.save'), primary('yr.reading.done')]).toEqual([false, true]);
    page.at('yr.reading.done')!.click();
    await page.settle();
    expect(page.sent).toEqual([]);
    expect(page.at('yr.reading.ask')!.textContent).toContain('Daniel Ryser wird informiert.');
    expect(page.at('yr.reading.ask.unsaved')).toBeUndefined();
    page.at('yr.reading.ask.cancel')!.click();
    await page.settle();
    const text = page.at('yr.note.text') as HTMLTextAreaElement;
    text.value = 'Halb';
    text.dispatchEvent(new Event('input'));
    await page.settle();
    expect([primary('yr.note.save'), primary('yr.reading.done')]).toEqual([true, false]);
    page.at('yr.reading.done')!.click();
    await page.settle();
    expect(page.at('yr.reading.ask.unsaved')).toBeDefined();
    page.at('yr.reading.ask.go')!.click();
    await page.settle();
    expect(page.sent).toEqual([['closeReading', 'julia', 'y1']]);
  });

  it('is taken up again while the coach did nothing, else it says what is possible', async () => {
    const done = { readByMe: true, readOn: { year: 2027, month: 6, day: 15 }, tells: ['Daniel Ryser', 'Ruth Ammann'] };
    const page = await report({ ...done, canReopen: true }, false);
    expect(page.at('yr.reading.byMe')!.textContent).toContain('Du hast am 15.06.2027 gegengelesen.');
    expect(page.at('yr.reading')!.textContent).toContain('Daniel Ryser und Ruth Ammann werden informiert.');
    page.at('yr.reading.reopen')!.click();
    await page.settle();
    expect(page.sent).toEqual([['reopenReading', 'julia', 'y1']]);
    TestBed.resetTestingModule();
    const over = await report(done, false);
    expect(over.at('yr.reading.reopen')).toBeUndefined();
    expect(over.at('yr.reading.over')!.textContent).toContain('Der Coach kann ihn dir nochmals zum Gegenlesen geben.');
    TestBed.resetTestingModule();
    const late = await report(
      { ...done, canReopen: true },
      false,
      new GrpcError(GrpcStatus.FAILED_PRECONDITION, 'changed_since'),
    );
    late.at('yr.reading.reopen')!.click();
    await late.settle();
    expect(late.at('yr.reading.error')!.textContent).toContain('Am Bericht wurde seither weitergearbeitet.');
  });

  it('says to everyone else with whom it is, and that nobody reads', async () => {
    const page = await report({ withReader: true }, false);
    expect(page.at('yr.reading.with')!.textContent).toContain('Beim Gegenlesen: Petra Lang, bis 21.06.2027.');
    expect(page.at('yr.reading.give')).toBeUndefined();
    TestBed.resetTestingModule();
    const nobody = await report({ readerName: '' }, true);
    expect(nobody.at('yr.reading.nobody')).toBeDefined();
    expect(nobody.at('yr.reading.give')).toBeUndefined();
  });
});

describe('who reads the reports of a coach', () => {
  it('offers the teachers but the coach, names who left, and goes back when somebody else chose', async () => {
    const sent: unknown[] = [];
    const held = new Held<YearReportTemplate>(() =>
      Promise.resolve(
        YearReportTemplate.fromPartial({
          templateId: 't1',
          pairs: [
            { coachUserId: 'daniel', coachName: 'Daniel Ryser' },
            { coachUserId: 'petra', coachName: 'Petra Lang', readerUserId: 'old', readerName: 'Eva Alt' },
          ],
        }),
      ),
    );
    await held.reload();
    const person = (userId: string, name: string, teacher = true) => ({ userId, name, teacher });
    const api = {
      people: () =>
        Promise.resolve({
          people: [person('daniel', 'Daniel Ryser'), person('petra', 'Petra Lang'), person('c', 'Claudia', false)],
        }),
      savePair: (r: unknown) => {
        sent.push(r);
        return Promise.reject(new GrpcError(GrpcStatus.ABORTED, 'stale'));
      },
    };
    const page = await render(api, { pairs: held });
    const [first, second] = page.all<HTMLSelectElement>('yr.pair.reader');
    const names = (x: HTMLSelectElement) => [...x.options].map((o) => o.text);
    expect(names(first!)).toEqual(['Noch niemand', 'Petra Lang']);
    expect(names(second!)).toEqual(['Noch niemand', 'Eva Alt', 'Daniel Ryser']);
    expect(page.at('yr.pair.gone')!.textContent).toContain('Eva Alt ist nicht mehr da.');
    expect(page.at('yr.pairs.missing')!.textContent).toContain('Ohne Gegenlesen: Daniel Ryser und Petra Lang');
    first!.value = 'petra';
    first!.dispatchEvent(new Event('change'));
    await page.settle();
    expect(sent).toEqual([{ templateId: 't1', coachUserId: 'daniel', readerUserId: 'petra', seenUserId: '' }]);
    expect(page.at('yr.pairs.error')).toBeDefined();
    expect(first!.value).toBe('');
  });
});

describe('the overview by stage', () => {
  it('counts the stages, keeps who left apart, and says who has no coach', async () => {
    const row = (studentId: string, more: object) => ({
      studentId,
      name: studentId,
      templateId: 't',
      canOpen: true,
      ...more,
    });
    const list = ListYearReportsResponse.fromPartial({
      academicYearId: 'y1',
      yearName: '2026/27',
      templates: [
        {
          templateId: 't',
          levelName: 'Mittelstufe',
          stages: [
            { stage: 1, used: false },
            { stage: 2, used: true, name: 'Schreiben', dueOn: { year: 2027, month: 6, day: 14 } },
            { stage: 3, used: true },
            { stage: 4, used: true },
          ],
        },
      ],
      reports: [
        row('Julia', { stage: 2, overdue: true, missing: ['Ziele', 'Kochen (Ruth Ammann)'], readerName: 'Petra Lang' }),
        row('Laura', { stage: 2, noCoach: true }),
        row('Emma', { stage: 4, finished: true }),
        row('Marco', { leftOn: { year: 2027, month: 5, day: 14 }, coachName: 'Daniel Ryser' }),
      ],
    });
    const none = signal(0);
    const page = await render(
      { list: () => Promise.resolve(list), changes: none, reports: none, modules: none, opened: '' },
      { overview: true },
    );
    expect(page.all('yr.stage').map((x) => x.textContent.replace(/\s+/g, ' ').trim())).toEqual([
      'Schreiben2bis 14.06.2027',
      'Gegenlesen0',
      'Fertig1',
    ]);
    expect(page.all('yr.row.name').map((x) => x.textContent)).toEqual(['Julia', 'Laura', 'Emma']);
    expect(page.all('yr.row.missing')[0]!.textContent.trim()).toBe('Ziele, Kochen (Ruth Ammann)');
    expect(page.at('yr.noCoach')!.textContent).toContain('Laura');
    expect(page.at('yr.gone.row')!.textContent).toContain('bis 14.05.2027 · Coach Daniel Ryser');
    expect(page.at('yr.gone.open')!.textContent).toContain('Bericht trotzdem schreiben');
  });
});
