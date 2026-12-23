import { fireEvent, render, screen, within } from '@testing-library/react';
import userEvent from '@testing-library/user-event';
import { describe, expect, it } from 'vitest';
import type { Schema } from '@/lib/api/types';
import { lot024 } from '@/test/fixtures/lot-024';
import { LotGallery } from './lot-gallery';
import { ILLUSTRATIVE_NOTE } from './media-notes';

type LotMedia = Schema<'LotMedia'>;

const { media } = lot024;
const TITLE = '2022 Honda Civic RS';

function renderGallery(value: LotMedia = media) {
  const user = userEvent.setup();
  const view = render(<LotGallery media={value} title={TITLE} />);
  return { user, ...view };
}

const carousel = () => screen.getByRole('group', { name: `Photographs of ${TITLE}` });
/** The slide on show: the others are hidden from assistive technology and inert. */
const shownSlide = () => within(carousel()).getByRole('group');
const position = () => within(shownSlide()).getByRole('img').getAttribute('alt');
const next = () => screen.getByRole('button', { name: 'Next photograph' });
const previous = () => screen.getByRole('button', { name: 'Previous photograph' });
const tab = (name: RegExp) => screen.getByRole('tab', { name });
const thumbnails = () => screen.getByRole('listbox');
const selectedThumbnail = () => within(thumbnails()).getByRole('option', { selected: true });

/** Replaces one image of the fixture, keeping everything else. */
function withImage(
  groupIndex: number,
  imageIndex: number,
  change: Partial<Schema<'MediaImage'>>,
): LotMedia {
  return {
    ...media,
    groups: media.groups.map((group, g) =>
      g === groupIndex
        ? {
            ...group,
            images: group.images.map((image, i) =>
              i === imageIndex ? { ...image, ...change } : image,
            ),
          }
        : group,
    ),
  };
}

describe('LotGallery', () => {
  it('opens on the cover with its caption, its place in the whole set and its credit', () => {
    renderGallery();

    expect(shownSlide()).toHaveAccessibleName('1 of 20');
    expect(position()).toBe('Illustration: left side of a grey 2022 Honda Civic RS');
    expect(screen.getByText('Left side (illustration)')).toBeInTheDocument();
    expect(screen.getByText('1 of 20', { selector: 'p' })).toBeInTheDocument();
    expect(
      screen.getByText(/Illustration: Alder demo illustration\. Original illustration created/),
    ).toBeInTheDocument();
  });

  it('lists the groups that have photographs, each with its count', () => {
    renderGallery();

    const tabs = screen.getAllByRole('tab');
    expect(tabs.map((element) => element.textContent)).toEqual([
      'Exterior6, 6 photographs',
      'Interior5, 5 photographs',
      'Mechanical2, 2 photographs',
      'Documents1, 1 photograph',
      'Faults6, 6 photographs',
    ]);
    expect(tab(/Exterior/)).toHaveAttribute('aria-selected', 'true');
    expect(screen.getByRole('tablist')).toHaveAccessibleName('Groups of photographs');
  });

  it('leaves out a group without photographs', () => {
    const withoutDocuments: LotMedia = {
      ...media,
      groups: media.groups.map((group) =>
        group.category === 'documents' ? { ...group, images: [] } : group,
      ),
    };
    renderGallery(withoutDocuments);

    expect(screen.queryByRole('tab', { name: /Documents/ })).toBeNull();
    expect(screen.getAllByRole('tab')).toHaveLength(4);
    expect(screen.getByText('1 of 19', { selector: 'p' })).toBeInTheDocument();
  });

  it('steps through the whole set and follows it into the next group', async () => {
    const { user } = renderGallery();

    expect(previous()).toHaveAttribute('aria-disabled', 'true');
    for (let step = 0; step < 5; step += 1) await user.click(next());
    expect(shownSlide()).toHaveAccessibleName('6 of 20');
    expect(tab(/Exterior/)).toHaveAttribute('aria-selected', 'true');

    await user.click(next());
    expect(shownSlide()).toHaveAccessibleName('7 of 20');
    expect(tab(/Interior/)).toHaveAttribute('aria-selected', 'true');
    expect(thumbnails()).toHaveAccessibleName('Interior photographs');
    expect(selectedThumbnail()).toHaveAccessibleName(/^Photograph 7 of 20: Dashboard/);

    await user.click(previous());
    expect(shownSlide()).toHaveAccessibleName('6 of 20');
    expect(previous()).not.toHaveAttribute('aria-disabled');
  });

  it('stops at the last photograph and keeps the button focusable', async () => {
    const { user } = renderGallery();

    await user.click(tab(/Faults/));
    for (let step = 0; step < 5; step += 1) await user.click(next());
    expect(shownSlide()).toHaveAccessibleName('20 of 20');
    expect(next()).toHaveAttribute('aria-disabled', 'true');
    expect(next()).toBeEnabled();

    await user.click(next());
    expect(shownSlide()).toHaveAccessibleName('20 of 20');
  });

  it('jumps to the first photograph of a group when its tab is chosen', async () => {
    const { user } = renderGallery();

    await user.click(tab(/Faults/));

    expect(shownSlide()).toHaveAccessibleName('15 of 20');
    expect(position()).toMatch(/Area: front bumper, lower lip/);
    expect(thumbnails()).toHaveAccessibleName('Faults photographs');
    expect(within(thumbnails()).getAllByRole('option')).toHaveLength(6);
  });

  it('moves between groups with the arrow keys on the tabs', async () => {
    const { user } = renderGallery();

    tab(/Exterior/).focus();
    await user.keyboard('{ArrowRight}');

    expect(tab(/Interior/)).toHaveFocus();
    expect(shownSlide()).toHaveAccessibleName('7 of 20');
  });

  describe('thumbnails', () => {
    it('are one stop in the tab order, on the selected photograph', () => {
      renderGallery();

      const options = within(thumbnails()).getAllByRole('option');
      expect(options.map((option) => option.tabIndex)).toEqual([0, -1, -1, -1, -1, -1]);
      expect(options[0]).toHaveAttribute('aria-selected', 'true');
      expect(options[1]).toHaveAttribute('aria-selected', 'false');
      expect(thumbnails()).toHaveAttribute('aria-orientation', 'horizontal');
    });

    it('move and select with the arrow keys, Home and End', async () => {
      const { user } = renderGallery();
      selectedThumbnail().focus();

      await user.keyboard('{ArrowRight}');
      expect(selectedThumbnail()).toHaveAccessibleName(/^Photograph 2 of 20/);
      expect(selectedThumbnail()).toHaveFocus();
      expect(shownSlide()).toHaveAccessibleName('2 of 20');

      await user.keyboard('{End}');
      expect(selectedThumbnail()).toHaveAccessibleName(/^Photograph 6 of 20/);
      expect(selectedThumbnail()).toHaveFocus();

      // The row ends with its group: the arrow does not wander into the next one.
      await user.keyboard('{ArrowRight}');
      expect(selectedThumbnail()).toHaveAccessibleName(/^Photograph 6 of 20/);

      await user.keyboard('{Home}');
      expect(selectedThumbnail()).toHaveAccessibleName(/^Photograph 1 of 20/);
      await user.keyboard('{ArrowLeft}');
      expect(selectedThumbnail()).toHaveAccessibleName(/^Photograph 1 of 20/);
      expect(selectedThumbnail().tabIndex).toBe(0);
    });

    it('handle the keys they use and leave page scrolling to the others', () => {
      renderGallery();
      const first = selectedThumbnail();

      // fireEvent returns false when the handler prevented the default action.
      for (const key of ['ArrowRight', 'ArrowLeft', 'Home', 'End']) {
        expect(fireEvent.keyDown(first, { key }), key).toBe(false);
      }
      for (const key of ['ArrowDown', 'ArrowUp', 'PageDown', 'PageUp']) {
        expect(fireEvent.keyDown(first, { key }), key).toBe(true);
      }
    });

    it('select on click and say what they show', async () => {
      const { user } = renderGallery();

      await user.click(screen.getByRole('option', { name: /^Photograph 5 of 20: Front/ }));

      expect(shownSlide()).toHaveAccessibleName('5 of 20');
      expect(selectedThumbnail()).toHaveAccessibleName(
        'Photograph 5 of 20: Front (illustration). Illustrative demo image.',
      );
    });
  });

  it('steps with the arrow keys when the photograph itself has focus', async () => {
    const { user } = renderGallery();

    carousel().focus();
    await user.keyboard('{ArrowRight}{ArrowRight}');
    expect(shownSlide()).toHaveAccessibleName('3 of 20');
    await user.keyboard('{ArrowLeft}');
    expect(shownSlide()).toHaveAccessibleName('2 of 20');
    expect(carousel()).toHaveAccessibleDescription(/left and right arrow keys/);
  });

  describe('full screen', () => {
    it('opens in a dialog that holds focus and has a visible way out', async () => {
      const { user } = renderGallery();

      await user.click(screen.getByRole('button', { name: 'Full screen' }));

      const dialog = screen.getByRole('dialog', { name: `Photographs of ${TITLE}` });
      expect(dialog).toHaveFocus();
      expect(within(dialog).getByRole('button', { name: 'Close full screen' })).toBeVisible();
      expect(within(dialog).getByText('1 of 20')).toBeInTheDocument();
      expect(within(dialog).getByText('Exterior')).toBeInTheDocument();

      // Focus cannot leave the dialog.
      for (let press = 0; press < 8; press += 1) {
        await user.tab();
        expect(dialog).toContainElement(document.activeElement as HTMLElement);
      }
    });

    it('closes on Escape and returns focus to the button that opened it', async () => {
      const { user } = renderGallery();
      const opener = screen.getByRole('button', { name: 'Full screen' });

      await user.click(opener);
      expect(screen.getByRole('dialog')).toBeInTheDocument();
      await user.keyboard('{Escape}');

      expect(screen.queryByRole('dialog')).toBeNull();
      expect(opener).toHaveFocus();
    });

    it('closes with its close button and returns focus', async () => {
      const { user } = renderGallery();
      const opener = screen.getByRole('button', { name: 'Full screen' });

      opener.focus();
      await user.keyboard('{Enter}');
      await user.click(screen.getByRole('button', { name: 'Close full screen' }));

      expect(screen.queryByRole('dialog')).toBeNull();
      expect(opener).toHaveFocus();
    });

    it('opens from a click on the photograph and gives focus back to it', async () => {
      const { user } = renderGallery();

      await user.click(within(shownSlide()).getByRole('img'));
      expect(screen.getByRole('dialog')).toBeInTheDocument();
      await user.keyboard('{Escape}');

      expect(carousel()).toHaveFocus();
    });

    it('has the same previous, next and count, and keeps the gallery in step', async () => {
      const { user } = renderGallery();
      await user.click(screen.getByRole('button', { name: 'Full screen' }));
      const dialog = screen.getByRole('dialog');

      expect(within(dialog).getByRole('button', { name: 'Previous photograph' })).toHaveAttribute(
        'aria-disabled',
        'true',
      );
      await user.click(within(dialog).getByRole('button', { name: 'Next photograph' }));
      expect(within(dialog).getByText('2 of 20')).toBeInTheDocument();
      await user.keyboard('{ArrowRight}');
      expect(within(dialog).getByText('3 of 20')).toBeInTheDocument();
      expect(
        within(dialog).getByText('Rear and right side, two elevations (illustration)'),
      ).toBeInTheDocument();

      await user.keyboard('{Escape}');
      expect(shownSlide()).toHaveAccessibleName('3 of 20');
    });

    it('switches between fitted and actual size, where the arrow keys move the photograph', async () => {
      const { user } = renderGallery();
      await user.click(screen.getByRole('button', { name: 'Full screen' }));
      const dialog = screen.getByRole('dialog');
      const toggle = within(dialog).getByRole('button', { name: 'Actual size' });

      expect(toggle).toHaveAttribute('aria-pressed', 'false');
      expect(
        within(dialog).getByRole('group', { name: /fitted to the screen/ }),
      ).toBeInTheDocument();

      await user.click(toggle);
      expect(toggle).toHaveAttribute('aria-pressed', 'true');
      const viewport = within(dialog).getByRole('group', { name: /actual size/ });
      expect(viewport).toHaveAccessibleName(/Drag, scroll or use the arrow keys/);

      // At actual size the arrows pan; they no longer change the photograph.
      await user.keyboard('{ArrowRight}{ArrowDown}');
      expect(within(dialog).getByText('1 of 20')).toBeInTheDocument();
      expect(viewport.scrollLeft).toBeGreaterThan(0);
      expect(viewport.scrollTop).toBeGreaterThan(0);

      await user.click(toggle);
      expect(toggle).toHaveAttribute('aria-pressed', 'false');
    });

    it('returns to the fitted view when the photograph changes', async () => {
      const { user } = renderGallery();
      await user.click(screen.getByRole('button', { name: 'Full screen' }));
      const dialog = screen.getByRole('dialog');

      await user.click(within(dialog).getByRole('button', { name: 'Actual size' }));
      await user.click(within(dialog).getByRole('button', { name: 'Next photograph' }));

      expect(within(dialog).getByRole('button', { name: 'Actual size' })).toHaveAttribute(
        'aria-pressed',
        'false',
      );
    });

    it('says that a demo image is one, whatever part of it is in view', async () => {
      const { user } = renderGallery();
      await user.click(screen.getByRole('button', { name: 'Full screen' }));

      expect(within(screen.getByRole('dialog')).getByText(ILLUSTRATIVE_NOTE)).toBeInTheDocument();
    });
  });

  describe('images', () => {
    it('all state their dimensions and have a text alternative', () => {
      const { container } = renderGallery();

      const images = [...container.querySelectorAll('img')];
      // Twenty slides and the six thumbnails of the group on show.
      expect(images).toHaveLength(26);
      for (const image of images) {
        expect(image.getAttribute('alt'), image.outerHTML).toBeTruthy();
        expect(Number(image.getAttribute('width')), image.outerHTML).toBe(1600);
        expect(Number(image.getAttribute('height')), image.outerHTML).toBe(1200);
        // Responsive: a narrower rendition is offered beside the full plate.
        expect(image.getAttribute('srcset'), image.outerHTML).toMatch(/\?w=(480|960) \d+w, /);
        expect(image.getAttribute('sizes'), image.outerHTML).toBeTruthy();
      }
      // A thumbnail asks for the smallest rendition, never the full plate first.
      const thumbnail = within(thumbnails()).getAllByRole('img', { hidden: true })[0];
      expect(thumbnail).toHaveAttribute('sizes', '112px');
      expect(thumbnail?.getAttribute('srcset')).toMatch(/^\S+\?w=480 /);
    });

    it('load the cover first and the rest lazily', () => {
      const { container } = renderGallery();

      const [cover, ...rest] = [...container.querySelectorAll('img')];
      expect(cover).toHaveAttribute('loading', 'eager');
      expect(cover).toHaveAttribute('fetchpriority', 'high');
      for (const image of rest) expect(image).toHaveAttribute('loading', 'lazy');
    });

    it('label every demo image as illustrative', () => {
      const { container } = renderGallery();

      // On each large image, in the caption of the one on show, and once for the thumbnails.
      const slides = [...carousel().children];
      expect(slides).toHaveLength(20);
      for (const slide of slides) expect(slide).toHaveTextContent('Illustrative demo image');
      expect(screen.getByText(ILLUSTRATIVE_NOTE)).toBeInTheDocument();
      expect(container.querySelector('[data-illustrative-statement]')).toHaveTextContent(
        'All 20 images of this lot are illustrations, not photographs of the car.',
      );
    });

    it('label each demo thumbnail when only some of the images are illustrative', () => {
      const { container } = renderGallery(
        withImage(0, 0, { is_illustrative: false, credit: null }),
      );

      expect(container.querySelector('[data-illustrative-statement]')).toBeNull();
      const options = within(thumbnails()).getAllByRole('option');
      expect(options[0]).not.toHaveTextContent(/demo/i);
      for (const option of options.slice(1)) expect(option).toHaveTextContent(/demo image/i);
      // A seller's own photograph carries no demo label and no credit.
      expect(shownSlide()).not.toHaveTextContent(/Illustrative/);
      expect(screen.queryByText(ILLUSTRATIVE_NOTE)).toBeNull();
    });

    it('show a fallback tile for an image without a file, and keep the frame', () => {
      const { container } = renderGallery(withImage(0, 0, { sources: [] }));

      const tile = within(shownSlide()).getByRole('img', { name: 'Photograph not available' });
      expect(tile).toBeVisible();
      expect(within(shownSlide()).getByText('Photograph not available')).toBeInTheDocument();
      // The slide still has the frame every slide shares, so nothing below it moves.
      expect(shownSlide().firstElementChild).toHaveClass('aspect-4/3');
      expect(container.querySelectorAll('.aspect-4\\/3').length).toBeGreaterThanOrEqual(20);
      expect(screen.getByText('1 of 20', { selector: 'p' })).toBeInTheDocument();
    });

    it('show the fallback tile when a file fails to load', () => {
      renderGallery();

      fireEvent.error(within(shownSlide()).getByRole('img'));

      expect(
        within(shownSlide()).getByRole('img', { name: 'Photograph not available' }),
      ).toBeInTheDocument();
    });
  });

  it('says so when a lot has no photographs at all', () => {
    renderGallery({ cover: null, groups: [], total: 0 });

    expect(screen.getByRole('heading', { name: 'No photographs' })).toBeInTheDocument();
    expect(screen.getByText(/published without photographs/)).toBeInTheDocument();
    expect(screen.queryByRole('img')).toBeNull();
    expect(screen.queryByRole('tab')).toBeNull();
    expect(screen.queryByRole('button', { name: 'Full screen' })).toBeNull();
  });
});
