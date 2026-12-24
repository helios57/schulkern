import { signal } from '@angular/core';
import { TestBed } from '@angular/core/testing';
import { provideRouter } from '@angular/router';
import { ListHead, ListKind, PhoneListChild } from '../../../gen/schulkern/core/v1/lists';
import { WhoAmIResponse, Role } from '../../../gen/schulkern/core/v1/session';
import { I18n } from '../i18n/i18n';
import { SessionStore } from '../rpc/session.store';
import { ListsApi } from './lists.api';
import { listsDictionary } from './lists.i18n';
import { PhonesPage } from './phones.page';
import { PlaceChoice } from './place-filter';

const child = (id: string, name: string, siteId: string, levelId: string, more: object = {}) =>
  PhoneListChild.fromPartial({
    studentId: id,
    firstName: name.split(' ')[0],
    lastName: name.split(' ')[1],
    siteId,
    levelId,
    ...more,
  });

// REQ-CUST-GOV-049, REQ-CUST-SAFE-012; UJ-17.S120, S123, E120, E121, E123, E126.
describe('the page of the telephone list', () => {
  const places = {
    sites: [
      { id: 's1', name: 'Lernwil' },
      { id: 's2', name: 'Spielhausen' },
    ],
    levels: [
      { id: 'l1', name: 'Mittelstufe' },
      { id: 'l2', name: 'Oberstufe' },
    ],
  };
  const children = [
    child('a', 'Lara Wenger', 's1', 'l2', { mobile: '+41790001122' }),
    child('b', 'Mael Wyss', 's2', 'l1', { notTo: ['Reto Wyss'] }),
    child('c', 'Leo Keller', 's2', 'l1', { ownChild: true }),
  ];

  async function render(
    o: { head?: object; children?: PhoneListChild[]; role?: Role; keep?: () => Promise<void> } = {},
  ) {
    const chosen: PlaceChoice[] = [];
    const printed: [PlaceChoice, string[]][] = [];
    const changes = signal(0);
    const answer = {
      head: ListHead.fromPartial({ ...places, ...o.head }),
      children: o.children ?? children,
    };
    const role = o.role ?? Role.ROLE_TEACHER;
    TestBed.configureTestingModule({
      providers: [
        provideRouter([]),
        {
          provide: SessionStore,
          useValue: {
            view: signal(role),
            features: () => [],
            me: signal(WhoAmIResponse.fromPartial({ today: { year: 2027, month: 1, day: 11 } })),
          },
        },
        {
          provide: ListsApi,
          useValue: {
            changes,
            phones: () => Promise.resolve(answer),
            choose: (_: ListKind, c: PlaceChoice) => {
              chosen.push(c);
              return o.keep?.() ?? Promise.resolve();
            },
            phonesPdf: (c: PlaceChoice, ids: string[]) => {
              printed.push([c, ids]);
              return Promise.reject(new Error('no file in this test'));
            },
          },
        },
      ],
    });
    const i18n = TestBed.inject(I18n);
    await i18n.use('de-CH');
    await i18n.register('lists', listsDictionary);
    const fixture = TestBed.createComponent(PhonesPage);
    await fixture.whenStable();
    const el: HTMLElement = fixture.nativeElement;
    const all = (id: string) => [...el.querySelectorAll<HTMLElement>(`[data-e2e="${id}"]`)];
    const text = (id: string) => all(id).map((e) => e.textContent!.trim());
    const act = async (id: string, value?: string) => {
      const target = all(id)[0]!;
      if (value === undefined) target.click();
      else {
        (target as HTMLInputElement).value = value;
        target.dispatchEvent(new Event(target.tagName === 'SELECT' ? 'change' : 'input'));
      }
      await fixture.whenStable();
    };
    return { fixture, all, text, act, chosen, printed, changes };
  }

  it('opens on what the server says, keeps another choice, and prints what it shows', async () => {
    const p = await render({ head: { scope: { siteId: 's2', levelId: 'l1' } } });
    expect(p.text('lists.phones.day')).toEqual(['11.01.2027']);
    expect(p.text('lists.child.name')).toEqual(['Keller Leo', 'Wyss Mael']);
    expect(p.text('lists.phones.count')).toEqual(['2 Kinder']);
    // A printout of the page says it too, since the filters are not printed.
    expect(p.text('lists.printed')).toEqual(['Spielhausen · Mittelstufe · 2 Kinder']);
    await p.act('lists.phones.turn');
    await p.act('lists.phones.pdf');
    expect(p.printed).toEqual([[{ siteId: 's2', levelId: 'l1' }, ['b', 'c']]]);
    expect(p.all('lists.phones.notPrinted')).toHaveLength(1);
    // The level does not exist at the other site.
    await p.act('lists.filter.site', 's1');
    expect(p.chosen).toEqual([{ siteId: 's1', levelId: '' }]);
    expect(p.text('lists.child.name')).toEqual(['Wenger Lara']);
    // The list loads again: her choice stays, although the server still answers with the old one.
    p.changes.set(1);
    await p.fixture.whenStable();
    expect(p.text('lists.child.name')).toEqual(['Wenger Lara']);
  });

  it('says that a choice was not kept, and still follows it', async () => {
    const p = await render({ keep: () => Promise.reject(new Error('offline')) });
    await p.act('lists.filter.level', 'l2');
    expect(p.text('lists.child.name')).toEqual(['Wenger Lara']);
    expect(p.all('lists.phones.notKept')).toHaveLength(1);
  });

  it('names whom a child is not handed over to with a sign and words, and links no page of her own child', async () => {
    const p = await render();
    expect(p.text('lists.child.notTo')).toEqual(['Nicht an Reto Wyss übergeben']);
    expect(p.all('lists.child.notTo')[0]!.querySelector('svg')).not.toBeNull();
    expect(p.all('lists.child.name').map((e) => e.getAttribute('href'))).toEqual([null, '/student/a', '/student/b']);
    expect(p.text('lists.child.own')).toEqual(['Dein Kind: Hier steht, was du auch als Elternteil siehst.']);
    expect(p.all('lists.phones.roles')).toHaveLength(0);
  });

  it('gives the office its own links', async () => {
    const p = await render({ role: Role.ROLE_SECRETARY });
    expect(p.all('lists.child.name')[1]!.getAttribute('href')).toBe('/people/a');
    expect(p.all('lists.phones.roles')[0]!.getAttribute('href')).toBe('/lists/roles');
  });

  it('leads out of a search and of a filter that find nobody', async () => {
    const p = await render({ head: { scope: { levelId: 'l2' } } });
    await p.act('lists.phones.search', 'wyss');
    expect(p.text('lists.phones.count')).toEqual(['0 von 1 Kindern']);
    expect((p.all('lists.phones.pdf')[0] as HTMLButtonElement).disabled).toBe(true);
    expect(p.all('lists.phones.clear')).toHaveLength(1);
    document.body.append(p.fixture.nativeElement);
    await p.act('lists.phones.showAll');
    expect(document.activeElement).toBe(p.all('lists.phones.search')[0]);
    expect(p.text('lists.child.name')).toHaveLength(3);
    expect(p.text('lists.printed')).toEqual(['Alle Standorte · Alle Stufen · 3 Kinder']);
    expect(p.chosen).toEqual([{ siteId: '', levelId: '' }]);
    await p.act('lists.phones.search', 'xyz');
    expect(p.all('lists.phones.showAll')).toHaveLength(0);
    await p.act('lists.phones.clear');
    expect(p.text('lists.child.name')).toHaveLength(3);
  });

  it('tells a teacher whose sites she sees, and one without any why the list is empty', async () => {
    const one = { sites: places.sites.slice(0, 1), ownSiteOnly: true };
    const own = await render({ head: one, children: children.slice(0, 1) });
    expect(own.text('lists.phones.ownSites')).toEqual(['Deine Schule zeigt dir die Kinder deiner Standorte.']);
    expect(own.all('lists.filter.site')).toHaveLength(0);
    TestBed.resetTestingModule();
    const none = await render({ head: { sites: [], levels: [], ownSiteOnly: true, noOwnSite: true }, children: [] });
    expect(none.text('lists.phones.none')[0]).toContain('Du hast keine Klasse und keine Coachees.');
    TestBed.resetTestingModule();
    const others = await render({ head: { sites: [], levels: [], ownSiteOnly: true, othersOnly: true }, children: [] });
    expect(others.text('lists.phones.none')).toEqual(['An deinen Standorten ist zurzeit kein Kind.']);
    TestBed.resetTestingModule();
    const empty = await render({ head: { sites: [], levels: [] }, children: [] });
    expect(empty.text('lists.phones.none')).toEqual(['Es ist noch kein Kind erfasst.']);
  });

  it('sorts by the head of a column and says in which direction', async () => {
    const p = await render();
    const head = () => p.all('lists.phones.head.mobile')[0]!.closest('th')!.getAttribute('aria-sort');
    expect(head()).toBeNull();
    await p.act('lists.phones.head.mobile');
    expect(head()).toBe('ascending');
    expect(p.text('lists.child.name')[0]).toBe('Wenger Lara');
    await p.act('lists.phones.head.mobile');
    expect(head()).toBe('descending');
    // Whoever has no number stays last.
    expect(p.text('lists.child.name')[0]).toBe('Wenger Lara');
  });
});
