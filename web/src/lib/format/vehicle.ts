import { market } from '@/config/market';
import { formatNumber } from './number';

/** Shown wherever a fact is missing. Never leave a blank or guess. */
export const UNKNOWN = 'Unknown';

/** "38,400 km" in the market's distance unit; "Unknown" when the value is missing. */
export function formatDistance(value: number | null | undefined): string {
  if (value === null || value === undefined) return UNKNOWN;
  return `${formatNumber(Math.round(value))} ${market.distance_unit}`;
}

/** "Lot 024": lot numbers are padded to three digits. */
export function formatLot(lotNumber: number): string {
  return `Lot ${String(lotNumber).padStart(3, '0')}`;
}

export interface VehicleName {
  year?: number | null;
  /** Same as `year`; the listing API calls it model_year. */
  model_year?: number | null;
  make?: string | null;
  model?: string | null;
  trim?: string | null;
}

/** "2022 Honda Civic RS": year, make, model and trim, skipping whatever is missing. */
export function vehicleTitle(vehicle: VehicleName): string {
  const parts = [vehicle.year ?? vehicle.model_year, vehicle.make, vehicle.model, vehicle.trim]
    .map((part) => (part === null || part === undefined ? '' : String(part).trim()))
    .filter(Boolean);
  return parts.length > 0 ? parts.join(' ') : UNKNOWN;
}
