package hold

// Consumed events, registered in server/worker.go. Each must be idempotent (inbox dedupe).
const SubscriberLiftOnPayment = "finance.hold.lift_on_payment"
