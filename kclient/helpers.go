// Copyright Istio Authors. Derived from Istio (https://github.com/istio/istio) under the Apache License 2.0; modified.

package kclient

import (
	kerrors "k8s.io/apimachinery/pkg/api/errors"

	"github.com/agentgateway/krt/controllers"
)

func CreateOrUpdate[T controllers.Object](c Writer[T], object T) (T, error) {
	res, err := c.Create(object)
	if kerrors.IsAlreadyExists(err) {
		// Already exist, update
		return c.Update(object)
	}
	return res, err
}
