// Scenes a detail view can zoom into. Most are the very drawings used for the
// wider plates, re-rendered at a larger scale around one anchor point, so a
// close-up always agrees with its context plate.

import { groundShadow } from '../../lib/plate.js';
import { createView, Sketch } from '../../lib/sketch.js';
import { drawSide } from '../../vehicle/bodies/index.js';
import { drawFront, drawRear } from '../../vehicle/ends/index.js';
import { drawDashboard } from '../dashboard.js';
import { drawFrontSeats } from '../frontSeats.js';
import { drawRearSeats } from '../rearSeats.js';

const side = (options = {}) => ({
  exterior: true,
  mirror: options.mirror ?? false,
  span: (c) => c.spec.L,
  extent: (c) => [0, c.spec.L],
  draw: (sk, c) => drawSide(sk, c.spec, c.paint, { roofUp: options.roofUp }),
});

const end = (draw) => ({
  exterior: true,
  extent: (c) => [-c.spec.W / 2 - 40, c.spec.W / 2 + 40],
  draw: (sk, c) => draw(sk, c.spec, c.paint),
});

export const SCENES = {
  left: side(),
  right: side({ mirror: true }),
  left_roof_up: side({ roofUp: true }),
  front: end(drawFront),
  rear: end(drawRear),
  dashboard: { draw: (sk, c) => drawDashboard(sk, c) },
  front_seats: { draw: (sk, c) => drawFrontSeats(sk, c) },
  rear_seats: { draw: (sk, c) => drawRearSeats(sk, c) },
};

/**
 * Renders `scene` so that `anchor` lands on (cx, cy) at `scale` pixels per
 * model unit. Returns the markup and the view, for placing overlays.
 */
export function zoomScene({ scene, anchor, scale, cx, cy, context }) {
  const definition = SCENES[scene];
  if (!definition) throw new Error(`Unknown detail scene "${scene}"`);
  const span = definition.span?.(context) ?? 0;
  const mirror = definition.mirror ?? false;

  // The first pass only measures: anchors do not depend on the view.
  const anchors = definition.draw(
    new Sketch(createView({ scale: 1, originX: 0, originY: 0, mirror, span }), 'probe'),
    context,
  );
  const target = anchors[anchor];
  if (!target) throw new Error(`Scene "${scene}" has no anchor "${anchor}"`);

  const view = createView({
    scale,
    originX: cx - (mirror ? span - target.x : target.x) * scale,
    originY: cy + target.y * scale,
    mirror,
    span,
  });
  const sk = new Sketch(view, 'zoom');
  definition.draw(sk, context);
  let shadow = '';
  if (definition.exterior) {
    const [from, to] = definition.extent(context).map((x) => view.x(x));
    shadow = groundShadow(Math.min(from, to), Math.max(from, to), view.y(0), { depth: 22 });
  }
  return { svg: shadow + sk.toString(), view };
}
