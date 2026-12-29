// Copyright Istio Authors. Derived from Istio (https://github.com/istio/istio) under the Apache License 2.0; modified.

package krt_test

import (
	"testing"

	"go.uber.org/atomic"

	"github.com/agentgateway/krt"
	"github.com/agentgateway/krt/internal/ptr"
	"github.com/agentgateway/krt/internal/test"
	"github.com/agentgateway/krt/internal/test/util/assert"
)

func TestRecomputeTrigger(t *testing.T) {
	opts := testOptions(t)
	rt := krt.NewRecomputeTrigger(false)
	col1 := krt.NewStatic(ptr.Of("foo"), true).AsCollection()
	response := atomic.NewString("foo")
	col2 := krt.NewCollection(col1, func(ctx krt.HandlerContext, i string) *string {
		rt.MarkDependant(ctx)
		return ptr.Of(response.Load())
	}, opts.WithName("col2")...)

	assert.Equal(t, col2.HasSynced(), false)
	rt.MarkSynced()
	assert.Equal(t, col2.WaitUntilSynced(test.NewStop(t)), true)

	tt := assert.NewTracker[string](t)
	col2.Register(TrackerHandler[string](tt))
	tt.WaitOrdered("add/foo")

	response.Store("bar")
	rt.TriggerRecomputation()
	tt.WaitUnordered("delete/foo", "add/bar")

	response.Store("baz")
	rt.TriggerRecomputation()
	tt.WaitUnordered("delete/bar", "add/baz")
}
