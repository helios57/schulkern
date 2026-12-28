import { DestroyRef, Directive, ElementRef, Injector, inject, signal } from '@angular/core';
import calendarCss from '../../styles/calendar.css' with { loader: 'file' };
import type { OpenCalendar } from '../core/calendar/calendar';
import { SessionStore } from '../core/rpc/session.store';
import { loadStyles } from '../core/styles';

/**
 * Sets the dots of a date while it is typed (issue 359): "15032015" becomes "15.03.2015", because the number
 * keypad of a phone has no dot. Whoever types the dots is not disturbed ("4.3.2012" stays). Text with anything but
 * digits and dots stays as it is.
 */
export function withDots(text: string): string {
  if (!/^[\d.]*$/.test(text)) return text;
  return text.replace(/^(\d{2})(?=\d)/, '$1.').replace(/^(\d{1,2}\.\d{2})(?=\d)/, '$1.');
}

/** How much of the right end of a field its calendar sign takes. */
const SIGN = 44;

/**
 * `skDate` on an input that takes a date, as TT.MM.JJJJ or `type="date"`; every date field has it (frontend/scripts/check-date-fields.mjs walks the templates).
 *
 * The dot comes with the next digit, never ahead, so deleting works as usual; a deletion and typing in the middle of the text change nothing.
 *
 * A click opens the calendar under the field (issue 521, UJ-17.S181), and typing goes on; the arrow down leads into it, Escape closes it. With a finger the
 * sign at its right end opens it, so the keypad of the phone stays closed. The calendar is loaded when it is first asked for (core/calendar).
 */
@Directive({
  selector: 'input[skDate]',
  host: { class: 'sk-day-field', 'aria-haspopup': 'dialog' },
})
export class DateDots {
  private readonly injector = inject(Injector);
  private readonly input = inject<ElementRef<HTMLInputElement>>(ElementRef).nativeElement;
  protected readonly open = signal<OpenCalendar | null>(null);
  private asked = false;
  /** Whether she still wants the calendar that is opening: Escape and typing end that too. */
  private wanted = false;
  private destroyed = false;

  constructor() {
    const input = this.input;
    loadStyles(calendarCss).catch((error) => console.warn('the sign of the date field did not load', error));
    // In the capture phase: the handler of the template, which reads the value, runs after it.
    input.addEventListener(
      'input',
      (event) => {
        this.wanted = false;
        this.open()?.close(); // she types on, or took a day
        if (event instanceof InputEvent && event.inputType.startsWith('delete')) return;
        if (input.type === 'date' || input.selectionStart !== input.value.length) return;
        const dotted = withDots(input.value);
        if (dotted !== input.value) input.value = dotted;
      },
      { capture: true },
    );
    let finger = false;
    input.addEventListener('pointerdown', (event) => {
      finger = event.pointerType === 'touch';
      if (finger && this.onSign(event)) event.preventDefault();
    });
    input.addEventListener('mousedown', (event) => {
      if (finger && this.onSign(event)) event.preventDefault(); // no focus, no keypad
    });
    input.addEventListener('click', (event) => {
      if (finger && !this.onSign(event)) return;
      event.preventDefault(); // the calendar of the browser does not open besides
      void this.show(false, finger);
    });
    input.addEventListener('keydown', (event) => {
      if (event.key === 'Escape' && this.asked && this.wanted) {
        // An open calendar hears Escape itself; the sheet the field lies on stays open here too.
        event.preventDefault();
        event.stopPropagation();
        this.wanted = false;
      }
      if (event.key !== 'ArrowDown') return;
      event.preventDefault();
      void this.show(true, false);
    });
    inject(DestroyRef).onDestroy(() => {
      this.destroyed = true;
      this.open()?.close();
    });
  }

  private onSign(event: MouseEvent): boolean {
    return event.clientX > this.input.getBoundingClientRect().right - SIGN;
  }

  private async show(focus: boolean, byTouch: boolean): Promise<void> {
    // Asked for only now: the session knows the day, and a page without one has no calendar.
    const today = this.injector.get(SessionStore, null, { optional: true })?.me()?.today;
    if (!today || this.input.disabled || this.input.readOnly) return;
    this.wanted = true;
    if (this.asked) return;
    this.asked = true;
    try {
      if (!this.open()) {
        const { openCalendar } = await import('../core/calendar/calendar');
        if (this.destroyed) return;
        const opened = await openCalendar(this.input, today, this.injector, byTouch, () => this.open.set(null));
        this.open.set(opened);
        if (this.destroyed || !this.wanted) return opened.close();
      }
      if (focus) this.open()?.focus();
    } catch (error) {
      console.warn('the calendar did not open', error); // the field takes a typed date as before
    } finally {
      this.asked = false;
    }
  }
}
