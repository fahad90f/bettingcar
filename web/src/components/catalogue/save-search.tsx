'use client';

import { BellPlus } from 'lucide-react';
import { useState } from 'react';
import { FormProblem } from '@/components/auth/form-problem';
import { useSubmission } from '@/components/auth/use-submission';
import { Button } from '@/components/ui/button';
import { Checkbox } from '@/components/ui/choice';
import {
  Dialog,
  DialogBody,
  DialogClose,
  DialogContent,
  DialogFooter,
  DialogTrigger,
} from '@/components/ui/dialog';
import { Field } from '@/components/ui/field';
import { Form } from '@/components/ui/form';
import { Icon } from '@/components/ui/icon';
import { Input } from '@/components/ui/input';
import { LinkButton } from '@/components/ui/link';
import { toast } from '@/components/ui/toast';
import { api, unwrap } from '@/lib/api/client';
import { signInPath } from '@/lib/routes';
import { useCatalogue } from './catalogue-navigation';
import {
  activeFilters,
  apiQuery,
  catalogueHref,
  type CatalogueView,
} from './catalogue-query.logic';

/** Keeps the filters on screen under a name and asks to be told about new matches. */
export function SaveSearch({
  view,
  pathname,
  signedIn,
}: {
  view: CatalogueView;
  pathname: string;
  signedIn: boolean;
}) {
  const { query } = useCatalogue();
  const form = useSubmission();
  const [open, setOpen] = useState(false);
  const [email, setEmail] = useState(true);
  const filters = activeFilters(query);
  if (filters.length === 0 || view === 'results') return null;

  if (!signedIn) {
    return (
      <LinkButton
        href={signInPath(catalogueHref(pathname, query))}
        variant="quiet"
        size="sm"
        iconStart={<Icon icon={BellPlus} size="sm" />}
      >
        Sign in to save this search
      </LinkButton>
    );
  }

  async function save(data: FormData) {
    const name = String(data.get('name') ?? '').trim();
    if (!name) {
      form.reject({ name: 'Give the search a name.' });
      return;
    }
    const { sort: _sort, ...rest } = apiQuery(query);
    const result = await form.run(() =>
      unwrap(
        api.POST('/v1/me/saved-searches', {
          body: { name, filters: { view, ...rest }, notify_in_app: true, notify_email: email },
        }),
      ),
    );
    if (result) {
      setOpen(false);
      toast({ tone: 'success', title: 'Search saved', description: 'Find it in your account.' });
    }
  }

  return (
    <Dialog open={open} onOpenChange={setOpen}>
      <DialogTrigger asChild>
        <Button variant="quiet" size="sm" iconStart={<Icon icon={BellPlus} size="sm" />}>
          Save this search
        </Button>
      </DialogTrigger>
      <DialogContent
        title="Save this search"
        description="We tell you when a new auction matches it."
        size="sm"
      >
        <Form onSubmit={save}>
          <DialogBody className="flex flex-col gap-5">
            <FormProblem message={form.message} />
            <Field label="Name" error={form.fields.name}>
              <Input
                name="name"
                maxLength={80}
                defaultValue={filters
                  .map((filter) => filter.label)
                  .join(', ')
                  .slice(0, 80)}
              />
            </Field>
            <Checkbox checked={email} onCheckedChange={(on) => setEmail(on === true)}>
              Also send me an email
            </Checkbox>
          </DialogBody>
          <DialogFooter>
            <DialogClose asChild>
              <Button variant="secondary">Cancel</Button>
            </DialogClose>
            <Button type="submit" loading={form.busy} loadingLabel="Saving">
              Save search
            </Button>
          </DialogFooter>
        </Form>
      </DialogContent>
    </Dialog>
  );
}
