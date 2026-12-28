import { ChangeDetectionStrategy, Component, computed, effect, inject, input, signal, untracked } from '@angular/core';
import { GrpcError } from 'nggorpc';
import type { LocalDate } from '../../../../gen/schulkern/common/v1/types';
import { ModuleCheckIn, ModuleChild, ModuleTickState } from '../../../../gen/schulkern/epochs/v1/daysheet';
import { I18n } from '../../../core/i18n/i18n';
import { ListSearch } from '../../../core/lists/search';
import { newestOf } from '../../../core/rpc/live-api';
import { Button } from '../../../ui/button';
import { Chip } from '../../../ui/chip';
import { Icon } from '../../../ui/icon';
import { DaySheetApi } from './day-sheet.api';

const { MODULE_TICK_STATE_OPEN, MODULE_TICK_STATE_HERE, MODULE_TICK_STATE_MISSING, MODULE_TICK_STATE_EXCUSED } =
  ModuleTickState;

/**
 * The modules of a time window below each other (board DaySheet; UJ-09.S100), each with its teachers and the number of its children; her own one is open. Whoever
 * teaches a module ticks its children and finishes it: who is missing is told to the module's other teachers and the child's coach alone.
 */
@Component({
  selector: 'sk-module-checks',
  imports: [Button, Chip, Icon],
  templateUrl: './module-checks.html',
  host: { class: 'sk-vstack' },
  changeDetection: ChangeDetectionStrategy.OnPush,
})
export class ModuleChecks {
  protected readonly i18n = inject(I18n);
  private readonly api = inject(DaySheetApi);
  protected readonly states = ModuleTickState;

  readonly date = input.required<LocalDate>();
  readonly gridId = input.required<string>();
  /** Empty for all that is there, wherever it stands: whoever stands in for the day and is no teacher. */
  readonly windowId = input('');
  readonly search = input.required<ListSearch>();

  private readonly all = signal<readonly ModuleCheckIn[]>([]);
  protected readonly loaded = signal(false);
  protected readonly failed = signal('');
  protected readonly busy = signal(false);
  protected readonly asking = signal('');
  /** The modules that somebody opened or closed herself. */
  private readonly toggled = signal<ReadonlyMap<string, boolean>>(new Map());
  /** The ticks whose answer is not there yet, by module and child. */
  private readonly unsaved = signal<ReadonlyMap<string, { readonly here: boolean }>>(new Map());

  protected readonly modules = computed(() =>
    this.all()
      .filter((m) => !this.windowId() || m.windowIds.includes(this.windowId()))
      .map((m) => {
        const children = m.children.map((c) => {
          const here = this.unsaved().get(`${m.offeringId} ${c.studentId}`)?.here;
          return here === undefined
            ? c
            : { ...c, by: '', clock: '', state: here ? MODULE_TICK_STATE_HERE : MODULE_TICK_STATE_OPEN };
        });
        const found = this.search().find(children, (c) => [c.name, c.className]);
        // Whoever looks for a module or its teacher finds it with everybody.
        const whole = found.length === 0 && this.search().find([m], (x) => [x.title, ...x.teachers]).length > 0;
        return { ...m, children, shown: whole ? children : found };
      })
      .filter((m) => !this.search().on() || m.shown.length > 0),
  );

  private readonly loads = newestOf();

  constructor() {
    effect(() => {
      this.api.changes();
      this.date();
      this.gridId();
      untracked(() => void this.load());
    });
  }

  private async load(): Promise<void> {
    const newest = this.loads();
    try {
      const modules = await this.api.modules(this.date(), this.gridId());
      if (!newest()) return;
      this.all.set(modules);
      this.loaded.set(true);
    } catch (error) {
      console.warn('the modules of the day did not load', error);
      if (newest()) this.failed.set(this.i18n.t('epochs.ds.error.failed'));
    }
  }

  protected isOpen(m: ModuleCheckIn): boolean {
    return this.search().on() || (this.toggled().get(m.offeringId) ?? m.mine);
  }
  protected toggle(m: ModuleCheckIn, event: Event): void {
    const { open } = event.target as HTMLDetailsElement;
    if (this.search().on() || open === this.isOpen(m)) return;
    this.toggled.update((t) => new Map([...t, [m.offeringId, open]]));
  }

  protected isHere(c: ModuleChild): boolean {
    return c.state === MODULE_TICK_STATE_HERE;
  }
  protected meta(m: ModuleCheckIn): string {
    const n = m.children.length;
    return [m.teachers.join(', '), m.times, this.i18n.t(n === 1 ? 'epochs.mc.one' : 'epochs.mc.other', { n })]
      .filter(Boolean)
      .join(' · ');
  }
  protected line(c: ModuleChild): string {
    const excused = c.state === MODULE_TICK_STATE_EXCUSED && this.i18n.t('epochs.mc.excused');
    return [c.className, excused, c.by && `${c.by}, ${c.clock}`].filter(Boolean).join(' · ');
  }
  private lost(m: ModuleCheckIn): ModuleChild[] {
    return m.children.filter((c) => c.state === MODULE_TICK_STATE_OPEN || c.state === MODULE_TICK_STATE_MISSING);
  }
  protected names(m: ModuleCheckIn): string {
    return this.lost(m)
      .map((c) => c.name)
      .join(', ');
  }

  /** The ticks are saved one after the other: whoever goes down the list quickly loses none. */
  private turn: Promise<void> = Promise.resolve();
  protected tick(m: ModuleCheckIn, c: ModuleChild): void {
    const here = !this.isHere(c);
    const key = `${m.offeringId} ${c.studentId}`;
    this.failed.set('');
    const mine = { here };
    this.unsaved.update((u) => new Map([...u, [key, mine]]));
    this.turn = this.turn.then(async () => {
      try {
        await this.api.tickModule(m.offeringId, c.studentId, here);
      } catch (error) {
        console.warn('a tick was not saved', error);
        this.failed.set(this.i18n.t('epochs.mc.error', { name: c.name }));
      }
      await this.load();
      // Only this click's own mark: a later one on the same child still waits, also when it says the same.
      if (this.unsaved().get(key) === mine) this.unsaved.update((u) => new Map([...u].filter(([k]) => k !== key)));
    });
  }

  /** *Fertig*: at once when everybody is there, else after the names. */
  protected async finish(id: string, sure: boolean): Promise<void> {
    if (this.busy()) return;
    this.busy.set(true);
    this.failed.set('');
    try {
      await this.turn;
      const m = this.modules().find((x) => x.offeringId === id);
      if (!m) return;
      const missing = this.lost(m).map((c) => c.studentId);
      if (!sure && missing.length > 0) {
        this.asking.set(id);
        return;
      }
      await this.api.finishModule(id, missing);
      this.asking.set('');
    } catch (error) {
      console.warn('the check-in of a module was not finished', error);
      const stale = error instanceof GrpcError && (error.message === 'stale' || error.message === 'done');
      this.failed.set(this.i18n.t(stale ? 'epochs.mc.stale' : 'epochs.ds.error.failed'));
      if (stale) this.asking.set('');
    } finally {
      this.busy.set(false);
    }
    await this.load();
  }
}
