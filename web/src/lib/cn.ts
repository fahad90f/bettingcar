import { clsx, type ClassValue } from 'clsx';
import { extendTailwindMerge } from 'tailwind-merge';

/*
 * tailwind-merge has to know the names of our type scale and named spacing, or it
 * would treat `text-body` as a colour and drop it next to `text-ink`.
 */
const merge = extendTailwindMerge({
  extend: {
    theme: {
      text: ['display', 'title-1', 'title-2', 'title-3', 'lead', 'body', 'small', 'micro'],
      spacing: ['margin', 'gutter', 'section', 'header'],
      container: ['page', 'content', 'reading', 'form'],
      radius: ['sm', 'md', 'lg'],
      shadow: ['overlay'],
      tracking: ['tight', 'normal', 'wide'],
      ease: ['in', 'out', 'in-out'],
    },
    classGroups: {
      z: [
        'z-sticky',
        'z-header',
        'z-overlay',
        'z-dialog',
        'z-popover',
        'z-toast',
        'z-tooltip',
        'z-skip-link',
      ],
      duration: ['duration-fast', 'duration-base', 'duration-slow'],
    },
  },
});

/**
 * Joins class names and resolves Tailwind conflicts so that the last one wins:
 * `cn('px-4', condition && 'px-6', className)`. Every primitive passes its
 * `className` prop through this, last.
 */
export function cn(...inputs: ClassValue[]): string {
  return merge(clsx(inputs));
}
