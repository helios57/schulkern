import { ChangeDetectionStrategy, Component, computed, input } from '@angular/core';

/** The icon set: 24-unit grid, stroke 1.8, currentColor (design/README §4). One entry per icon. */
const ICONS = {
  check: 'M5 12.5l4.5 4.5L19 7.5',
  alert:
    'M12 8v5m0 3.5v.01M10.4 3.9 2.6 17.5a1.8 1.8 0 0 0 1.6 2.7h15.6a1.8 1.8 0 0 0 1.6-2.7L13.6 3.9a1.8 1.8 0 0 0-3.2 0z',
  refresh: 'M20 12a8 8 0 1 1-2.6-5.9M20 4v4.5h-4.5',
  logo: 'M3 9c3-3 6-3 9 0s6 3 9 0M3 15c3-3 6-3 9 0s6 3 9 0',
  home: 'M4 11l8-7 8 7v8a1 1 0 0 1-1 1h-4v-6h-6v6H5a1 1 0 0 1-1-1z',
  overview: 'M4 4h7v7H4zM13 4h7v7h-7zM4 13h7v7H4zM13 13h7v7h-7z',
  mail: 'M4 6h16v12H4zM4 7l8 6 8-6',
  clock: 'M12 4a8 8 0 1 0 0 16a8 8 0 0 0 0-16zM12 8v4l3 2',
  phone: 'M8 3h8a1 1 0 0 1 1 1v16a1 1 0 0 1-1 1H8a1 1 0 0 1-1-1V4a1 1 0 0 1 1-1zM11 18h2',
  message: 'M4 5h16v11H9l-5 4z',
  image: 'M4 5h16v14H4zM4 16l5-5 4 4 3-3 4 4M9 7.5a1.5 1.5 0 1 0 0 3a1.5 1.5 0 0 0 0-3z',
  close: 'M6 6l12 12M18 6L6 18',
  copy: 'M9 9h10v10H9zM5 15V5h10',
  chart: 'M5 20V11M12 20V4M19 20v-6M3 20h18',
  key: 'M4 12a4 4 0 1 0 8 0a4 4 0 1 0-8 0M12 12h9M17 12v4M21 12v3',
  lock: 'M6 11h12v9H6zM9 11V8a3 3 0 0 1 6 0v3',
  shield: 'M12 3l8 3v6c0 5-3.5 8-8 9-4.5-1-8-4-8-9V6zM9 12l2 2 4-4',
  flask: 'M9 3h6M10 3v6l-5 9a2 2 0 0 0 2 3h10a2 2 0 0 0 2-3l-5-9V3',
  chevron: 'M9 6l6 6-6 6',
  play: 'M8 5v14l11-7z',
  plus: 'M12 5v14M5 12h14',
  minus: 'M12 4a8 8 0 1 0 0 16a8 8 0 0 0 0-16zM8 12h8',
  edit: 'M4 20h4L19 9l-4-4L4 16zM13 7l4 4',
  import: 'M4 9h13l-3-3M20 15H7l3 3',
  people:
    'M9 4.5a3.5 3.5 0 1 0 0 7a3.5 3.5 0 0 0 0-7zM2.5 20c1-3.5 3.5-5 6.5-5s5.5 1.5 6.5 5M16 5a3.5 3.5 0 0 1 0 6.5M18 15c2 .6 3.2 2.3 3.8 5',
  back: 'M15 6l-6 6 6 6',
  settings: 'M4 7h10M18 7h2M4 17h2M10 17h10M14 7a2 2 0 1 0 4 0a2 2 0 1 0-4 0M6 17a2 2 0 1 0 4 0a2 2 0 1 0-4 0',
  trash: 'M5 7h14M10 7V4h4v3M7 7l1 13h8l1-13',
  search: 'M11 5a6 6 0 1 0 0 12a6 6 0 0 0 0-12zM16 16l4 4',
  bell: 'M6 16V11a6 6 0 0 1 12 0v5l2 2H4zM10 20a2 2 0 0 0 4 0',
  unlock: 'M6 11h12v9H6zM9 11V8a3 3 0 0 1 5.8-1',
  file: 'M7 3h7l4 4v14H7zM14 3v4h4',
  download: 'M12 4v11M7 10l5 5 5-5M4 20h16',
  error: 'M12 4a8 8 0 1 0 0 16a8 8 0 0 0 0-16zM9 9l6 6M15 9l-6 6',
  send: 'M4 12l16-8-6 16-3-7z',
  calendar: 'M5 6h14v14H5zM5 10h14M9 3v4M15 3v4',
  meal: 'M7 3v7a2 2 0 0 1-4 0V3M5 12v9M5 3v5M17 21v-7M17 14c-2 0-3-2-3-5s1-6 3-6z',
  more: 'M5 12h.5M12 12h.5M19 12h.5',
  up: 'M12 19V5M6 11l6-6 6 6',
  down: 'M12 5v14M6 13l6 6 6-6',
  drop: 'M12 3c4 5 6 8 6 11a6 6 0 0 1-12 0c0-3 2-6 6-11z',
  hourglass: 'M6 3h12M6 21h12M8 3v3l4 6-4 6v3M16 3v3l-4 6 4 6v3',
  info: 'M12 3a9 9 0 1 0 0 18a9 9 0 0 0 0-18zM12 11v5M12 8v.5',
} as const;

export type IconName = keyof typeof ICONS;

/**
 * A decorative icon: `<sk-icon name="check" />`. It is hidden from assistive technology; the word next
 * to it carries the meaning.
 */
@Component({
  selector: 'sk-icon',
  template: `
    <svg class="sk-i" viewBox="0 0 24 24" aria-hidden="true" focusable="false"><path [attr.d]="path()" /></svg>
  `,
  changeDetection: ChangeDetectionStrategy.OnPush,
})
export class Icon {
  readonly name = input.required<IconName>();
  protected readonly path = computed(() => ICONS[this.name()]);
}
