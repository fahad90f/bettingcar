import { Monogram } from '@/components/brand/monogram';
import { Wordmark } from '@/components/brand/wordmark';
import { Panel } from '@/components/ui/panel';
import { Text } from '@/components/ui/typography';
import { Chapter, Row, ScrollRegion, Specimen } from './frame';

export function BrandChapter() {
  return (
    <Chapter
      id="brand"
      title="Wordmark"
      lead="The lettering is drawn as vector outlines generated from the brand name in config/market.json, so it never waits for a font. The leaf loses its veins below 40px to stay open."
    >
      <Specimen title="Compact" note="Header on small screens. Minimum height 24px.">
        <ScrollRegion label="Compact wordmark sizes" className="flex flex-col items-start gap-6">
          {[24, 32, 48, 80].map((height) => (
            <div key={height} className="flex items-center gap-6">
              <Text as="span" size="small" tone="muted" tabular className="w-12 shrink-0">
                {height}px
              </Text>
              <Wordmark height={height} />
            </div>
          ))}
        </ScrollRegion>
      </Specimen>

      <Specimen title="Full" note="With the descriptor. Minimum height 28px.">
        <ScrollRegion label="Full wordmark sizes" className="flex flex-col items-start gap-6">
          {[28, 40, 64].map((height) => (
            <div key={height} className="flex items-center gap-6">
              <Text as="span" size="small" tone="muted" tabular className="w-12 shrink-0">
                {height}px
              </Text>
              <Wordmark variant="full" height={height} />
            </div>
          ))}
        </ScrollRegion>
      </Specimen>

      <Specimen title="On a dark surface">
        <Panel tone="inverse">
          <ScrollRegion
            label="Wordmark on a dark surface"
            className="flex flex-col items-start gap-6"
          >
            <Wordmark variant="full" height={40} tone="inverse" />
            <Wordmark height={28} tone="inverse" />
          </ScrollRegion>
        </Panel>
      </Specimen>

      <Specimen title="Monogram" note="Favicon, app icon, tight spaces, the photograph fallback.">
        <Row className="items-end gap-8">
          {[16, 24, 32, 64].map((size) => (
            <Monogram key={size} size={size} variant="tile" />
          ))}
          {[16, 24, 40, 64].map((size) => (
            <Monogram key={size} size={size} className="text-green" />
          ))}
        </Row>
      </Specimen>
    </Chapter>
  );
}
