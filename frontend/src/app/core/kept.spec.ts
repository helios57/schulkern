import source from '../../../public/kept.js' with { loader: 'text' };

describe('the first script of a kept page', () => {
  it('gives the questions before the first display a limit of one second, and none after it', async () => {
    vi.useFakeTimers();
    const real = window.fetch;
    let answer: (r: Response) => void = () => undefined;
    window.fetch = () => new Promise((resolve) => (answer = resolve));
    try {
      new Function(source)();
      const ask = (path: string) =>
        window.fetch(path).then(
          () => 'answered',
          () => 'nobody',
        );
      for (const path of ['/school.json', '/auth/session', '/auth/refresh']) {
        const first = ask(path);
        await vi.advanceTimersByTimeAsync(1000);
        expect(await first).toBe('nobody');
      }
      const shown = document.body.appendChild(document.createElement('main'));
      const later = ask('/auth/session');
      await vi.advanceTimersByTimeAsync(2500);
      answer(new Response());
      expect(await later).toBe('answered');
      shown.remove();
    } finally {
      window.fetch = real;
      vi.useRealTimers();
    }
  });
});
