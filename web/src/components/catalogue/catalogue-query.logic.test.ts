import { describe, expect, it } from 'vitest';
import {
  activeFilters,
  apiQuery,
  catalogueHref,
  catalogueSearch,
  emptyQuery,
  parseCatalogueQuery,
  parsePage,
  withoutFilters,
} from './catalogue-query.logic';

describe('the catalogue query in the address bar', () => {
  it('reads every filter and writes the same address back', () => {
    const search =
      'q=civic&make=Honda,Toyota&model=Civic&body_type=sedan,suv&fuel_type=petrol&transmission=automatic&year_min=2018&year_max=2024&price_min=5000000&price_max=9000000&mileage_max=60000&city=Lahore,Karachi&reserve=reserve_met&outcome=sold&sort=price_asc';
    const query = parseCatalogueQuery(Object.fromEntries(new URLSearchParams(search)));
    expect(query.make).toEqual(['Honda', 'Toyota']);
    expect(query.body_type).toEqual(['sedan', 'suv']);
    expect(query.year_min).toBe(2018);
    expect(query.price_max).toBe('9000000');
    expect(catalogueSearch(query)).toBe(search);
  });

  it('treats a repeated parameter as a list', () => {
    expect(parseCatalogueQuery({ make: ['Honda', 'Toyota,Suzuki', 'Honda'] }).make).toEqual([
      'Honda',
      'Toyota',
      'Suzuki',
    ]);
  });

  it('drops what it cannot use instead of failing', () => {
    const query = parseCatalogueQuery({
      year_min: 'old',
      price_min: '-5',
      price_max: '1e9',
      mileage_max: '99999999999',
      transmission: 'telepathic',
      fuel_type: 'petrol,coal',
      body_type: 'constructor',
      reserve: '8400000',
      sort: 'toString',
      city: ' , ,',
    });
    expect(query).toEqual({ ...emptyQuery, fuel_type: ['petrol'] });
    expect(parsePage({ page: '-1' })).toBe(1);
    expect(parsePage({ page: 'x' })).toBe(1);
    expect(parsePage({ page: '3' })).toBe(3);
  });

  it('puts ranges the right way round', () => {
    const query = parseCatalogueQuery({
      year_min: '2024',
      year_max: '2018',
      price_min: '9000000',
      price_max: '10000',
    });
    expect([query.year_min, query.year_max]).toEqual([2018, 2024]);
    expect([query.price_min, query.price_max]).toEqual(['10000', '9000000']);
  });

  it('keeps a plain list at its plain address', () => {
    expect(catalogueHref('/auctions', emptyQuery)).toBe('/auctions');
    expect(Object.values(apiQuery(emptyQuery)).every((value) => value === undefined)).toBe(true);
  });

  it('names each filter in use and removes only that one', () => {
    const query = parseCatalogueQuery({
      make: 'Honda,Toyota',
      price_max: '9000000',
      year_min: '2018',
      mileage_max: '60000',
      reserve: 'no_reserve',
    });
    const filters = activeFilters(query);
    expect(filters.map((filter) => filter.label)).toEqual([
      'Honda',
      'Toyota',
      'From 2018',
      'Up to PKR 9,000,000',
      'Up to 60,000 km',
      'No reserve',
    ]);
    expect(filters[0]!.without).toEqual({ ...query, make: ['Toyota'] });
  });

  it('clears the filters and keeps the sort', () => {
    const query = parseCatalogueQuery({ make: 'Honda', q: 'civic', sort: 'price_desc' });
    expect(withoutFilters(query)).toEqual({ ...emptyQuery, sort: 'price_desc' });
  });
});
