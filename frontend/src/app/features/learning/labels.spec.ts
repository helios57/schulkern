import { GrpcStatus } from 'nggorpc';
import { describe, expect, it } from 'vitest';
import {
  YearReportBegin,
  YearReportBlock,
  YearReportBlockKind,
  YearReportPerson,
  YearReportResponsible,
  YearReportSentence,
} from '../../../gen/schulkern/learning/v1/year_report_template';
import type { I18n } from '../../core/i18n/i18n';
import { blockMeta, languageName, lineProblem, paragraphs, problemText, scopeText } from './labels';

// The words of the year report's screens (slice 6B.2; REQ-CUST-ACAD-069 to -071).

const i18n = { t: (key: string, params?: object) => key + (params ? JSON.stringify(params) : '') } as unknown as I18n;
const refusal = (message: string) => ({ code: GrpcStatus.INVALID_ARGUMENT, message });

describe('what is wrong with a text of a template', () => {
  it('names the unknown placeholder with the nearest one, and the missing third form', () => {
    expect(lineProblem(i18n, 'unknown:{Vornahme}:{Vorname}')).toBe(
      'learning.problem.unknown{"found":"{Vornahme}","nearest":"{Vorname}"}',
    );
    expect(lineProblem(i18n, 'third_form:{ihre/seine}')).toBe('learning.problem.thirdForm{"forms":"{ihre/seine/…}"}');
    expect(lineProblem(i18n, 'first_word:{ihre/seine/Vornames}:Vorname:{ihre/seine/die}')).toBe(
      'learning.problem.firstWord{"word":"Vorname","sample":"{ihre/seine/die}"}',
    );
    expect(lineProblem(i18n, 'brace')).toBe('learning.problem.brace');
    expect(lineProblem(i18n, 'empty')).toBe('learning.problem.empty');
    expect(lineProblem(i18n, 'too_long')).toBe('learning.problem.tooLong');
    expect(lineProblem(i18n, '')).toBe('');
    expect(lineProblem(i18n, 'something')).toBe('learning.failed.save');
  });

  it('stands next to the field, but not for two people at once', () => {
    expect(problemText(i18n, refusal('text:brace'))).toBe('learning.problem.brace');
    expect(problemText(i18n, refusal('too_long:1501:1500'))).toBe('learning.draft.tooLong{"n":1500}');
    expect(problemText(i18n, refusal('title'))).toBe('learning.problem.empty');
    expect(problemText(i18n, refusal('stale'))).toBe('');
  });
});

describe('a block in the list of a template', () => {
  const block = (b: Partial<YearReportBlock>) => blockMeta(i18n, YearReportBlock.create(b));

  it('says its kind, how many sentences it has without the removed ones, and who writes', () => {
    const sentence = (archived: boolean) => YearReportSentence.create({ archived });
    expect(
      block({
        kind: YearReportBlockKind.YEAR_REPORT_BLOCK_KIND_SENTENCE,
        beginsWith: YearReportBegin.YEAR_REPORT_BEGIN_PRONOUN,
        sentences: [sentence(false), sentence(true)],
        responsible: YearReportResponsible.YEAR_REPORT_RESPONSIBLE_COACH,
      }),
    ).toBe('learning.kind.sentence · learning.sentences.one{"n":1} · learning.by.coach');
  });

  it('names the people, or that there is nobody yet', () => {
    const free = {
      kind: YearReportBlockKind.YEAR_REPORT_BLOCK_KIND_FREE_TEXT,
      responsible: YearReportResponsible.YEAR_REPORT_RESPONSIBLE_PEOPLE,
    };
    const people = ['Daniel Ryser', 'Petra Lang'].map((name) => YearReportPerson.create({ name }));
    expect(block({ ...free, people })).toBe('learning.kind.free · Daniel Ryser, Petra Lang');
    expect(block({ ...free, optional: true })).toBe('learning.kind.free · learning.by.nobody · learning.optional');
  });
});

describe('a report as it is read', () => {
  const s = (text: string, heading = '') => ({ text, heading, sentence: true });

  it('runs sentences on in one paragraph and begins a new one for everything else', () => {
    expect(
      paragraphs([
        s('Eins.'),
        s(''),
        s('Zwei.'),
        { text: 'Frei.', heading: '', sentence: false },
        s('Drei.'),
        s('Vier.', 'Titel'),
      ]),
    ).toEqual([
      { heading: '', text: 'Eins. Zwei.' },
      { heading: '', text: 'Frei.' },
      { heading: '', text: 'Drei.' },
      { heading: 'Titel', text: 'Vier.' },
    ]);
  });

  it('names whom a template is for and its language', () => {
    expect(scopeText(i18n, { levelName: 'Mittelstufe', siteName: '' })).toBe('Mittelstufe · learning.allSites');
    expect(languageName(i18n, 'fr-CH')).toBe('learning.language.fr');
    expect(languageName(i18n, 'rm-CH')).toBe('rm-CH');
  });
});
