import {
  ChangeDetectionStrategy,
  Component,
  Injectable,
  computed,
  effect,
  inject,
  input,
  output,
  signal,
  untracked,
} from '@angular/core';
import { NG_GO_RPC_CLIENT } from 'nggorpc';
import { firstValueFrom } from 'rxjs';
import type { LocalDate } from '../../../gen/schulkern/common/v1/types';
import {
  CoachDeputy,
  GetOwnDeputiesResponse,
  MasterDataServiceDefinition,
  SetCoachDeputyRequest,
} from '../../../gen/schulkern/core/v1/people';
import { Button } from '../../ui/button';
import { DateDots } from '../../ui/date-input';
import { EffectLine } from '../../ui/effect-line';
import { I18n, I18nKey } from '../i18n/i18n';
import { Commands } from '../rpc/attempt';
import { SessionStore } from '../rpc/session.store';
import { deputyDays } from './deputy-days';
import { numericDate, parseDate, value } from './labels';

/** The calls about the deputies of a coach (slice 2D.19, issue 519). */
@Injectable()
export class DeputiesApi {
  private readonly transport = inject(NG_GO_RPC_CLIENT).createTransport();
  private readonly service = MasterDataServiceDefinition;
  private readonly commands = new Commands();

  own(): Promise<GetOwnDeputiesResponse> {
    return firstValueFrom(this.transport.request(this.service, this.service.methods.getOwnDeputies, {}));
  }

  async set(deputy: Omit<SetCoachDeputyRequest, 'idempotencyKey'>): Promise<void> {
    await this.commands.send('setCoachDeputy', deputy, (request) =>
      this.transport.request(this.service, this.service.methods.setCoachDeputy, request),
    );
  }

  async remove(deputyId: string): Promise<void> {
    await this.commands.send('removeCoachDeputy', { deputyId }, (request) =>
      this.transport.request(this.service, this.service.methods.removeCoachDeputy, request),
    );
  }
}

/** Who hears of a saved form, by who fills it in and what it means for the families. */
const TELLS: Record<'own' | 'office', Record<'told' | 'changed' | 'ended' | 'staff', I18nKey>> = {
  own: {
    told: 'people.classes.deputy.tell.own',
    changed: 'people.classes.deputy.tell.own.changed',
    ended: 'people.classes.deputy.tell.own.ended',
    staff: 'people.classes.deputy.tell.own.staff',
  },
  office: {
    told: 'people.classes.deputy.tell',
    changed: 'people.classes.deputy.tell.changed',
    ended: 'people.classes.deputy.tell.ended',
    staff: 'people.classes.deputy.tell.staff',
  },
};

const order = (d: LocalDate) => d.year * 10000 + d.month * 100 + d.day;

/** Somebody to choose. */
export interface Choice {
  id: string;
  name: string;
}

/** The form: a new deputy (id '') or the one being changed; the days as typed; only: the chosen coachees, null for all of them. */
interface Form {
  id: string;
  deputy: string;
  first: string;
  last: string;
  only: ReadonlySet<string> | null;
  tell: boolean;
}

/** "Stellvertretung: Petra Lang · 02.11.–13.11.2026", with the number of single coachees. */
export function deputyLine(i18n: I18n, d: CoachDeputy): string {
  const { from, to } = deputyDays(d.firstDay, d.lastDay);
  const line = i18n.t('people.classes.deputy.line', { name: d.name, from, to });
  if (!d.selected) return line;
  const n = d.studentIds.length;
  return `${line} · ${i18n.t(n === 1 ? 'people.classes.deputy.for.one' : 'people.classes.deputy.for', { n })}`;
}

/**
 * The deputies of one coach with their form (REQ-CUST-GOV-030): the office opens it under every coach in *Klassen und Coaches* (UJ-17.S81), a coach for
 * herself under *Coachees* (UJ-16.S95). A deputy stands in for all coachees or for single ones, and the families hear of it only when somebody says so.
 */
@Component({
  selector: 'sk-coach-deputies',
  imports: [Button, DateDots, EffectLine],
  providers: [DeputiesApi],
  templateUrl: './coach-deputies.html',
  host: { class: 'sk-block' },
  changeDetection: ChangeDetectionStrategy.OnPush,
})
export class CoachDeputies {
  protected readonly i18n = inject(I18n);
  private readonly api = inject(DeputiesApi);
  private readonly session = inject(SessionStore);
  readonly coach = input.required<Choice>();
  readonly deputies = input.required<readonly CoachDeputy[]>();
  /** Who can stand in. */
  readonly teachers = input.required<readonly Choice[]>();
  readonly coachees = input.required<readonly Choice[]>();
  /** She enters her own deputy. */
  readonly own = input(false);
  readonly changed = output();

  protected readonly value = value;
  protected readonly noOne: ReadonlySet<string> = new Set();
  protected readonly form = signal<Form | null>(null);
  protected readonly error = signal('');
  protected readonly busy = signal(false);
  protected readonly done = signal('');
  /** The deputy whose *Entfernen* waits for the confirmation. */
  protected readonly removing = signal('');
  /**
   * Who will be told, before anyone saves, by the rule of the server (people.familyNews): without the tick a family that knows of a deputy hears of it when
   * nobody stands in for its child on one of the days it knows. Before a later first day whoever has begun goes on.
   */
  protected readonly tells = computed(() => {
    const f = this.form();
    const was = this.deputies().find((d) => d.id === f?.id);
    const known = was?.toldStudentIds ?? [];
    const [first, last] = [parseDate(f?.first ?? ''), parseDate(f?.last ?? '')];
    const today = this.session.me()?.today;
    const begun = !!was && !!today && order(was.firstDay!) < order(today);
    const fewer =
      known.length > 0 &&
      ((!!last && order(last) < order(was!.lastDay!)) || (!begun && !!first && order(first) > order(was!.firstDay!)));
    const ends = fewer || (f?.only ? known.some((id) => !f.only!.has(id)) : false);
    const families = f?.tell ? (f.id ? 'changed' : 'told') : ends ? 'ended' : 'staff';
    return this.i18n.t(TELLS[this.own() ? 'own' : 'office'][families], {
      coach: this.coach().name,
    });
  });

  constructor() {
    // Another coach: nothing of the one before stays open.
    const coachId = computed(() => this.coach().id);
    effect(() => {
      coachId();
      untracked(() => {
        this.close();
        this.done.set('');
      });
    });
  }

  protected line(d: CoachDeputy): string {
    return deputyLine(this.i18n, d);
  }

  /** Opens the form: empty for a new deputy, filled for *Ändern*. */
  protected open(d?: CoachDeputy): void {
    this.form.set({
      id: d?.id ?? '',
      deputy: d?.userId ?? '',
      first: d ? numericDate(d.firstDay) : '',
      last: d ? numericDate(d.lastDay) : '',
      only: d?.selected ? new Set(d.studentIds) : null,
      tell: d?.tellFamilies ?? false,
    });
    this.error.set('');
    this.done.set('');
    this.removing.set('');
  }

  protected close(): void {
    this.form.set(null);
    this.error.set('');
    this.removing.set('');
  }

  protected edit(change: Partial<Form>): void {
    this.form.update((f) => f && { ...f, ...change });
    this.error.set('');
  }

  protected pick(id: string): void {
    const only = new Set(this.form()?.only);
    if (!only.delete(id)) only.add(id);
    this.edit({ only });
  }

  /** Saves the form; a refusal shows next to the fields (UJ-17.E59). */
  protected async save(): Promise<void> {
    const f = this.form();
    if (!f || this.busy()) return;
    const [first, last] = [parseDate(f.first), parseDate(f.last)];
    if (!f.deputy || !first || !last) return this.error.set(this.i18n.t('people.classes.deputy.error.missing'));
    if (order(last) < order(first)) return this.error.set(this.i18n.t('people.classes.deputy.error.order'));
    if (f.only?.size === 0) return this.error.set(this.i18n.t('people.classes.deputy.error.nobody'));
    this.busy.set(true);
    try {
      await this.api.set({
        deputyId: f.id,
        coachUserId: this.coach().id,
        deputyUserId: f.deputy,
        firstDay: first,
        lastDay: last,
        studentIds: [...(f.only ?? [])],
        tellFamilies: f.tell,
      });
      this.close();
      this.done.set(this.i18n.t('people.classes.deputy.saved'));
      this.changed.emit();
    } catch (error) {
      this.error.set(this.refusal((error as { message?: string }).message ?? ''));
    } finally {
      this.busy.set(false);
    }
  }

  /** The text of a refusal of SetCoachDeputy. */
  private refusal(message: string): string {
    const coach = this.coach().name;
    if (message.startsWith('deputy_overlap')) {
      // deputy_overlap:<id>|<name>|<first day>|<last day>
      const [, name, first, last] = message.slice('deputy_overlap:'.length).split('|');
      const day = (text = '') => {
        const [year, month, d] = text.split('-').map(Number);
        return year && month && d ? { year, month, day: d } : undefined;
      };
      const [firstDay, lastDay] = [day(first), day(last)];
      if (name && firstDay && lastDay) {
        const { from, to } = deputyDays(firstDay, lastDay);
        return this.i18n.t('people.classes.deputy.error.overlap', { coach, from, to, name });
      }
      return this.i18n.t('people.classes.deputy.error.overlapAny', { coach });
    }
    if (message.includes('student_ids')) return this.i18n.t('people.classes.deputy.error.notHers');
    if (message.includes('period')) return this.i18n.t('people.classes.deputy.error.past');
    if (message.includes('deputy_invalid')) return this.i18n.t('people.classes.deputy.error.invalid');
    if (message.includes('teacher_locked')) return this.i18n.t('people.classes.deputy.error.locked');
    console.warn('the deputy was not saved', message);
    return this.i18n.t('people.classes.deputy.error.failed');
  }

  protected removeAsk(d: CoachDeputy): I18nKey {
    if (this.own())
      return `people.classes.deputy.${d.toldStudentIds.length > 0 ? 'removeAskOwnFamilies' : 'removeAskOwn'}`;
    return `people.classes.deputy.${d.toldStudentIds.length > 0 ? 'removeAsk' : 'removeAskStaff'}`;
  }

  /** *Entfernen*, after the confirmation. */
  protected async remove(d: CoachDeputy): Promise<void> {
    if (this.busy()) return;
    this.busy.set(true);
    try {
      await this.api.remove(d.id);
      this.removing.set('');
      this.done.set(this.i18n.t('people.classes.deputy.removed'));
      this.changed.emit();
    } catch (error) {
      console.warn('the deputy was not removed', error);
      this.done.set(this.i18n.t('people.classes.deputy.error.failed'));
    } finally {
      this.busy.set(false);
    }
  }
}
