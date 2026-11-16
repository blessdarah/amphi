package outbox

import (
	"fmt"
	"sort"
)

type subscription struct {
	Name    string
	Handler Handler
}

type Registry struct {
	byType map[string][]subscription
	names  map[string]bool
	dupes  []string
}

func NewRegistry() *Registry {
	return &Registry{byType: map[string][]subscription{}, names: map[string]bool{}}
}

// Subscribe registers a named, idempotent handler. The dispatcher wraps it:
// set tenant → Tx{ insert inbox_handled (skip if exists) → handler }.
func (r *Registry) Subscribe(eventType, subscriber string, h Handler) {
	if r.names[subscriber] {
		r.dupes = append(r.dupes, subscriber)
	}
	r.names[subscriber] = true
	r.byType[eventType] = append(r.byType[eventType], subscription{subscriber, h})
}

func (r *Registry) For(eventType string) []subscription { return r.byType[eventType] }

// Validate is a start-up check: every subscribed type is in the catalogue and no name is reused.
func (r *Registry) Validate(catalogue map[string]bool) error {
	if len(r.dupes) > 0 {
		return fmt.Errorf("outbox: subscriber names used twice: %v", r.dupes)
	}
	var unknown []string
	for t := range r.byType {
		if !catalogue[t] {
			unknown = append(unknown, t)
		}
	}
	if len(unknown) > 0 {
		sort.Strings(unknown)
		return fmt.Errorf("outbox: subscriptions to unknown event types: %v", unknown)
	}
	return nil
}
