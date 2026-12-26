import { ChangeDetectionStrategy, Component } from '@angular/core';
import { TestBed } from '@angular/core/testing';
import { describe, expect, it } from 'vitest';
import { CallLinks, Calls } from './calls';

@Component({
  imports: [CallLinks],
  providers: [Calls],
  template: `
    <div skCalls="s1" callsGuardian="g1">
      <a href="tel:+41790001122"><b>079</b></a>
      <a href="mailto:mirjam@example.ch">E-Mail</a>
    </div>
  `,
  changeDetection: ChangeDetectionStrategy.OnPush,
})
class Row {}

describe('CallLinks', () => {
  it('remembers a tapped number and leaves the link alone (UJ-04.S97)', () => {
    const fixture = TestBed.createComponent(Row);
    fixture.detectChanges();
    const calls = fixture.debugElement.injector.get(Calls);
    const tap = (selector: string) => {
      const event = new MouseEvent('click', { bubbles: true, cancelable: true });
      let prevented = false;
      const host = fixture.nativeElement as HTMLElement;
      // Behind the handler of the row: what it did to the event; the test itself goes nowhere.
      host.addEventListener(
        'click',
        (e) => {
          prevented = e.defaultPrevented;
          e.preventDefault();
        },
        { once: true },
      );
      host.querySelector(selector)!.dispatchEvent(event);
      return prevented;
    };
    expect(tap('a[href^="mailto:"]')).toBe(false);
    expect(calls.last()).toBeUndefined();
    expect(tap('b')).toBe(false);
    expect(calls.last()).toEqual({ studentId: 's1', whose: 'g1' });
  });
});
