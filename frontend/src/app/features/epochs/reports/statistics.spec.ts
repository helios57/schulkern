import { ListSearch } from '../../../core/lists/search';
import { foundIn, summarize } from './found';
import { describe, expect, it } from 'vitest';
import {
  ReportState,
  Statistics,
  SubjectGroup,
  SubjectStatistics,
  TargetStanding,
} from '../../../../gen/schulkern/epochs/v1/reports';
import type { I18n } from '../../../core/i18n/i18n';
import texts from '../../../../i18n/de-CH/reports.json';
import { coachLabel, feedbackRows, groupTiles, personRows, subjectRows } from './statistics';

/** The German texts, as the page has them. */
const i18n = {
  locale: () => 'de-CH',
  t: (key: string, params: Record<string, string | number> = {}) => {
    const text = (texts as Record<string, string>)[key.replace('reports.', '')] ?? key;
    return text.replace(/\{(\w+)\}/g, (_, name: string) => String(params[name]));
  },
} as unknown as I18n;

const { REPORT_STATE_ENDED: ENDED, REPORT_STATE_RUNNING: RUNNING, REPORT_STATE_PLANNED: PLANNED } = ReportState;

/** Nora below her target, Mael without weekly hours, Leo with feedback. */
const group = (state: ReportState) =>
  Statistics.fromPartial({
    state,
    rows: [
      {
        studentId: 'n',
        name: 'Nora Keller',
        figures: { modules: 14, notCompletedModules: 1, enrolledTenths: 205, completedTenths: 190 },
        target: { minTenths: 220, maxTenths: 240, standing: TargetStanding.TARGET_STANDING_UNDER },
        averageEnrolledTenths: 205,
        averageCompletedTenths: 190,
        averagedEpochs: 1,
        withdrawn: 1,
      },
      {
        studentId: 'm',
        name: 'Mael Wyss',
        figures: { byModules: true, modules: 5, completedModules: 4, openModules: 1 },
      },
    ],
    feedback: [
      { studentId: 'l', name: 'Leo Keller', offerings: 4, written: 3 },
      { studentId: 'j', name: 'Julia Widmer', offerings: 0, written: 0 },
    ],
    summary: {
      students: 2,
      withHours: 1,
      averaged: 1,
      averageCompletedTenths: 190,
      averageEnrolledTenths: 205,
      judged: state === ENDED ? 1 : 0,
      belowTarget: state === ENDED ? ['Nora Keller'] : [],
      notCompletedModules: 1,
      notCompletedStudents: 1,
      openModules: 1,
    },
  });

describe('the figures of those whom a search finds', () => {
  it('adds up everybody as the server does, and those who are found on their own', () => {
    const search = new ListSearch();
    for (const state of [ENDED, RUNNING]) {
      const g = group(state);
      if (state === ENDED) expect(summarize(g.rows, false, state)).toEqual(g.summary);
      expect(foundIn(g, search, false)).toBe(g);
    }
    search.text.set('keller');
    const found = foundIn(group(ENDED), search, false)!;
    expect(found.rows.map((r) => r.name)).toEqual(['Nora Keller']);
    expect(found.feedback.map((r) => r.name)).toEqual(['Leo Keller']);
    expect(found.summary).toMatchObject({ students: 1, withHours: 1, openModules: 0, belowTarget: ['Nora Keller'] });
    search.text.set('wyss');
    expect(foundIn(group(ENDED), search, false)!.summary).toMatchObject({
      students: 1,
      withHours: 0,
      averaged: 0,
      judged: 0,
    });
    // Of a year only those with an epoch in their average count, and it is rounded half up.
    const year = group(RUNNING).rows.map((r) => ({
      ...r,
      figures: { ...r.figures!, byModules: false },
      averageCompletedTenths: 15,
    }));
    expect(summarize([...year, { ...year[0]!, averageCompletedTenths: 16 }], true, RUNNING)).toMatchObject({
      averaged: 2,
      averageCompletedTenths: 16,
    });
    expect(summarize(year, false, PLANNED).judged).toBe(0);
  });
});

describe('the statistics of a coach', () => {
  it('writes a row per coachee, and modules for one without weekly hours', () => {
    const [nora, mael] = personRows(i18n, group(ENDED), false);
    expect(nora).toMatchObject({
      target: '22–24 WS',
      enrolled: '20,5',
      completed: '19',
      beside: '',
      not: '1 Modul',
      withdrawn: '1',
      stand: { key: 'reports.standing.under' },
      track: 85.4,
      fill: 92.7,
      tick: 91.7,
    });
    expect(mael).toMatchObject({
      target: '–',
      enrolled: '–',
      completed: '–',
      beside: '4 von 5 Modulen',
      not: '– · 1 offen',
      withdrawn: '–',
      stand: { key: 'reports.standing.none' },
      track: 100,
      fill: 80,
      tick: undefined,
    });
  });

  it('writes no average while nothing is over or recorded', () => {
    const tile = (more: Partial<NonNullable<Statistics['summary']>>, year: boolean) => {
      const g = group(RUNNING);
      g.summary = { ...g.summary!, averaged: 0, averageCompletedTenths: 0, ...more };
      g.rows[0]!.averagedEpochs = 0;
      const average = groupTiles(i18n, g, year).find((t) => t.key === 'average')!;
      return [average.value, average.unit, average.text, personRows(i18n, g, year)[0]!.beside];
    };
    expect(tile({ averageEnrolledTenths: 0 }, true)).toEqual(['–', '', 'Erst nach der Epoche.', 'bisher']);
    expect(tile({}, false)).toEqual(['–', '', 'Ø 20,5 WS eingeschrieben', 'bisher']);
  });

  it('has no average and no target for a group without weekly hours, now or later', () => {
    const g = group(ENDED);
    g.rows = g.rows.slice(1);
    g.summary = {
      ...g.summary!,
      students: 1,
      withHours: 0,
      averaged: 0,
      averageCompletedTenths: 0,
      averageEnrolledTenths: 0,
      judged: 0,
    };
    const text = (key: string) => groupTiles(i18n, g, true).find((t) => t.key === key)!;
    expect([text('average').value, text('average').text]).toEqual(['–', 'ohne Wochenstunden']);
    expect([text('target').value, text('target').text]).toEqual(['–', 'ohne Wochenstunden']);
  });

  it('says what is only so far, planned, or an average of the year', () => {
    expect(personRows(i18n, group(RUNNING), false)[0]!.beside).toBe('bisher');
    expect(personRows(i18n, group(ENDED), true)[0]!.beside).toBe('Ø 19 pro Epoche');
    const planned = personRows(i18n, group(PLANNED), false);
    expect(planned[0]).toMatchObject({ completed: '–', fill: 0, stand: { key: 'reports.state.planned' } });
    expect(planned[1]!.beside).toBe('5 Module');
  });

  it('names who is below the target, and judges nobody before the end', () => {
    const value = (state: ReportState, year = false) =>
      groupTiles(i18n, group(state), year).map((t) => [t.key, t.value, t.text]);
    expect(value(ENDED)).toEqual([
      ['enrolled', '2', '1 mit Wochenstunden · 1 ohne · dazu 2 mit Rückmeldung'],
      ['average', '19', 'Ø 20,5 WS eingeschrieben'],
      ['target', '1', 'Nora Keller'],
      ['modules', '1', 'bei 1 Coachee · 1 Abschluss offen'],
    ]);
    expect(value(RUNNING)[1]).toEqual(['average', '19', 'bisher · Ø 20,5 WS eingeschrieben']);
    expect(value(RUNNING)[2]).toEqual(['target', '–', 'Erst nach der Epoche.']);
    expect(value(PLANNED)[1]).toEqual(['average', '20,5', 'geplant']);
    expect(groupTiles(i18n, Statistics.fromPartial({ summary: {} }), false)).toEqual([]);
  });

  it('counts the written feedback and never judges it', () => {
    expect(feedbackRows(i18n, group(ENDED).feedback).map((f) => [f.offerings, f.written, f.complete])).toEqual([
      ['4', '3 von 4 geschrieben', false],
      ['–', '–', false],
    ]);
  });

  it('names a coach with the number of coachees and the last day of a deputy', () => {
    const lukas = { userId: 'u', name: 'Lukas Meier', coachees: 10, own: false, deputyUntil: undefined };
    expect(coachLabel(i18n, lukas)).toBe('Lukas Meier (10 Coachees)');
    expect(coachLabel(i18n, { ...lukas, own: true })).toBe('Lukas Meier (10) · meine Coachees');
    expect(coachLabel(i18n, { ...lukas, deputyUntil: { year: 2027, month: 1, day: 8 } })).toBe(
      'Lukas Meier (10) · Vertretung bis 08.01.',
    );
  });
});

describe('the statistics of the school per subject', () => {
  it('counts enrolments, with a dash where there are no weekly hours or no offerings', () => {
    const list = [
      {
        name: 'Deutsch',
        group: SubjectGroup.SUBJECT_GROUP_SUBJECT,
        offerings: 2,
        figures: { modules: 3, completedModules: 2, openModules: 1, enrolledTenths: 45, completedTenths: 30 },
      },
      {
        group: SubjectGroup.SUBJECT_GROUP_NONE,
        offerings: 5,
        figures: { modules: 5, completedModules: 4, notCompletedModules: 1 },
      },
      {
        group: SubjectGroup.SUBJECT_GROUP_SELF,
        figures: { modules: 1, completedModules: 1, enrolledTenths: 15, completedTenths: 15 },
      },
    ].map((s) => SubjectStatistics.fromPartial(s));
    expect(subjectRows(i18n, list)).toEqual([
      { name: 'Deutsch', offerings: '2', enrolments: '3', completed: '2', not: '0 · 1 offen', ws: '3' },
      { name: 'ohne Fach', offerings: '5', enrolments: '5', completed: '4', not: '1', ws: '–' },
      { name: 'Selbstmodule', offerings: '–', enrolments: '1', completed: '1', not: '0', ws: '1,5' },
    ]);
  });
});
