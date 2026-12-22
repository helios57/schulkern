import { Directive, ElementRef, inject } from '@angular/core';

/**
 * Sets the dots of a date while it is typed (issue 359): "15032015" becomes "15.03.2015", because the number
 * keypad of a phone has no dot. Whoever types the dots is not disturbed ("4.3.2012" stays). Text with anything but
 * digits and dots stays as it is.
 */
export function withDots(text: string): string {
  if (!/^[\d.]*$/.test(text)) return text;
  return text.replace(/^(\d{2})(?=\d)/, '$1.').replace(/^(\d{1,2}\.\d{2})(?=\d)/, '$1.');
}

/**
 * `skDate` on a text input that takes a date as TT.MM.JJJJ. The dot comes with the next digit, never ahead, so
 * deleting works as usual; a deletion and typing in the middle of the text change nothing.
 */
@Directive({ selector: 'input[skDate]' })
export class DateDots {
  constructor() {
    const input = inject<ElementRef<HTMLInputElement>>(ElementRef).nativeElement;
    // In the capture phase: the handler of the template, which reads the value, runs after it.
    input.addEventListener(
      'input',
      (event) => {
        if (event instanceof InputEvent && event.inputType.startsWith('delete')) return;
        if (input.selectionStart !== input.value.length) return;
        const dotted = withDots(input.value);
        if (dotted !== input.value) input.value = dotted;
      },
      { capture: true },
    );
  }
}
