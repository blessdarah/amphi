# Manual test: payments (M18, A-10, S-07 to S-09)

A student pays by MTN MoMo or Orange Money, or submits a bank slip. A confirmed payment updates the
invoice, lifts any hold it clears and issues a numbered receipt with a verification QR. The automated
checks are in `internal/server/itest/finance/payments_test.go`.

## Set-up

Add to `.env` (values in `.env.example`), then restart the api, the worker and the fake aggregator:

```
PAYMENT_AGGREGATOR_URL=http://localhost:9090
PAYMENT_CALLBACK_SECRET=local-callback-secret
PAYMENT_CALLBACK_URL=http://host.docker.internal:8080/v1/payment-callbacks/aggregator
```

The worker must be running a build with these subscribers: an older one marks payment events as delivered without applying them.

The fake aggregator picks its behaviour from the payer number's last digit: `0` accept, `1` decline, `2` delayed callback, `3` duplicate callback, `4` no callback (the status job finds it).

## Student

| Method | Path | Result |
|---|---|---|
| `POST` | `/v1/me/payments` + `Idempotency-Key` | 202 pending; 200 for this key's payment or the one already open on the instalment |
| `GET` | `/v1/me/payments`, `/v1/me/payments/{id}` | History; the polling target, with the receipt once issued |
| `GET` | `/v1/me/receipts/{id}/pdf` | Receipt PDF with QR |
| `POST` | `/v1/me/bank-slips/upload-url` | Presigned PUT for the photo (JPEG, PNG or PDF, up to 5 MB) |
| `POST` | `/v1/me/bank-slips` | 201 pending |
| `GET` | `/v1/me/bank-slips` | My slips |
| `PUT` | `/v1/me/bank-slips/{id}` | Correct and resubmit a rejected slip |

## Cashier and Bursar

| Method | Path | Who | Result |
|---|---|---|---|
| `GET` | `/v1/reconciliation` | Cashier · Bursar | Today's total and the queues with their age |
| `GET` | `/v1/bank-slips?status=`, `/v1/bank-slips/{id}/file` | Cashier · Bursar | The queue; a 5-minute link to the photo |
| `POST` | `/v1/bank-statements` | Cashier | Imports lines, auto-matches on reference, amount and date (±3 days) |
| `GET` | `/v1/bank-statement-lines?status=unmatched` | Cashier · Bursar | The unmatched queue |
| `POST` | `/v1/bank-statement-lines/{id}/assign` | Cashier | Gives the line to a student, for the Bursar to approve |
| `POST` | `/v1/bank-statement-lines/{id}/close` | Cashier | `external` or `refund_requested`, with a reason |
| `POST` | `/v1/bank-slips/{id}/confirm`, `/reject` | Cashier | Against the statement; or back to the student with a reason |
| `POST` | `/v1/bank-slips/{id}/approve`, `/v1/bank-slips/approve-batch` | Bursar | Creates the confirmed payment |

Public, no login, on the school's host: `GET /v1/verify/receipts/{code}` answers valid, revoked or not found, with only what the receipt prints.

## Rules to check

- **No double charge:** retries, double taps and duplicate callbacks make one payment and one provider request.
- **Callbacks** need a valid signature less than 5 minutes old. A wrong amount or reference changes nothing.
- **No callback:** the worker asks the provider after 2 minutes, then with backoff. After 30 minutes with no answer the payment fails as `timeout`. If the provider later reports success, it is confirmed, because the money moved.
- **Holds lift automatically** when no overdue blocking instalment remains. A pending slip doesn't lift one.
- **Separation of duties:** whoever confirmed a slip can't approve it (`payment.same_user`).
- **Overpayment:** the excess isn't applied. The receipt shows the full amount and what it paid off.

## Not in this slice

Virus scanning of slip photos, a real aggregator vendor, per-school provider keys, the refund flow, credit balances, partial payments, the job that places holds at each deadline, notifications, and PDF signing.
