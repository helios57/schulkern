import { ChangeDetectionStrategy, Component, signal } from '@angular/core';
import { TestBed } from '@angular/core/testing';
import { Button } from '../../ui/button';
import { SaveNote } from './save-note';

// Issue 359, UJ-17.E100: the note comes into view after a save, and leaves the page where it is while somebody types.
@Component({
  imports: [Button, SaveNote],
  template: `
    <section class="sk-card">
      <input #name (input)="wrong.set(!name.value)" />
      <button skButton variant="primary" type="button" (click)="tried.set(true)">Speichern</button>
      <sk-save-note okId="ok" badId="bad" [failed]="tried() && wrong() ? 'Nicht gespeichert' : ''" />
    </section>
    @if (closed()) {
      <sk-save-note okId="row" badId="rowBad" saved="Gespeichert" />
    }
  `,
  changeDetection: ChangeDetectionStrategy.OnPush,
})
class Card {
  readonly wrong = signal(true);
  readonly tried = signal(false);
  readonly closed = signal(false);
}

describe('the note at the button', () => {
  async function render() {
    const fixture = TestBed.createComponent(Card);
    await fixture.whenStable();
    const host: HTMLElement = fixture.nativeElement;
    document.body.append(host);
    onTestFinished(() => host.remove());
    const scrolled = vi.spyOn(Element.prototype, 'scrollIntoView');
    onTestFinished(() => scrolled.mockRestore());
    const [field, button] = [host.querySelector('input')!, host.querySelector('button')!];
    return {
      card: fixture.componentInstance,
      scrolled,
      stable: () => fixture.whenStable(),
      bad: () => host.querySelector('[data-e2e="bad"]'),
      click: async () => {
        button.click();
        await fixture.whenStable();
      },
      type: async (text: string) => {
        field.value = text;
        field.dispatchEvent(new Event('input', { bubbles: true }));
        await fixture.whenStable();
      },
    };
  }

  it('scrolls into view after the click, not while the refused name is typed again', async () => {
    const page = await render();
    await page.click();
    expect(page.scrolled).toHaveBeenCalledTimes(1);
    await page.type('O');
    expect(page.bad()).toBeNull();
    await page.type('');
    expect(page.bad()).not.toBeNull();
    expect(page.scrolled).toHaveBeenCalledTimes(1);
  });

  it('comes back into view when the save is refused again for the same reason', async () => {
    const page = await render();
    await page.click();
    await page.click();
    expect(page.scrolled).toHaveBeenCalledTimes(2);
    await page.type('O');
    await page.click();
    expect(page.bad()).toBeNull();
    expect(page.scrolled).toHaveBeenCalledTimes(2);
  });

  it('leaves the page where it is when a note is made while somebody types elsewhere', async () => {
    const page = await render();
    await page.click();
    await page.type('Oberstufe');
    page.scrolled.mockClear();
    page.card.closed.set(true);
    await page.stable();
    expect(page.scrolled).not.toHaveBeenCalled();
  });
});
