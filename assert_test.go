// Copyright Istio Authors. Derived from Istio (https://github.com/istio/istio) under the Apache License 2.0; modified.

package krt

import "testing"

// TestAssertState logs the state of KRT test assertions. In the future we may wish to make this fail if tests are being run without strict assertions
func TestAssertState(t *testing.T) {
	state := "disabled"
	if EnableAssertions {
		state = "enabled"
	}
	t.Logf("krt test assertions are %s.", state)
}
