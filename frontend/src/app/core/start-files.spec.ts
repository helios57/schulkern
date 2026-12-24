import { START_KEY, keepStart, loadStart } from './start-files';

describe('the files of the start page', () => {
  const view = window as { skLoadStart?: (start: string, locale: string) => void };
  afterEach(() => {
    delete view.skLoadStart;
    localStorage.removeItem(START_KEY);
  });

  it('asks boot.js for them, and does without a list', () => {
    expect(() => loadStart('week', 'de-CH')).not.toThrow();
    const asked: string[] = [];
    view.skLoadStart = (start, locale) => asked.push(`${start} ${locale}`);
    loadStart('week', 'fr-CH');
    expect(asked).toEqual(['week fr-CH']);
  });

  it('remembers the page for the next visit and forgets it with the session', () => {
    keepStart('teacher');
    expect(localStorage.getItem(START_KEY)).toBe('teacher');
    keepStart(null);
    expect(localStorage.getItem(START_KEY)).toBeNull();
  });
});
