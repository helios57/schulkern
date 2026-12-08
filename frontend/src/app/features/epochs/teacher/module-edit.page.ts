import { ChangeDetectionStrategy, Component, computed, inject, signal } from '@angular/core';
import { ActivatedRoute, Router, RouterLink } from '@angular/router';
import { Subject } from '../../../../gen/schulkern/core/v1/settings';
import { Module, ModuleKind } from '../../../../gen/schulkern/epochs/v1/modules';
import { I18n, I18nKey } from '../../../core/i18n/i18n';
import { value } from '../../../core/people/labels';
import { Button } from '../../../ui/button';
import { Field, Input } from '../../../ui/field';
import { Icon } from '../../../ui/icon';
import { KINDS, WORKLOADS, hours } from './labels';
import { ModulesApi } from './modules.api';

/** The value of the subject choice *ohne Fach*. */
const NO_SUBJECT = '';

/** The fields of the form that need a correction (UJ-14.E1). */
interface FormErrors {
  title?: I18nKey;
  description?: I18nKey;
}

/**
 * A module in one short form (board ModuleEdit; slice 2A.2, UJ-14.S1, E1, E6, E21): title, subject,
 * kind, weekly hours (none for *Lernzeit*) and description, all required; the code is generated when
 * it is first saved and shown read-only under *Weitere Angaben*. The route /modules/new creates, the
 * route /modules/:id edits. Rules, the texts of *Mehr zum Modul* and offering follow in later slices.
 */
@Component({
  selector: 'sk-module-edit-page',
  imports: [RouterLink, Button, Field, Input, Icon],
  templateUrl: './module-edit.page.html',
  host: { class: 'sk-page' },
  changeDetection: ChangeDetectionStrategy.OnPush,
})
export class ModuleEditPage {
  protected readonly i18n = inject(I18n);
  private readonly api = inject(ModulesApi);
  private readonly router = inject(Router);

  private readonly route = inject(ActivatedRoute).snapshot;
  /** The module's ID; empty on /modules/new. */
  protected readonly id: string = this.route.paramMap.get('id') ?? '';
  protected readonly kinds = KINDS;
  protected readonly workloads = WORKLOADS;
  protected readonly value = value;
  protected readonly noSubject = NO_SUBJECT;
  protected readonly hours = (tenths: number) => hours(this.i18n, tenths);

  protected readonly subjects = signal<readonly Subject[]>([]);
  /** The module as saved; null while new or loading. */
  protected readonly module = signal<Module | null>(null);
  protected readonly failed = signal(false);

  protected readonly title = signal('');
  protected readonly subject = signal('');
  protected readonly kind = signal<ModuleKind>(ModuleKind.MODULE_KIND_GUIDED);
  protected readonly workload = signal(20);
  protected readonly description = signal('');

  protected readonly more = signal(false);
  protected readonly tried = signal(false);
  protected readonly saving = signal(false);
  /** The line under the actions: saved, or the server's refusal. */
  protected readonly status = signal<I18nKey | null>(
    this.route.queryParamMap.get('saved') ? 'modules.form.saved' : null,
  );
  protected readonly failedSave = signal(false);
  /** One key per save: a repeated click or a retry after a lost answer saves once. */
  private key = crypto.randomUUID();

  protected readonly studyTime = computed(() => this.kind() === ModuleKind.MODULE_KIND_STUDY_TIME);
  protected readonly kindHelp = computed(() => KINDS.find((k) => k.kind === this.kind())?.help ?? KINDS[0].help);
  /** New, or the caller may change it (her own; the school admin every one). */
  protected readonly editable = computed(() => !this.id || !!this.module()?.editable);

  protected readonly errors = computed(() => {
    const e: FormErrors = {};
    if (!this.title().trim()) e.title = 'modules.form.title.error';
    if (!this.description().trim()) e.description = 'modules.form.description.error';
    return e;
  });

  constructor() {
    void this.api.subjects().then(
      (subjects) => {
        this.subjects.set(subjects);
        if (!this.id && subjects.length > 0 && this.subject() === '') this.subject.set(subjects[0].id);
      },
      (error: unknown) => console.warn('the subjects did not load', error),
    );
    if (this.id) {
      void this.api.get(this.id).then(
        (m) => {
          if (m) this.take(m);
        },
        (error: unknown) => {
          console.warn('the module did not load', error);
          this.failed.set(true);
        },
      );
    }
  }

  private take(m: Module): void {
    this.module.set(m);
    this.title.set(m.title);
    this.subject.set(m.subjectId);
    this.kind.set(m.kind);
    this.workload.set(m.workloadTenths || 20);
    this.description.set(m.description);
  }

  protected setKind(raw: string): void {
    this.kind.set(Number(raw) as ModuleKind);
    this.status.set(null);
  }

  protected async save(): Promise<void> {
    if (this.saving()) return;
    this.tried.set(true);
    this.status.set(null);
    this.failedSave.set(false);
    if (Object.keys(this.errors()).length > 0) return;
    this.saving.set(true);
    const fields = {
      title: this.title().trim(),
      subjectId: this.subject(),
      kind: this.kind(),
      workloadTenths: this.studyTime() ? 0 : this.workload(),
      description: this.description().trim(),
    };
    try {
      if (!this.id) {
        const m = await this.api.create(this.key, fields);
        if (m) await this.router.navigate(['/modules', m.id], { queryParams: { saved: 1 }, replaceUrl: true });
        return;
      }
      const m = await this.api.update(this.key, this.id, fields);
      this.key = crypto.randomUUID();
      if (m) this.take(m);
      this.status.set('modules.form.saved');
    } catch (error) {
      console.warn('saving the module failed', error);
      this.failedSave.set(true);
    } finally {
      this.saving.set(false);
    }
  }
}
