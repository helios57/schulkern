import { SurveyFormOffering, SurveyQuestions, SurveyText } from '../../../../gen/schulkern/epochs/v1/surveys';
import { TEXTS, draftOf, missingLanguages, textProblem } from './settings-draft';
import { answersOf, averageText, commentError, length, starRows, textIn } from './surveys';

const text = (t: Partial<SurveyText>) => SurveyText.fromPartial(t);

describe('the surveys', () => {
  it('shows a text in the language of the reader, else in the first that has one', () => {
    expect(textIn(text({ de: 'Wie war es?', it: 'Com’era?' }), 'it-CH')).toBe('Com’era?');
    expect(textIn(text({ de: 'Wie war es?', it: 'Com’era?' }), 'fr-CH')).toBe('Wie war es?');
    expect(textIn(text({ en: 'How was it?' }), 'de-CH')).toBe('How was it?');
    expect(textIn(undefined, 'de-CH')).toBe('');
  });

  it('writes an average with one decimal or two', () => {
    expect([450, 400, 425, 433, 1000 / 3].map((n) => averageText(Math.round(n), 'de-CH'))).toEqual([
      '4,5',
      '4,0',
      '4,25',
      '4,33',
      '3,33',
    ]);
    expect(averageText(450, 'en')).toBe('4.5');
  });

  it('lists the ratings from 5 to 1 with the longest bar for the most frequent one', () => {
    expect(starRows({ answers: 10, averageHundredths: 450, distribution: [0, 0, 1, 3, 6] })).toEqual([
      { star: 5, n: 6, share: 100 },
      { star: 4, n: 3, share: 50 },
      { star: 3, n: 1, share: 17 },
      { star: 2, n: 0, share: 0 },
      { star: 1, n: 0, share: 0 },
    ]);
  });

  it('sends the rated offerings the form still shows, and no comment without a rating', () => {
    const offerings = ['a', 'b', 'c'].map((offeringId) => SurveyFormOffering.fromPartial({ offeringId }));
    const drafts = new Map([
      ['a', { rating: 5, comment: ' Gut \n' }],
      ['b', { rating: 0, comment: '' }],
      ['gone', { rating: 3, comment: '' }],
    ]);
    expect(answersOf(offerings, drafts)).toEqual([{ offeringId: 'a', rating: 5, comment: 'Gut' }]);
    expect(commentError({ rating: 0, comment: 'Gut' })).toBe('rate');
    expect(commentError({ rating: 0, comment: '  ' })).toBeUndefined();
    expect(commentError({ rating: 1, comment: 'Gut' })).toBeUndefined();
    // Characters, not UTF-16 units, as the server counts.
    expect(length(' 👍👍 ')).toBe(2);
  });

  it('checks the texts of the settings over all languages', () => {
    const [offering, surroundings, low] = TEXTS;
    expect(textProblem(offering!, text({ fr: 'Oui ?' }))).toBeUndefined();
    expect(textProblem(offering!, text({ de: '  ' }))).toEqual({ kind: 'missing' });
    expect(textProblem(surroundings!, undefined)).toBeUndefined();
    expect(textProblem(low!, text({ de: 'gut', it: 'x'.repeat(41) }))).toEqual({ kind: 'long', language: 'it' });
    const q = SurveyQuestions.fromPartial({
      offering: { de: 'a', fr: 'b', it: 'c', en: 'd' },
      scaleLow: { de: 'a', fr: 'b' },
    });
    expect(missingLanguages(q)).toEqual(['it', 'en']);
    expect(draftOf(undefined).questions?.offering).toEqual({ de: '', fr: '', it: '', en: '' });
  });
});
