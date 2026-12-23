import { fireEvent, render, screen } from '@testing-library/react';
import { describe, expect, it } from 'vitest';
import { VehicleImage } from './vehicle-image';
import { pickSource, safePlaceholderColor, type VehicleImageData } from './vehicle-image.logic';

const sources = [
  { url: 'https://media.example/lot-640.webp', width: 640, height: 427 },
  { url: 'https://media.example/lot-1280.webp', width: 1280, height: 853 },
  { url: 'https://media.example/lot-1920.webp', width: 1920, height: 1280 },
];

const image: VehicleImageData = {
  alt: '2022 Honda Civic RS, front three-quarter view',
  placeholder_color: '#5B6064',
  is_illustrative: false,
  credit: null,
  sources,
};

describe('pickSource', () => {
  it('picks the narrowest rendition that is wide enough', () => {
    expect(pickSource(sources, 320)?.width).toBe(640);
    expect(pickSource(sources, 640)?.width).toBe(640);
    expect(pickSource(sources, 641)?.width).toBe(1280);
    expect(pickSource(sources, 1920)?.width).toBe(1920);
  });

  it('falls back to the widest when none is wide enough', () => {
    expect(pickSource(sources, 3840)?.width).toBe(1920);
  });

  it('does not depend on the order of the renditions', () => {
    expect(pickSource([...sources].reverse(), 700)?.width).toBe(1280);
  });

  it('returns nothing when there are no renditions', () => {
    expect(pickSource([], 640)).toBeUndefined();
  });
});

describe('safePlaceholderColor', () => {
  it('accepts a six-digit hex colour only', () => {
    expect(safePlaceholderColor('#5B6064')).toBe('#5B6064');
    expect(safePlaceholderColor('red')).toBeUndefined();
    expect(safePlaceholderColor('#fff')).toBeUndefined();
    expect(safePlaceholderColor('#5B6064; background: url(//evil.example)')).toBeUndefined();
    expect(safePlaceholderColor(null)).toBeUndefined();
  });
});

describe('VehicleImage', () => {
  it('renders the photograph with its text alternative and placeholder colour', () => {
    const { container } = render(<VehicleImage image={image} />);
    const img = screen.getByRole('img', { name: '2022 Honda Civic RS, front three-quarter view' });

    expect(img.getAttribute('srcset')).toContain('https://media.example/lot-640.webp 640w');
    expect(img.getAttribute('srcset')).toContain('https://media.example/lot-1920.webp 1920w');
    expect(img).toHaveAttribute('loading', 'lazy');
    expect(container.firstElementChild).toHaveStyle({ backgroundColor: '#5B6064' });
    expect(screen.queryByText('Photograph not available')).toBeNull();
  });

  it('shows the fallback when there is no image', () => {
    render(<VehicleImage image={null} />);
    expect(screen.getByRole('img', { name: 'Photograph not available' })).toBeInTheDocument();
    expect(screen.getByText('Photograph not available')).toBeInTheDocument();
  });

  it('shows the fallback when the image has no renditions', () => {
    render(<VehicleImage image={{ ...image, sources: [] }} />);
    expect(screen.getByRole('img', { name: 'Photograph not available' })).toBeInTheDocument();
  });

  it('shows the fallback when the file fails to load', () => {
    render(<VehicleImage image={image} />);
    fireEvent.error(screen.getByRole('img'));

    expect(screen.getByRole('img', { name: 'Photograph not available' })).toBeInTheDocument();
    expect(screen.queryByRole('img', { name: image.alt })).toBeNull();
  });

  it('tries again when a different image is supplied after a failure', () => {
    const { rerender } = render(<VehicleImage image={image} />);
    fireEvent.error(screen.getByRole('img'));

    const other = {
      ...image,
      alt: 'Rear view',
      sources: [{ url: 'https://media.example/rear-640.webp', width: 640, height: 427 }],
    };
    rerender(<VehicleImage image={other} />);
    expect(screen.getByRole('img', { name: 'Rear view' })).toBeInTheDocument();
  });

  it('labels illustrative demo imagery', () => {
    render(<VehicleImage image={{ ...image, is_illustrative: true }} />);
    expect(screen.getByText('Illustrative')).toBeInTheDocument();
    expect(screen.getByText('demo image')).toBeInTheDocument();
    // The one-word form for thumbnails is for the eye only; the full phrase is read out.
    expect(screen.getByText('Demo')).toHaveAttribute('aria-hidden', 'true');
  });

  it('does not label real photographs as illustrative', () => {
    render(<VehicleImage image={image} />);
    expect(screen.queryByText('Illustrative')).toBeNull();
  });

  it('prints the credit when asked and the image has one', () => {
    const credited = {
      ...image,
      credit: { author: 'A. Photographer', license: 'CC BY-SA 4.0', source_url: null },
    };
    render(<VehicleImage image={credited} showCredit />);
    expect(screen.getByText('Photograph: A. Photographer, CC BY-SA 4.0')).toBeInTheDocument();
  });

  it('loads the main image eagerly when it has priority', () => {
    render(<VehicleImage image={image} priority />);
    const img = screen.getByRole('img');
    expect(img).toHaveAttribute('loading', 'eager');
    expect(img).toHaveAttribute('fetchpriority', 'high');
  });

  it('ignores a placeholder colour that is not a plain hex value', () => {
    const { container } = render(
      <VehicleImage image={{ ...image, placeholder_color: 'url(javascript:alert(1))' }} />,
    );
    expect(container.firstElementChild?.getAttribute('style') ?? '').not.toContain('url');
  });
});
