import { CareOffer, CareOfferKind } from '../../../gen/schulkern/care/v1/offers';
import { checkOffer, francs, offerDraft, parseFrancs } from './offer-form';

const autumn = CareOffer.fromPartial({
  id: 'o',
  name: 'Herbstferien',
  kind: CareOfferKind.CARE_OFFER_KIND_HOLIDAY,
  weekdays: [1, 2, 3, 4, 5],
  startsAt: '07:30',
  endsAt: '18:00',
  places: 20,
  priceRappen: 9000n,
  firstDay: { year: 2027, month: 10, day: 11 },
  lastDay: { year: 2027, month: 10, day: 15 },
  version: 2n,
});

describe('the form of a care group', () => {
  it('reads and writes francs', () => {
    expect(['28', '28,5', '28.05', '28.52', '1000.05', 'x'].map(parseFrancs)).toEqual([
      2800n,
      2850n,
      2805n,
      undefined,
      undefined,
      undefined,
    ]);
    expect([francs(2805n), francs(0n)]).toEqual(['28.05', '0.00']);
  });

  it('saves what it opened with', () => {
    expect(checkOffer(offerDraft(autumn))).toEqual({ offer: autumn, errors: {} });
  });

  it('names every wrong field; only the holidays need their days', () => {
    expect(checkOffer({ ...offerDraft(), holiday: true }).errors).toEqual({
      name: 'care.error.name',
      days: 'care.error.days',
      starts: 'care.error.time',
      ends: 'care.error.time',
      places: 'care.error.places',
      price: 'care.error.price',
      first: 'care.error.day',
      last: 'care.error.day',
    });
    const term = { ...offerDraft(autumn), holiday: false, first: '', last: '' };
    expect(checkOffer(term).offer?.firstDay).toBeUndefined();
    expect(checkOffer({ ...offerDraft(autumn), ends: '07:30', last: '10.10.2027' }).errors).toEqual({
      ends: 'care.error.ends',
      last: 'care.error.dayOrder',
    });
  });
});
