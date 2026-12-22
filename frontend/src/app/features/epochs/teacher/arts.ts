import { ModuleKind } from '../../../../gen/schulkern/epochs/v1/modules';
import { Offering, OfferingType } from '../../../../gen/schulkern/epochs/v1/offerings';

/**
 * The choice *Art* of a module (UJ-14.S34, REQ-CUST-ACAD-039): empty for none, "b" for the Art that keeps the built-in label of the
 * Modulform, "l:Werkstatt" for one with an own label. A module names the Art without a time grid, so one label stands for the Arten
 * of all grids.
 */
export type ArtChoice = string;

const BUILTIN = 'b';
const LABEL = 'l:';

export interface ArtOption {
  value: ArtChoice;
  text: string;
}

export function artOf(m: { typeLabel: string; typeBuiltin: boolean }): ArtChoice {
  return m.typeBuiltin ? BUILTIN : m.typeLabel ? LABEL + m.typeLabel : '';
}

export function artFields(art: ArtChoice): { typeLabel: string; typeBuiltin: boolean } {
  return { typeLabel: art.startsWith(LABEL) ? art.slice(LABEL.length) : '', typeBuiltin: art === BUILTIN };
}

/**
 * The Art a new offering names when it starts from an earlier one (*Mit anderer Zeit anbieten*), as a copy does on the server: the one
 * a teacher chose there, else none, so it takes over the module's of today.
 */
export function copiedArt(from: Offering, kind: ModuleKind): string {
  return from.moduleKind === kind && !from.typeFromModule ? (from.fields?.typeId ?? '') : '';
}

/**
 * The Art the form of an offering names after its epoch was changed: one that nobody chose, the module's when its epoch ended, stays
 * behind with that epoch and is there again on the way back. An Art picked in the form is kept.
 */
export function movedArt(o: Offering, from: string, to: string, now: string): string {
  const held = o.fields;
  if (!held || !o.typeFromModule || from === to) return now;
  if (from === held.epochId && now === held.typeId) return '';
  return to === held.epochId && now === '' ? held.typeId : now;
}

/** What an offering saves for the picked Art: none for the one it takes over; one that keeps the past takes over nothing. */
export function pickedArt(id: string, taken: string, keepsPast: boolean): string {
  return id === taken && !keepsPast ? '' : id;
}

/** The time grids that have the *Art* of a module among their own; a module without one has none. */
export function gridsWithArt(types: readonly OfferingType[], kind: ModuleKind, art: ArtChoice): Set<string> {
  return new Set(
    types
      .filter((t) => art && t.kind === kind && sameArt(artOf({ typeLabel: t.label, typeBuiltin: !t.label }), art))
      .map((t) => t.gridId),
  );
}

export function sameArt(a: ArtChoice, b: ArtChoice): boolean {
  return a.toLowerCase() === b.toLowerCase();
}

/** The Arten the time grids have for the Modulform, each once, by name; `builtin` is the built-in label of the Modulform. */
export function offeredArts(types: readonly OfferingType[], kind: ModuleKind, builtin: string): ArtOption[] {
  const out: ArtOption[] = [];
  for (const t of types) {
    const value = artOf({ typeLabel: t.label, typeBuiltin: !t.label });
    if (t.kind === kind && !out.some((o) => sameArt(o.value, value))) out.push({ value, text: t.label || builtin });
  }
  return out.sort((a, b) => a.text.localeCompare(b.text, 'de'));
}

/** The options of the field: an Art the school removed since stays on the module until another is chosen. */
export function artOptions(
  types: readonly OfferingType[],
  kind: ModuleKind,
  builtin: string,
  chosen: ArtChoice,
): ArtOption[] {
  const out = offeredArts(types, kind, builtin);
  if (chosen && !out.some((o) => sameArt(o.value, chosen)))
    out.push({ value: chosen, text: artFields(chosen).typeLabel || builtin });
  return out;
}
