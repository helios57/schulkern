import { TestBed } from '@angular/core/testing';
import { describe, expect, it } from 'vitest';
import { FormattedBox } from './formatted-box';

describe('a text of the school in its frame', () => {
  it('shows paragraphs, one list for neighbouring points and bold words, and never markup', () => {
    const fixture = TestBed.createComponent(FormattedBox);
    const line = (text: string, bullet = false, bold = false) => ({ bullet, runs: [{ text, bold }] });
    fixture.componentRef.setInput('text', {
      title: 'Titel',
      blocks: [line('<b>Eins</b>'), line('a', true), line('b', true, true), line('Zwei')],
    });
    fixture.detectChanges();
    const host = fixture.nativeElement as HTMLElement;
    // A long word or address breaks inside the frame (UJ-02.S127 looks at 320 px).
    expect(host.classList).toContain('sk-wrap-anywhere');
    expect([...host.querySelectorAll('p, li')].map((e) => e.textContent.trim())).toEqual([
      'Titel',
      '<b>Eins</b>',
      'a',
      'b',
      'Zwei',
    ]);
    expect(host.querySelectorAll('ul')).toHaveLength(1);
    expect(host.querySelector('li .sk-strong')?.textContent).toBe('b');
    fixture.componentRef.setInput('text', { title: '', blocks: [line('Eins')] });
    fixture.detectChanges();
    expect(host.querySelector('[data-e2e="box.title"]')).toBeNull();
  });
});
