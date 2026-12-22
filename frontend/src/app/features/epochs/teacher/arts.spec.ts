import { ModuleKind } from '../../../../gen/schulkern/epochs/v1/modules';
import { OfferingType } from '../../../../gen/schulkern/epochs/v1/offerings';
import { artFields, artOf, artOptions, offeredArts } from './arts';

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

  it('goes to the server and back', () => {
    for (const f of [
      { typeLabel: '', typeBuiltin: false },
      { typeLabel: '', typeBuiltin: true },
      { typeLabel: 'b', typeBuiltin: false },
    ])
      expect(artFields(artOf(f))).toEqual(f);
  });
});
