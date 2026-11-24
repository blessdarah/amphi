package outbox

import "time"

const maxBackoff = 10 * time.Minute

// retryDelay is how long an event waits after its nth failed attempt: 2ⁿ seconds, at most
// ten minutes (ADR-004).
func retryDelay(attempt int) time.Duration {
	if attempt < 1 {
		attempt = 1
	}
	if attempt >= 10 { // 2¹⁰ s is already past the cap
		return maxBackoff
	}
	return min(time.Duration(1<<attempt)*time.Second, maxBackoff)
}
