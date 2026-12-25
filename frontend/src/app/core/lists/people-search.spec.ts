import { Component, computed, signal } from '@angular/core';
import { TestBed } from '@angular/core/testing';
import { PeopleSearch } from './people-search';
import { ListSearch, fold } from './search';

// The one search of the lists with people (REQ-CUST-GOV-078; UJ-17.S170, E150).

const people = [
  { id: 'a', first: 'Hélène', last: 'Favre', className: '5./6. Klasse' },
  { id: 'b', first: 'Leo', last: 'Keller', className: '3./4. Klasse' },
  { id: 'c', first: 'Norah', last: 'Keller', className: 'OS 7/8' },
];

@Component({
  imports: [PeopleSearch],
  template: `<sk-people-search [search]="search" [shown]="shown().length" [of]="of()" />
    @for (p of shown(); track p.id) {
      <i>{{ p.first }}</i>
    }`,
})
class Page {
  readonly search = new ListSearch();
  readonly people = signal(people);
  readonly of = signal<number | undefined>(people.length);
  readonly shown = computed(() => this.search.find(this.people(), (p) => [p.first, p.last, p.className]));
}

async function open() {
  const fixture = TestBed.createComponent(Page);
  await fixture.whenStable();
  const el = fixture.nativeElement as HTMLElement;
  const at = <T extends HTMLElement>(id: string) => el.querySelector<T>(`[data-e2e="${id}"]`);
  return {
    page: fixture.componentInstance,
    at,
    names: () => [...el.querySelectorAll('i')].map((i) => i.textContent),
    type: async (text: string) => {
      const field = at<HTMLInputElement>('search')!;
      field.value = text;
      field.dispatchEvent(new Event('input'));
      await fixture.whenStable();
    },
    host: () => el.querySelector<HTMLElement>('sk-people-search')!,
    settle: () => fixture.whenStable(),
  };
}

describe('the search of a list with people', () => {
  it('finds every word somewhere, in any order, without accents and capital letters', () => {
    const search = new ListSearch();
    const found = (text: string) => {
      search.text.set(text);
      return search.find(people, (p) => [p.first, p.last, p.className]).map((p) => p.id);
    };
    expect(found('')).toEqual(['a', 'b', 'c']);
    expect(found('  ')).toEqual(['a', 'b', 'c']);
    expect(found('helene')).toEqual(['a']);
    expect(found('KELLER leo')).toEqual(['b']);
    expect(found('keller os 7')).toEqual(['c']);
    expect(found('keller favre')).toEqual([]);
    expect(fold('Łukasz  Yıldız')).toBe('lukasz yildiz');
  });

  it('gives a printout the word and each row once, and nothing without a search', () => {
    const search = new ListSearch();
    expect(search.printed(['a'])).toBeUndefined();
    expect(search.said()).toBe('');
    search.text.set(' keller ');
    expect(search.printed(['b', 'c', 'b'])).toEqual({ text: 'keller', ids: ['b', 'c'] });
    expect(search.said()).toBe('«keller»');
  });

  it('says how many of how many, and leads back to the whole list when it is nobody', async () => {
    const p = await open();
    expect(p.at('search.found')!.textContent).toBe('');
    await p.type('keller');
    expect(p.names()).toEqual(['Leo', 'Norah']);
    expect(p.at('search.found')!.textContent).toBe('2 von 3');
    expect(p.at('search.none')).toBeNull();
    await p.type('zzz');
    expect(p.names()).toEqual([]);
    expect(p.at('search.none')!.textContent).toContain('Niemand gefunden.');
    p.at('search.clear')!.click();
    await p.settle();
    expect(p.names()).toHaveLength(3);
    expect(p.at<HTMLInputElement>('search')!.value).toBe('');
    expect(document.activeElement).toBe(p.at('search'));
  });

  it('says no number where the page may say none', async () => {
    const p = await open();
    p.page.of.set(undefined);
    await p.type('keller');
    expect(p.at('search.found')!.textContent).toBe('');
    await p.type('zzz');
    expect(p.at('search.none')).not.toBeNull();
  });

  it('has the word and the numbers for the head of a printout, whose sheet leaves the field out', async () => {
    const p = await open();
    const printed = () => p.host().dataset['print'];
    expect(printed()).toBeUndefined();
    await p.type(' keller ');
    expect(printed()).toBe('Suche: «keller», 2 von 3');
    await p.type('zzz');
    expect(printed()).toBe('Suche: «zzz», 0 von 3');
    // A reader without numbers gets the word alone.
    p.page.of.set(undefined);
    await p.settle();
    expect(printed()).toBe('Suche: «zzz»');
  });
});
