import { ChangeDetectionStrategy, Component, computed, effect, inject, signal, untracked } from '@angular/core';
import { toSignal } from '@angular/core/rxjs-interop';
import { ActivatedRoute, RouterLink } from '@angular/router';
import { GrpcStatus } from 'nggorpc';
import { map } from 'rxjs';
import type { EmergencyCard, ReadParentsNoteResponse } from '../../../gen/schulkern/health/v1/health';
import { StepUp, StepUpCancelled } from '../../core/auth/step-up';
import { I18n } from '../../core/i18n/i18n';
import { gradeLabel, numericDate, zurichDateTime } from '../../core/people/labels';
import { BackLink } from '../../core/back-link';
import { Button } from '../../ui/button';
import { Icon } from '../../ui/icon';
import { CallList, CardImportant } from './card-parts';
import { refusedWith, studentName } from './health';
import { HealthApi } from './health.api';

/**
 * The emergency card of a student for the class teacher, the coach and their substitute (boards EmergencyCard, EmergencyCardPhone; slice 6A.1; UJ-06.S1,
 * S20, S21, E5): opening asks for the second factor and is logged, the note is an access of its own. When the family changes something the
 * card follows live; the contacts alone are read again without opening the health data.
 */
@Component({
  selector: 'sk-emergency-card-page',
  imports: [Button, CallList, CardImportant, Icon, RouterLink, BackLink],
  templateUrl: './card.page.html',
  host: { class: 'sk-page' },
  changeDetection: ChangeDetectionStrategy.OnPush,
})
export class EmergencyCardPage {
  protected readonly i18n = inject(I18n);
  private readonly api = inject(HealthApi);
  private readonly stepUp = inject(StepUp);
  private readonly id = toSignal(inject(ActivatedRoute).paramMap.pipe(map((p) => p.get('id') ?? '')), {
    initialValue: '',
  });
  protected readonly dateTime = zurichDateTime;

  protected readonly card = signal<EmergencyCard | null>(null);
  protected readonly mayReadNote = signal(false);
  protected readonly note = signal<ReadParentsNoteResponse | null>(null);
  protected readonly busy = signal(false);
  protected readonly denied = signal(false);
  protected readonly failed = signal(false);
  protected readonly name = computed(() => studentName(this.card()?.student));
  protected readonly meta = computed(() => {
    const s = this.card()?.student;
    if (!s) return '';
    return [
      s.className ? gradeLabel(this.i18n, s.grade) : '',
      s.birthDate ? this.i18n.t('health.card.meta.born', { date: numericDate(s.birthDate) }) : '',
      s.coachName ? this.i18n.t('health.card.meta.coach', { name: s.coachName }) : '',
    ]
      .filter(Boolean)
      .join(' · ');
  });

  constructor() {
    effect(() => {
      const id = this.id();
      untracked(() => {
        this.card.set(null);
        this.note.set(null);
        if (id) void this.open();
      });
    });
    effect(() => {
      const change = this.api.health();
      if (!change || (change.studentId && change.studentId !== untracked(this.id))) return;
      untracked(() => {
        // While it loads, the answer may be the one from before the change: it is asked for once more.
        if (!this.card() && !this.busy()) return;
        // What the page shows may not hold any more: it goes at once, and the card is opened again.
        this.card.set(null);
        this.note.set(null);
        void this.open();
      });
    });
    effect(() => {
      const change = this.api.contacts();
      const id = untracked(this.id);
      if (!change || (change.studentId && change.studentId !== id)) return;
      untracked(() => {
        if (this.card()) this.readContacts(id);
        else if (this.busy()) this.contactsChanged = true;
      });
    });
  }

  private latest = 0;
  /** The contacts changed while the card was loading. */
  private contactsChanged = false;
  private latestContacts = 0;

  private readContacts(id: string): void {
    const call = ++this.latestContacts;
    this.contactsChanged = false;
    this.api.contactList(id).then(
      (answer) => {
        if (call !== this.latestContacts || id !== this.id()) return;
        this.card.update((c) => (c ? { ...c, contacts: answer.list?.contacts ?? [] } : c));
      },
      (error: unknown) => console.warn('the emergency contacts did not load', error),
    );
  }

  protected async open(): Promise<void> {
    const [id, call] = [this.id(), ++this.latest];
    this.busy.set(true);
    this.failed.set(false);
    this.denied.set(false);
    try {
      const answer = await this.stepUp.run(() => this.api.openCard(id), 'health.stepup.action');
      if (call !== this.latest) return;
      this.card.set(answer.card ?? null);
      this.mayReadNote.set(answer.canReadNote);
      if (this.contactsChanged) this.readContacts(id);
    } catch (error) {
      if (call !== this.latest || error instanceof StepUpCancelled) return;
      console.warn('the emergency card did not open', error);
      this.denied.set(refusedWith(error, GrpcStatus.PERMISSION_DENIED));
      this.failed.set(!this.denied());
    } finally {
      if (call === this.latest) this.busy.set(false);
    }
  }

  protected async readNote(): Promise<void> {
    const [id, call] = [this.id(), this.latest];
    if (this.busy()) return;
    this.busy.set(true);
    this.failed.set(false);
    try {
      const note = await this.stepUp.run(() => this.api.readNote(id), 'health.stepup.action');
      if (call === this.latest) this.note.set(note);
    } catch (error) {
      if (call !== this.latest || error instanceof StepUpCancelled) return;
      console.warn('the note did not open', error);
      this.failed.set(true);
    } finally {
      if (call === this.latest) this.busy.set(false);
    }
  }
}
