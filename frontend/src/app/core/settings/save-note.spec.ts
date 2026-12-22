import { ChangeDetectionStrategy, Component, signal } from '@angular/core';
import { TestBed } from '@angular/core/testing';
import { SaveNote } from './save-note';

// Issue 359, UJ-17.E100: the note comes into view after a save, and leaves the page where it is while somebody types.
@Component({
  imports: [SaveNote],
  template: `
    <input #name (input)="wrong.set(!name.value)" />
    <button type="button" (click)="tried.set(true)">Speichern</button>
    <sk-save-note okId="ok" badId="bad" [failed]="tried() && wrong() ? 'Nicht gespeichert' : ''" />
  `,
  changeDetection: ChangeDetectionStrategy.OnPush,
})
class Card {
  readonly wrong = signal(true);
  readonly tried = signal(false);
}

describe('the note at the button', () => {
  it('scrolls into view after the click, not while the refused name is typed again', async () => {
    const fixture = TestBed.createComponent(Card);
    await fixture.whenStable();
    const host: HTMLElement = fixture.nativeElement;
    document.body.append(host);
    const scrolled = vi.spyOn(host.querySelector('sk-save-note')!, 'scrollIntoView');
    const [field, button] = [host.querySelector('input')!, host.querySelector('button')!];
    const type = async (text: string) => {
      field.value = text;
      field.dispatchEvent(new Event('input', { bubbles: true }));
      await fixture.whenStable();
    };
    button.click();
    await fixture.whenStable();
    expect(scrolled).toHaveBeenCalledTimes(1);
    await type('O');
    expect(host.querySelector('[data-e2e="bad"]')).toBeNull();
    await type('');
    expect(host.querySelector('[data-e2e="bad"]')).not.toBeNull();
    expect(scrolled).toHaveBeenCalledTimes(1);
    // Fixed and broken again, then saved again: the note comes back into view.
    await type('O');
    button.click();
    fixture.componentInstance.wrong.set(true);
    await fixture.whenStable();
    expect(scrolled).toHaveBeenCalledTimes(2);
    host.remove();
  });
});
