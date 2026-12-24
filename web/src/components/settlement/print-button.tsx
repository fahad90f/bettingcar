'use client';

import { Printer } from 'lucide-react';
import { Button } from '@/components/ui/button';
import { Icon } from '@/components/ui/icon';

export function PrintButton() {
  return (
    <Button variant="secondary" iconStart={<Icon icon={Printer} />} onClick={() => window.print()}>
      Print or save as PDF
    </Button>
  );
}
