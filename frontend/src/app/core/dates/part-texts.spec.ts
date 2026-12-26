import { TestBed } from '@angular/core/testing';
import { YearPart, YearPartChange, YearPartChild } from '../../../gen/schulkern/core/v1/year_parts';
import { I18n } from '../i18n/i18n';
import { datesDictionary } from './dates.i18n';
import { partLine, partText } from './part-texts';

// REQ-CUST-GOV-085; UJ-07.S43.
describe('what a part of the next school year says', () => {
  const none = { sites: [], levels: [], kinds: [] };
  const { YEAR_PART_DATES: dates, YEAR_PART_COACHES: coaches, YEAR_PART_CLASSES: classes } = YearPart;
  const anna = (more: Partial<YearPartChild> = {}) =>
    YearPartChild.fromPartial({ name: 'Anna N.', coachName: 'Ruth Ammann', ...more });

  it('of a child is one line, from what the team knows to what holds now', async () => {
    const i18n = TestBed.inject(I18n);
    await i18n.use('de-CH');
    await i18n.register('dates', datesDictionary);
    const line = (part: YearPart, childBefore?: YearPartChild, childAfter?: YearPartChild) =>
      partLine(i18n, part, YearPartChange.fromPartial({ childBefore, childAfter }), none);
    expect(line(coaches, anna(), anna({ coachName: 'Daniel Ryser' }))).toBe('Anna N.: Ruth Ammann → Daniel Ryser');
    expect(line(coaches, anna(), anna({ coachName: '' }))).toBe('Anna N.: Ruth Ammann → ohne Coach');
    expect(line(coaches, undefined, anna())).toBe('Neu: Anna N., Ruth Ammann');
    expect(line(coaches, anna())).toBe('Nicht mehr dabei: Anna N.');
    const [was, now] = [
      anna({ className: '3./4. Klasse', levelName: 'Mittelstufe' }),
      anna({ className: '', levelName: 'Oberstufe' }),
    ];
    expect(line(classes, was, now)).toBe('Anna N.: 3./4. Klasse → ohne Klasse; Mittelstufe → Oberstufe');
  });

  it('has a title of its own for each part and shares the rest between the children', () => {
    expect(partText(dates, 'title')).toBe('dates.preview.title');
    expect(partText(coaches, 'title')).toBe('dates.coaches.title');
    expect(partText(classes, 'lead')).toBe('dates.classes.lead');
    expect(partText(classes, 'sentence')).toBe(partText(coaches, 'sentence'));
  });
});
