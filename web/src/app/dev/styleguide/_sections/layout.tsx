import { Col, Grid } from '@/components/ui/grid';
import { Panel } from '@/components/ui/panel';
import { Rule } from '@/components/ui/rule';
import { Text } from '@/components/ui/typography';
import { Chapter, Row, Specimen } from './frame';

const steps = [
  { name: '1', px: 4, width: 'w-1' },
  { name: '2', px: 8, width: 'w-2' },
  { name: '3', px: 12, width: 'w-3' },
  { name: '4', px: 16, width: 'w-4' },
  { name: '6', px: 24, width: 'w-6' },
  { name: '8', px: 32, width: 'w-8' },
  { name: '10', px: 40, width: 'w-10' },
  { name: '12', px: 48, width: 'w-12' },
  { name: '16', px: 64, width: 'w-16' },
  { name: '24', px: 96, width: 'w-24' },
] as const;

const named = [
  { name: 'margin', note: 'Page margin, 16 to 56px', width: 'w-margin' },
  { name: 'gutter', note: 'Gap between columns, 16 to 32px', width: 'w-gutter' },
  { name: 'section', note: 'Between page sections, 40 to 88px', width: 'w-section' },
] as const;

const columns = Array.from({ length: 12 }, (_, index) => index + 1);

export function LayoutChapter() {
  return (
    <Chapter
      id="layout"
      title="Space and grid"
      lead="Every distance is a multiple of 4px. Content sits on a 12-column grid no wider than 1360px, with margins and gutters that grow with the viewport."
    >
      <Specimen title="Spacing scale">
        <ul className="flex flex-col gap-2">
          {steps.map((step) => (
            <li key={step.name} className="flex items-center gap-4">
              <span className="w-20 shrink-0 font-mono text-small text-ink">{step.name}</span>
              <span className="w-12 shrink-0 text-small text-graphite tabular">{step.px}px</span>
              <span aria-hidden="true" className={`h-3 rounded-sm bg-green ${step.width}`} />
            </li>
          ))}
          {named.map((step) => (
            <li key={step.name} className="flex items-center gap-4">
              <span className="w-20 shrink-0 font-mono text-small text-ink">{step.name}</span>
              <span
                aria-hidden="true"
                className={`h-3 shrink-0 rounded-sm bg-green-border ${step.width}`}
              />
              <span className="text-small text-graphite">{step.note}</span>
            </li>
          ))}
        </ul>
      </Specimen>

      <Specimen
        title="Grid"
        note="<Grid> and <Col span md lg>. Columns collapse to full width on phones unless told otherwise."
      >
        <div className="relative">
          <Grid aria-hidden="true" rowGap="none" className="absolute inset-0">
            {columns.map((column) => (
              <Col key={column} span={1} className="bg-green-tint" />
            ))}
          </Grid>
          <Grid className="relative py-4">
            <Col md={8}>
              <Panel padding="sm" className="text-small">
                span 12 · md 8
              </Panel>
            </Col>
            <Col md={4}>
              <Panel padding="sm" className="text-small">
                span 12 · md 4
              </Panel>
            </Col>
            <Col span={6} lg={3}>
              <Panel padding="sm" className="text-small">
                6 · lg 3
              </Panel>
            </Col>
            <Col span={6} lg={3}>
              <Panel padding="sm" className="text-small">
                6 · lg 3
              </Panel>
            </Col>
            <Col lg={5} lgStart={8}>
              <Panel padding="sm" className="text-small">
                lg 5, starting at column 8
              </Panel>
            </Col>
          </Grid>
        </div>
      </Specimen>

      <Specimen title="Rules, corners and depth">
        <div className="grid grid-cols-1 gap-gutter md:grid-cols-3">
          <div className="flex flex-col gap-4">
            <Text size="small" tone="muted">
              Decorative rule (mineral)
            </Text>
            <Rule />
            <Text size="small" tone="muted">
              Strong rule (control tone)
            </Text>
            <Rule tone="strong" />
          </div>
          <Row className="items-end">
            {(['rounded-sm', 'rounded-md', 'rounded-lg'] as const).map((radius, index) => (
              <div key={radius} className="flex flex-col items-center gap-2">
                <span
                  aria-hidden="true"
                  className={`size-16 border border-control bg-surface ${radius}`}
                />
                <span className="font-mono text-micro text-graphite">{[4, 6, 8][index]}px</span>
              </div>
            ))}
          </Row>
          <div className="flex flex-col gap-2">
            <div className="rounded-md border border-mineral bg-surface p-4 text-small shadow-overlay">
              The only shadow: floating layers such as menus and dialogs.
            </div>
          </div>
        </div>
      </Specimen>
    </Chapter>
  );
}
