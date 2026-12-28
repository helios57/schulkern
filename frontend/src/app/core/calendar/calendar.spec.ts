import { Component, signal } from '@angular/core';
import { TestBed } from '@angular/core/testing';
import { DateDots } from '../../ui/date-input';
import { I18n } from '../i18n/i18n';
import { SessionStore } from '../rpc/session.store';

@Component({
  imports: [DateDots],
  template: `<input skDate type="date" [value]="day()" min="2027-01-04" max="2027-02-19" (input)="take($event)" />
    <input skDate type="text" id="free" />`,
})
class Host {
  readonly day = signal('2027-01-05');
  take(event: Event): void {
    this.day.set((event.target as HTMLInputElement).value);
  }
}

// Issue 521, UJ-17.S181, REQ-TECH-RPC-019. Today is 11 January 2027, or another day of a test.
describe('the calendar of a date field', () => {
  async function open(today = { year: 2027, month: 1, day: 11 }, pointerType = 'mouse', selector = 'input') {
    TestBed.configureTestingModule({ providers: [{ provide: SessionStore, useValue: { me: () => ({ today }) } }] });
    await TestBed.inject(I18n).use('de-CH');
    const fixture = TestBed.createComponent(Host);
    document.body.append(fixture.nativeElement);
    await fixture.whenStable();
    const field = (fixture.nativeElement as HTMLElement).querySelector<HTMLInputElement>(selector)!;
    const at = { bubbles: true, cancelable: true, clientX: field.getBoundingClientRect().right - 5 };
    field.dispatchEvent(new PointerEvent('pointerdown', { ...at, pointerType }));
    field.dispatchEvent(new MouseEvent('click', at));
    await vi.waitFor(() => expect(document.querySelector('sk-calendar')).not.toBeNull());
    const calendar = document.querySelector<HTMLElement>('sk-calendar')!;
    const days = () => [...calendar.querySelectorAll<HTMLButtonElement>('td button')];
    const click = async (e2e: string) => {
      calendar.querySelector<HTMLElement>(`[data-e2e="calendar.${e2e}"]`)!.click();
      await fixture.whenStable();
      TestBed.tick();
    };
    return { fixture, field, calendar, days, click };
  }
  afterEach(() => {
    TestBed.resetTestingModule();
    document.querySelectorAll('sk-calendar').forEach((c) => c.remove());
  });

  it('offers only the days between min and max of the field', async () => {
    const { calendar, days, click, field } = await open();
    const off = () => days().filter((d) => d.disabled);
    expect(off().map((d) => d.textContent!.trim())).toEqual(['28', '29', '30', '31', '1', '2', '3']);
    await click('back');
    expect(calendar.querySelector<HTMLSelectElement>('[data-e2e="calendar.month"]')!.value).toBe('1');
    await click('next');
    await click('next');
    expect(calendar.querySelector<HTMLSelectElement>('[data-e2e="calendar.month"]')!.value).toBe('2');
    expect(off()[0]!.textContent!.trim()).toBe('20');
    expect(calendar.querySelector<HTMLSelectElement>('[data-e2e="calendar.year"]')!.options).toHaveLength(1);
    await click('today');
    expect(field.value).toBe('2027-01-11');
  });

  it('has no Heute when today lies outside', async () => {
    const { calendar } = await open({ year: 2027, month: 3, day: 1 });
    expect(calendar.querySelector<HTMLButtonElement>('[data-e2e="calendar.today"]')!.disabled).toBe(true);
  });

  it('gives the focus back to the field, but not to a finger: the keypad would open', async () => {
    const mouse = await open(undefined, 'mouse', '#free');
    await mouse.click('today');
    expect(mouse.field.value).toBe('11.01.2027');
    expect(document.activeElement).toBe(mouse.field);
    mouse.field.blur();
    TestBed.resetTestingModule();
    const finger = await open(undefined, 'touch', '#free');
    await finger.click('today');
    expect(finger.field.value).toBe('11.01.2027');
    expect(document.activeElement).not.toBe(finger.field);
  });

  it('hears Escape and typing while it is still opening', async () => {
    const { field } = await open(undefined, 'mouse', '#free');
    const press = (key: string) =>
      field.dispatchEvent(new KeyboardEvent('keydown', { key, bubbles: true, cancelable: true }));
    press('Escape');
    expect(document.querySelector('sk-calendar')).toBeNull();
    let shown = 0;
    const watch = new MutationObserver(() => shown++);
    watch.observe(document.body, { childList: true });
    const sheet = vi.fn();
    document.body.addEventListener('keydown', (e) => e.key === 'Escape' && sheet());
    for (const stop of [
      () => press('Escape'),
      () => field.dispatchEvent(new InputEvent('input', { inputType: 'insertText' })),
    ]) {
      shown = 0;
      press('ArrowDown');
      stop();
      await vi.waitFor(() => expect(shown).toBeGreaterThan(0)); // it came
      await vi.waitFor(() => expect(document.querySelector('sk-calendar')).toBeNull()); // and went by itself
    }
    expect(sheet).not.toHaveBeenCalled();
    press('ArrowDown');
    await vi.waitFor(() => expect(document.querySelector('sk-calendar')).not.toBeNull());
    watch.disconnect();
  });
});
