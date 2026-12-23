import { act, fireEvent, render, screen, within } from '@testing-library/react';
import userEvent from '@testing-library/user-event';
import { beforeEach, describe, expect, it } from 'vitest';
import { lot024 } from '@/test/fixtures/lot-024';
import { ConditionIndex } from './condition-index';
import type { ConditionFinding } from './condition-index.logic';
import { ILLUSTRATIVE_NOTE } from './media-notes';

const { findings } = lot024.condition;
const finding = (seq: number) => findings.find((entry) => entry.seq === seq)!;

beforeEach(() => {
  window.history.replaceState(null, '', '/lots/024-2022-honda-civic-rs');
});

function renderIndex(list: readonly ConditionFinding[] = findings) {
  const user = userEvent.setup();
  const view = render(<ConditionIndex findings={list} />);
  return { user, ...view };
}

const list = () => screen.getByRole('list', { name: 'Findings' });
const entry = (name: RegExp) => within(list()).getByRole('link', { name });
const viewer = () => screen.getByRole('group', { name: /^(Close-up of finding|Wider view)/ });
const picture = () => within(viewer()).getByRole('img');
const markers = () =>
  within(viewer())
    .queryAllByRole('link')
    .map((link) => link.textContent);
const marker = (number: string) =>
  within(viewer()).getByRole('link', { name: new RegExp(`^Finding ${number} `) });
const back = () => screen.getByRole('button', { name: 'Back to wider view' });
const nextFinding = () => screen.getByRole('button', { name: 'Next finding' });
const previousFinding = () => screen.getByRole('button', { name: 'Previous finding' });

describe('ConditionIndex', () => {
  it('lists every finding by number, area and finding, with its severity and source in words', () => {
    renderIndex();

    const entries = within(list()).getAllByRole('link');
    expect(entries).toHaveLength(7);
    // What is printed is what is read out: the brief's own form, then severity and source.
    expect(entries[2]).toHaveAccessibleName(
      '03 · Left rear door · Paint scratch Minor Independent inspection',
    );
    expect(entries[0]).toHaveAccessibleName(
      '01 · Front bumper, lower lip · Stone chips Minor Seller statement',
    );
    expect(entries[6]).toHaveAccessibleName(
      '07 · Boot · Tool kit incomplete For information Seller statement No photograph provided',
    );
    expect(entries[2]).not.toHaveAttribute('aria-label');
    expect(entries[4]).toHaveTextContent('For information');
    expect(entries[5]).toHaveTextContent('Moderate');
    expect(entries.map((link) => link.getAttribute('href'))).toEqual([
      '#finding-01',
      '#finding-02',
      '#finding-03',
      '#finding-04',
      '#finding-05',
      '#finding-06',
      '#finding-07',
    ]);
  });

  it('gives seller statements and inspection findings different source labels', () => {
    renderIndex();

    const source = (name: RegExp) => entry(name).querySelector('[data-source]');
    expect(source(/^01 /)).toHaveAttribute('data-source', 'seller_statement');
    expect(source(/^01 /)).toHaveTextContent('Seller statement');
    expect(source(/^03 /)).toHaveAttribute('data-source', 'independent_inspection');
    expect(source(/^03 /)).toHaveTextContent('Independent inspection');
    expect(source(/^01 /)?.className).not.toBe(source(/^03 /)?.className);
    // Each label is explained once, under the index.
    expect(screen.getByText(/Nobody has checked it/)).toBeInTheDocument();
    expect(screen.getByText(/Seen by a third-party inspector/)).toBeInTheDocument();
  });

  it('opens on a wider photograph with a numbered marker where each of its findings is', () => {
    renderIndex();

    expect(viewer()).toHaveAccessibleName('Wider view');
    expect(picture()).toHaveAttribute('alt', finding(1).context?.alt);
    expect(markers()).toEqual(['01', '02']);
    expect(marker('01')).toHaveStyle({ left: '57.08%', top: '64.31%' });
    expect(marker('02')).toHaveStyle({ left: '62.29%', top: '30.64%' });
    expect(marker('01')).toHaveAccessibleName(
      'Finding 01 · Front bumper, lower lip · Stone chips. Show the close-up.',
    );
    expect(screen.queryByRole('button', { name: 'Back to wider view' })).toBeNull();
    expect(window.location.hash).toBe('');
  });

  it('shows the exact close-up of a finding chosen from the list', async () => {
    const { user } = renderIndex();

    await user.click(entry(/03 · Left rear door · Paint scratch/));

    expect(viewer()).toHaveAccessibleName(
      'Close-up of finding 03 · Left rear door · Paint scratch',
    );
    expect(picture()).toHaveAttribute('alt', finding(3).closeup?.alt);
    expect(picture().getAttribute('srcset')).toContain('17-fault-03-left-rear-door.jpg');
    expect(markers()).toEqual([]);
    expect(within(viewer()).getByRole('heading', { level: 3 })).toHaveTextContent(
      'Left rear door · Paint scratch',
    );
    expect(
      within(viewer()).getByText('About 12 cm, through the clear coat, not to metal.'),
    ).toBeInTheDocument();
    expect(within(viewer()).getByText('3 of 7')).toBeInTheDocument();
    expect(entry(/^03 /)).toHaveAttribute('aria-current', 'true');
    expect(entry(/^04 /)).not.toHaveAttribute('aria-current');
    expect(window.location.hash).toBe('#finding-03');
    // Like the target of any in-page link, the viewer takes focus.
    expect(viewer()).toHaveFocus();
  });

  it('shows the close-up of a finding chosen by its marker, with the keyboard', async () => {
    const { user } = renderIndex();

    marker('02').focus();
    await user.keyboard('{Enter}');

    expect(viewer()).toHaveAccessibleName(/^Close-up of finding 02 · Windscreen/);
    expect(picture()).toHaveAttribute('alt', finding(2).closeup?.alt);
    expect(window.location.hash).toBe('#finding-02');
    expect(viewer()).toHaveFocus();
  });

  it('shows the close-up of a finding chosen by its marker, with the pointer', async () => {
    const { user } = renderIndex();

    await user.click(marker('01'));

    expect(picture()).toHaveAttribute('alt', finding(1).closeup?.alt);
    expect(window.location.hash).toBe('#finding-01');
  });

  it('goes back to the wider photograph of that finding, with its marker picked out', async () => {
    const { user } = renderIndex();
    await user.click(entry(/^03 /));

    await user.click(back());

    expect(viewer()).toHaveAccessibleName('Wider view, finding 03 picked out');
    // The left side, where finding 03 is: not the front view the index opened on.
    expect(picture()).toHaveAttribute('alt', finding(3).context?.alt);
    expect(markers()).toEqual(['03']);
    expect(marker('03')).toHaveAttribute('aria-current', 'true');
    expect(marker('03')).toHaveStyle({ left: '60.01%', top: '51.01%' });
    expect(marker('03')).toHaveFocus();
    expect(entry(/^03 /)).toHaveAttribute('aria-current', 'true');
    expect(screen.queryByRole('button', { name: 'Back to wider view' })).toBeNull();
    expect(window.location.hash).toBe('');
    expect(window.location.pathname).toBe('/lots/024-2022-honda-civic-rs');
  });

  it('does not add history entries, so the back button still leaves the page', async () => {
    const { user } = renderIndex();
    const before = window.history.length;

    await user.click(entry(/^03 /));
    await user.click(nextFinding());
    await user.click(back());

    expect(window.history.length).toBe(before);
  });

  describe('the fragment', () => {
    it('selects the finding it names when the page loads', () => {
      window.history.replaceState(null, '', '/lots/024-2022-honda-civic-rs#finding-06');
      renderIndex();

      expect(viewer()).toHaveAccessibleName(/^Close-up of finding 06 · Rear bumper, right corner/);
      expect(picture()).toHaveAttribute('alt', finding(6).closeup?.alt);
      expect(entry(/^06 /)).toHaveAttribute('aria-current', 'true');
    });

    it('survives a reload', async () => {
      const first = renderIndex();
      await first.user.click(entry(/^05 /));
      expect(window.location.hash).toBe('#finding-05');
      first.unmount();

      renderIndex();

      expect(viewer()).toHaveAccessibleName(/^Close-up of finding 05 /);
      expect(picture()).toHaveAttribute('alt', finding(5).closeup?.alt);
    });

    it('follows a change made in the address bar or by a link', () => {
      renderIndex();

      act(() => {
        window.location.hash = '#finding-04';
        window.dispatchEvent(new HashChangeEvent('hashchange'));
      });
      expect(viewer()).toHaveAccessibleName(/^Close-up of finding 04 /);

      act(() => {
        window.location.hash = '#specification';
        window.dispatchEvent(new HashChangeEvent('hashchange'));
      });
      // Another part of the page was linked to: the index returns to the wider view
      // and keeps the finding that was open picked out.
      expect(viewer()).toHaveAccessibleName('Wider view, finding 04 picked out');
      expect(marker('04')).toHaveAttribute('aria-current', 'true');
    });

    it('has an anchor for every finding, so the browser can scroll to it before any script runs', () => {
      const { container } = renderIndex();

      for (const { seq } of findings) {
        const anchor = container.querySelector(`#finding-${String(seq).padStart(2, '0')}`);
        expect(anchor, `anchor for finding ${seq}`).not.toBeNull();
        expect(viewer()).toContainElement(anchor as HTMLElement);
      }
    });

    it.each(['#finding-99', '#finding-0', '#finding-x', '#questions'])(
      'shows the wider view for %s',
      (hash) => {
        window.history.replaceState(null, '', `/lots/024-2022-honda-civic-rs${hash}`);
        renderIndex();

        expect(viewer()).toHaveAccessibleName('Wider view');
        expect(markers()).toEqual(['01', '02']);
      },
    );

    it('leaves a modified click to the browser, so a finding opens in a new tab', () => {
      renderIndex();

      // fireEvent returns true when nothing prevented the default action.
      expect(fireEvent.click(entry(/^03 /), { ctrlKey: true })).toBe(true);
      expect(fireEvent.click(entry(/^03 /), { metaKey: true })).toBe(true);
      expect(window.location.hash).toBe('');
      expect(viewer()).toHaveAccessibleName('Wider view');
    });
  });

  describe('missing evidence', () => {
    it('is labelled in the list', () => {
      renderIndex();

      expect(entry(/^07 /)).toHaveTextContent('No photograph provided');
      for (const number of ['01', '02', '03', '04', '05', '06']) {
        expect(entry(new RegExp(`^${number} `))).not.toHaveTextContent('No photograph provided');
      }
    });

    it('is labelled where the close-up would be, and no other picture takes its place', async () => {
      const { user } = renderIndex();

      await user.click(entry(/^07 /));

      expect(viewer()).toHaveAccessibleName('Close-up of finding 07 · Boot · Tool kit incomplete');
      expect(within(viewer()).queryByRole('img')).toBeNull();
      expect(viewer().querySelector('img')).toBeNull();
      const labels = within(viewer()).getAllByText('No photograph provided');
      expect(labels.length).toBeGreaterThanOrEqual(2);
      expect(
        within(viewer()).getByText(/The seller recorded this finding without a photograph/),
      ).toBeInTheDocument();
      expect(
        within(viewer()).getByText(/No other picture is shown in its place/),
      ).toBeInTheDocument();
      expect(
        within(viewer()).getByText('No further description was recorded.'),
      ).toBeInTheDocument();
      expect(window.location.hash).toBe('#finding-07');
    });

    it('still shows where the finding is on the wider photograph', async () => {
      const { user } = renderIndex();
      await user.click(entry(/^07 /));

      await user.click(back());

      expect(picture()).toHaveAttribute('alt', finding(7).context?.alt);
      expect(marker('07')).toHaveAttribute('aria-current', 'true');
      expect(marker('07')).toHaveAccessibleName(
        'Finding 07 · Boot · Tool kit incomplete. No photograph provided.',
      );
    });

    it('names the inspector when the finding is the inspector’s', async () => {
      const unphotographed: ConditionFinding = {
        ...finding(3),
        evidence_status: 'not_provided',
        closeup: null,
      };
      const { user } = renderIndex([unphotographed]);

      await user.click(entry(/^03 /));

      expect(
        within(viewer()).getByText(/The inspector recorded this finding without a photograph/),
      ).toBeInTheDocument();
    });
  });

  describe('a finding without a marker', () => {
    const adrift: ConditionFinding = {
      seq: 8,
      area: 'Second key',
      finding: 'Remote does not respond',
      severity: 'info',
      description: null,
      source: 'seller_statement',
      evidence_status: 'not_provided',
      closeup: null,
      context: null,
      marker: null,
    };

    it('is still in the list', () => {
      renderIndex([...findings, adrift]);

      expect(within(list()).getAllByRole('link')).toHaveLength(8);
      expect(entry(/^08 · Second key · Remote does not respond/)).toHaveTextContent(
        'No photograph provided',
      );
    });

    it('can be opened, and says on the wider view that it is not marked there', async () => {
      const { user } = renderIndex([...findings, adrift]);

      await user.click(entry(/^08 /));
      expect(within(viewer()).queryByRole('img')).toBeNull();
      await user.click(back());

      expect(viewer()).toHaveAccessibleName('Wider view, finding 08 picked out');
      // No picture is invented for it: the index shows the view it opens on.
      expect(markers()).toEqual(['01', '02']);
      expect(
        within(viewer()).getByText('This finding is not marked on a photograph.'),
      ).toBeInTheDocument();
      expect(viewer()).toHaveFocus();
    });

    it('keeps its wider photograph when only the marker is missing', async () => {
      const unmarked: ConditionFinding = { ...finding(3), marker: null };
      const { user } = renderIndex([unmarked]);

      await user.click(entry(/^03 /));
      await user.click(back());

      expect(picture()).toHaveAttribute('alt', finding(3).context?.alt);
      expect(markers()).toEqual([]);
      expect(
        within(viewer()).getByText('This finding is not marked on a photograph.'),
      ).toBeInTheDocument();
    });
  });

  describe('previous and next', () => {
    it('step through the close-ups and go round at both ends', async () => {
      const { user } = renderIndex();
      await user.click(entry(/^06 /));

      await user.click(nextFinding());
      expect(window.location.hash).toBe('#finding-07');
      expect(within(viewer()).getByText('7 of 7')).toBeInTheDocument();

      await user.click(nextFinding());
      expect(window.location.hash).toBe('#finding-01');
      expect(picture()).toHaveAttribute('alt', finding(1).closeup?.alt);
      expect(within(viewer()).getByText('1 of 7')).toBeInTheDocument();

      await user.click(previousFinding());
      expect(window.location.hash).toBe('#finding-07');
      expect(viewer()).toHaveAccessibleName(/^Close-up of finding 07 /);

      await user.click(previousFinding());
      expect(window.location.hash).toBe('#finding-06');
    });

    it('start from the first, or the last, when nothing is selected', async () => {
      const { user } = renderIndex();

      await user.click(nextFinding());
      expect(viewer()).toHaveAccessibleName('Wider view, finding 01 picked out');
      expect(marker('01')).toHaveAttribute('aria-current', 'true');

      await user.click(previousFinding());
      expect(viewer()).toHaveAccessibleName('Wider view, finding 07 picked out');
      expect(picture()).toHaveAttribute('alt', finding(7).context?.alt);
    });

    it('walk the markers on the wider views without opening a close-up', async () => {
      const { user } = renderIndex();
      await user.click(entry(/^02 /));
      await user.click(back());

      await user.click(nextFinding());

      expect(viewer()).toHaveAccessibleName('Wider view, finding 03 picked out');
      expect(picture()).toHaveAttribute('alt', finding(3).context?.alt);
      expect(marker('03')).toHaveAttribute('aria-current', 'true');
      expect(window.location.hash).toBe('');
      // The button keeps focus, so the next press continues from here.
      expect(nextFinding()).toHaveFocus();
    });

    it('keep the button focused while stepping through close-ups', async () => {
      const { user } = renderIndex();
      await user.click(entry(/^01 /));

      nextFinding().focus();
      await user.keyboard('{Enter}{Enter}');

      expect(window.location.hash).toBe('#finding-03');
      expect(nextFinding()).toHaveFocus();
    });
  });

  describe('images', () => {
    it('state their dimensions, have a text alternative and are labelled as demo images', async () => {
      const { user } = renderIndex();

      const check = () => {
        const image = picture();
        expect(image.getAttribute('alt')).toBeTruthy();
        expect(image).toHaveAttribute('width', '1600');
        expect(image).toHaveAttribute('height', '1200');
        expect(image).toHaveAttribute('sizes');
        // On the picture itself, and in words under it.
        expect(image.parentElement).toHaveTextContent(/Illustrative demo image/);
        expect(within(viewer()).getByText(ILLUSTRATIVE_NOTE)).toBeInTheDocument();
      };

      check();
      await user.click(entry(/^03 /));
      check();
      expect(
        within(viewer()).getByText(/^Close-up: Left rear door: paint scratch/),
      ).toBeInTheDocument();
    });

    it('keep one frame for every picture, so nothing below it moves', async () => {
      const { user } = renderIndex();
      const frame = () => viewer().querySelector('.aspect-4\\/3');

      expect(frame()).not.toBeNull();
      await user.click(entry(/^03 /));
      expect(frame()).not.toBeNull();
      await user.click(entry(/^07 /));
      expect(frame()).not.toBeNull();
    });
  });

  it('says plainly when there are no findings', () => {
    renderIndex([]);

    expect(screen.getByText(/No findings have been recorded for this lot/)).toBeInTheDocument();
    expect(
      screen.getByText(/not that the car was examined and found to be without faults/),
    ).toBeInTheDocument();
    expect(screen.queryByRole('list')).toBeNull();
  });

  it('says so when no finding is located on a photograph', () => {
    renderIndex(
      findings.map((entry) => ({
        ...entry,
        evidence_status: 'not_provided' as const,
        closeup: null,
        context: null,
        marker: null,
      })),
    );

    expect(within(viewer()).getByText('No wider view')).toBeInTheDocument();
    expect(viewer().querySelector('img')).toBeNull();
    expect(screen.getByText(/None has a photograph\./)).toBeInTheDocument();
    expect(
      screen.getByText('Choose a number in the list to read what was recorded.'),
    ).toBeInTheDocument();
  });
});
