import { Component, signal } from '@angular/core';
import { TestBed } from '@angular/core/testing';
import { expect, it } from 'vitest';
import { SavedChoice } from './saved-choice';

// A select that saves at once: what is chosen last stays while earlier choices are answered, in whatever way they end.
it('shows the last choice until every save has ended, then what is held', async () => {
  const ends: ((ok: boolean) => void)[] = [];
  @Component({
    imports: [SavedChoice],
    template: `<select [skSaved]="held()" #s="skSaved" (change)="s.until(save())">
      @for (n of [1, 2, 3]; track n) {
        <option [value]="n">{{ n }}</option>
      }
    </select>`,
  })
  class Host {
    readonly held = signal(2);
    save() {
      return new Promise<void>((resolve, reject) => ends.push((ok) => (ok ? resolve() : reject(new Error('lost')))));
    }
  }
  const page = TestBed.createComponent(Host);
  await page.whenStable();
  const select = (page.nativeElement as HTMLElement).querySelector('select')!;
  const choose = (v: string) => {
    select.value = v;
    select.dispatchEvent(new Event('change'));
  };
  const end = async (nth: number, ok: boolean) => {
    ends[nth]!(ok);
    for (let i = 0; i < 4; i++) await page.whenStable();
  };
  expect(select.value).toBe('2');
  choose('3');
  choose('1');
  page.componentInstance.held.set(3);
  await end(0, true);
  expect(select.value).toBe('1');
  await end(1, false);
  expect(select.value).toBe('3');
  page.componentInstance.held.set(2);
  await page.whenStable();
  expect(select.value).toBe('2');
});
