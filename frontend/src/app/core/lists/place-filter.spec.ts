import { TestBed } from '@angular/core/testing';
import { I18n } from '../i18n/i18n';
import { listsDictionary } from './lists.i18n';
import { Place, PlaceChoice, PlaceFilter, shownChoice } from './place-filter';

// REQ-CUST-GOV-050, UJ-17.S120: the site first, then only the levels that exist there.
describe('the filter by site and level', () => {
  const sites: Place[] = [
    { id: 's1', name: 'Lernwil' },
    { id: 's2', name: 'Spielhausen' },
  ];
  const levels: Place[] = [
    { id: 'l1', name: 'Basisstufe' },
    { id: 'l2', name: 'Mittelstufe' },
    { id: 'l3', name: 'Oberstufe' },
  ];
  const pairs: PlaceChoice[] = [
    { siteId: 's1', levelId: 'l2' },
    { siteId: 's1', levelId: 'l3' },
    { siteId: 's2', levelId: 'l1' },
    { siteId: 's2', levelId: 'l2' },
    { siteId: 's2', levelId: '' },
  ];

  it('shows only a choice that fits', () => {
    for (const [choice, want] of [
      [
        ['s1', 'l3'],
        ['s1', 'l3'],
      ],
      [
        ['s2', 'l3'],
        ['s2', ''],
      ],
      [
        ['gone', 'l3'],
        ['', 'l3'],
      ],
      [
        ['', 'gone'],
        ['', ''],
      ],
    ] as const) {
      const shown = shownChoice({ siteId: choice[0], levelId: choice[1] }, sites, levels, pairs);
      expect([shown.siteId, shown.levelId], choice.join('/')).toEqual(want);
    }
    // With one site or one level there is no choice, whatever was saved before.
    expect(shownChoice({ siteId: 's1', levelId: 'l2' }, sites.slice(0, 1), levels.slice(1, 2), pairs)).toEqual({
      siteId: '',
      levelId: '',
    });
  });

  async function render(choice: PlaceChoice, has = { sites, levels }) {
    const i18n = TestBed.inject(I18n);
    await i18n.use('de-CH');
    await i18n.register('lists', listsDictionary);
    const fixture = TestBed.createComponent(PlaceFilter);
    const set = (c: PlaceChoice) => fixture.componentRef.setInput('choice', c);
    fixture.componentRef.setInput('sites', has.sites);
    fixture.componentRef.setInput('levels', has.levels);
    fixture.componentRef.setInput('pairs', pairs);
    set(choice);
    const picked: PlaceChoice[] = [];
    fixture.componentInstance.picked.subscribe((c) => picked.push(c));
    await fixture.whenStable();
    const el: HTMLElement = fixture.nativeElement;
    const at = (id: string) => el.querySelector<HTMLSelectElement>(`[data-e2e="lists.filter.${id}"]`);
    const options = (id: string) => [...at(id)!.options].map((o) => o.text);
    const pick = async (id: string, text: string) => {
      const select = at(id)!;
      select.selectedIndex = options(id).indexOf(text);
      select.dispatchEvent(new Event('change'));
      set(picked.at(-1)!);
      await fixture.whenStable();
    };
    return { at, options, pick, picked };
  }

  it('offers the levels of the site, and another site keeps the level only when it exists there', async () => {
    const { at, options, pick, picked } = await render({ siteId: '', levelId: '' });
    expect(options('site')).toEqual(['Alle Standorte', 'Lernwil', 'Spielhausen']);
    expect(options('level')).toEqual(['Alle Stufen', 'Basisstufe', 'Mittelstufe', 'Oberstufe']);
    await pick('site', 'Lernwil');
    expect(options('level')).toEqual(['Alle Stufen', 'Mittelstufe', 'Oberstufe']);
    await pick('level', 'Mittelstufe');
    await pick('site', 'Spielhausen');
    expect(options('level')).toEqual(['Alle Stufen', 'Basisstufe', 'Mittelstufe']);
    expect(at('level')!.value).toBe('l2');
    await pick('level', 'Basisstufe');
    await pick('site', 'Lernwil');
    expect(at('level')!.value).toBe('');
    expect(picked.map((c) => `${c.siteId}/${c.levelId}`)).toEqual(['s1/', 's1/l2', 's2/l2', 's2/l1', 's1/']);
  });

  it('draws nothing to choose for a school without sites or levels', async () => {
    const { at } = await render({ siteId: '', levelId: '' }, { sites: [], levels: levels.slice(0, 1) });
    expect(at('site')).toBeNull();
    expect(at('level')).toBeNull();
  });
});
