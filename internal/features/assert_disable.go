// Copyright Istio Authors. Derived from Istio (https://github.com/istio/istio) under the Apache License 2.0; modified.

//go:build !assert

package features

// EnableUnsafeAssertions replaces istio's UNSAFE_PILOT_ENABLE_RUNTIME_ASSERTIONS. It is controlled by the same
// `assert` build tag as krt.EnableAssertions.
const EnableUnsafeAssertions = false
