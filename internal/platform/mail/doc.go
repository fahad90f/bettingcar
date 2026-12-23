// Package mail sends email and SMS through an outbox in PostgreSQL.
//
// Nothing is sent while a request is being handled. The code that wants a message
// sent stores it and enqueues a delivery job, both in its own transaction; a
// worker delivers it afterwards and records what really happened:
//
//	id, err := outbox.QueueEmail(ctx, tx, mail.Message{
//		To: user.Email, Template: "verify_email", Subject: subject, Text: text, HTML: html,
//		UserID: &user.ID, DedupeKey: "verify_email:" + tokenID.String(),
//	})
//	// then, in the same transaction:
//	_, err = jobs.Enqueue(ctx, tx, mail.JobDeliverEmail, mail.DeliverEmailJob{MessageID: id})
//
//	// in the worker:
//	reg.Register(mail.JobDeliverEmail, func(ctx context.Context, job jobs.Job) error {
//		var p mail.DeliverEmailJob
//		if err := job.Decode(&p); err != nil {
//			return err
//		}
//		return outbox.DeliverEmail(ctx, pool, p.MessageID)
//	})
//
// # Drivers
//
// Email: [Capture] delivers nowhere and marks messages "captured" so the local
// mailbox can show them; [SMTP] talks to a relay (Mailpit locally, a real one in
// production); [None] refuses every message with [ErrUnavailable]. SMS has
// [SMSCapture] and [SMSNone]. NewSender and NewSMSSender choose by name.
//
// # Honest status
//
// A message is "sent" only after a provider accepted it and "captured" only when
// the capture driver kept it. When no provider is configured the email is recorded
// as "failed" and the SMS as "unavailable", each with the reason, and the Deliver
// call returns an error: success is never invented. Delivery is at least once: a
// worker that dies between the provider accepting a message and the outbox
// recording it will send the message again on retry.
package mail
