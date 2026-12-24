'use client';

import { ChevronDown } from 'lucide-react';
import { Accordion as AccordionPrimitive } from 'radix-ui';
import type { ComponentPropsWithoutRef, ReactNode } from 'react';
import { cn } from '@/lib/cn';
import { Icon } from './icon';

export function Accordion({
  className,
  ...props
}: ComponentPropsWithoutRef<typeof AccordionPrimitive.Root>) {
  return (
    <AccordionPrimitive.Root className={cn('border-t border-mineral', className)} {...props} />
  );
}

export interface AccordionItemProps extends Omit<
  ComponentPropsWithoutRef<typeof AccordionPrimitive.Item>,
  'title'
> {
  /** The always-visible question or section name. */
  title: ReactNode;
  /** Heading level of the title in the page outline. */
  headingLevel?: 2 | 3 | 4;
}

export function AccordionItem({
  title,
  headingLevel = 3,
  className,
  children,
  ...props
}: AccordionItemProps) {
  const Heading = `h${headingLevel}` as const;
  return (
    <AccordionPrimitive.Item className={cn('border-b border-mineral', className)} {...props}>
      <AccordionPrimitive.Header asChild>
        <Heading>
          <AccordionPrimitive.Trigger className="group flex w-full items-center justify-between gap-4 py-4 text-left text-body font-medium text-ink transition-colors duration-fast hover:text-green">
            {title}
            <Icon
              icon={ChevronDown}
              className="text-graphite transition-transform duration-base group-data-[state=open]:rotate-180"
            />
          </AccordionPrimitive.Trigger>
        </Heading>
      </AccordionPrimitive.Header>
      <AccordionPrimitive.Content className="overflow-hidden data-[state=closed]:animate-collapse-up data-[state=open]:animate-collapse-down">
        <div className="pr-10 pb-5 text-body text-graphite">{children}</div>
      </AccordionPrimitive.Content>
    </AccordionPrimitive.Item>
  );
}
