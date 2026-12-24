/*
 * The only place the application formats money, dates, distances and lot labels.
 * Components never call Intl or toLocaleString themselves.
 */
export type { Money } from '@/lib/amount';
export { lotPath } from '@/lib/routes';
export {
  formatDate,
  formatDateTime,
  formatInViewerZone,
  formatTime,
  marketYear,
  toIsoString,
  type DateFormatOptions,
  type DateInput,
  type TimeFormatOptions,
} from './datetime';
export {
  countdownSegments,
  durationParts,
  formatCountdown,
  formatDuration,
  formatRelative,
  type CountdownSegment,
  type DurationParts,
  type FormatDurationOptions,
} from './duration';
export { fromMarketInput, toMarketDateInput, toMarketInput } from './market-input';
export { formatBasisPoints, formatDecimal, formatMoney, type FormatMoneyOptions } from './money';
export {
  formatBytes,
  formatCount,
  formatFixed,
  formatFraction,
  formatNumber,
  numberSeparators,
  type NumberSeparators,
} from './number';
export { UNKNOWN, formatDistance, formatLot, vehicleTitle, type VehicleName } from './vehicle';
