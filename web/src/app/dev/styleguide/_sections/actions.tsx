import { ArrowRight, Heart, Share2, X } from 'lucide-react';
import { Button } from '@/components/ui/button';
import { Icon } from '@/components/ui/icon';
import { IconButton } from '@/components/ui/icon-button';
import { LinkButton, TextLink } from '@/components/ui/link';
import { Panel } from '@/components/ui/panel';
import { Text } from '@/components/ui/typography';
import { Chapter, Row, Specimen } from './frame';

const variants = ['primary', 'secondary', 'quiet', 'danger'] as const;

export function ActionsChapter() {
  return (
    <Chapter
      id="actions"
      title="Buttons and links"
      lead="One primary action per view. Buttons do things; links go places. A link styled as a button is still a link."
    >
      <Specimen title="Variants">
        <Row>
          {variants.map((variant) => (
            <Button key={variant} variant={variant}>
              {variant.charAt(0).toUpperCase() + variant.slice(1)}
            </Button>
          ))}
        </Row>
      </Specimen>

      <Specimen title="Sizes" note="32, 40 and 48px. The 40px size grows to 44px on touch screens.">
        <Row className="items-end">
          <Button size="sm">Small</Button>
          <Button size="md">Medium</Button>
          <Button size="lg">Large</Button>
          <Button size="lg" variant="secondary" iconEnd={<Icon icon={ArrowRight} />}>
            With an icon
          </Button>
        </Row>
      </Specimen>

      <Specimen
        title="States"
        note="A loading button keeps its width, stays focusable and reports itself as busy."
      >
        <div className="grid grid-cols-[auto_1fr] items-center gap-x-6 gap-y-4">
          <Text as="span" size="small" tone="muted">
            Disabled
          </Text>
          <Row>
            {variants.map((variant) => (
              <Button key={variant} variant={variant} disabled>
                Disabled
              </Button>
            ))}
          </Row>
          <Text as="span" size="small" tone="muted">
            Loading
          </Text>
          <Row>
            {variants.map((variant) => (
              <Button key={variant} variant={variant} loading loadingLabel="Placing your bid">
                Place bid
              </Button>
            ))}
          </Row>
          <Text as="span" size="small" tone="muted">
            Focus
          </Text>
          <Row>
            <Button className="outline-2 outline-offset-2 outline-green">Focused</Button>
            <Button variant="secondary" className="outline-2 outline-offset-2 outline-green">
              Focused
            </Button>
            <Panel tone="inverse" padding="sm">
              <Button variant="secondary" className="outline-2 outline-offset-2 outline-on-inverse">
                On a dark surface
              </Button>
            </Panel>
          </Row>
        </div>
      </Specimen>

      <Specimen title="Full width" note="For the main action in a narrow column or a sheet.">
        <div className="max-w-sm">
          <Button size="lg" fullWidth>
            Confirm bid
          </Button>
        </div>
      </Specimen>

      <Specimen
        title="Icon buttons"
        note="The label is required and becomes the accessible name and the tooltip."
      >
        <Row>
          <IconButton label="Add to watchlist">
            <Icon icon={Heart} />
          </IconButton>
          <IconButton label="Share" variant="secondary">
            <Icon icon={Share2} />
          </IconButton>
          <IconButton label="Close" size="sm">
            <Icon icon={X} />
          </IconButton>
          <IconButton label="Add to watchlist" disabled>
            <Icon icon={Heart} />
          </IconButton>
          <Panel tone="inverse" padding="sm">
            <IconButton label="Close" variant="inverse">
              <Icon icon={X} />
            </IconButton>
          </Panel>
        </Row>
      </Specimen>

      <Specimen title="Links">
        <div className="flex flex-col items-start gap-4">
          <Text>
            Fees are set out in the <TextLink href="#actions">fee schedule</TextLink>, and the
            excise authority publishes its own{' '}
            <TextLink href="https://example.org" external>
              transfer charges
            </TextLink>
            .
          </Text>
          <TextLink href="#actions" variant="quiet">
            Quiet link, for navigation and link lists
          </TextLink>
          <Row>
            <LinkButton href="#actions">Link as primary button</LinkButton>
            <LinkButton href="#actions" variant="secondary">
              Link as secondary button
            </LinkButton>
            <LinkButton
              href="#actions"
              variant="quiet"
              iconEnd={<Icon icon={ArrowRight} size="sm" />}
            >
              View all results
            </LinkButton>
          </Row>
        </div>
      </Specimen>
    </Chapter>
  );
}
