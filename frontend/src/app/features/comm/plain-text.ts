import { ChangeDetectionStrategy, Component, computed, input } from '@angular/core';

/** A piece of a text: words, or an address shown exactly as it was typed. */
export interface Piece {
  text: string;
  href: string;
}

/**
 * The pieces of a text people typed: http and https addresses become links whose text is the address itself, so nobody is led anywhere
 * else than she reads. A full stop, comma or bracket after an address belongs to the sentence.
 */
export function pieces(text: string): Piece[] {
  const out: Piece[] = [];
  let at = 0;
  for (const m of text.matchAll(/https?:\/\/[^\s<>"«»]+/gi)) {
    const address = m[0].replace(/[.,;:!?)\]}']+$/, '');
    if (!URL.canParse(address)) continue;
    if (m.index > at) out.push({ text: text.slice(at, m.index), href: '' });
    out.push({ text: address, href: address });
    at = m.index + address.length;
  }
  if (at < text.length) out.push({ text: text.slice(at), href: '' });
  return out;
}

/** A text people typed: plain text with its line breaks and visible links; textContent keeps every character as it is. */
@Component({
  selector: 'sk-plain-text',
  template: `@for (p of parts(); track $index) {
    @if (p.href) {
      <a [href]="p.href" target="_blank" rel="noopener noreferrer nofollow" [textContent]="p.text"></a>
    } @else {
      <span [textContent]="p.text"></span>
    }
  }`,
  host: { class: 'sk-cm-text' },
  changeDetection: ChangeDetectionStrategy.OnPush,
})
export class PlainText {
  readonly text = input.required<string>();
  protected readonly parts = computed(() => pieces(this.text()));
}
