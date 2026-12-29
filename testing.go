// Copyright Istio Authors. Derived from Istio (https://github.com/istio/istio) under the Apache License 2.0; modified.

package krt

type TestingDummyContext struct{}

func (t TestingDummyContext) _internalHandler() {
}

func (t TestingDummyContext) registerDependency(d *dependency, s Syncer, f func(f erasedEventHandler) HandlerRegistration) {
}

func (t TestingDummyContext) name() string {
	return "testing"
}

func (t TestingDummyContext) DiscardResult() {
	panic("TestingDummyContext cannot DiscardResult")
}

var (
	_ registerDependency = TestingDummyContext{}
	_ HandlerContext     = TestingDummyContext{}
)
