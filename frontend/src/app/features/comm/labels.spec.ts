import { GrpcError, GrpcStatus } from 'nggorpc';
import { AudienceKind } from '../../../gen/schulkern/comm/v1/announcements';
import type { I18n } from '../../core/i18n/i18n';
import { audienceName, changeText, fileMeta, isStale, refusal, typeNames, weekday } from './labels';
import { pieces } from './plain-text';

/** Shows the key and its parameters, so a test sees which text is chosen. */
const i18n = {
  t: (key: string, params?: object) => (params ? `${key} ${JSON.stringify(params)}` : key),
} as unknown as I18n;

describe('the texts of an announcement', () => {
  it('names the audience', () => {
    expect(audienceName(i18n, AudienceKind.AUDIENCE_KIND_SCHOOL, [])).toBe('comm.audience.school');
    expect(audienceName(i18n, AudienceKind.AUDIENCE_KIND_COACHEES, [])).toBe('comm.audience.coachees');
    expect(audienceName(i18n, AudienceKind.AUDIENCE_KIND_COACHEES, [], 'Lukas Meier')).toBe(
      'comm.audience.coacheesOf {"name":"Lukas Meier"}',
    );
    expect(audienceName(i18n, AudienceKind.AUDIENCE_KIND_CLASSES, ['A', 'B'])).toBe('A, B');
    expect(audienceName(i18n, AudienceKind.AUDIENCE_KIND_GROUP, ['Wald'])).toBe('comm.audience.named {"name":"Wald"}');
  });

  it('says what changed, before and after', () => {
    expect(changeText(i18n, { field: 'day', before: '2026-10-06', after: '2026-10-13' })).toBe(
      'comm.field.day: 06.10.2026 → 13.10.2026',
    );
    expect(changeText(i18n, { field: 'place', before: 'Aula', after: '' })).toBe('comm.field.place: Aula → –');
    expect(changeText(i18n, { field: 'text', before: '', after: '' })).toBe('comm.field.text');
    expect(changeText(i18n, { field: 'new', before: 'a', after: 'b' })).toBe('new: a → b');
  });

  it('reads files and days', () => {
    const file = (contentType: string, size: number) => fileMeta({ id: '', name: '', contentType, size: BigInt(size) });
    expect([file('application/pdf', 184320), file('image/png', 10), file('image/jpeg', 2621440)]).toEqual([
      'PDF · 180 KB',
      'PNG · 1 KB',
      'JPEG · 2.5 MB',
    ]);
    expect(typeNames(['application/pdf', 'image/jpeg'])).toBe('PDF, JPEG');
    expect(weekday({ year: 2026, month: 10, day: 6 }, 'de-CH')).toBe('Dienstag');
    expect(weekday(undefined, 'de-CH')).toBe('');
  });

  it('tells a refusal by its reason and a stale save apart', () => {
    expect(refusal(i18n, new GrpcError(GrpcStatus.FAILED_PRECONDITION, 'answered'))).toBe('comm.error.answered');
    expect(refusal(i18n, new Error('offline'))).toBe('comm.error.other');
    expect(isStale(new GrpcError(GrpcStatus.ABORTED, 'stale'))).toBe(true);
    expect(isStale(new Error('stale'))).toBe(false);
  });
});

describe('a text people typed', () => {
  it('shows an address as it is and nothing else as a link', () => {
    const text =
      'Karte (https://example.ch/wald?x=1). Nicht: javascript:alert(1), <a href="https://b.example">hier</a>';
    expect(pieces(text)).toEqual([
      { text: 'Karte (', href: '' },
      { text: 'https://example.ch/wald?x=1', href: 'https://example.ch/wald?x=1' },
      { text: '). Nicht: javascript:alert(1), <a href="', href: '' },
      { text: 'https://b.example', href: 'https://b.example' },
      { text: '">hier</a>', href: '' },
    ]);
    expect(pieces('')).toEqual([]);
    expect(pieces('https://')).toEqual([{ text: 'https://', href: '' }]);
  });
});
