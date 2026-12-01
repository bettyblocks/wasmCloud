package integration

import (
	"context"
	"time"

	. "github.com/onsi/ginkgo/v2"
	. "github.com/onsi/gomega"
	apierrors "k8s.io/apimachinery/pkg/api/errors"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/types"
	"k8s.io/utils/ptr"
	"sigs.k8s.io/controller-runtime/pkg/client"

	runtimev1alpha1 "go.wasmcloud.dev/runtime-operator/v2/api/runtime/v1alpha1"
)

var _ = Describe("WorkloadDeployment rolling update", func() {
	BeforeEach(registerTestHost)

	It("creates one ReplicaSet per change", func() {
		key := deploymentKey("one-per-change")
		first := deployReady(key, "example.com/once:1")

		setImage(key, "example.com/once:2")
		Eventually(settledReplicaSet(key), 30*time.Second).ShouldNot(BeElementOf("", first))

		Expect(testHost.startedWithPrefix(key.Name + "-")).To(HaveLen(2))
	})

	It("keeps the serving ReplicaSet when redeployed again before the new one is Ready", func() {
		key := deploymentKey("redeployed-twice")
		serving := deployReady(key, "example.com/rollout:1")
		release := testHost.holdImages("example.com/rollout:2", "example.com/rollout:3")
		DeferCleanup(release)

		setImage(key, "example.com/rollout:2")
		Eventually(currentReplicaSet(key)).ShouldNot(Equal(serving))
		setImage(key, "example.com/rollout:3")
		Consistently(replicaSetExists(key, serving), 2*time.Second).Should(BeTrue())

		release()
		Eventually(replicaSetExists(key, serving), 30*time.Second).Should(BeFalse())
	})
})

func registerTestHost() {
	host := &runtimev1alpha1.Host{
		ObjectMeta: metav1.ObjectMeta{Name: testHostID, Namespace: metav1.NamespaceDefault},
		HostID:     testHostID,
	}
	if err := k8sClient.Create(context.Background(), host); !apierrors.IsAlreadyExists(err) {
		Expect(err).NotTo(HaveOccurred())
	}
}

func deploymentKey(name string) types.NamespacedName {
	return types.NamespacedName{Namespace: metav1.NamespaceDefault, Name: name}
}

func deployReady(key types.NamespacedName, image string) string {
	GinkgoHelper()
	wd := &runtimev1alpha1.WorkloadDeployment{
		ObjectMeta: metav1.ObjectMeta{Name: key.Name, Namespace: key.Namespace},
		Spec: runtimev1alpha1.WorkloadDeploymentSpec{
			WorkloadReplicaSetSpec: runtimev1alpha1.WorkloadReplicaSetSpec{
				Replicas: ptr.To[int32](1),
				Template: runtimev1alpha1.WorkloadReplicaTemplate{
					Spec: runtimev1alpha1.WorkloadSpec{
						HostID:     testHostID,
						Components: []runtimev1alpha1.WorkloadComponent{{Name: "http", Image: image}},
					},
				},
			},
		},
	}
	Expect(k8sClient.Create(context.Background(), wd)).To(Succeed())
	Eventually(settledReplicaSet(key), 30*time.Second).ShouldNot(BeEmpty())
	return settledReplicaSet(key)()
}

func setImage(key types.NamespacedName, image string) {
	GinkgoHelper()
	var wd runtimev1alpha1.WorkloadDeployment
	Expect(k8sClient.Get(context.Background(), key, &wd)).To(Succeed())
	base := wd.DeepCopy()
	wd.Spec.Template.Spec.Components[0].Image = image
	Expect(k8sClient.Patch(context.Background(), &wd, client.MergeFrom(base))).To(Succeed())
}

func currentReplicaSet(key types.NamespacedName) func() string {
	return func() string {
		var wd runtimev1alpha1.WorkloadDeployment
		if k8sClient.Get(context.Background(), key, &wd) != nil || wd.Status.CurrentReplicaSet == nil {
			return ""
		}
		return wd.Status.CurrentReplicaSet.Name
	}
}

// settledReplicaSet returns the current ReplicaSet once it is Ready and the previous one is gone.
func settledReplicaSet(key types.NamespacedName) func() string {
	return func() string {
		var wd runtimev1alpha1.WorkloadDeployment
		if k8sClient.Get(context.Background(), key, &wd) != nil ||
			!wd.Status.IsAvailable() || wd.Status.PreviousReplicaSet != nil || wd.Status.CurrentReplicaSet == nil {
			return ""
		}
		return wd.Status.CurrentReplicaSet.Name
	}
}

func replicaSetExists(key types.NamespacedName, name string) func() bool {
	return func() bool {
		rs := types.NamespacedName{Namespace: key.Namespace, Name: name}
		err := k8sClient.Get(context.Background(), rs, &runtimev1alpha1.WorkloadReplicaSet{})
		return !apierrors.IsNotFound(err)
	}
}
