import { ModuleKind } from '../../../../gen/schulkern/epochs/v1/modules';
import { Offering, OfferingType } from '../../../../gen/schulkern/epochs/v1/offerings';
import { artFields, artOf, artOptions, copiedArt, gridsWithArt, movedArt, offeredArts, pickedArt } from './arts';

const GUIDED = ModuleKind.MODULE_KIND_GUIDED;
const OFFER = ModuleKind.MODULE_KIND_OFFER;
const types = [
  { label: 'Werkstatt', kind: GUIDED },
  { label: '', kind: GUIDED },
  { label: 'werkstatt', kind: GUIDED },
  { label: 'draussen', kind: OFFER },
].map((t) => OfferingType.fromPartial(t));

describe('the Art of a module', () => {
  it('offers each name of the Modulform once, the built-in one included', () => {
    expect(offeredArts(types, GUIDED, 'Treffpunkt').map((o) => o.text)).toEqual(['Treffpunkt', 'Werkstatt']);
    expect(offeredArts(types, OFFER, 'Angebot').map((o) => o.text)).toEqual(['draussen']);
    expect(offeredArts([], GUIDED, 'Treffpunkt')).toEqual([]);
  });

  it('keeps a removed one until another is chosen', () => {
    expect(artOptions(types, OFFER, 'Angebot', 'l:Kochen').map((o) => o.text)).toEqual(['draussen', 'Kochen']);
    expect(artOptions(types, OFFER, 'Angebot', 'b').map((o) => o.text)).toEqual(['draussen', 'Angebot']);
    expect(artOptions(types, GUIDED, 'Treffpunkt', 'l:WERKSTATT')).toHaveLength(2);
  });

  it('is taken over from the module of today in a new offering, unless a teacher had chosen another one', () => {
    const from = (o: object) => Offering.fromPartial({ moduleKind: OFFER, fields: { typeId: 'küche' }, ...o });
    expect(copiedArt(from({}), OFFER)).toBe('küche');
    expect(copiedArt(from({ typeFromModule: true, keepsPast: true }), OFFER)).toBe('');
    expect(copiedArt(from({ moduleKind: GUIDED }), OFFER)).toBe('');
  });

  it('stays behind when a draft leaves the ended epoch, unless it is picked again on purpose', () => {
    const held = Offering.fromPartial({ typeFromModule: true, fields: { epochId: 'one', typeId: 'küche' } });
    expect(movedArt(held, 'one', 'two', 'küche')).toBe('');
    expect(movedArt(held, 'two', 'one', '')).toBe('küche');
    expect(movedArt(held, 'two', 'three', 'küche')).toBe('küche');
    expect(movedArt(held, 'one', 'two', 'garten')).toBe('garten');
    const chosen = Offering.fromPartial({ fields: { epochId: 'one', typeId: 'küche' } });
    expect(movedArt(chosen, 'one', 'two', 'küche')).toBe('küche');
  });

  it('is saved for an offering that keeps the past, also when it is the first one or the module’s of today', () => {
    expect(pickedArt('a', 'a', false)).toBe('');
    expect(pickedArt('b', 'a', false)).toBe('b');
    expect(pickedArt('a', 'a', true)).toBe('a');
  });

  it('names the time grids that have it for the Modulform: a new offering starts on one of them', () => {
    const type = (gridId: string, kind: ModuleKind, label: string) => OfferingType.fromPartial({ gridId, kind, label });
    const types = [type('a', OFFER, ''), type('b', OFFER, 'Kochen'), type('c', GUIDED, 'Kochen')];
    expect([...gridsWithArt(types, OFFER, 'l:kochen')]).toEqual(['b']);
    expect([...gridsWithArt(types, OFFER, artOf({ typeLabel: '', typeBuiltin: true }))]).toEqual(['a']);
    expect(gridsWithArt(types, OFFER, '').size).toBe(0);
  });

  it('goes to the server and back', () => {
    for (const f of [
      { typeLabel: '', typeBuiltin: false },
      { typeLabel: '', typeBuiltin: true },
      { typeLabel: 'b', typeBuiltin: false },
    ])
      expect(artFields(artOf(f))).toEqual(f);
  });
});
