// Copyright Istio Authors. Derived from Istio (https://github.com/istio/istio) under the Apache License 2.0; modified.

package test

import (
	"context"
	"os"

	"go.uber.org/atomic"
)

// SetForTest sets a variable for the duration of a test, then resets it once the test is complete.
func SetForTest[T any](t Failer, vv *T, v T) {
	old := *vv
	*vv = v
	t.Cleanup(func() {
		*vv = old
	})
}

// SetEnvForTest sets an environment variable for the duration of a test, then resets it once the test is complete.
func SetEnvForTest(t Failer, k, v string) {
	old, oldset := os.LookupEnv(k)
	if err := os.Setenv(k, v); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		if oldset {
			if err := os.Setenv(k, old); err != nil {
				t.Fatal(err)
			}
		} else {
			if err := os.Unsetenv(k); err != nil {
				t.Fatal(err)
			}
		}
	})
}

// SetAtomicBoolForTest sets a variable for the duration of a test, then resets it once the test is complete atomically.
func SetAtomicBoolForTest(t Failer, vv *atomic.Bool, v bool) {
	old := vv.Load()
	vv.Store(v)
	t.Cleanup(func() {
		vv.Store(old)
	})
}

// NewStop returns a stop channel that will automatically be closed when the test is complete
func NewStop(t Failer) chan struct{} {
	s := make(chan struct{})
	t.Cleanup(func() {
		close(s)
	})
	return s
}

// NewContext returns a context that will automatically be closed when the test is complete
func NewContext(t Failer) context.Context {
	ctx, cancel := context.WithCancel(context.Background())
	t.Cleanup(cancel)
	return ctx
}
