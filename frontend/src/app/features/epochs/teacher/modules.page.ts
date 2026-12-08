import { ChangeDetectionStrategy, Component, computed, inject, signal } from '@angular/core';
import { RouterLink } from '@angular/router';
import { Module, ModuleKind } from '../../../../gen/schulkern/epochs/v1/modules';
import { I18n } from '../../../core/i18n/i18n';
import { value } from '../../../core/people/labels';
import { Button } from '../../../ui/button';
import { Chip } from '../../../ui/chip';
import { Field, Input } from '../../../ui/field';
import { Icon } from '../../../ui/icon';
import { KINDS, kindName, meta, subjectName } from './labels';
import { ModulesApi } from './modules.api';

type View = 'mine' | 'all';

/** The filter value of *ohne Fach*: no subject ID is empty. */
const NO_SUBJECT = '-';

/**
 * The teacher's modules (board Modules; slice 2A.2, UJ-14.S1, S14, E21): *Meine Module* as cards with
 * their offering state (none yet: offerings arrive in slice 2A.4), and *Alle Module der Schule* to look
 * up, searched by title or code and filtered by subject and kind. Only the author (and the school
 * admin) has the edit action.
 */
@Component({
  selector: 'sk-modules-page',
  imports: [RouterLink, Button, Chip, Field, Input, Icon],
  templateUrl: './modules.page.html',
  host: { class: 'sk-page' },
  changeDetection: ChangeDetectionStrategy.OnPush,
})
export class ModulesPage {
  protected readonly i18n = inject(I18n);
  private readonly api = inject(ModulesApi);

  protected readonly kinds = KINDS;
  protected readonly value = value;
  protected readonly noSubject = NO_SUBJECT;
  protected readonly meta = (m: Module) => meta(this.i18n, m);
  protected readonly kindName = (k: ModuleKind) => kindName(this.i18n, k);
  protected readonly subjectName = (m: Module) => subjectName(this.i18n, m);

  protected readonly view = signal<View>('mine');
  protected readonly mine = signal<readonly Module[] | null>(null);
  protected readonly all = signal<readonly Module[] | null>(null);
  protected readonly failed = signal(false);

  protected readonly query = signal('');
  protected readonly subject = signal('');
  protected readonly kind = signal('');

  /** The school's subjects (the settings' list), then *ohne Fach*. */
  protected readonly schoolSubjects = signal<readonly { id: string; name: string }[]>([]);
  protected readonly subjects = computed(() => [
    ...this.schoolSubjects(),
    { id: NO_SUBJECT, name: this.i18n.t('modules.noSubject') },
  ]);

  protected readonly filtered = computed(() => {
    const q = this.query().trim().toLowerCase();
    const subject = this.subject();
    const kind = this.kind();
    return (this.all() ?? []).filter(
      (m) =>
        (!q || m.title.toLowerCase().includes(q) || m.code.toLowerCase().includes(q)) &&
        (!subject || (subject === NO_SUBJECT ? !m.subjectId : m.subjectId === subject)) &&
        (!kind || String(m.kind) === kind),
    );
  });

  protected readonly hasFilter = computed(() => !!(this.query() || this.subject() || this.kind()));

  constructor() {
    void this.load();
  }

  private async load(): Promise<void> {
    try {
      const [mine, all, subjects] = await Promise.all([this.api.mine(), this.api.all(), this.api.subjects()]);
      this.schoolSubjects.set(subjects);
      this.mine.set(mine);
      this.all.set(all);
    } catch (error) {
      console.warn('the modules did not load', error);
      this.failed.set(true);
    }
  }

  protected clearFilter(): void {
    this.query.set('');
    this.subject.set('');
    this.kind.set('');
  }

  protected offered(m: Module): string {
    return m.timesOffered === 0
      ? this.i18n.t('modules.offered.never')
      : this.i18n.t(m.timesOffered === 1 ? 'modules.offered.one' : 'modules.offered.other', { n: m.timesOffered });
  }
}
