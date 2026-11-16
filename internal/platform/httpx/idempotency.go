package httpx

// Idempotency (LLD Platform §1, table idempotency_keys):
//   same key + same request hash      → replay the stored response
//   same key + different request hash → 422 idempotency.key_reused
// Applied only to routes tagged x-idempotent in the OpenAPI specs.
//
// TODO(S-07): implement against idempotency_keys once the first money route
// (POST /v1/payments) lands. Store access will go through database.Conn(ctx).
