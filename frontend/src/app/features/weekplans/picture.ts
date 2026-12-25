import {
  ChangeDetectionStrategy,
  Component,
  DestroyRef,
  computed,
  effect,
  inject,
  input,
  signal,
  untracked,
} from '@angular/core';
import { Icon } from '../../ui/icon';
import { WeekPlansApi } from './weekplans.api';

/** A picture of a task, read like the plan it stands in; one that cannot be read shows only its frame (REQ-CUST-ACAD-096). */
@Component({
  selector: 'sk-week-picture',
  imports: [Icon],
  template: `
    @if (url(); as u) {
      <!-- eslint-disable-next-line @angular-eslint/template/prefer-ngsrc -- the directive takes no blob: address -->
      <img [src]="u" [alt]="label()" data-e2e="weekplan.picture" />
    } @else {
      <span class="sk-wp-frame"><sk-icon name="image" /></span>
    }
  `,
  host: { class: 'sk-wp-picture' },
  changeDetection: ChangeDetectionStrategy.OnPush,
})
export class WeekPicture {
  readonly picture = input.required<string>();
  /** The task that has it; empty for one of the collection or a new one. */
  readonly task = input('');
  readonly label = input.required<string>();
  private readonly api = inject(WeekPlansApi);
  protected readonly url = signal('');
  /** A live change of the plan does not read the same picture again. */
  private readonly which = computed(() => `${this.picture()} ${this.task()}`);

  constructor() {
    let latest = 0;
    effect(() => {
      this.which();
      const call = ++latest;
      untracked(() => {
        this.show('');
        this.api.picture(this.picture(), this.task()).then(
          (data) => call === latest && this.show(URL.createObjectURL(new Blob([data.slice()], { type: 'image/jpeg' }))),
          () => undefined,
        );
      });
    });
    inject(DestroyRef).onDestroy(() => {
      latest++;
      this.show('');
    });
  }

  private show(url: string): void {
    if (this.url()) URL.revokeObjectURL(this.url());
    this.url.set(url);
  }
}
