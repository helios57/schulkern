import { describe, expect, it } from 'vitest';
import { ModuleKind } from '../../../../gen/schulkern/epochs/v1/modules';
import { OfferingType } from '../../../../gen/schulkern/epochs/v1/offerings';
import {
  GridDrafts,
  canEdit,
  isDirty,
  kindRefusal,
  mergeRows,
  openedAfter,
  openedOf,
  rowsOf,
  toSave,
  withAdded,
} from './kinds';

const builtin = (k: ModuleKind) => `built-in ${k}`;
const stored = (id: string, label: string, kind: ModuleKind, colour = 0, uses = 0) =>
  ({ id, gridId: 'g', label, kind, colour, uses }) as OfferingType;
const guided = ModuleKind.MODULE_KIND_GUIDED;

// UJ-17.S70, REQ-CUST-ACAD-039: the rows of a grid and what a save sends.
describe('the kinds of a grid', () => {
  it('lists the stored ones, then the built-in label of every kind that has none', () => {
    const rows = rowsOf([stored('a', 'Input', guided, 8)], builtin);
    expect(rows.map((r) => r.label)).toEqual([
      'Input',
      `built-in ${ModuleKind.MODULE_KIND_GUIDED_TASKS}`,
      `built-in ${ModuleKind.MODULE_KIND_TASKS}`,
      `built-in ${ModuleKind.MODULE_KIND_SELF}`,
      `built-in ${ModuleKind.MODULE_KIND_STUDY_TIME}`,
      `built-in ${ModuleKind.MODULE_KIND_OFFER}`,
    ]);
    expect(rowsOf([], builtin)).toHaveLength(6);
  });

  it('sends nothing for rows that are left as they are, and never stores a built-in label', () => {
    const saved = [stored('a', 'Input', guided, 8)];
    const rows = rowsOf(saved, builtin);
    expect(toSave(rows, saved, builtin)).toEqual([]);
    expect(isDirty(rows, saved, builtin)).toBe(false);
  });

  it('sends a renamed built-in row, a recoloured stored one and a new one, with the kind', () => {
    const saved = [stored('a', 'Input', guided, 8)];
    let rows = rowsOf(saved, builtin);
    rows = rows.map((r) =>
      r.kind === ModuleKind.MODULE_KIND_STUDY_TIME
        ? { ...r, label: ' Blockzeit ', colour: 5 }
        : r.id === 'a'
          ? { ...r, colour: 2 }
          : r,
    );
    rows = withAdded(rows, guided).map((r) => (r.added ? { ...r, label: 'Werkstatt' } : r));
    expect(toSave(rows, saved, builtin)).toEqual([
      { id: 'a', label: 'Input', kind: guided, colour: 2, ownText: false },
      { id: '', label: 'Werkstatt', kind: guided, colour: 0, ownText: false },
      { id: '', label: 'Blockzeit', kind: ModuleKind.MODULE_KIND_STUDY_TIME, colour: 5, ownText: true },
    ]);
    expect(isDirty(rows, saved, builtin)).toBe(true);
  });

  it('keeps the built-in label of a kind when a row is added to it without renaming that kind', () => {
    const rows = withAdded(rowsOf([], builtin), guided).map((r) =>
      r.added ? { ...r, label: 'Werkstatt', colour: 5 } : r,
    );
    expect(toSave(rows, [], builtin)).toEqual([
      { id: '', label: '', kind: guided, colour: 0, ownText: false },
      { id: '', label: 'Werkstatt', kind: guided, colour: 5, ownText: false },
    ]);
    // A renamed built-in row is the first Art of its kind already: nothing is added before it.
    const renamed = rows.map((r) => (!r.added && r.kind === guided ? { ...r, label: 'Input' } : r));
    expect(toSave(renamed, [], builtin).map((t) => t.label)).toEqual(['Input', 'Werkstatt']);
  });

  it('stores a label typed exactly as the built-in one as no label', () => {
    const rows = rowsOf([], builtin).map((r) =>
      r.kind === guided ? { ...r, label: ` built-in ${guided} `, colour: 4 } : r,
    );
    expect(toSave(rows, [], builtin)).toEqual([{ id: '', label: '', kind: guided, colour: 4, ownText: false }]);
    const added = withAdded(rowsOf([], builtin), guided).map((r) =>
      r.added ? { ...r, label: `built-in ${guided}` } : r,
    );
    expect(toSave(added, [], builtin)).toEqual([{ id: '', label: '', kind: guided, colour: 0, ownText: false }]);
  });

  // Issue #426: whether the offerings of an Art have a text of the student.
  it('has a text for the study time while nothing is set, and sends what is switched', () => {
    const study = ModuleKind.MODULE_KIND_STUDY_TIME;
    const saved = [{ ...stored('a', 'Input', guided), ownText: true }];
    const rows = rowsOf(saved, builtin);
    expect(rows.filter((r) => r.ownText).map((r) => r.kind)).toEqual([guided, study]);
    expect(isDirty(rows, saved, builtin)).toBe(false);
    const switched = rows.map((r) => (r.kind === guided || r.kind === study ? { ...r, ownText: false } : r));
    expect(toSave(switched, saved, builtin)).toEqual([
      { id: 'a', label: 'Input', kind: guided, colour: 0, ownText: false },
      { id: '', label: '', kind: study, colour: 0, ownText: false },
    ]);
  });

  it('puts a new row at the bottom, and shows it with its kind once it is stored', () => {
    const rows = withAdded(rowsOf([stored('a', 'Input', guided), stored('b', 'Werkstatt', guided)], builtin), guided);
    expect(rows).toHaveLength(8);
    expect(rows[7]).toMatchObject({ added: true, kind: guided, label: '' });
    const tasks = ModuleKind.MODULE_KIND_TASKS;
    const after = [stored('a', 'Input', guided), stored('t', 'Auftrag', tasks), stored('c', 'Neu', guided)];
    expect(rowsOf(after, builtin).map((r) => r.id)).toEqual(['a', 'c', 't', '', '', '', '']);
  });

  it('keeps what was typed in the other rows when one stored Art is removed', () => {
    const before = [stored('a', 'Input', guided, 8), stored('b', 'Werkstatt', guided, 3, 2)];
    let rows = rowsOf(before, builtin).map((r) => (r.id === 'b' ? { ...r, label: 'Werkstatt neu' } : r));
    rows = withAdded(rows, guided).map((r) => (r.added ? { ...r, label: 'Neu' } : r));
    const left = [stored('b', 'Werkstatt', guided, 3, 1)];
    const merged = mergeRows(rows, left, builtin, before);
    expect(merged.map((r) => `${r.id}:${r.label}`)).toEqual([
      'b:Werkstatt neu',
      `:built-in ${ModuleKind.MODULE_KIND_GUIDED_TASKS}`,
      `:built-in ${ModuleKind.MODULE_KIND_TASKS}`,
      `:built-in ${ModuleKind.MODULE_KIND_SELF}`,
      `:built-in ${ModuleKind.MODULE_KIND_STUDY_TIME}`,
      `:built-in ${ModuleKind.MODULE_KIND_OFFER}`,
      ':Neu',
    ]);
    expect(merged[0]!.uses).toBe(1);
    // When the last Art of a kind goes, the kind falls back to its built-in row.
    expect(mergeRows(rowsOf(left, builtin), [], builtin, left).map((r) => r.id)).toEqual(['', '', '', '', '', '']);
  });

  it('reads the refusals of the server', () => {
    expect(kindRefusal('label_taken:Input')).toEqual({ kind: 'taken', label: 'Input' });
    expect(kindRefusal('label')).toEqual({ kind: 'label' });
    expect(kindRefusal('colour')).toEqual({ kind: 'colour' });
    expect(kindRefusal('type_in_use:Werkstatt:1')).toEqual({ kind: 'inUse', label: 'Werkstatt', n: 1 });
    expect(kindRefusal('type_in_use:A:B:3')).toEqual({ kind: 'inUse', label: 'A:B', n: 3 });
    expect(kindRefusal('anything else')).toEqual({ kind: 'other' });
  });
});

// Slice 2D.27: the unsaved rows of a grid are kept only when that grid was loaded.
describe('the unsaved rows of the grids left behind', () => {
  const rows = rowsOf([stored('a', 'Input', guided)], builtin);

  it('keeps the rows of a loaded grid with changes and gives them back', () => {
    const drafts = new GridDrafts();
    const opened = [stored('a', 'Input', guided)];
    drafts.stash('g1', 'g1', true, rows, opened);
    expect(drafts.restore('g1')).toEqual({ rows, opened });
    drafts.forget('g1');
    expect(drafts.restore('g1')).toBeUndefined();
  });

  it('keeps nothing of a grid whose load failed or has not finished, or that has no changes', () => {
    const drafts = new GridDrafts();
    drafts.stash('g1', '', true, rows, []);
    drafts.stash('g2', 'g1', true, rows, []);
    drafts.stash('', '', true, rows, []);
    expect(drafts.restore('g1')).toBeUndefined();
    expect(drafts.restore('g2')).toBeUndefined();
    drafts.stash('g3', 'g3', true, rows, []);
    drafts.stash('g3', 'g3', false, rows, []);
    expect(drafts.restore('g3')).toBeUndefined();
  });
});

describe('when the rows may be changed', () => {
  it('only while the rows on the page are those of the grid shown', () => {
    expect(canEdit('g1', 'g1')).toBe(true);
    expect(canEdit('g1', 'g2')).toBe(false);
    expect(canEdit('', 'g1')).toBe(false);
    expect(canEdit('', '')).toBe(false);
  });

  // Issue 364: somebody else renamed both Arten while this admin typed into one of them.
  it('keep the opened state of a row that was typed in, and follow the server in the others', () => {
    const before = [stored('a', 'Input', guided), stored('b', 'Werkstatt', guided)];
    const rows = rowsOf(before, builtin).map((r) => (r.id === 'a' ? { ...r, label: 'Impuls' } : r));
    const now = [stored('a', 'Auftakt', guided), stored('b', 'Atelier', guided)];
    const opened = openedAfter(rows, now, builtin, before);
    const merged = mergeRows(rows, now, builtin, before);
    expect(opened.map((t) => t.label)).toEqual(['Input', 'Atelier']);
    expect(merged.slice(0, 2).map((r) => r.label)).toEqual(['Impuls', 'Atelier']);
    expect(toSave(merged, opened, builtin).map((t) => t.label)).toEqual(['Impuls']);
  });

  it('are sent with the state they were opened with, a built-in row as the kind without an Art', () => {
    const saved = [stored('a', 'Input', guided)];
    const tasks = ModuleKind.MODULE_KIND_TASKS;
    const rows = rowsOf(saved, builtin).map((r) => (r.kind === tasks ? { ...r, colour: 3 } : r));
    const opened = (list: typeof rows) => openedOf(toSave(list, saved, builtin), saved, 'g').map((t) => [t.id, t.kind]);
    expect(opened(rows)).toEqual([['', tasks]]);
    // A new Art of a kind that has one leaves the others alone; the first of its kind brings the built-in one along.
    const added = (kind: ModuleKind) =>
      withAdded(rowsOf(saved, builtin), kind).map((r) => (r.added ? { ...r, label: 'Neu' } : r));
    expect(opened(added(guided))).toEqual([]);
    expect(opened(added(tasks))).toEqual([['', tasks]]);
  });
});
