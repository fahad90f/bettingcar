import { describe, expect, it } from 'vitest';
import type { SignedInSession } from '@/lib/session';
import { acceptsRequests, lotViewer } from './lot-viewer';

const signedIn = (emailVerified: boolean): SignedInSession => ({
  state: 'signed_in',
  user: { id: 'u1', display_name: 'Ayesha', email: 'ayesha@demo.example' },
  roles: [],
  permissions: [],
  is_staff: false,
  email_verified: emailVerified,
  phone_verified: false,
  mfa: { required: false, enrolled: false, verified: false },
  bidder_status: null,
  seller_status: null,
  unread_notifications: 0,
});

describe('lotViewer', () => {
  it('treats everyone without a session as a visitor', () => {
    expect(lotViewer({ state: 'signed_out' })).toBe('visitor');
    expect(lotViewer({ state: 'unavailable' })).toBe('visitor');
  });

  it('tells a verified member from one who has not verified an email address', () => {
    expect(lotViewer(signedIn(true))).toBe('verified');
    expect(lotViewer(signedIn(false))).toBe('unverified');
  });
});

describe('acceptsRequests', () => {
  it('is true while a lot is upcoming or live, and never afterwards', () => {
    expect(acceptsRequests('upcoming')).toBe(true);
    expect(acceptsRequests('live')).toBe(true);
    expect(acceptsRequests('confirming')).toBe(false);
    expect(acceptsRequests('closed')).toBe(false);
    expect(acceptsRequests('cancelled')).toBe(false);
  });
});
