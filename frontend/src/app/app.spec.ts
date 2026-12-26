import { Component } from '@angular/core';
import { TestBed } from '@angular/core/testing';
import { Router, provideRouter } from '@angular/router';
import { App } from './app';
import { I18n } from './core/i18n/i18n';
import { SessionEnd } from './core/session-end';
import { LossSheet } from './core/shell/loss.sheet';
import { shellDictionary } from './core/shell/shell.i18n';

@Component({ template: '<button data-e2e="below">Abmelden</button>' })
class Below {}

describe('App', () => {
  it('asks before entries are lost, over a page that cannot be used meanwhile', async () => {
    TestBed.configureTestingModule({ providers: [provideRouter([{ path: '', component: Below }])] });
    const i18n = TestBed.inject(I18n);
    await i18n.use('de-CH');
    await i18n.register('shell', shellDictionary);
    const fixture = TestBed.createComponent(App);
    await TestBed.inject(Router).navigateByUrl('/');
    await fixture.whenStable();
    const el: HTMLElement = fixture.nativeElement;
    document.body.append(el);
    const at = (id: string) => el.querySelector<HTMLElement>(`[data-e2e="${id}"]`);
    const session = TestBed.inject(SessionEnd);
    session.keep({ waiting: () => 3, end: async () => undefined }, LossSheet);
    const below = at('below')!;

    for (const [whose, words, tap, lose] of [
      ['', /^3 Einträge sind noch nicht übertragen/, 'shell.loss.leave', true],
      ['Beat Zimmermann', /^3 Haken von Beat Zimmermann sind noch nicht übertragen/, 'shell.loss.stay', false],
    ] as const) {
      const answer = session.mayLose(whose);
      await fixture.whenStable();
      expect(at('shell.loss.text')!.textContent!.trim()).toMatch(words);
      expect(document.activeElement).toBe(at('shell.loss.stay'));
      expect(el.querySelector('sk-loss-sheet')!.className).toContain('sk-fb-layer');
      below.focus();
      expect(document.activeElement).not.toBe(below);
      at(tap)!.click();
      expect(await answer).toBe(lose);
      await fixture.whenStable();
      expect(at('shell.loss')).toBeNull();
      below.focus();
      expect(document.activeElement).toBe(below);
    }
    el.remove();
  });
});
