import { NgTemplateOutlet } from '@angular/common';
import { ChangeDetectionStrategy, Component, DestroyRef, computed, inject, signal } from '@angular/core';
import { GrpcError, GrpcStatus } from 'nggorpc';
import type { ListClassesResponse, SchoolClass, SiteRef, StaffRef } from '../../../gen/schulkern/core/v1/people';
import { Button } from '../../ui/button';
import { Field, Input } from '../../ui/field';
import { Icon } from '../../ui/icon';
import { zurichTime } from '../format/zurich-time';
import { I18n } from '../i18n/i18n';
import { PEOPLE_EVENT } from '../people/people.api';
import { value } from '../people/labels';
import { EventStream } from '../rpc/events';
import { ClassRefusal, MAX_CLASS_NAME, classRefusal } from './classes';
import { SaveNote } from './save-note';
import { SettingsApi } from './settings.api';
import { StaleSave } from './stale';

/** The form of a class: a new one ('' as ID) or the one with that ID. */
interface Draft {
  id: string;
  name: string;
  siteId: string;
  teacherId: string;
}

/**
 * The school's classes (slice 1D.17; REQ-CUST-GOV-029; UJ-17.S72, S73, E47, E48, E49, E53), a card of the
 * school settings (board SettingsSchool). Each class is a card of its own (name, site, class teacher,
 * students, levels, the import's name after a local rename); a form creates or changes one, *Archivieren*
 * hides one without students and *Archiviert* holds them with *Wiederherstellen*. Clearing the class teacher
 * of a class whose students then have no coach asks for a plain confirmation. It loads again whenever the
 * people or the settings change.
 */
@Component({
  selector: 'sk-classes-card',
  imports: [Button, Field, Icon, Input, NgTemplateOutlet, SaveNote],
  templateUrl: './classes-card.html',
  host: { id: 'classes' },
  changeDetection: ChangeDetectionStrategy.OnPush,
})
export class ClassesCard {
  protected readonly i18n = inject(I18n);
  private readonly api = inject(SettingsApi);
  protected readonly value = value;
  protected readonly maxName = MAX_CLASS_NAME;

  protected readonly classes = signal<readonly SchoolClass[]>([]);
  protected readonly archived = signal<readonly SchoolClass[]>([]);
  protected readonly teachers = signal<readonly StaffRef[]>([]);
  protected readonly sites = signal<readonly SiteRef[]>([]);
  protected readonly loaded = signal(false);
  protected readonly failed = signal(false);
  protected readonly draft = signal<Draft | null>(null);
  protected readonly tried = signal(false);
  protected readonly saving = signal(false);
  protected readonly refusal = signal<ClassRefusal | null>(null);
  /** The confirmation of a save that leaves students without a coach. */
  protected readonly noCoach = signal<readonly string[] | null>(null);
  /** The refusal of an archiving, shown at the class. */
  protected readonly archiveRefusal = signal<{ id: string; text: string } | null>(null);
  private key = '';
  /** The class as its form was opened with it; the server compares it (issue 364). */
  private opened: SchoolClass | undefined;
  protected readonly stale = new StaleSave();

  /** A name is required; the server's refusal of a name stands next to it. */
  protected readonly nameError = computed(() => {
    const d = this.draft();
    const r = this.refusal();
    if (!d) return undefined;
    if (r?.kind === 'taken') return this.i18n.t('settings.classes.error.taken');
    if (r?.kind === 'import') return this.i18n.t('settings.classes.error.import', { name: r.name });
    if (r?.kind === 'long') return this.i18n.t('settings.classes.error.long', { max: this.maxName });
    if (r?.kind === 'empty' || (this.tried() && d.name.trim() === ''))
      return this.i18n.t('settings.classes.error.empty');
    return undefined;
  });
  /** What stands at the button when nothing was saved. */
  protected readonly formError = computed(() => {
    const stale = this.stale.text();
    if (stale) return this.i18n.t(stale);
    if (this.nameError()) return this.i18n.t('settings.error.entry');
    return this.refusal()?.kind === 'other' ? this.i18n.t('settings.error.save') : '';
  });
  /** The class saved last and "Gespeichert um 10:04". */
  protected readonly saved = signal<{ id: string; text: string } | null>(null);

  constructor() {
    const events = inject(EventStream);
    const subs = [
      events.of(PEOPLE_EVENT).subscribe(() => void this.load()),
      events.snapshots.subscribe(() => void this.load()),
    ];
    inject(DestroyRef).onDestroy(() => subs.forEach((s) => s.unsubscribe()));
    void this.load();
  }

  private async load(): Promise<void> {
    try {
      this.show(await this.api.classes());
      this.failed.set(false);
    } catch (error) {
      console.warn('the classes did not load', error);
      this.failed.set(true);
    } finally {
      this.loaded.set(true);
    }
  }

  private show(answer: ListClassesResponse): void {
    this.classes.set(answer.classes);
    this.archived.set(answer.archived);
    this.teachers.set(answer.teachers);
    this.sites.set(answer.sites);
  }

  /** Drops what was typed and opens the class as it is now; a class that is gone closes the form. */
  protected reload(): Promise<void> {
    const id = this.draft()?.id;
    return this.stale.reload(async () => {
      this.show(await this.api.classes());
      const now = this.classes().find((c) => c.id === id);
      if (now) this.edit(now);
      else this.cancel();
    });
  }

  protected siteName(id: string): string {
    return this.sites().find((s) => s.id === id)?.name ?? '';
  }

  /** "Lernwil · Petra Lang · 14 · Orientierungsschule": what a class card shows below its name. */
  protected meta(c: SchoolClass): string {
    const parts: string[] = [];
    if (this.sites().length > 0) parts.push(this.siteName(c.siteId));
    parts.push(c.classTeacherName || this.i18n.t('settings.classes.noTeacher'));
    parts.push(String(c.students));
    if (c.levels.length > 0) parts.push(c.levels.map((n) => n || this.i18n.t('people.classes.noLevel')).join(', '));
    return parts.filter((p) => p !== '').join(' · ');
  }

  protected add(): void {
    this.open({ id: '', name: '', siteId: this.sites()[0]?.id ?? '', teacherId: '' });
  }

  protected edit(c: SchoolClass): void {
    this.open({ id: c.id, name: c.name, siteId: c.siteId, teacherId: c.classTeacherId });
    this.opened = c;
  }

  private open(d: Draft): void {
    this.saved.set(null);
    this.stale.clear();
    this.opened = undefined;
    this.key = crypto.randomUUID();
    this.draft.set(d);
    this.tried.set(false);
    this.refusal.set(null);
    this.noCoach.set(null);
    this.archiveRefusal.set(null);
  }

  protected cancel(): void {
    this.stale.clear();
    this.draft.set(null);
    this.noCoach.set(null);
    this.refusal.set(null);
  }

  protected set(patch: Partial<Draft>): void {
    this.draft.update((d) => (d ? { ...d, ...patch } : d));
    this.refusal.set(null);
    this.noCoach.set(null);
  }

  protected save(confirm = false): void {
    void this.submit(confirm);
  }

  private async submit(confirm: boolean): Promise<void> {
    const d = this.draft();
    this.tried.set(true);
    if (!d || d.name.trim() === '' || this.saving()) return;
    this.saving.set(true);
    this.refusal.set(null);
    const key = this.key;
    // Another form opened meanwhile: its key is new, and the answer of this one must not close it, mark it or scroll it away.
    const left = () => this.key !== key;
    this.stale.clear();
    try {
      const answer = await this.api.saveClass({
        idempotencyKey: key,
        classId: d.id,
        name: d.name.trim(),
        siteId: d.siteId,
        classTeacherId: d.teacherId,
        confirmNoCoach: confirm,
        opened: this.opened,
      });
      if (!left()) {
        this.draft.set(null);
        this.noCoach.set(null);
      }
      await this.load();
      if (left()) return;
      this.saved.set({
        id: answer.class?.id ?? '',
        text: this.i18n.t('settings.saved', { time: answer.savedAt ? zurichTime(answer.savedAt.toISOString()) : '' }),
      });
    } catch (error) {
      console.warn('saving the class failed', error);
      if (left()) return;
      if (this.stale.refused(error)) {
        this.noCoach.set(null);
        return;
      }
      const r = error instanceof GrpcError ? classRefusal(error.message) : ({ kind: 'other' } as const);
      if (r.kind === 'noCoach' && error instanceof GrpcError && error.code === GrpcStatus.FAILED_PRECONDITION) {
        this.noCoach.set(r.names);
      } else {
        this.refusal.set(r);
      }
    } finally {
      this.saving.set(false);
    }
  }

  /** "2 Schülerinnen und Schüler haben dann keinen Coach: A, B." */
  protected readonly noCoachText = computed(() => {
    const names = this.noCoach();
    if (!names) return '';
    // Nobody is named to whom one of them is kept back.
    if (names.length === 0) return this.i18n.t('settings.classes.noCoach.none');
    return this.i18n.t(names.length === 1 ? 'settings.classes.noCoach.one' : 'settings.classes.noCoach.other', {
      n: names.length,
      names: names.join(', '),
    });
  });

  /** Another class teacher is another coach for the children without one of their own: whoever saves reads first who will know of it (UJ-17.E48). */
  protected readonly told = computed(() => {
    const d = this.draft();
    const c = this.classes().find((x) => x.id === d?.id);
    if (!d || !c || c.coachedByTeacher === 0 || c.classTeacherId === d.teacherId) return '';
    return this.i18n.t(c.coachedByTeacher === 1 ? 'settings.classes.told.one' : 'settings.classes.told.other', {
      n: c.coachedByTeacher,
    });
  });

  protected async archive(c: SchoolClass): Promise<void> {
    this.archiveRefusal.set(null);
    try {
      await this.api.archiveClass(c.id);
      await this.load();
    } catch (error) {
      console.warn('archiving the class failed', error);
      const r = error instanceof GrpcError ? classRefusal(error.message) : ({ kind: 'other' } as const);
      this.archiveRefusal.set({
        id: c.id,
        text:
          r.kind === 'inUse'
            ? this.i18n.t(
                r.students === 1 ? 'settings.classes.error.inUse.one' : 'settings.classes.error.inUse.other',
                {
                  name: c.name,
                  n: r.students,
                },
              )
            : this.i18n.t(r.kind === 'someoneElse' ? 'settings.error.someoneElse' : 'settings.error.save'),
      });
    }
  }

  protected async restore(c: SchoolClass): Promise<void> {
    try {
      await this.api.restoreClass(c.id);
      await this.load();
    } catch (error) {
      console.warn('restoring the class failed', error);
      this.failed.set(true);
    }
  }
}
