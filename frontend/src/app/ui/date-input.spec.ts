import { Component, signal } from '@angular/core';
import { TestBed } from '@angular/core/testing';
import { DateDots, withDots } from './date-input';

@Component({
  imports: [DateDots],
  template: `<input skDate type="text" [value]="text()" (input)="take($event)" />`,
})
class Host {
  readonly text = signal('');
  take(event: Event): void {
    this.text.set((event.target as HTMLInputElement).value);
  }
}

// Issue 359, UJ-17.S7: the number keypad of a phone has no dot.
describe('the dots of a date field', () => {
  it('sets them between the day, the month and the year', () => {
    expect(withDots('15032015')).toBe('15.03.2015');
    expect(['1', '15', '150', '15.0', '15.032'].map(withDots)).toEqual(['1', '15', '15.0', '15.0', '15.03.2']);
  });

  it('does not disturb whoever types them, and leaves other text alone', () => {
    for (const text of ['4.3.2012', '14.03.2012', '14.', '14.3.', '4.12', '2015-03-15', '15. März', '']) {
      expect(withDots(text)).toBe(text);
    }
  });

  it('gives the page the dotted text as it is typed, and leaves a deletion and the middle of the text alone', async () => {
    const fixture = TestBed.createComponent(Host);
    await fixture.whenStable();
    const input: HTMLInputElement = fixture.nativeElement.querySelector('input');
    const type = (text: string, caret: number, inputType: string) => {
      input.value = text;
      input.setSelectionRange(caret, caret);
      input.dispatchEvent(new InputEvent('input', { inputType }));
    };
    for (const digit of '15032015') type(input.value + digit, input.value.length + 1, 'insertText');
    expect(fixture.componentInstance.text()).toBe('15.03.2015');
    type('1503', 4, 'deleteContentBackward');
    expect(fixture.componentInstance.text()).toBe('1503');
    type('115.03.2015', 1, 'insertText');
    expect(fixture.componentInstance.text()).toBe('115.03.2015');
  });
});
