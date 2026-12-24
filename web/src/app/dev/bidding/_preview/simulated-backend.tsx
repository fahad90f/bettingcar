'use client';

import { createContext, use, useLayoutEffect, useState, type ReactNode } from 'react';
import { resetCsrfToken } from '@/lib/api/client';
import { clockOffset, syncServerClock } from '@/lib/clock';
import {
  FakeAuctionServer,
  installFakeNetwork,
  type FakeAuctionServerOptions,
  type SimulatedAuction,
} from '@/test/fake-auction-server';

const ServerContext = createContext<FakeAuctionServer | null>(null);

/** The simulated server behind this part of the preview, for its controls. */
export function useSimulatedServer(): FakeAuctionServer {
  const server = use(ServerContext);
  if (!server) throw new Error('Render inside <SimulatedBackend>');
  return server;
}

export interface SimulatedBackendProps extends FakeAuctionServerOptions {
  auctions: readonly SimulatedAuction[];
  children: ReactNode;
}

/**
 * Preview only. Gives the bidding components beneath it a server to talk to: an
 * in-memory one, in this tab. The components are the real ones and use the real API
 * client; this replaces the network under them for the simulated auctions, and puts
 * it back when the preview is left.
 */
export function SimulatedBackend({ auctions, children, ...options }: SimulatedBackendProps) {
  const [server] = useState(() => {
    const created = new FakeAuctionServer(options);
    for (const auction of auctions) created.add(auction);
    return created;
  });

  // A layout effect runs before the effects of the components beneath it, so the
  // simulated network is in place before any of them makes a request.
  useLayoutEffect(() => {
    const offset = clockOffset();
    resetCsrfToken();
    const uninstall = installFakeNetwork(server);
    return () => {
      uninstall();
      resetCsrfToken();
      // The simulation may have moved the shared clock; give the real one back.
      syncServerClock(Date.now() + offset);
    };
  }, [server]);

  return <ServerContext value={server}>{children}</ServerContext>;
}
