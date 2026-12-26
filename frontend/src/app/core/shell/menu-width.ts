import { ChangeDetectionStrategy, Component, DOCUMENT, DestroyRef, inject, signal } from '@angular/core';
import { I18n } from '../i18n/i18n';

/** The widths of the menu in CSS pixels: with the icons alone, the narrowest and the widest one with the names. */
export const ICONS = 64;
export const NARROWEST = 128;
export const WIDEST = 360;
const STEP = 16;
const KEPT = 'sk.menuWidth';

/** The width somebody asked for as the menu takes it: too narrow for the names, it keeps the icons alone. */
export function fitted(width: number): number {
  if (width < (ICONS + NARROWEST) / 2) return ICONS;
  return Math.round(Math.min(WIDEST, Math.max(NARROWEST, width)));
}

/** The width after a key at the handle, `now` as the menu stands; 0 is the width by the longest name, undefined for a key that means nothing here. */
export function byKey(key: string, now: number): number | undefined {
  switch (key) {
    case 'ArrowLeft':
      return now <= NARROWEST ? ICONS : fitted(now - STEP);
    case 'ArrowRight':
      return now < NARROWEST ? NARROWEST : fitted(now + STEP);
    case 'Home':
      return ICONS;
    case 'End':
      return WIDEST;
    case 'Enter':
      return 0;
    default:
      return undefined;
  }
}

/**
 * The handle at the right edge of the menu (issue 504, boards Dashboard, Home; UJ-13.S21): the mouse or the arrow keys make the menu wider or narrower,
 * Enter or a double click gives it the width of its longest name back. Very narrow, only the icons stand there, and the name comes on hover and focus.
 * The device keeps the width. The frame shows it after itself, and boot.js loads it with the frame (frontend/scripts/starts.mjs); on a phone the menu is the bar at the bottom, and there is no handle (menu.css).
 */
@Component({
  selector: 'sk-menu-width',
  template: `
    <div
      class="sk-menu-handle"
      role="separator"
      tabindex="0"
      aria-orientation="vertical"
      aria-controls="sk-menu"
      [attr.aria-label]="i18n.t('shell.menu.width')"
      [attr.aria-valuemin]="ICONS"
      [attr.aria-valuemax]="WIDEST"
      [attr.aria-valuenow]="now()"
      (pointerdown)="grab($event)"
      (keydown)="key($event)"
      (dblclick)="set(0)"
      data-e2e="shell.menu.handle"
    ></div>
    @if (tip(); as t) {
      <div class="sk-menu-tip" aria-hidden="true" [style.top.px]="t.top" data-e2e="shell.menu.tip">{{ t.text }}</div>
    }
  `,
  changeDetection: ChangeDetectionStrategy.OnPush,
})
export class MenuWidth {
  protected readonly i18n = inject(I18n);
  protected readonly ICONS = ICONS;
  protected readonly WIDEST = WIDEST;
  private readonly document = inject(DOCUMENT);
  private readonly app = this.document.querySelector<HTMLElement>('.sk-app')!;
  private readonly menu = this.app.querySelector<HTMLElement>('.sk-menu')!;
  /** The width of the menu as it stands. */
  protected readonly now = signal(0);
  protected readonly tip = signal<{ top: number; text: string } | null>(null);
  private icons = false;

  constructor() {
    this.set(this.kept(), false);
    const stop = new AbortController();
    const seen = typeof ResizeObserver === 'undefined' ? undefined : new ResizeObserver(() => this.measure());
    seen?.observe(this.menu);
    for (const name of ['pointerover', 'focusin'] as const)
      this.menu.addEventListener(name, (event) => this.name(event), { signal: stop.signal });
    for (const name of ['pointerleave', 'focusout', 'scroll', 'click'] as const)
      this.menu.addEventListener(name, () => this.tip.set(null), { signal: stop.signal });
    inject(DestroyRef).onDestroy(() => {
      seen?.disconnect();
      stop.abort();
    });
  }

  private measure(): void {
    const width = Math.round(this.menu.getBoundingClientRect().width);
    this.now.set(width);
    this.app.style.setProperty('--sk-menu-now', `${width}px`);
  }

  /** Takes a width; 0 is the one of the longest name. */
  protected set(width: number, keep = true): void {
    if (width) this.app.style.setProperty('--sk-menu-w', `${width}px`);
    else this.app.style.removeProperty('--sk-menu-w');
    this.icons = width > 0 && width < NARROWEST;
    this.app.classList.toggle('sk-app--icons', this.icons);
    this.app.classList.toggle('sk-app--names', width >= NARROWEST);
    this.tip.set(null);
    this.measure();
    if (!keep) return;
    try {
      if (width) localStorage.setItem(KEPT, String(width));
      else localStorage.removeItem(KEPT);
    } catch {
      // Without storage the width holds until the page is loaded again.
    }
  }

  private kept(): number {
    try {
      const width = Number(localStorage.getItem(KEPT));
      return width > 0 ? fitted(width) : 0;
    } catch {
      return 0;
    }
  }

  protected grab(event: PointerEvent): void {
    if (event.button !== 0) return;
    const handle = event.currentTarget as HTMLElement;
    const stop = new AbortController();
    const left = this.menu.getBoundingClientRect().left;
    handle.setPointerCapture(event.pointerId);
    handle.addEventListener('pointermove', (e) => this.set(fitted(e.clientX - left)), { signal: stop.signal });
    for (const end of ['pointerup', 'pointercancel', 'lostpointercapture'] as const)
      handle.addEventListener(end, () => stop.abort(), { signal: stop.signal });
  }

  protected key(event: KeyboardEvent): void {
    const width = byKey(event.key, this.now());
    if (width === undefined) return;
    event.preventDefault();
    this.set(width);
  }

  /** The name of an entry whose icon stands alone, beside it. */
  private name(event: Event): void {
    const link = this.icons ? (event.target as Element).closest('a') : null;
    if (!link) return this.tip.set(null);
    const box = link.getBoundingClientRect();
    this.tip.set({ top: box.top + box.height / 2, text: (link.textContent ?? '').trim() });
  }
}
