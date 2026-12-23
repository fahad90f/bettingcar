import { DescriptionItem, DescriptionList } from '@/components/ui/description-list';
import { Col, Grid } from '@/components/ui/grid';
import { VehicleImage } from '@/components/ui/vehicle-image';
import type { VehicleImageData } from '@/components/ui/vehicle-image.logic';
import { moneyFromMinor } from '@/lib/amount';
import { formatDistance, formatNumber } from '@/lib/format';
import { Chapter, Specimen } from './frame';
import { SampleLotCard, type SampleLot } from './sample-lot-card';

const illustration: VehicleImageData = {
  alt: 'Illustration of a grey saloon car, side view, in a studio',
  placeholder_color: '#c9cfc9',
  is_illustrative: true,
  credit: {
    author: 'Styleguide illustration',
    license: 'drawn for this project',
    source_url: null,
  },
  sources: [{ url: '/dev/sample-vehicle.svg', width: 1200, height: 800 }],
};

const brokenImage: VehicleImageData = {
  ...illustration,
  alt: 'A photograph that fails to load',
  is_illustrative: false,
  credit: null,
  // Not a decodable image, so the browser reports an error without a failed request.
  sources: [{ url: 'data:image/png;base64,AAAA', width: 1200, height: 800 }],
};

function sampleLots(now: number): SampleLot[] {
  return [
    {
      lotNumber: 24,
      slug: '024-2022-honda-civic-rs',
      title: '2022 Honda Civic RS',
      city: 'Lahore',
      mileageKm: 38_400,
      detail: 'CVT · Petrol',
      image: illustration,
      status: { tone: 'positive', label: 'Live' },
      priceLabel: 'Current bid',
      price: moneyFromMinor(845_000_000),
      bidCount: 14,
      endsAt: new Date(now + (4 * 3600 + 15 * 60 + 9) * 1000).toISOString(),
    },
    {
      lotNumber: 27,
      slug: '027-2021-toyota-corolla-altis',
      title: '2021 Toyota Corolla Altis Grande',
      city: 'Karachi',
      mileageKm: null,
      detail: 'Automatic · Petrol',
      image: null,
      status: { tone: 'neutral', label: 'Upcoming' },
      priceLabel: 'Opening bid',
      price: moneyFromMinor(520_000_000),
      bidCount: 0,
      timing: { label: 'Opens', at: now + 3 * 86_400_000 },
    },
    {
      lotNumber: 18,
      slug: '018-2020-honda-city-aspire',
      title: '2020 Honda City 1.5L Aspire CVT',
      city: 'Lahore',
      mileageKm: 58_200,
      detail: 'CVT · Petrol',
      image: illustration,
      status: { tone: 'inactive', label: 'Sold' },
      priceLabel: 'Sold for',
      price: moneyFromMinor(412_500_000),
      bidCount: 17,
      timing: { label: 'Closed', at: now - 2 * 86_400_000 },
    },
  ];
}

export function MediaChapter({ now }: { now: number }) {
  return (
    <Chapter
      id="media"
      title="Photographs and lots"
      lead="The photographs carry the page. Every frame reserves its space, shows the image's own colour while loading, and says so plainly when there is nothing to show."
    >
      <Specimen title="Vehicle image" note="Fixed ratios: 3:2 (default), 4:3, 16:9, 1:1.">
        <Grid>
          <Col span={12} sm={6} lg={4}>
            <VehicleImage image={illustration} showCredit />
            <p className="mt-2 text-small text-graphite">Demo imagery is labelled on the image.</p>
          </Col>
          <Col span={12} sm={6} lg={4}>
            <VehicleImage image={null} />
            <p className="mt-2 text-small text-graphite">No image supplied.</p>
          </Col>
          <Col span={12} sm={6} lg={4}>
            <VehicleImage image={brokenImage} />
            <p className="mt-2 text-small text-graphite">The file failed to load.</p>
          </Col>
          <Col span={6} sm={3} lg={2}>
            <VehicleImage image={illustration} ratio="1:1" sizes="160px" />
            <p className="mt-2 text-small text-graphite">1:1. The label shortens with the frame.</p>
          </Col>
          <Col span={6} sm={3} lg={2}>
            <VehicleImage image={null} ratio="1:1" />
            <p className="mt-2 text-small text-graphite">1:1, no image.</p>
          </Col>
          <Col span={12} sm={6} lg={4}>
            <VehicleImage image={illustration} ratio="16:9" />
            <p className="mt-2 text-small text-graphite">16:9.</p>
          </Col>
          <Col span={12} sm={6} lg={4}>
            <VehicleImage image={illustration} ratio="4:3" square />
            <p className="mt-2 text-small text-graphite">
              4:3 with square corners, for a photograph that runs to the edge of its container.
            </p>
          </Col>
        </Grid>
      </Specimen>

      <Specimen
        title="Shown whole"
        note="Where a photograph is evidence it is never cropped: galleries, close-ups, the full-screen view."
      >
        <Grid>
          <Col span={12} sm={6} lg={4}>
            <VehicleImage image={illustration} ratio="4:3" fit="contain" illustrativeLabel="top" />
            <p className="mt-2 text-small text-graphite">
              <code>fit=&quot;contain&quot;</code> in a 4:3 frame: the whole 3:2 picture, on the
              neutral tone. The demo label moves to the top with{' '}
              <code>illustrativeLabel=&quot;top&quot;</code>, clear of a caption along the lower
              edge.
            </p>
          </Col>
          <Col span={12} sm={6} lg={4}>
            <div className="h-48">
              <VehicleImage image={illustration} ratio="container" fit="contain" />
            </div>
            <p className="mt-2 text-small text-graphite">
              <code>ratio=&quot;container&quot;</code>: the frame fills a box its caller has sized,
              here 192px high.
            </p>
          </Col>
          <Col span={12} sm={6} lg={4}>
            <div className="flex gap-2">
              {['first', 'second', 'third'].map((name) => (
                <VehicleImage
                  key={name}
                  image={illustration}
                  ratio="4:3"
                  sizes="112px"
                  illustrativeLabel="beside"
                  className="w-24"
                />
              ))}
            </div>
            <p className="mt-2 text-small text-graphite">
              <code>illustrativeLabel=&quot;beside&quot;</code>: nothing is drawn on a row of
              thumbnails because the label is printed once next to it, as this sentence would have
              to be: illustrative demo images.
            </p>
          </Col>
        </Grid>
      </Specimen>

      <Specimen
        title="Sample lot cards"
        note="A pattern, not a component: the catalogue builds the real card from the API's LotCard."
      >
        <ul className="grid grid-cols-1 gap-x-gutter gap-y-12 sm:grid-cols-2 lg:grid-cols-3">
          {sampleLots(now).map((lot) => (
            <li key={lot.lotNumber}>
              <SampleLotCard lot={lot} now={now} />
            </li>
          ))}
        </ul>
      </Specimen>

      <Specimen
        title="Sample specification"
        note="As it would sit on a lot page, beside the photographs."
      >
        <Grid>
          <Col lg={7}>
            <VehicleImage
              image={illustration}
              ratio="3:2"
              sizes="(min-width: 1024px) 55vw, 100vw"
            />
          </Col>
          <Col lg={5}>
            <h3 className="font-serif text-title-2 font-medium text-ink">Specification</h3>
            <DescriptionList className="mt-4">
              <DescriptionItem label="Body">Saloon, 5 seats</DescriptionItem>
              <DescriptionItem label="Engine">{formatNumber(1498)} cc petrol</DescriptionItem>
              <DescriptionItem label="Transmission">CVT, front-wheel drive</DescriptionItem>
              <DescriptionItem label="Mileage">{formatDistance(38_400)}</DescriptionItem>
              <DescriptionItem label="Colour">Meteoroid Grey, black interior</DescriptionItem>
              <DescriptionItem label="Assembly">Local</DescriptionItem>
              <DescriptionItem label="Owners">{undefined}</DescriptionItem>
            </DescriptionList>
          </Col>
        </Grid>
      </Specimen>
    </Chapter>
  );
}
