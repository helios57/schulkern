import { GetOfferingTimeWarningsRequest, TeamWarning } from '../../../../gen/schulkern/epochs/v1/teamday';
import { unfitTime } from './time-question';

// UJ-17.S250, S252: the one question about the time of an offering, for the form and the list of modules.
describe('unfitTime', () => {
  const request = GetOfferingTimeWarningsRequest.fromPartial({ startsAt: '08:30', endsAt: '09:15' });
  const off = TeamWarning.fromPartial({ name: 'Lukas Meier', outside: true, weekday: 2, part: 1 });
  const other = TeamWarning.fromPartial({ name: 'Lukas Meier', startsAt: '08:30', title: 'Turnen' });
  const coaching = TeamWarning.fromPartial({ name: 'Lukas Meier', startsAt: '08:30', children: ['Noah'] });
  const api = { timeWarnings: () => Promise.resolve([off, other, coaching]) };

  it('leaves out another offering when the release names it itself', async () => {
    expect(await unfitTime(api, request, () => false)).toEqual([off, other, coaching]);
    expect(await unfitTime(api, request, () => true)).toEqual([off, coaching]);
  });

  it('asks nothing without a time, and never stands in the way when the question fails', async () => {
    expect(await unfitTime(api, { ...request, endsAt: '' }, () => false)).toEqual([]);
    expect(await unfitTime({ timeWarnings: () => Promise.reject(new Error('x')) }, request, () => false)).toEqual([]);
  });
});
