import { firstValueFrom } from 'rxjs';
import { CatalogServiceDefinition } from '../../frontend/src/gen/schulkern/epochs/v1/catalog';
import { ModuleKind } from '../../frontend/src/gen/schulkern/epochs/v1/modules';
import { SettingsServiceDefinition } from '../../frontend/src/gen/schulkern/core/v1/settings';
import { gridId } from './grids';
import type { RawRpc } from './rpc';
import { seed } from './seed';

/**
 * The kinds (*Arten*) of UJ-17.S70, written through the school admin's own raw client as the setup of a step: in the
 * Standardraster *Input* (Treffpunkt, Blau), *Werkstatt* (Treffpunkt, Grün) and *Input mit Auftrag* (Treffpunkt mit
 * Aufträgen, Orange); in *Mittelstufe Spielhausen* *Blockzeit* (Lernzeit/Blockzeit, Grün). The numbers are those of the palette.
 */
const catalog = CatalogServiceDefinition;

export const BLUE = 8;
export const GREEN = 5;
export const ORANGE = 2;

export const ARTEN = {
  input: { label: 'Input', kind: ModuleKind.MODULE_KIND_GUIDED, colour: BLUE },
  werkstatt: { label: 'Werkstatt', kind: ModuleKind.MODULE_KIND_GUIDED, colour: GREEN },
  auftrag: { label: 'Input mit Auftrag', kind: ModuleKind.MODULE_KIND_GUIDED_TASKS, colour: ORANGE },
  blockzeit: { label: 'Blockzeit', kind: ModuleKind.MODULE_KIND_STUDY_TIME, colour: GREEN },
} as const;

/** The Arten of the Modulform Angebot of UJ-17.S96 on Mittelstufe Spielhausen, in their order. */
export const ANGEBOTE = [
  { label: '', kind: ModuleKind.MODULE_KIND_OFFER, colour: 9 },
  { label: 'draussen', kind: ModuleKind.MODULE_KIND_OFFER, colour: GREEN },
  { label: 'Kochen', kind: ModuleKind.MODULE_KIND_OFFER, colour: ORANGE },
] as const;

/** Saves Arten into a grid, in this order; returns the IDs by label. */
export async function saveArten(
  rpc: RawRpc,
  grid: string,
  list: readonly { label: string; kind: ModuleKind; colour: number }[],
): Promise<Record<string, string>> {
  const saved = await firstValueFrom(
    rpc.transport.request(catalog, catalog.methods.saveOfferingTypes, {
      idempotencyKey: crypto.randomUUID(),
      opened: [],
      gridId: grid,
      types: list.map((t) => ({ id: '', gridId: grid, label: t.label, kind: t.kind, colour: t.colour, uses: 0 })),
    }),
  );
  return Object.fromEntries(saved.types.map((t) => [t.label, t.id]));
}

/** UJ-17.S70's result: the Arten of the Standardraster and of *Mittelstufe Spielhausen*; the IDs by label. */
export async function setUpArten(rpc: RawRpc, grids: Record<string, string>): Promise<Record<string, string>> {
  const def = await gridId(rpc, seed.grids.defaultName);
  const standard = await saveArten(rpc, def, [ARTEN.input, ARTEN.werkstatt, ARTEN.auftrag]);
  const spielhausen = await saveArten(rpc, grids[seed.grids.grids[0]!.name]!, [ARTEN.blockzeit]);
  return { ...standard, ...spielhausen };
}

/** Werken orange and Mathematik blue (UJ-15 precondition 5): the colours of the subjects, set by the school admin. */
export async function setSubjectColours(rpc: RawRpc, colours: readonly (readonly [string, number])[]): Promise<void> {
  const svc = SettingsServiceDefinition;
  for (const [subject, colour] of colours) {
    const now = (await firstValueFrom(rpc.transport.request(svc, svc.methods.getSchoolSettings, {}))).settings!;
    await firstValueFrom(
      rpc.transport.request(svc, svc.methods.setSubjectColour, {
        idempotencyKey: crypto.randomUUID(),
        expectedVersion: now.version,
        subjectId: now.subjects.find((s) => s.name === subject)!.id,
        colour,
      }),
    );
  }
}
