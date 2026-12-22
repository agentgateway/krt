// Copyright Istio Authors. Derived from Istio (https://github.com/istio/istio) under the Apache License 2.0; modified.

package krt

import (
	"context"
	"runtime/pprof"

	"github.com/agentgateway/krt/internal/slices"
)

// BatchedEventFilter allows an event handler to have alternative event suppression mechanics to filter out unnecessary events.
// For instance, I can make a transformation from `object => object.name` to only trigger events for changes to the name;
// the output will be compared (using standard equality checking), and only changes will trigger the handler.
// Note this is in addition to the normal event mechanics, so this can only filter things further.
func BatchedEventFilter[I, O any](
	cf func(a I) O,
	handler func(ctx context.Context, events []Event[I]),
) func(ctx context.Context, o []Event[I]) {
	return func(ctx context.Context, events []Event[I]) {
		ev := slices.Filter(events, func(e Event[I]) bool {
			if e.Old != nil && e.New != nil {
				if Equal(cf(*e.Old), cf(*e.New)) {
					// Equal under conversion, so we can skip
					return false
				}
			}
			return true
		})
		if len(ev) == 0 {
			return
		}
		handler(ctx, ev)
	}
}

// setProfilerLabels tags the calling goroutine with the collection name, so CPU and goroutine
// profiles attribute the collection's processing work to it.
func setProfilerLabels(name string) {
	pprof.SetGoroutineLabels(pprof.WithLabels(context.Background(), pprof.Labels("krt_collection", name)))
}
