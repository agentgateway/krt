// Copyright Istio Authors. Derived from Istio (https://github.com/istio/istio) under the Apache License 2.0; modified.

package clienttest

import (
	"testing"

	corev1 "k8s.io/api/core/v1"
	networkingv1 "k8s.io/api/networking/v1"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	klabels "k8s.io/apimachinery/pkg/labels"

	"github.com/agentgateway/krt/internal/test/kubetest"
	"github.com/agentgateway/krt/internal/test/util/assert"
)

func TestDirectClient(t *testing.T) {
	kc := kubetest.NewFakeClient()
	t.Run("core", func(t *testing.T) {
		dc := NewDirectClient[*corev1.Pod, corev1.Pod, *corev1.PodList](t, kc)
		dc.Create(&corev1.Pod{ObjectMeta: metav1.ObjectMeta{Name: "x"}})
		assert.Equal(t, len(dc.List("", klabels.Everything())), 1)
	})
	// istio uses an Istio CRD (ServiceEntry) here; use a non-core registered type instead.
	t.Run("istio", func(t *testing.T) {
		dc := NewDirectClient[*networkingv1.NetworkPolicy, networkingv1.NetworkPolicy, *networkingv1.NetworkPolicyList](t, kc)
		dc.Create(&networkingv1.NetworkPolicy{ObjectMeta: metav1.ObjectMeta{Name: "x"}})
		assert.Equal(t, len(dc.List("", klabels.Everything())), 1)
	})
}
