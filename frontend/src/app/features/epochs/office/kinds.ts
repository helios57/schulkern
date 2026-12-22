import { ModuleKind } from '../../../../gen/schulkern/epochs/v1/modules';
import { OfferingType } from '../../../../gen/schulkern/epochs/v1/offerings';

/**
 * The kinds (*Arten*) of a time grid as the school admin edits them (slice 2D.11; REQ-CUST-ACAD-039; UJ-17.S70, E45): the
 * stored ones by position, then one row with the built-in label for each kind that has none. A row that is unchanged
 * and has no ID is not sent. A built-in label is never stored as text (it would stay in the admin's language): such a
 * row is sent, and stored, with an empty label, which every reader sees as the built-in label of the kind in her language.
 */
export interface KindRow {
  /** A key of the page; stable while the row is edited. */
  key: number;
  /** The stored Art's ID; empty for a built-in row and a new one. */
  id: string;
  kind: ModuleKind;
  label: string;
  /** 1–12, 0 for none. */
  colour: number;
  /** The offerings that name it. */
  uses: number;
  /** A row the admin added and has not saved yet (its kind is chosen before and fixed once saved). */
  added: boolean;
}

export const MAX_LABEL = 30;

/** The six kinds in the order of the module form. */
export const KIND_ORDER: readonly ModuleKind[] = [
  ModuleKind.MODULE_KIND_GUIDED,
  ModuleKind.MODULE_KIND_GUIDED_TASKS,
  ModuleKind.MODULE_KIND_TASKS,
  ModuleKind.MODULE_KIND_SELF,
  ModuleKind.MODULE_KIND_STUDY_TIME,
  ModuleKind.MODULE_KIND_OFFER,
];

let counter = 0;
const nextKey = () => ++counter;

/** The rows with those of one kind together, the kinds in the order in which each comes first. */
function grouped(rows: readonly KindRow[]): KindRow[] {
  const first = new Map<ModuleKind, number>();
  rows.forEach((r, i) => first.set(r.kind, first.get(r.kind) ?? i));
  return [...rows].sort((a, b) => first.get(a.kind)! - first.get(b.kind)!);
}

/** The rows of a grid: its stored Arten, those of one kind together, then the built-in label of each kind without one. */
export function rowsOf(types: readonly OfferingType[], builtin: (kind: ModuleKind) => string): KindRow[] {
  const stored: KindRow[] = types.map((t) => ({
    key: nextKey(),
    id: t.id,
    kind: t.kind,
    label: t.label || builtin(t.kind),
    colour: t.colour,
    uses: t.uses,
    added: false,
  }));
  const has = new Set(types.map((t) => t.kind));
  const left = KIND_ORDER.filter((k) => !has.has(k)).map((kind) => ({
    key: nextKey(),
    id: '',
    kind,
    label: builtin(kind),
    colour: 0,
    uses: 0,
    added: false,
  }));
  return [...grouped(stored), ...left];
}

/**
 * The rows after the server's list changed (an Art was removed) while the admin has typed more: the stored list gives
 * the rows and their counts, the draft keeps what was typed in the rows that are still there and the rows not yet saved.
 */
export function mergeRows(
  draft: readonly KindRow[],
  types: readonly OfferingType[],
  builtin: (kind: ModuleKind) => string,
): KindRow[] {
  const now = rowsOf(types, builtin);
  const out = now.map((fresh) => {
    const mine = draft.find(
      (r) => !r.added && (fresh.id !== '' ? r.id === fresh.id : r.id === '' && r.kind === fresh.kind),
    );
    return mine ? { ...mine, uses: fresh.uses } : fresh;
  });
  return [...out, ...draft.filter((r) => r.added)];
}

/** The rows on the page are those of the grid shown: only then may they be changed, saved or removed (never grid A's rows into grid B). */
export function canEdit(loaded: string, grid: string): boolean {
  return grid !== '' && loaded === grid;
}

/**
 * The unsaved rows of the grids the admin left behind. Only the rows of a grid that was loaded are kept (a grid whose load
 * failed or has not finished has no rows of its own to keep), and a grid without changes keeps nothing.
 */
export class GridDrafts {
  private readonly rows = new Map<string, KindRow[]>();

  /** Keeps the rows of `shown` when they are its loaded rows and differ from the saved list; else forgets that grid. */
  stash(shown: string, loaded: string, dirty: boolean, rows: readonly KindRow[]): void {
    if (shown === '' || loaded !== shown) return;
    if (dirty) this.rows.set(shown, [...rows]);
    else this.rows.delete(shown);
  }

  /** The kept rows of a grid, if any. */
  restore(grid: string): KindRow[] | undefined {
    return this.rows.get(grid);
  }

  /** Forgets a grid's rows (they were saved). */
  forget(grid: string): void {
    this.rows.delete(grid);
  }
}

/** A new row at the bottom of the list, where the button is (issue 359); once saved it stands with its kind. */
export function withAdded(rows: readonly KindRow[], kind: ModuleKind): KindRow[] {
  return [...rows, { key: nextKey(), id: '', kind, label: '', colour: 0, uses: 0, added: true }];
}

/**
 * What a save sends: a stored row whose label or colour changed, a built-in row that got another label or a colour, and a
 * new row. Everything else stays as it is on the server.
 */
export function toSave(
  rows: readonly KindRow[],
  saved: readonly OfferingType[],
  builtin: (kind: ModuleKind) => string,
): Pick<OfferingType, 'id' | 'label' | 'kind' | 'colour'>[] {
  const out: Pick<OfferingType, 'id' | 'label' | 'kind' | 'colour'>[] = [];
  // The kinds that have a stored Art, or that this save gives one: a new row of any other kind brings the built-in
  // label of its kind along, so the offerings that show the kind keep their label.
  const stored = new Set(saved.map((t) => t.kind));
  for (const r of grouped(rows)) {
    const was = saved.find((t) => t.id === r.id && r.id !== '');
    const edited = was
      ? (was.label || builtin(was.kind)) !== r.label.trim() || was.colour !== r.colour
      : r.added || r.label.trim() !== builtin(r.kind) || r.colour !== 0;
    if (edited) {
      // The built-in label, also typed out in full, is stored as no label at all.
      const label = r.label.trim() === builtin(r.kind) ? '' : r.label.trim();
      if (r.added && !stored.has(r.kind) && label !== '') out.push({ id: '', label: '', kind: r.kind, colour: 0 });
      stored.add(r.kind);
      out.push({ id: r.id, label, kind: r.kind, colour: r.colour });
    }
  }
  return out;
}

/** True when the draft differs from the saved list. */
export function isDirty(
  rows: readonly KindRow[],
  saved: readonly OfferingType[],
  builtin: (kind: ModuleKind) => string,
): boolean {
  return toSave(rows, saved, builtin).length > 0;
}

/** A refusal of the server, read from its message. */
export type KindRefusal =
  | { kind: 'taken'; label: string }
  | { kind: 'label' }
  | { kind: 'colour' }
  | { kind: 'inUse'; label: string; n: number }
  | { kind: 'other' };

/** Reads "label_taken:<label>", "label", "colour", "type_in_use:<label>:<n>". */
export function kindRefusal(message: string): KindRefusal {
  const [what, ...rest] = message.split(':');
  switch (what) {
    case 'label_taken':
      return { kind: 'taken', label: rest.join(':') };
    case 'label':
      return { kind: 'label' };
    case 'colour':
      return { kind: 'colour' };
    case 'type_in_use': {
      const n = Number(rest[rest.length - 1]);
      return { kind: 'inUse', label: rest.slice(0, -1).join(':'), n: Number.isFinite(n) ? n : 0 };
    }
    default:
      return { kind: 'other' };
  }
}
