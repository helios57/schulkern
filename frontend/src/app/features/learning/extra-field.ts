import {
  ChangeDetectionStrategy,
  Component,
  ElementRef,
  Injector,
  afterNextRender,
  inject,
  input,
  signal,
} from '@angular/core';
import { YearReport, YearReportField } from '../../../gen/schulkern/learning/v1/year_report';
import { I18n } from '../../core/i18n/i18n';
import { value } from '../../core/people/labels';
import { Button } from '../../ui/button';
import { Icon } from '../../ui/icon';
import type { Held } from './held';
import { fieldText, sameKey } from './labels';
import { LearningApi } from './learning.api';

let nextId = 0;

/**
 * A field that stands only in the report of one child (board YearReport, *Feld hinzufügen*; slice 6B.6; REQ-CUST-ACAD-077; UJ-02.S97): at the end of a
 * section the way to add one, and below such a field the way to rename it, to give it to somebody else and to remove it. Removing one that
 * holds a text asks first.
 */
@Component({
  selector: 'sk-yr-extra',
  imports: [Button, Icon],
  template: `
    @if (failed()) {
      <p class="sk-error sk-m0" role="alert" data-e2e="yr.extra.error">
        <sk-icon name="alert" />{{ i18n.t('learning.failed.save') }}
      </p>
    }
    @if (open() === 'form') {
      <form class="sk-form sk-yr-add" novalidate (submit)="$event.preventDefault(); save()" data-e2e="yr.extra.form">
        <h3 class="sk-sm sk-strong sk-m0">
          {{ i18n.t(field() ? 'learning.extra.change' : 'learning.extra.new', { name: report().firstName }) }}
        </h3>
        <p class="sk-help sk-m0">{{ i18n.t('learning.extra.help') }}</p>
        <div class="sk-field">
          <label class="sk-label" [attr.for]="id + '-t'">{{ i18n.t('learning.suggestions.title') }}</label>
          <input
            class="sk-input"
            type="text"
            autocomplete="off"
            maxlength="120"
            [id]="id + '-t'"
            [value]="title()"
            (input)="title.set(value($event))"
            data-e2e="yr.extra.title"
          />
        </div>
        <div class="sk-field">
          <label class="sk-label" [attr.for]="id + '-w'">{{ i18n.t('learning.extra.who') }}</label>
          <select class="sk-input" [id]="id + '-w'" (change)="who.set(value($event))" data-e2e="yr.extra.who">
            <option value="" [selected]="who() === ''">{{ i18n.t('learning.by.coach') }}</option>
            @for (p of report().teachers; track p.userId) {
              <option [value]="p.userId" [selected]="who() === p.userId">{{ p.name }}</option>
            }
          </select>
          <span class="sk-help">{{ i18n.t('learning.extra.who.help') }}</span>
        </div>
        <div class="sk-actions">
          <button skButton type="button" (click)="close()" data-e2e="yr.extra.cancel">
            {{ i18n.t('learning.cancel') }}
          </button>
          <button
            skButton
            variant="primary"
            type="submit"
            [disabled]="busy() || !title().trim()"
            data-e2e="yr.extra.save"
          >
            {{ i18n.t(field() ? 'learning.save' : 'learning.add') }}
          </button>
        </div>
      </form>
    } @else if (open() === 'remove') {
      <div
        class="sk-sheet sk-vstack"
        role="alertdialog"
        [attr.aria-labelledby]="id + '-r'"
        [attr.aria-describedby]="id + '-d'"
        data-e2e="yr.extra.ask"
      >
        <h3 class="sk-h3 sk-m0" [id]="id + '-r'">
          {{ i18n.t('learning.block.remove.ask', { name: field()!.name }) }}
        </h3>
        <p class="sk-m0" [id]="id + '-d'">{{ i18n.t('learning.extra.remove.text') }}</p>
        <div class="sk-actions">
          <button skButton (click)="close()" data-e2e="yr.extra.keep">{{ i18n.t('learning.cancel') }}</button>
          <button skButton variant="danger" [disabled]="busy()" (click)="remove(true)" data-e2e="yr.extra.yes">
            {{ i18n.t('learning.remove') }}
          </button>
        </div>
      </div>
    } @else if (field(); as f) {
      <div class="sk-yr-acts">
        <button
          skButton
          variant="ghost"
          class="sk-btn--flush"
          [attr.aria-label]="i18n.t('learning.act.of', { act: i18n.t('learning.extra.edit'), name: f.name })"
          (click)="begin()"
          data-e2e="yr.extra.edit"
        >
          {{ i18n.t('learning.extra.edit') }}
        </button>
        <button
          skButton
          variant="ghost"
          class="sk-btn--flush"
          [disabled]="busy()"
          [attr.aria-label]="i18n.t('learning.act.of', { act: i18n.t('learning.extra.remove'), name: f.name })"
          (click)="askRemove()"
          data-e2e="yr.extra.remove"
        >
          {{ i18n.t('learning.extra.remove') }}
        </button>
      </div>
    } @else {
      <button skButton variant="ghost" class="sk-btn--flush sk-self-start" (click)="begin()" data-e2e="yr.extra.add">
        <sk-icon name="plus" />{{ i18n.t('learning.extra.add') }}
      </button>
    }
  `,
  host: { class: 'sk-vstack sk-yr-extra' },
  changeDetection: ChangeDetectionStrategy.OnPush,
})
export class ExtraField {
  protected readonly i18n = inject(I18n);
  private readonly api = inject(LearningApi);
  private readonly host = inject<ElementRef<HTMLElement>>(ElementRef).nativeElement;
  private readonly injector = inject(Injector);
  protected readonly value = value;
  protected readonly id = `yr-extra-${nextId++}`;

  readonly held = input.required<Held<YearReport>>();
  readonly report = input.required<YearReport>();
  /** A new field: the section it goes to. */
  readonly sectionId = input('');
  /** The field that is changed; absent for a new one. */
  readonly field = input<YearReportField>();

  protected readonly open = signal<'' | 'form' | 'remove'>('');
  protected readonly title = signal('');
  protected readonly who = signal('');
  protected readonly busy = signal(false);
  protected readonly failed = signal(false);

  protected begin(): void {
    this.title.set(this.field()?.name ?? '');
    this.who.set(this.field()?.responsibleUserId ?? '');
    this.failed.set(false);
    this.open.set('form');
    this.focusOn('yr.extra.title');
  }

  protected close(): void {
    const was = this.open();
    this.open.set('');
    this.failed.set(false);
    this.focusOn(was === 'remove' ? 'yr.extra.remove' : this.field() ? 'yr.extra.edit' : 'yr.extra.add');
  }

  protected async save(): Promise<void> {
    if (!this.title().trim() || this.busy()) return;
    const extraId = this.field()?.key?.blockId ?? '';
    const done = await this.act((r) =>
      this.api.saveExtra({
        studentId: r.studentId,
        academicYearId: r.academicYearId,
        extraId,
        sectionId: extraId ? '' : this.sectionId(),
        title: this.title().trim(),
        responsibleUserId: this.who(),
      }),
    );
    if (done) this.close();
  }

  /** One with a text asks first; the server knows whether it has one by now. */
  protected askRemove(): void {
    if (!fieldText(this.field()!)) {
      void this.remove(false);
      return;
    }
    this.open.set('remove');
    this.focusOn('yr.extra.keep');
  }

  protected async remove(withText: boolean): Promise<void> {
    const key = this.field()!.key;
    const done = await this.act((r) => {
      const now = r.sections.flatMap((s) => s.fields).find((f) => sameKey(f.key, key));
      if (!withText && now && fieldText(now)) throw new Error('somebody wrote in it meanwhile');
      return this.api.removeExtra(r.studentId, r.academicYearId, key!.blockId, withText);
    });
    if (done) this.open.set('');
  }

  private async act(job: (r: YearReport) => Promise<unknown>): Promise<boolean> {
    this.busy.set(true);
    this.failed.set(false);
    try {
      await this.held().act(job);
      return true;
    } catch (error) {
      console.warn('the field of this child was not changed', error);
      this.failed.set(true);
      return false;
    } finally {
      this.busy.set(false);
    }
  }

  private focusOn(e2e: string): void {
    afterNextRender(() => this.host.querySelector<HTMLElement>(`[data-e2e="${e2e}"]`)?.focus(), {
      injector: this.injector,
    });
  }
}
