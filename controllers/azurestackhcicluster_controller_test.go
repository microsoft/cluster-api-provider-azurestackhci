/*
Copyright 2020 The Kubernetes Authors.

Licensed under the Apache License, Version 2.0 (the "License");
you may not use this file except in compliance with the License.
You may obtain a copy of the License at

    http://www.apache.org/licenses/LICENSE-2.0

Unless required by applicable law or agreed to in writing, software
distributed under the License is distributed on an "AS IS" BASIS,
WITHOUT WARRANTIES OR CONDITIONS OF ANY KIND, either express or implied.
See the License for the specific language governing permissions and
limitations under the License.
*/

package controllers

import (
	"context"

	infrav1 "github.com/microsoft/cluster-api-provider-azurestackhci/api/v1beta2"
	"github.com/microsoft/cluster-api-provider-azurestackhci/cloud/scope"
	. "github.com/onsi/ginkgo/v2"
	. "github.com/onsi/gomega"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/client-go/kubernetes/scheme"
	clusterv1 "sigs.k8s.io/cluster-api/api/core/v1beta2"
	"sigs.k8s.io/cluster-api/util/conditions"
	"sigs.k8s.io/controller-runtime/pkg/client/fake"
	"sigs.k8s.io/controller-runtime/pkg/log"
)

var _ = Describe("AzureStackHCICluster Controller", func() {

	const (
		AzureStackHCIClusterName = "test-cluster"
		ClusterNamespace         = "default"
	)

	ctx := context.Background()

	// newScope builds a ClusterScope whose AzureStackHCICluster requests a load balancer, plus a
	// fake client seeded with the supplied AzureStackHCILoadBalancer.
	newScope := func(lb *infrav1.AzureStackHCILoadBalancer) (*scope.ClusterScope, *AzureStackHCIClusterReconciler) {
		logger := log.FromContext(ctx)

		cluster := &clusterv1.Cluster{
			ObjectMeta: metav1.ObjectMeta{Name: AzureStackHCIClusterName, Namespace: ClusterNamespace},
		}
		azureStackHCICluster := &infrav1.AzureStackHCICluster{
			ObjectMeta: metav1.ObjectMeta{Name: AzureStackHCIClusterName, Namespace: ClusterNamespace},
			Spec: infrav1.AzureStackHCIClusterSpec{
				AzureStackHCILoadBalancer: &infrav1.AzureStackHCILoadBalancerSpec{},
			},
		}

		fakeClient := fake.NewClientBuilder().WithScheme(scheme.Scheme).WithObjects(lb).Build()

		clusterScope := &scope.ClusterScope{
			Logger:               logger,
			Client:               fakeClient,
			Cluster:              cluster,
			AzureStackHCICluster: azureStackHCICluster,
			Context:              ctx,
		}

		return clusterScope, &AzureStackHCIClusterReconciler{Client: fakeClient, Recorder: fakeRecorder}
	}

	newLB := func() *infrav1.AzureStackHCILoadBalancer {
		return &infrav1.AzureStackHCILoadBalancer{
			ObjectMeta: metav1.ObjectMeta{
				Name:      AzureStackHCIClusterName + "-load-balancer",
				Namespace: ClusterNamespace,
			},
		}
	}

	Context("reconcileAzureStackHCILoadBalancer readiness gating", func() {

		// A freshly created load balancer carries no readiness condition at all. Reporting ready here
		// marked the cluster provisioned with an empty ControlPlaneEndpoint and stopped the requeue,
		// so the endpoint was only picked up on the next informer resync.
		It("should not report ready when the load balancer has no readiness condition yet", func() {
			clusterScope, reconciler := newScope(newLB())

			ready, err := reconciler.reconcileAzureStackHCILoadBalancer(clusterScope)

			Expect(err).NotTo(HaveOccurred())
			Expect(ready).To(BeFalse())
			Expect(clusterScope.AzureStackHCICluster.Spec.ControlPlaneEndpoint.Host).To(BeEmpty())
		})

		It("should not report ready when the condition is true but no address is published", func() {
			lb := newLB()
			conditions.Set(lb, metav1.Condition{
				Type:   infrav1.LoadBalancerInfrastructureReadyCondition,
				Status: metav1.ConditionTrue,
				Reason: infrav1.InfrastructureReadyReason,
			})
			clusterScope, reconciler := newScope(lb)

			ready, err := reconciler.reconcileAzureStackHCILoadBalancer(clusterScope)

			Expect(err).NotTo(HaveOccurred())
			Expect(ready).To(BeFalse())
			Expect(clusterScope.AzureStackHCICluster.Spec.ControlPlaneEndpoint.Host).To(BeEmpty())
		})

		It("should report ready and publish the endpoint once the address exists", func() {
			lb := newLB()
			conditions.Set(lb, metav1.Condition{
				Type:   infrav1.LoadBalancerInfrastructureReadyCondition,
				Status: metav1.ConditionTrue,
				Reason: infrav1.InfrastructureReadyReason,
			})
			lb.Status.Address = "10.0.0.5"
			clusterScope, reconciler := newScope(lb)

			ready, err := reconciler.reconcileAzureStackHCILoadBalancer(clusterScope)

			Expect(err).NotTo(HaveOccurred())
			Expect(ready).To(BeTrue())
			Expect(clusterScope.AzureStackHCICluster.Spec.ControlPlaneEndpoint.Host).To(Equal("10.0.0.5"))
			Expect(clusterScope.AzureStackHCICluster.Spec.ControlPlaneEndpoint.Port).To(Equal(int32(6443)))
		})

		It("should surface the load balancer reason when the condition is explicitly false", func() {
			lb := newLB()
			conditions.Set(lb, metav1.Condition{
				Type:    infrav1.LoadBalancerInfrastructureReadyCondition,
				Status:  metav1.ConditionFalse,
				Reason:  infrav1.LoadBalancerWaitingForReplicasReadyReason,
				Message: "waiting for replicas",
			})
			clusterScope, reconciler := newScope(lb)

			ready, err := reconciler.reconcileAzureStackHCILoadBalancer(clusterScope)

			Expect(err).NotTo(HaveOccurred())
			Expect(ready).To(BeFalse())
			cond := conditions.Get(clusterScope.AzureStackHCICluster, infrav1.NetworkInfrastructureReadyCondition)
			Expect(cond).NotTo(BeNil())
			Expect(cond.Reason).To(Equal(infrav1.LoadBalancerWaitingForReplicasReadyReason))
		})
	})
})
