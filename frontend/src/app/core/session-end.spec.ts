import { TestBed } from '@angular/core/testing';
import { SessionEnd } from './session-end';
import { LossSheet } from './shell/loss.sheet';

describe('SessionEnd', () => {
  const holding = (waiting: number) => {
    const end = TestBed.inject(SessionEnd);
    end.keep({ waiting: () => waiting, end: () => Promise.resolve() }, LossSheet);
    return end;
  };

  it('asks nothing when nothing waits', async () => {
    const end = holding(0);
    expect(await end.mayLose()).toBe(true);
    expect(end.question()).toBeUndefined();
  });

  it('keeps the second question open when the first one gives way to it', async () => {
    const end = holding(2);
    const signOut = end.mayLose();
    const other = end.mayLose('Reto Wyss');
    expect(await signOut).toBe(false);
    expect(end.question()).toMatchObject({ entries: 2, whose: 'Reto Wyss' });
    end.question()!.answer(true);
    expect(await other).toBe(true);
    expect(end.question()).toBeUndefined();
  });
});
