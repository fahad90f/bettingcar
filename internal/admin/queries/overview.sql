-- name: CountQueues :one
-- The size of every staff queue that is a plain count over another domain's table.
-- The case queues come from casework and the approvals queue from CountPendingApprovals.
SELECT
  (SELECT count(*) FROM seller_profiles sp WHERE sp.status = 'pending') AS seller_reviews,
  (SELECT count(*) FROM bidder_profiles bp WHERE bp.status = 'pending') AS bidder_reviews,
  (SELECT count(*) FROM listings l WHERE l.status = 'submitted') AS listing_reviews,
  (SELECT count(*)
     FROM media_assets m
     JOIN listings ml ON ml.id = m.listing_id
    WHERE ml.status = 'submitted'
      AND m.purpose = 'listing_photo'
      AND m.status = 'ready'
      AND m.redaction_status IN ('not_reviewed', 'required')) AS media_redaction_reviews,
  (SELECT count(*) FROM auctions a WHERE a.status = 'draft') AS auctions_awaiting_approval,
  (SELECT count(*) FROM lot_questions q WHERE q.status = 'pending' OR q.answer_status = 'pending') AS questions_to_moderate,
  (SELECT count(*)
     FROM payout_destinations p
    WHERE p.status = 'pending_approval'
      AND NOT EXISTS (
        SELECT 1 FROM dual_approvals d
         WHERE d.action = 'change_payout_destination' AND d.target_id = p.id
           AND d.status = 'pending' AND d.expires_at > clock_timestamp())) AS payout_destinations;

-- name: CountPendingApprovals :one
-- Two-person requests still waiting for their second seat, among the given actions.
SELECT count(*)
FROM dual_approvals d
WHERE d.status = 'pending'
  AND d.expires_at > clock_timestamp()
  AND d.action = ANY(sqlc.arg(actions)::text[]);

-- name: HealthSignals :one
-- Signs that the platform is not keeping up with itself, with the database time they
-- were counted at. Every threshold is measured on the database clock.
SELECT
  (SELECT count(*) FROM auctions a
    WHERE a.status IN ('scheduled', 'live') AND a.ends_at <= clock_timestamp()) AS overdue_auctions,
  (SELECT count(*) FROM jobs j WHERE j.status IN ('failed', 'dead')) AS failed_jobs,
  (SELECT count(*) FROM jobs j
    WHERE (j.status = 'queued' AND j.run_at < clock_timestamp() - interval '5 minutes')
       OR (j.status = 'running' AND j.locked_at < clock_timestamp() - interval '5 minutes')) AS stalled_jobs,
  (SELECT count(DISTINCT COALESCE(e.order_id::text, e.provider || ':' || COALESCE(e.provider_ref, e.provider_event_id)))
     FROM payment_events e
    WHERE e.outcome IN ('mismatch', 'unknown_order')
      AND e.received_at > clock_timestamp() - interval '7 days'
      AND NOT EXISTS (
        SELECT 1 FROM payment_events later
         WHERE later.order_id = e.order_id AND later.outcome = 'applied' AND later.id > e.id)) AS unreconciled_payments,
  (SELECT count(*) FROM email_messages em
    WHERE em.status = 'failed' AND em.created_at > clock_timestamp() - interval '24 hours') AS failed_emails,
  (SELECT count(*) FROM dual_approvals d
    WHERE d.status = 'pending'
      AND d.expires_at > clock_timestamp()
      AND d.expires_at <= clock_timestamp() + interval '2 hours') AS expiring_approvals,
  clock_timestamp()::timestamptz AS generated_at;
