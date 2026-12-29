// Copyright Istio Authors. Derived from Istio (https://github.com/istio/istio) under the Apache License 2.0; modified.

package labels

type Instance map[string]string

// SubsetOf reports whether all of the selector's key-value pairs are present.
func (i Instance) SubsetOf(that Instance) bool {
	if len(that) < len(i) {
		return false
	}

	for k, v1 := range i {
		if v2, ok := that[k]; !ok || v1 != v2 {
			return false
		}
	}
	return true
}

// Match requires a nonempty selector for service-to-workload matching.
func (i Instance) Match(that Instance) bool {
	return len(i) > 0 && i.SubsetOf(that)
}
