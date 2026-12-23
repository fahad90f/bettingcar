import { Accordion, AccordionItem } from '@/components/ui/accordion';
import { Breadcrumbs } from '@/components/ui/breadcrumbs';
import { Pagination } from '@/components/ui/pagination';
import { Stepper } from '@/components/ui/stepper';
import { TabNav, Tabs, TabsContent, TabsList, TabsTrigger } from '@/components/ui/tabs';
import { Text } from '@/components/ui/typography';
import { routes } from '@/lib/routes';
import { Chapter, Specimen } from './frame';

const listingSteps = [
  { id: 'vehicle', label: 'Vehicle', href: '#navigation' },
  { id: 'photos', label: 'Photographs', href: '#navigation' },
  { id: 'condition', label: 'Condition' },
  { id: 'reserve', label: 'Reserve' },
  { id: 'review', label: 'Review' },
];

export function NavigationChapter() {
  return (
    <Chapter
      id="navigation"
      title="Navigation"
      lead="Where am I, what else is here, how far along am I."
    >
      <Specimen title="Breadcrumbs">
        <Breadcrumbs
          items={[
            { label: 'Auctions', href: routes.auctions },
            { label: 'Saloons', href: routes.auctions },
            { label: 'Lot 024 · 2022 Honda Civic RS' },
          ]}
        />
      </Specimen>

      <Specimen title="Tabs" note="Panels on one page. Arrow keys move between tabs.">
        <Tabs defaultValue="overview">
          <TabsList aria-label="Lot sections">
            <TabsTrigger value="overview">Overview</TabsTrigger>
            <TabsTrigger value="condition">Condition</TabsTrigger>
            <TabsTrigger value="history">History</TabsTrigger>
            <TabsTrigger value="bids">Bids</TabsTrigger>
          </TabsList>
          <TabsContent value="overview">
            <Text tone="muted">The seller&rsquo;s description and the main specification.</Text>
          </TabsContent>
          <TabsContent value="condition">
            <Text tone="muted">Numbered findings, each linked to its photograph.</Text>
          </TabsContent>
          <TabsContent value="history">
            <Text tone="muted">Ownership, service records and disclosures.</Text>
          </TabsContent>
          <TabsContent value="bids">
            <Text tone="muted">Every accepted bid, newest first.</Text>
          </TabsContent>
        </Tabs>
      </Specimen>

      <Specimen title="Tab navigation" note="The same look for links between separate pages.">
        <TabNav
          label="Auctions"
          items={[
            { href: '#navigation', label: 'Live', current: true },
            { href: '#navigation', label: 'Upcoming' },
            { href: '#navigation', label: 'Results' },
          ]}
        />
      </Specimen>

      <Specimen
        title="Pagination"
        note="Plain links that keep every other query parameter. On phones only the position is shown."
      >
        <div className="flex flex-col gap-6">
          <Pagination
            page={1}
            totalPages={12}
            pathname={routes.devStyleguide}
            searchParams={{ make: 'honda', sort: 'ending_soon' }}
            label="First page example"
          />
          <Pagination
            page={6}
            totalPages={12}
            pathname={routes.devStyleguide}
            searchParams={{ make: 'honda', sort: 'ending_soon' }}
            label="Middle page example"
          />
        </div>
      </Specimen>

      <Specimen
        title="Stepper"
        note="Completed steps link back. On phones it becomes one line and a row of segments."
      >
        <Stepper label="Listing a vehicle" steps={listingSteps} currentIndex={2} />
      </Specimen>

      <Specimen title="Accordion">
        <Accordion type="single" collapsible defaultValue="extension" className="max-w-3xl">
          <AccordionItem
            value="extension"
            title="What happens if someone bids in the last minutes?"
          >
            A bid in the final two minutes moves the deadline to two minutes after that bid, so
            every bidder has time to respond. The countdown on the lot updates straight away.
          </AccordionItem>
          <AccordionItem value="reserve" title="Can I see the reserve price?">
            No. The reserve is confidential. Each lot shows only whether it has been met.
          </AccordionItem>
          <AccordionItem value="fees" title="What do I pay on top of my bid?">
            A buyer fee, shown with every quote before you confirm, and the transfer charges of the
            excise authority, which you pay to them directly.
          </AccordionItem>
        </Accordion>
      </Specimen>
    </Chapter>
  );
}
