import { beforeEach, describe, expect, it } from 'vitest';
import { insertAt } from './text-draft';

// *Platzhalter einsetzen* (UJ-02.S81): the words go in at the cursor, and Ctrl+Z takes them away again.

let box: HTMLTextAreaElement;
beforeEach(() => {
  box = document.createElement('textarea');
  document.body.replaceChildren(box);
});

describe('putting a placeholder in', () => {
  it('puts it in the middle of the text and the cursor behind it', () => {
    box.value = 'kam am  zu uns.';
    box.setSelectionRange(7, 7);
    expect(insertAt(box, '{Eintrittsdatum}')).toBe('kam am {Eintrittsdatum} zu uns.');
    expect([box.selectionStart, box.selectionEnd]).toEqual([23, 23]);
    expect(document.activeElement).toBe(box);
  });

  it('replaces what is marked, and the browser can undo it', () => {
    box.focus();
    document.execCommand('insertText', false, 'Mia lernte gerne.');
    box.setSelectionRange(0, 3);
    expect(insertAt(box, '{Vorname}')).toBe('{Vorname} lernte gerne.');
    document.execCommand('undo');
    expect(box.value).toBe('Mia lernte gerne.');
  });
});
