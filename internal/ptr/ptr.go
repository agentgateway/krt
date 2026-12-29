// Copyright Istio Authors. Derived from Istio (https://github.com/istio/istio) under the Apache License 2.0; modified.

package ptr

import (
	"fmt"
)

func Empty[T any]() T {
	var empty T
	return empty
}

func TypeName[T any]() string {
	var empty T
	return fmt.Sprintf("%T", empty)
}

// Of returns a pointer to the input. In most cases, callers should just do &t. However, in some cases
// Go cannot take a pointer. For example, `ptr.Of(f())`.
func Of[T any](t T) *T {
	return &t
}

// OrEmpty returns *t if its non-nil, or else an empty T
func OrEmpty[T any](t *T) T {
	if t != nil {
		return *t
	}
	var empty T
	return empty
}
