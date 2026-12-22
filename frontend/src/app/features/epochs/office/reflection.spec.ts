import { signal } from '@angular/core';
import { TestBed } from '@angular/core/testing';
import { GrpcError, GrpcStatus } from 'nggorpc';
import { ReflectionCatalog } from '../../../../gen/schulkern/epochs/v1/reflections';
import de from '../../../../i18n/de-CH/reflection.json';
import en from '../../../../i18n/en/reflection.json';
import fr from '../../../../i18n/fr-CH/reflection.json';
import it_ from '../../../../i18n/it-CH/reflection.json';
import { I18n } from '../../../core/i18n/i18n';
import { settingsDictionary } from '../../../core/settings/settings.i18n';
import frozen from '../plan/reflection-built-in.frozen.json';
import { Draft, clean, draftErrors, moved, toItem } from './reflection-draft';
import { ReflectionPanel } from './reflection-panel';
import { QuestionLists, ReflectionApi } from './reflection.api';

// *Reflexion* in the settings (slice 2F.11; REQ-CUST-ACAD-057; UJ-17.S94, E94).

const draft = (text: string, key = '', builtIn = ''): Draft => ({ id: 0, text, key, builtIn });

describe('the lists of the reflection in the form', () => {
  it('keeps a built-in entry while its text is unchanged and makes it the text of the school otherwise', () => {
    expect(clean('  Ich \n lerne ')).toBe('Ich lerne');
    expect(toItem(draft('Immer ', 'scale.1', 'Immer'))).toEqual({ key: 'scale.1', text: '' });
    expect(toItem(draft('Oft', 'scale.1', 'Immer'))).toEqual({ key: '', text: 'Oft' });
  });

  it('finds a missing, a long and a double text and moves an entry inside the list', () => {
    const errors = draftErrors([draft('a'), draft(' '), draft('ä'.repeat(5)), draft(' a ')], 4);
    expect([...errors]).toEqual([
      [1, 'empty'],
      [2, 'long'],
      [3, 'double'],
    ]);
    expect(moved(['a', 'b', 'c'], 0, 1)).toEqual(['b', 'a', 'c']);
    expect(moved(['a', 'b'], 0, -1)).toEqual(['a', 'b']);
    expect(moved(['a', 'b'], 1, 1)).toEqual(['a', 'b']);
  });

  // Answers are kept as positions in a version whose built-in entries are only keys, so another wording would change answers already
  // given. A new wording takes these steps, and the old key stays:
  // 1. a new key with the text in the four reflection.json; 2. the same lines added to reflection-built-in.frozen.json (never changed
  // there); 3. the number of keys below; 4. the key in BUILT_IN (plan/reflection-entry.ts); 5. on the server the number of built-in
  // entries (`itemKind.builtIn` in completions/questions.go) and which of them `builtIn()` puts into the set of a new school.
  it('never changes the text of a built-in key, in no language', () => {
    for (const [locale, dictionary] of Object.entries({ 'de-CH': de, 'fr-CH': fr, 'it-CH': it_, en })) {
      const builtIn = Object.entries(dictionary).filter(([key]) => /^(scale|statement|question)\./.test(key));
      expect(Object.fromEntries(builtIn), locale).toEqual((frozen as Record<string, unknown>)[locale]);
      expect(builtIn).toHaveLength(26);
    }
  });
});

describe('the card Reflexion', () => {
  async function render() {
    const builtIn = ReflectionCatalog.fromPartial({
      scale: [{ key: 'scale.1' }, { key: 'scale.2' }],
      statements: [{ key: 'statement.9' }],
      questions: [{ key: 'question.4' }],
    });
    const saves: QuestionLists[] = [];
    const from: string[] = [];
    const changes = signal(0);
    const server = { catalog: builtIn };
    const outcome: { fail: unknown } = { fail: undefined };
    const api = {
      changes,
      read: () => Promise.resolve({ catalog: server.catalog, defaults: builtIn }),
      save: (_key: string, catalogId: string, lists: QuestionLists) => {
        saves.push(lists);
        from.push(catalogId);
        return outcome.fail
          ? Promise.reject(outcome.fail as Error)
          : Promise.resolve({
              catalog: ReflectionCatalog.fromPartial({ catalogId: 'v2', ...lists }),
              savedAt: new Date('2026-11-13T08:00:00Z'),
            });
      },
    };
    TestBed.overrideComponent(ReflectionPanel, { set: { providers: [{ provide: ReflectionApi, useValue: api }] } });
    const i18n = TestBed.inject(I18n);
    await i18n.use('de-CH');
    await i18n.register('settings', settingsDictionary);
    const fixture = TestBed.createComponent(ReflectionPanel);
    const el: HTMLElement = fixture.nativeElement;
    const all = (id: string) => [...el.querySelectorAll<HTMLElement>(`[data-e2e="settings.reflection${id}"]`)];
    await vi.waitUntil(() => {
      fixture.detectChanges();
      return all('.shown').length > 0;
    });
    const settle = async () => {
      for (let round = 0; round < 4; round++) {
        fixture.detectChanges();
        await fixture.whenStable();
      }
    };
    const click = async (id: string, nth = 0) => {
      all(id)[nth]!.click();
      await settle();
    };
    const fields = () => all('.text') as HTMLTextAreaElement[];
    const type = async (nth: number, text: string) => {
      fields()[nth]!.value = text;
      fields()[nth]!.dispatchEvent(new Event('input'));
      await settle();
    };
    /** Another admin saves `text` as the only statement; `live` tells this window at once. */
    const elsewhere = async (text: string, live: boolean) => {
      server.catalog = ReflectionCatalog.fromPartial({ ...builtIn, catalogId: 'v2', statements: [{ text }] });
      if (live) changes.update((n) => n + 1);
      await settle();
    };
    return { all, click, type, fields, saves, from, outcome, el, elsewhere };
  }

  it('saves the changed entry as the text of the school, a new one and the order, and shows them', async () => {
    const page = await render();
    expect(page.all('.shown').map((e) => e.textContent!.trim())).toEqual([
      'Immer · Meistens',
      'Ich arbeite konzentriert.',
      'Schreibe 3 Dinge auf, die in dieser Epoche schwierig für Dich waren.',
    ]);
    await page.click('.edit');
    await page.type(1, 'Oft');
    await page.click('.add', 1);
    await page.type(3, 'Ich lerne jeden Tag etwas Neues.');
    await page.click('.up', 3);
    await page.click('.save');
    expect(page.saves).toEqual([
      {
        scale: [
          { key: 'scale.1', text: '' },
          { key: '', text: 'Oft' },
        ],
        statements: [
          { key: '', text: 'Ich lerne jeden Tag etwas Neues.' },
          { key: 'statement.9', text: '' },
        ],
        questions: [{ key: 'question.4', text: '' }],
      },
    ]);
    expect(page.all('.form')).toEqual([]);
    expect(page.all('.shown')[0]!.textContent).toContain('Immer · Oft');
    expect(page.all('.saved')[0]!.textContent).toContain('09:00');
  });

  it('says what is wrong next to the field and saves nothing (UJ-17.E94)', async () => {
    const page = await render();
    await page.click('.edit');
    await page.type(2, '');
    await page.click('.remove', 0);
    await page.click('.save');
    expect(page.saves).toEqual([]);
    expect(page.el.textContent).toContain('Der Text fehlt.');
    expect(page.el.textContent).toContain('Es braucht mindestens zwei Antworten.');
    // The same at the button, with the way to the entry.
    expect(page.all('.failed')[0]!.textContent).toContain('Weiter oben stimmt eine Eingabe noch nicht.');
    await page.click('.failed.go');
    expect(document.activeElement).toBe(page.fields()[1]);
    // *Vorgabe wiederherstellen* fills the form with the built-in set; it holds once it is saved.
    await page.click('.restore');
    expect(page.fields().map((f) => f.value)[2]).toBe('Ich arbeite konzentriert.');
    expect(page.saves).toEqual([]);
    page.outcome.fail = new Error('connection closed');
    await page.click('.save');
    expect(page.all('.failed')[0]!.textContent).toContain('Nicht gespeichert');
    expect(page.fields().length).toBe(4);
  });

  it('says what somebody else saved while the form is open, keeps what is typed and replaces it only knowingly (UJ-17.E95)', async () => {
    const page = await render();
    await page.click('.edit');
    await page.type(2, 'Von mir.');
    await page.elsewhere('Von Beat.', true);
    expect(page.fields()[2]!.value).toBe('Von mir.');
    expect(page.all('.newer.added')[0]!.textContent).toContain('«Von Beat.»');
    expect(page.all('.newer.gone')[0]!.textContent).toContain('«Ich arbeite konzentriert.»');
    await page.click('.save');
    expect(page.saves).toEqual([]);
    await page.click('.newer.keep');
    expect(document.activeElement).toBe(page.all('.save')[0]);
    expect(page.all('.newer')).toEqual([]);
    await page.click('.save');
    expect(page.from).toEqual(['v2']);
    expect(page.saves[0]!.statements).toEqual([{ key: '', text: 'Von mir.' }]);
  });

  it('shows the newer version when the server refuses the save as stale, and loads it on request', async () => {
    const page = await render();
    await page.click('.edit');
    await page.type(2, 'Von mir.');
    await page.elsewhere('Von Beat.', false);
    page.outcome.fail = new GrpcError(GrpcStatus.ABORTED, 'stale');
    await page.click('.save');
    expect(page.from).toEqual(['']);
    expect(page.fields()[2]!.value).toBe('Von mir.');
    expect(page.all('.newer')).toHaveLength(1);
    expect(page.all('.failed')).toEqual([]);
    await page.click('.newer.load');
    expect(document.activeElement).toBe(page.fields()[0]);
    expect(page.fields()[2]!.value).toBe('Von Beat.');
    expect(page.all('.newer')).toEqual([]);
  });
});
