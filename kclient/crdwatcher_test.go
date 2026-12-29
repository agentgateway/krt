// Copyright Istio Authors. Derived from Istio (https://github.com/istio/istio) under the Apache License 2.0; modified.

package kclient_test

import (
	"testing"

	"go.uber.org/atomic"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/runtime/schema"

	"github.com/agentgateway/krt/internal/test"
	"github.com/agentgateway/krt/internal/test/kubetest"
	"github.com/agentgateway/krt/internal/test/util/assert"
	"github.com/agentgateway/krt/kclient"
	"github.com/agentgateway/krt/kclient/clienttest"
)

// gvr stands in for istio's pkg/config/schema/gvr. The CRD watcher only keys on the CRD name
// (<resource>.<group>), so these resources need not be registered with the client.
var gvr = struct {
	VirtualService, GatewayClass, ServiceAccount schema.GroupVersionResource
}{
	VirtualService: schema.GroupVersionResource{Group: "networking.istio.io", Version: "v1", Resource: "virtualservices"},
	GatewayClass:   schema.GroupVersionResource{Group: "gateway.networking.k8s.io", Version: "v1", Resource: "gatewayclasses"},
	ServiceAccount: kubetest.ServiceAccount,
}

// TestCRDWatcherRace tests for a previous bug where callbacks may be skipped if added during a handler
func TestCRDWatcherRace(t *testing.T) {
	stop := test.NewStop(t)
	c := kubetest.NewFakeClient()
	ctl := c.CrdWatcher()
	vsCalls := atomic.NewInt32(0)

	// Race callback and CRD creation
	go func() {
		if ctl.KnownOrCallback(gvr.VirtualService, func(s <-chan struct{}) {
			assert.Equal(t, s, stop)
			// Happened async
			vsCalls.Inc()
		}) {
			// Happened sync
			vsCalls.Inc()
		}
	}()
	clienttest.MakeCRD(t, c, gvr.VirtualService)
	c.RunAndWait(stop)
	assert.EventuallyEqual(t, vsCalls.Load, 1)
}

func TestCRDWatcher(t *testing.T) {
	stop := test.NewStop(t)
	c := kubetest.NewFakeClient()

	clienttest.MakeCRD(t, c, gvr.VirtualService)
	vsCalls := atomic.NewInt32(0)

	clienttest.MakeCRD(t, c, gvr.GatewayClass)

	ctl := c.CrdWatcher()
	// Created before informer runs
	assert.Equal(t, ctl.KnownOrCallback(gvr.VirtualService, func(s <-chan struct{}) {
		assert.Equal(t, s, stop)
		vsCalls.Inc()
	}), false)

	c.RunAndWait(stop)
	assert.EventuallyEqual(t, vsCalls.Load, 1)

	// created once running
	assert.Equal(t, ctl.KnownOrCallback(gvr.GatewayClass, func(s <-chan struct{}) {
		t.Fatal("callback should not be called")
	}), true)

	// Create CRD later
	saCalls := atomic.NewInt32(0)
	// When should return false
	assert.Equal(t, ctl.KnownOrCallback(gvr.ServiceAccount, func(s <-chan struct{}) {
		assert.Equal(t, s, stop)
		saCalls.Inc()
	}), false)
	clienttest.MakeCRD(t, c, gvr.ServiceAccount)
	// And call the callback when the CRD is created
	assert.EventuallyEqual(t, saCalls.Load, 1)
}

// TestCRDWatcherAccept replaces istio's TestCRDWatcherMinimumVersion and TestCRDWatcherWithUnionFilter: istio's
// gateway-api minimum-version and PILOT_IGNORE_RESOURCES filters are replaced by NewCrdWatcher's accept function.
func TestCRDWatcherAccept(t *testing.T) {
	stop := test.NewStop(t)
	c := kubetest.NewFakeClientWithoutCrdWatcher()
	c.SetCrdWatcher(kclient.NewCrdWatcher(c, func(crd *metav1.PartialObjectMetadata) bool {
		return crd.Annotations["accept"] != "false"
	}))

	clienttest.MakeCRDWithAnnotations(t, c, gvr.VirtualService, map[string]string{"accept": "false"})
	calls := atomic.NewInt32(0)
	clienttest.MakeCRD(t, c, gvr.GatewayClass)

	ctl := c.CrdWatcher()
	// Created before informer runs: not ready yet
	assert.Equal(t, ctl.KnownOrCallback(gvr.VirtualService, func(s <-chan struct{}) {
		assert.Equal(t, s, stop)
		calls.Inc()
	}), false)

	c.RunAndWait(stop)

	// Still not ready
	assert.Equal(t, calls.Load(), 0)
	assert.Equal(t, ctl.KnownOrCallback(gvr.VirtualService, func(s <-chan struct{}) {
		calls.Inc()
	}), false)
	assert.Equal(t, ctl.KnownOrCallback(gvr.GatewayClass, func(s <-chan struct{}) {
		t.Fatal("callback should not be called")
	}), true)

	// Update it to be accepted
	clienttest.MakeCRDWithAnnotations(t, c, gvr.VirtualService, map[string]string{"accept": "true"})
	assert.EventuallyEqual(t, calls.Load, 2)
}
