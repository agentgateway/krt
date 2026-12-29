// Copyright Istio Authors. Derived from Istio (https://github.com/istio/istio) under the Apache License 2.0; modified.

//go:build assert

package krt

// EnableAssertions = true enables krt assertions. These typically are violations of the krt collection requirements.
// This is const to allow go's dead code elimination to optimize the conditionals out of the krt core
const EnableAssertions = true
