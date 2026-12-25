import {
  EvacuationGroup,
  EvacuationMark,
  EvacuationPerson,
  EvacuationState,
  EvacuationWho,
} from '../../../gen/schulkern/safety/v1/evacuation';
import { Said, countWho, missing, stand, unsettled, withOwn } from './stand';

const S = EvacuationState;
const [THERE, MISSING, NOT_HERE, OPEN] = [
  S.EVACUATION_STATE_PRESENT,
  S.EVACUATION_STATE_MISSING,
  S.EVACUATION_STATE_NOT_HERE,
  S.EVACUATION_STATE_OPEN,
];
const said = (id: string, state: EvacuationState, ...replaces: string[]): Said => ({
  id,
  state,
  by: '',
  clock: '',
  replaces,
});

describe('what several devices say about a person', () => {
  // The server has the same table (backend/internal/domain/safety/stand_test.go).
  it.each<[string, Said[], EvacuationState, string]>([
    ['nobody ticked', [], OPEN, ''],
    ['one tick', [said('a', THERE)], THERE, 'a'],
    ['two at once count once', [said('a', THERE), said('b', THERE)], THERE, 'ab'],
    ['taken back by the same device', [said('a', THERE), said('b', OPEN, 'a')], OPEN, 'b'],
    [
      'taken back, but somebody else had ticked unseen',
      [said('a', THERE), said('b', THERE), said('c', OPEN, 'a')],
      THERE,
      'bc',
    ],
    ['both seen and taken back', [said('a', THERE), said('b', THERE), said('c', OPEN, 'a', 'b')], OPEN, 'c'],
    ['there goes before not here', [said('a', NOT_HERE), said('b', THERE)], THERE, 'ab'],
    ['missing goes before not here', [said('a', NOT_HERE), said('b', MISSING)], MISSING, 'ab'],
    ['there goes before missing', [said('a', MISSING), said('b', THERE)], THERE, 'ab'],
    ['ticked again', [said('a', THERE), said('b', OPEN, 'a'), said('c', THERE, 'b')], THERE, 'c'],
  ])('%s', (_, ticks, state, heads) => {
    for (const order of [ticks, [...ticks].reverse()]) {
      const got = stand(order);
      expect([
        got.state,
        got.heads
          .map((h) => h.id)
          .sort()
          .join(''),
      ]).toEqual([state, heads]);
    }
  });
});

describe('the list with the ticks of this device', () => {
  const G = EvacuationGroup;
  const W = EvacuationWho;
  const person = (id: string, more: Partial<EvacuationPerson> = {}) =>
    EvacuationPerson.fromPartial({
      id,
      name: id,
      who: W.EVACUATION_WHO_CHILD,
      group: G.EVACUATION_GROUP_EXPECTED,
      state: OPEN,
      ...more,
    });
  const own = (id: string, personId: string, state: EvacuationState, more: Partial<EvacuationMark> = {}) => ({
    mark: EvacuationMark.fromPartial({ id, personId, state, ...more }),
    clock: '14:07',
  });

  it('shows a tick at once, and counts it once when the server has it too', () => {
    const list = [person('mia'), person('kevin')];
    const got = withOwn(list, [own('1', 'mia', THERE)], 'Lukas Meier', []);
    expect(got[0]).toMatchObject({ state: THERE, ticks: [{ id: '1', by: 'Lukas Meier', clock: '14:07' }] });
    expect(got.filter(missing).map((p) => p.id)).toEqual(['kevin']);
    const known = [{ ...list[0]!, state: THERE, ticks: got[0]!.ticks }, list[1]!];
    expect(withOwn(known, [own('1', 'mia', THERE)], 'Lukas Meier', [])[0]!.ticks).toHaveLength(1);
    expect(list[0]!.state).toBe(OPEN);
  });

  it('puts whoever is there in addition on the list, from the school or by the typed name, and takes her off again', () => {
    const everybody = [person('leo', { fullName: 'Leo Keller', className: '3./4. Klasse', site: 'Spielhausen' })];
    const guest = own('2', 'x', THERE, { firstName: 'Ruth', lastName: 'Keller' });
    const got = withOwn([], [own('1', 'leo', THERE), guest], 'me', everybody);
    expect(got).toMatchObject([
      { id: 'leo', fullName: 'Leo Keller', group: G.EVACUATION_GROUP_ADDED, site: '', state: THERE },
      { name: 'Ruth K.', who: W.EVACUATION_WHO_VISITOR, state: THERE },
    ]);
    const back = own('3', 'leo', OPEN, { replaces: ['1'] });
    expect(withOwn([], [own('1', 'leo', THERE), back], 'me', everybody)).toEqual([]);
  });

  it('misses only whom somebody expects or misses, and asks about the groups around noon', () => {
    const list = [
      person('left', { group: G.EVACUATION_GROUP_JUST_LEFT }),
      person('soon', { group: G.EVACUATION_GROUP_ABOUT_TO_COME }),
      person('away', { group: G.EVACUATION_GROUP_AWAY }),
      person('petra', { who: W.EVACUATION_WHO_ADULT }),
    ];
    expect(list.filter(missing).map((p) => p.id)).toEqual(['petra']);
    expect(list.filter(unsettled).map((p) => p.id)).toEqual(['left', 'soon']);
    const lost = withOwn(list, [own('1', 'away', MISSING), own('2', 'left', MISSING)], 'me', []);
    expect(countWho(lost.filter(missing))).toEqual({ children: 2, adults: 1, visits: 0 });
    expect(lost.filter(unsettled).map((p) => p.id)).toEqual(['soon']);
  });
});
