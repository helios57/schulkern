import { TestBed } from '@angular/core/testing';
import { I18n } from '../i18n/i18n';
import { ICONS, MenuWidth, NARROWEST, WIDEST, byKey, fitted } from './menu-width';
import { shellDictionary } from './shell.i18n';

// Issue 504, UJ-13.S21: the width of the menu.
describe('the width of the menu', () => {
  it('has the names whole or the icons alone', () => {
    expect([20, 95, 96, 130, 200.4, 900].map(fitted)).toEqual([ICONS, ICONS, NARROWEST, 130, 200, WIDEST]);
  });

  it('follows the keys', () => {
    expect(byKey('ArrowRight', 200)).toBe(216);
    expect(byKey('ArrowLeft', 200)).toBe(184);
    expect(byKey('ArrowLeft', NARROWEST)).toBe(ICONS);
    expect(byKey('ArrowRight', ICONS)).toBe(NARROWEST);
    expect([byKey('Home', 200), byKey('End', 200), byKey('Enter', 200), byKey('Tab', 200)]).toEqual([
      ICONS,
      WIDEST,
      0,
      undefined,
    ]);
  });

  it('is kept on the device, names the icons that stand alone, and goes back to the longest name', async () => {
    localStorage.setItem('sk.menuWidth', '70');
    const app = document.createElement('div');
    app.className = 'sk-app';
    app.innerHTML = '<nav class="sk-menu"><a href="#">Zugangsdaten</a></nav>';
    document.body.append(app);
    await TestBed.inject(I18n).use('de-CH');
    await TestBed.inject(I18n).register('shell', shellDictionary);
    const fixture = TestBed.createComponent(MenuWidth);
    await fixture.whenStable();
    const el: HTMLElement = fixture.nativeElement;
    const handle = el.querySelector<HTMLElement>('[role="separator"]')!;
    expect(app.classList.contains('sk-app--icons')).toBe(true);
    expect(app.style.getPropertyValue('--sk-menu-w')).toBe('64px');
    app.querySelector('a')!.dispatchEvent(new FocusEvent('focusin', { bubbles: true }));
    await fixture.whenStable();
    expect(el.querySelector('.sk-menu-tip')?.textContent).toBe('Zugangsdaten');
    handle.dispatchEvent(new KeyboardEvent('keydown', { key: 'End' }));
    expect([app.style.getPropertyValue('--sk-menu-w'), localStorage.getItem('sk.menuWidth')]).toEqual(['360px', '360']);
    expect(app.className).toBe('sk-app sk-app--names');
    handle.dispatchEvent(new KeyboardEvent('keydown', { key: 'Enter' }));
    await fixture.whenStable();
    expect([app.style.getPropertyValue('--sk-menu-w'), localStorage.getItem('sk.menuWidth')]).toEqual(['', null]);
    expect(el.querySelector('.sk-menu-tip')).toBeNull();
    app.remove();
  });
});
