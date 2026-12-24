'use client';

import {
  startAuthentication,
  startRegistration,
  type PublicKeyCredentialCreationOptionsJSON,
  type PublicKeyCredentialRequestOptionsJSON,
} from '@simplewebauthn/browser';
import { ApiError, api, unwrap } from '@/lib/api/client';
import type { Schema } from '@/lib/api/types';

/** The person closed the browser's passkey prompt, or it timed out: not an error to report. */
export class PasskeyCancelled extends Error {}

async function prompt<T>(ceremony: () => Promise<T>): Promise<T> {
  try {
    return await ceremony();
  } catch (error) {
    if (error instanceof ApiError) throw error;
    const name = error instanceof Error ? error.name : '';
    if (name === 'NotAllowedError' || name === 'AbortError') throw new PasskeyCancelled();
    if (name === 'InvalidStateError') {
      throw new ApiError(0, {
        code: 'passkey_already_registered',
        detail: 'This device already holds a passkey for your account.',
      });
    }
    throw new ApiError(0, {
      code: 'passkey_failed',
      detail: 'Your browser could not use a passkey here. Sign in with your password instead.',
    });
  }
}

/** Asks the browser for a passkey and signs in with it. */
export async function signInWithPasskey(): Promise<Schema<'AuthResult'>> {
  const options = await unwrap(api.POST('/v1/auth/passkeys/login/options'));
  const credential = await prompt(() =>
    startAuthentication({
      optionsJSON: options.public_key as unknown as PublicKeyCredentialRequestOptionsJSON,
    }),
  );
  return unwrap(
    api.POST('/v1/auth/passkeys/login/verify', {
      body: {
        challenge_id: options.challenge_id,
        credential: credential as unknown as Record<string, unknown>,
      },
    }),
  );
}

/** Proves again, with a passkey, that the account holder is at the keyboard. */
export async function reauthenticateWithPasskey(): Promise<Schema<'FreshAuth'>> {
  const options = await unwrap(api.POST('/v1/auth/passkeys/reauth/options'));
  const credential = await prompt(() =>
    startAuthentication({
      optionsJSON: options.public_key as unknown as PublicKeyCredentialRequestOptionsJSON,
    }),
  );
  return unwrap(
    api.POST('/v1/auth/passkeys/reauth/verify', {
      body: {
        challenge_id: options.challenge_id,
        credential: credential as unknown as Record<string, unknown>,
      },
    }),
  );
}

/** Creates a passkey on this device and stores it under a name. */
export async function registerPasskey(name: string): Promise<Schema<'Passkey'>> {
  const options = await unwrap(api.POST('/v1/me/passkeys/register/options'));
  const credential = await prompt(() =>
    startRegistration({
      optionsJSON: options.public_key as unknown as PublicKeyCredentialCreationOptionsJSON,
    }),
  );
  return unwrap(
    api.POST('/v1/me/passkeys/register/verify', {
      body: {
        challenge_id: options.challenge_id,
        credential: credential as unknown as Record<string, unknown>,
        name,
      },
    }),
  );
}
