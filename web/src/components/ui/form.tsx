'use client';

import type { ComponentPropsWithoutRef, FormEvent } from 'react';

export interface FormProps extends Omit<
  ComponentPropsWithoutRef<'form'>,
  'onSubmit' | 'method' | 'action'
> {
  /** Receives the form's values on submit. Validate them, then call the API. */
  onSubmit: (data: FormData, event: FormEvent<HTMLFormElement>) => void | Promise<void>;
}

/**
 * A form handled in the browser. Use it for every form instead of a bare `<form>`.
 *
 * It submits with POST: if someone presses the button before the page has become
 * interactive, the browser's own submission reloads the page instead of writing the
 * field values (an email address, a password) into the URL. Native validation
 * bubbles are off; errors are shown with `<Field error>` and `<FormErrorSummary>`.
 */
export function Form({ onSubmit, children, ...props }: FormProps) {
  return (
    <form
      method="post"
      noValidate
      onSubmit={(event) => {
        event.preventDefault();
        void onSubmit(new FormData(event.currentTarget), event);
      }}
      {...props}
    >
      {children}
    </form>
  );
}
