import { DataTable, type DataTableColumn } from '@/components/ui/data-table';
import { StatusLabel } from '@/components/ui/status-label';
import { Text } from '@/components/ui/typography';
import { contrastRatio } from '@/lib/contrast';
import { formatFixed } from '@/lib/format';
import { contrastPairs, palette, swatchGroups, type ContrastPair } from '@/styles/palette';
import { Chapter, Specimen } from './frame';

const ratioOf = (pair: ContrastPair) =>
  contrastRatio(palette[pair.foreground], palette[pair.background]);

const columns: DataTableColumn<ContrastPair>[] = [
  {
    id: 'sample',
    header: 'Sample',
    cell: (pair) => (
      <span
        className="inline-flex h-8 items-center rounded-sm border border-mineral px-3 text-small font-medium"
        style={{ color: palette[pair.foreground], backgroundColor: palette[pair.background] }}
      >
        {pair.minimum < 4.5 ? (
          <span
            aria-hidden="true"
            className="block h-3 w-10 rounded-sm border-2"
            style={{ borderColor: palette[pair.foreground] }}
          />
        ) : (
          'Aa 123'
        )}
      </span>
    ),
  },
  { id: 'use', header: 'Used for', cell: (pair) => pair.use },
  {
    id: 'pair',
    header: 'Tokens',
    cell: (pair) => (
      <span className="font-mono text-small">
        {pair.foreground} on {pair.background}
      </span>
    ),
  },
  {
    id: 'ratio',
    header: 'Measured',
    numeric: true,
    cell: (pair) => `${formatFixed(ratioOf(pair), 2)}:1`,
  },
  { id: 'minimum', header: 'Required', numeric: true, cell: (pair) => `${pair.minimum}:1` },
  {
    id: 'result',
    header: 'Result',
    cell: (pair) =>
      ratioOf(pair) >= pair.minimum ? (
        <StatusLabel tone="positive">Pass</StatusLabel>
      ) : (
        <StatusLabel tone="critical">Fail</StatusLabel>
      ),
  },
];

export function ColourChapter() {
  return (
    <Chapter
      id="colour"
      title="Colour"
      lead="Warm white, ink and one deep green. Amber is reserved for attention and red for errors, and both always come with words. The mineral tone is for decoration only; anything a person must find or operate uses the control tone."
    >
      <div className="grid grid-cols-1 gap-x-gutter gap-y-10 md:grid-cols-2 xl:grid-cols-3">
        {swatchGroups.map((group) => (
          <Specimen key={group.title} title={group.title}>
            <ul className="flex flex-col gap-3">
              {group.swatches.map((swatch) => (
                <li key={swatch.token} className="flex items-center gap-4">
                  <span
                    aria-hidden="true"
                    className="size-12 shrink-0 rounded-md border border-mineral"
                    style={{ backgroundColor: palette[swatch.token] }}
                  />
                  <span className="min-w-0">
                    <span className="block text-small font-medium text-ink">{swatch.role}</span>
                    <span className="block font-mono text-micro text-graphite">
                      {swatch.token} · {palette[swatch.token].toUpperCase()}
                    </span>
                  </span>
                </li>
              ))}
            </ul>
          </Specimen>
        ))}
      </div>

      <Specimen
        title="Measured contrast"
        note="WCAG 2.2 AA: 4.5:1 for text, 3:1 for boundaries and focus rings. Calculated from the token values on every render; the same pairs are enforced by a unit test."
      >
        <DataTable
          caption="Contrast of every text and boundary pairing in the system"
          hideCaption
          columns={columns}
          rows={contrastPairs}
          rowKey={(pair) => `${pair.foreground}-${pair.background}-${pair.use}`}
        />
        <Text size="small" tone="muted" className="mt-4">
          Disabled text is exempt from contrast requirements and is not listed.
        </Text>
      </Specimen>
    </Chapter>
  );
}
