'use client';

import { SlidersHorizontal } from 'lucide-react';
import { useState } from 'react';
import { Button } from '@/components/ui/button';
import { Checkbox } from '@/components/ui/choice';
import {
  AlertDialog,
  AlertDialogAction,
  AlertDialogCancel,
  AlertDialogContent,
  AlertDialogTrigger,
  Dialog,
  DialogBody,
  DialogClose,
  DialogContent,
  DialogFooter,
  DialogTrigger,
} from '@/components/ui/dialog';
import {
  DropdownMenu,
  DropdownMenuContent,
  DropdownMenuItem,
  DropdownMenuLabel,
  DropdownMenuSeparator,
  DropdownMenuTrigger,
} from '@/components/ui/dropdown-menu';
import { Fieldset } from '@/components/ui/field';
import { Icon } from '@/components/ui/icon';
import { Money } from '@/components/ui/money';
import { Popover, PopoverContent, PopoverTrigger } from '@/components/ui/popover';
import { Sheet, SheetClose, SheetContent, SheetTrigger } from '@/components/ui/sheet';
import { toast } from '@/components/ui/toast';
import { Tooltip } from '@/components/ui/tooltip';
import { Text } from '@/components/ui/typography';
import { moneyFromMinor } from '@/lib/amount';

const bid = moneyFromMinor(847_500_000);
const fee = moneyFromMinor(8_475_000);
const total = moneyFromMinor(855_975_000);

export function DialogDemo() {
  return (
    <Dialog>
      <DialogTrigger asChild>
        <Button variant="secondary">Open dialog</Button>
      </DialogTrigger>
      <DialogContent
        title="Confirm your bid"
        description="Check the amount and the costs before you commit. A bid cannot be withdrawn."
      >
        <DialogBody>
          <dl className="grid grid-cols-[1fr_auto] gap-y-2 text-body">
            <dt className="text-graphite">Your bid</dt>
            <dd className="text-right">
              <Money value={bid} />
            </dd>
            <dt className="text-graphite">Buyer fee (1%)</dt>
            <dd className="text-right">
              <Money value={fee} />
            </dd>
            <dt className="border-t border-control pt-2 font-semibold">Total if you win</dt>
            <dd className="border-t border-control pt-2 text-right font-semibold">
              <Money value={total} />
            </dd>
          </dl>
          <Text size="small" tone="muted" className="mt-4">
            The body scrolls when it is taller than the screen; the actions stay in view.
          </Text>
        </DialogBody>
        <DialogFooter>
          <DialogClose asChild>
            <Button variant="secondary">Cancel</Button>
          </DialogClose>
          <DialogClose asChild>
            <Button>Confirm bid</Button>
          </DialogClose>
        </DialogFooter>
      </DialogContent>
    </Dialog>
  );
}

export function AlertDialogDemo() {
  return (
    <AlertDialog>
      <AlertDialogTrigger asChild>
        <Button variant="secondary">Open confirmation</Button>
      </AlertDialogTrigger>
      <AlertDialogContent
        title="Withdraw this listing?"
        description="The listing leaves the review queue and your photographs are kept as a draft. You can submit it again later."
      >
        <DialogFooter>
          <AlertDialogCancel asChild>
            <Button variant="secondary">Keep listing</Button>
          </AlertDialogCancel>
          <AlertDialogAction asChild>
            <Button variant="danger">Withdraw listing</Button>
          </AlertDialogAction>
        </DialogFooter>
      </AlertDialogContent>
    </AlertDialog>
  );
}

export function SheetDemo() {
  return (
    <Sheet>
      <SheetTrigger asChild>
        <Button variant="secondary" iconStart={<Icon icon={SlidersHorizontal} size="sm" />}>
          Open filters
        </Button>
      </SheetTrigger>
      <SheetContent
        title="Filters"
        description="A bottom sheet on phones, a side panel from 768px."
      >
        <DialogBody className="pt-5">
          <Fieldset legend="Body type">
            {['Saloon', 'Hatchback', 'SUV', 'Pickup'].map((type) => (
              <Checkbox key={type} defaultChecked={type === 'Saloon'}>
                {type}
              </Checkbox>
            ))}
          </Fieldset>
        </DialogBody>
        <DialogFooter>
          <SheetClose asChild>
            <Button variant="secondary">Clear all</Button>
          </SheetClose>
          <SheetClose asChild>
            <Button>Show 12 lots</Button>
          </SheetClose>
        </DialogFooter>
      </SheetContent>
    </Sheet>
  );
}

export function PopoverDemo() {
  return (
    <Popover>
      <PopoverTrigger asChild>
        <Button variant="secondary">What is a reserve?</Button>
      </PopoverTrigger>
      <PopoverContent>
        <p className="font-semibold">Reserve</p>
        <p className="mt-1 text-graphite">
          The lowest price at which the seller will sell. The amount is confidential; the lot shows
          only whether it has been met.
        </p>
      </PopoverContent>
    </Popover>
  );
}

export function DropdownMenuDemo() {
  const [last, setLast] = useState('nothing yet');
  return (
    <div className="flex flex-wrap items-center gap-4">
      <DropdownMenu>
        <DropdownMenuTrigger asChild>
          <Button variant="secondary">Listing actions</Button>
        </DropdownMenuTrigger>
        <DropdownMenuContent align="start">
          <DropdownMenuLabel>2022 Honda Civic RS</DropdownMenuLabel>
          <DropdownMenuItem onSelect={() => setLast('Edit details')}>Edit details</DropdownMenuItem>
          <DropdownMenuItem onSelect={() => setLast('Preview')}>Preview</DropdownMenuItem>
          <DropdownMenuItem disabled>Duplicate (not available)</DropdownMenuItem>
          <DropdownMenuSeparator />
          <DropdownMenuItem destructive onSelect={() => setLast('Withdraw')}>
            Withdraw
          </DropdownMenuItem>
        </DropdownMenuContent>
      </DropdownMenu>
      <Text as="span" size="small" tone="muted">
        Last chosen: {last}
      </Text>
    </div>
  );
}

export function TooltipDemo() {
  return (
    <Tooltip content="Bids in the final two minutes extend the auction">
      <Button variant="quiet">Hover or focus for a tooltip</Button>
    </Tooltip>
  );
}

export function ToastDemo() {
  return (
    <div className="flex flex-wrap gap-3">
      <Button
        variant="secondary"
        onClick={() =>
          toast({ title: 'Added to your watchlist', description: 'Lot 024 · 2022 Honda Civic RS' })
        }
      >
        Show a toast
      </Button>
      <Button
        variant="secondary"
        onClick={() =>
          toast({
            tone: 'attention',
            title: 'You have been outbid',
            description: 'The auction now ends two minutes later.',
          })
        }
      >
        Show an attention toast
      </Button>
    </div>
  );
}
