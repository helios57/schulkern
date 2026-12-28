import { expect, it } from 'vitest';
import { LastChoice } from './last-choice';
import { Turns } from './turns';

// Two controls that save at once share one message: the refusal of a control's last choice is said, never one that a later choice of it took the place of.
it('says only why the last choice of a control was refused', async () => {
  const choices = new LastChoice();
  const turns = new Turns();
  const said: string[] = [];
  const choose = (control: string | undefined, why?: string) =>
    choices.save(
      control,
      () => turns.run(() => (why ? Promise.reject(new Error(why)) : Promise.resolve())),
      (e) => said.push((e as Error).message),
    );
  expect(await Promise.all([choose('a', 'first'), choose('a')])).toEqual([false, true]);
  expect(said).toEqual([]);
  expect(await Promise.all([choose('a', 'lost'), choose('b')])).toEqual([false, true]);
  expect(said).toEqual(['lost']);
  await Promise.all([choose('b'), choose('b', 'last')]);
  expect(said).toEqual(['lost', 'last']);
  await Promise.all([choose(undefined, 'one person'), choose(undefined)]);
  expect(said).toEqual(['lost', 'last', 'one person']);
});
