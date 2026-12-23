import { Container } from '@/components/ui/container';

/**
 * Shown on every page of a demo environment, so that no screen of sample data can be
 * mistaken for a real sale. The root layout keeps it in view while the page scrolls.
 */
export function DemoBanner() {
  return (
    <aside
      aria-label="Demo environment notice"
      data-chrome
      data-surface="inverse"
      className="bg-inverse text-on-inverse"
    >
      <Container className="py-1.5 text-micro sm:text-small">
        <p>
          <strong className="font-semibold">Demo environment.</strong>{' '}
          <span className="text-on-inverse-muted">
            Sample vehicles, illustrative images, no real sales or payments.
          </span>
        </p>
      </Container>
    </aside>
  );
}
