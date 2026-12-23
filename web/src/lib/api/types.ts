/*
 * Short names for the generated contract types. Import schema types from here:
 *
 *   import type { Schema } from '@/lib/api/types';
 *   function LotCard({ lot }: { lot: Schema<'LotCard'> }) { ... }
 */
import type { Client } from 'openapi-fetch';
import type { components, paths } from './schema';

export type { components, paths };

export type Schemas = components['schemas'];

/** One named schema from the contract, for example `Schema<'Money'>`. */
export type Schema<Name extends keyof Schemas> = Schemas[Name];

/** The typed client both `serverApi()` and the browser `api` expose. */
export type ApiClient = Client<paths>;
