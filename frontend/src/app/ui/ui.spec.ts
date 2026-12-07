import { Component, signal } from '@angular/core';
import { TestBed } from '@angular/core/testing';
import { Button, ButtonVariant } from './button';
import { Card } from './card';
import { Chip, ChipTone } from './chip';
import { Field, Input } from './field';
import { Icon } from './icon';

@Component({
  imports: [Button, Card, Chip, Field, Input, Icon],
  template: `
    <section skCard>
      <button skButton [variant]="variant()" [block]="block()">Senden</button>
      <a skButton href="/">Zurück</a>
      <span skChip [tone]="tone()"><sk-icon name="check" /> Bereit</span>
      <sk-field label="E-Mail" [help]="help()" [error]="error()">
        <input skInput type="email" />
      </sk-field>
    </section>
  `,
})
class Host {
  readonly variant = signal<ButtonVariant>('default');
  readonly block = signal(false);
  readonly tone = signal<ChipTone>('neutral');
  readonly help = signal<string | undefined>(undefined);
  readonly error = signal<string | undefined>(undefined);
}

describe('ui primitives', () => {
  async function render() {
    const fixture = TestBed.createComponent(Host);
    await fixture.whenStable();
    const el: HTMLElement = fixture.nativeElement;
    return { fixture, host: fixture.componentInstance, el };
  }

  it('renders the design classes', async () => {
    const { el } = await render();
    expect(el.querySelector('section')!.className).toBe('sk-card');
    expect(el.querySelector('button')!.className).toBe('sk-btn');
    expect(el.querySelector('span[skChip]')!.className).toBe('sk-chip');
    expect(el.querySelector('input')!.className).toBe('sk-input');
    expect(el.querySelector('sk-field')!.className).toBe('sk-field');
  });

  it('button: variants, full width, and never a submit by accident', async () => {
    const { fixture, host, el } = await render();
    const button = el.querySelector('button')!;
    expect(button.getAttribute('type')).toBe('button');

    for (const variant of ['primary', 'soft', 'ghost', 'danger'] as const) {
      host.variant.set(variant);
      await fixture.whenStable();
      expect(button.className).toBe(`sk-btn sk-btn--${variant}`);
    }
    host.variant.set('default');
    host.block.set(true);
    await fixture.whenStable();
    expect(button.className).toBe('sk-btn sk-btn--block');
    expect(el.querySelector('a')!.className).toBe('sk-btn');
  });

  it('chip: tones, with an icon that assistive technology skips', async () => {
    const { fixture, host, el } = await render();
    const chip = el.querySelector('span[skChip]')!;
    for (const tone of ['primary', 'accent', 'ok', 'warn', 'danger'] as const) {
      host.tone.set(tone);
      await fixture.whenStable();
      expect(chip.className).toBe(`sk-chip sk-chip--${tone}`);
    }
    const icon = chip.querySelector('svg')!;
    expect(icon.getAttribute('aria-hidden')).toBe('true');
    expect(icon.getAttribute('viewBox')).toBe('0 0 24 24');
    expect(icon.querySelector('path')!.getAttribute('d')).toMatch(/^M5 12\.5/);
    expect(chip.textContent).toContain('Bereit');
  });

  it('field: ties label, help and error to the control', async () => {
    const { fixture, host, el } = await render();
    const input = el.querySelector('input')!;
    const label = el.querySelector('label')!;
    expect(label.textContent).toBe('E-Mail');
    expect(label.getAttribute('for')).toBe(input.id);
    expect(input.id).not.toBe('');
    expect(input.hasAttribute('aria-describedby')).toBe(false);
    expect(input.hasAttribute('aria-invalid')).toBe(false);

    host.help.set('Wir senden einen Link.');
    await fixture.whenStable();
    const help = el.querySelector('.sk-help')!;
    expect(help.textContent).toBe('Wir senden einen Link.');
    expect(input.getAttribute('aria-describedby')).toBe(help.id);

    host.error.set('Bitte eine E-Mail-Adresse eingeben.');
    await fixture.whenStable();
    const error = el.querySelector('.sk-error')!;
    expect(error.getAttribute('role')).toBe('alert');
    expect(input.getAttribute('aria-describedby')).toBe(`${error.id} ${help.id}`);
    expect(input.getAttribute('aria-invalid')).toBe('true');

    host.error.set(undefined);
    await fixture.whenStable();
    expect(el.querySelector('.sk-error')).toBeNull();
    expect(input.hasAttribute('aria-invalid')).toBe(false);
  });

  it('two fields get different ids', async () => {
    const a = await render();
    const b = await render();
    expect(a.el.querySelector('input')!.id).not.toBe(b.el.querySelector('input')!.id);
  });
});
