import { bandDrafts, checkBands, formatWs, minimum, parseWs } from './bands';

// The workload bands of the school settings (slice 2A.1, UJ-17.E26).
describe('the workload bands', () => {
  it('shows tenths in the page language and reads both separators', () => {
    expect(formatWs(160, 'de-CH')).toBe('16');
    expect(formatWs(155, 'de-CH')).toBe('15,5');
    expect(formatWs(155, 'en')).toBe('15.5');
    expect(parseWs(' 15,5 ')).toBe(155);
    expect(parseWs('15.5')).toBe(155);
    expect(parseWs('28')).toBe(280);
    for (const bad of ['', '0', 'x', '15,55', '100', '-3']) expect(parseWs(bad)).toBeUndefined();
  });

  it('refuses a band whose from is above its to, and keeps the others', () => {
    const drafts = bandDrafts(
      [
        { fromTenths: 160, toTenths: 180 },
        { fromTenths: 220, toTenths: 240 },
        { fromTenths: 280, toTenths: 280 },
      ],
      'de-CH',
    );
    expect(drafts).toEqual([
      { from: '16', to: '18' },
      { from: '22', to: '24' },
      { from: '28', to: '28' },
    ]);
    const wrong = checkBands([drafts[0]!, { from: '24', to: '22' }, drafts[2]!]);
    expect(wrong.bands).toBeNull();
    expect([...wrong.bad]).toEqual([1]);
    const ok = checkBands([{ from: '15', to: '18' }, drafts[1]!, drafts[2]!]);
    expect(ok.bands?.[0]).toEqual({ fromTenths: 150, toTenths: 180 });
    expect(minimum(ok.bands ?? [])).toBe(150);
    expect(minimum([])).toBe(0);
  });
});
