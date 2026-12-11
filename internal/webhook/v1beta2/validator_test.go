// Copyright The Cryostat Authors.
//
// Licensed under the Apache License, Version 2.0 (the "License");
// you may not use this file except in compliance with the License.
// You may obtain a copy of the License at
//
// http://www.apache.org/licenses/LICENSE-2.0
//
// Unless required by applicable law or agreed to in writing, software
// distributed under the License is distributed on an "AS IS" BASIS,
// WITHOUT WARRANTIES OR CONDITIONS OF ANY KIND, either express or implied.
// See the License for the specific language governing permissions and
// limitations under the License.

package webhook_test

import (
	"fmt"
	"strconv"

	operatorv1beta2 "github.com/cryostatio/cryostat-operator/api/v1beta2"
	"github.com/cryostatio/cryostat-operator/internal/controller/model"
	"github.com/cryostatio/cryostat-operator/internal/test"
	webhooktests "github.com/cryostatio/cryostat-operator/internal/webhook/test"
	webhook "github.com/cryostatio/cryostat-operator/internal/webhook/v1beta2"
	. "github.com/onsi/ginkgo/v2"
	. "github.com/onsi/gomega"

	corev1 "k8s.io/api/core/v1"
	kerrors "k8s.io/apimachinery/pkg/api/errors"
	"k8s.io/client-go/rest"
	ctrlclient "sigs.k8s.io/controller-runtime/pkg/client"
	logf "sigs.k8s.io/controller-runtime/pkg/log"
	"sigs.k8s.io/controller-runtime/pkg/log/zap"
)

type validatorTestInput struct {
	client ctrlclient.Client
	objs   []ctrlclient.Object
	*webhooktests.WebhookTestResources
}

var _ = Describe("CryostatValidator", func() {
	var t *validatorTestInput
	var otherNS string
	count := 0

	namespaceWithSuffix := func(name string) string {
		return name + "-validator-" + strconv.Itoa(count)
	}

	BeforeEach(func() {
		ns := namespaceWithSuffix("test")
		otherNS = namespaceWithSuffix("other")
		t = &validatorTestInput{
			WebhookTestResources: &webhooktests.WebhookTestResources{
				TestResources: &test.TestResources{
					Name:      "cryostat",
					Namespace: ns,
					TargetNamespaces: []string{
						ns, otherNS,
					},
				},
			},
		}
		t.objs = []ctrlclient.Object{
			t.NewNamespace(), t.NewOtherNamespace(otherNS),
		}
	})

	JustBeforeEach(func() {
		logger := zap.New()
		logf.SetLogger(logger)

		t.client = k8sClient
		for _, obj := range t.objs {
			err := t.client.Create(ctx, obj)
			Expect(err).ToNot(HaveOccurred())
		}
	})

	JustAfterEach(func() {
		for _, obj := range t.objs {
			err := ctrlclient.IgnoreNotFound(t.client.Delete(ctx, obj))
			Expect(err).ToNot(HaveOccurred())
		}
	})

	AfterEach(func() {
		count++
	})

	Context("authorized user", func() {
		var cr *model.CryostatInstance

		BeforeEach(func() {
			cr = t.NewCryostat()
		})

		Context("creates a Cryostat", func() {
			It("should allow the request", func() {
				err := t.client.Create(ctx, cr.Object)
				Expect(err).ToNot(HaveOccurred())
			})
		})

		Context("updates a Cryostat", func() {
			BeforeEach(func() {
				t.objs = append(t.objs, cr.Object)
			})

			It("should allow the request", func() {
				err := t.client.Update(ctx, cr.Object)
				Expect(err).ToNot(HaveOccurred())
			})
		})

		Context("deletes a Cryostat", func() {
			BeforeEach(func() {
				t.objs = append(t.objs, cr.Object)
			})

			It("should allow the request", func() {
				err := t.client.Delete(ctx, cr.Object)
				Expect(err).ToNot(HaveOccurred())
			})
		})

		Context("creates a Cryostat with invalid trusted certificate entries", func() {
			BeforeEach(func() {
				cr.Spec.TrustedCertSecrets = []operatorv1beta2.CertificateSecret{
					{},
				}
			})

			It("should reject an entry without a secret or config map", func() {
				err := t.client.Create(ctx, cr.Object)
				expectErrInvalidTrustedCertEntry(err)
			})
		})

		Context("creates a Cryostat with ambiguous trusted certificate entries", func() {
			BeforeEach(func() {
				cr.Spec.TrustedCertSecrets = []operatorv1beta2.CertificateSecret{
					{
						SecretName:    "test-secret",
						ConfigMapName: "test-configmap",
					},
				}
			})

			It("should reject an entry with both a secret and config map", func() {
				err := t.client.Create(ctx, cr.Object)
				expectErrInvalidTrustedCertEntry(err)
			})
		})

		Context("creates a Cryostat with invalid rbacPermissions keys", func() {
			BeforeEach(func() {
				cr.Spec.AuthorizationOptions = &operatorv1beta2.AuthorizationOptions{
					RBACPermissions: map[string]string{
						"UPPERCASE:read": "pods:get",
					},
				}
			})

			It("should reject a key with uppercase letters", func() {
				err := t.client.Create(ctx, cr.Object)
				expectErrInvalidRBACPermissionKey(err)
			})
		})

		Context("creates a Cryostat with invalid rbacPermissions values", func() {
			BeforeEach(func() {
				cr.Spec.AuthorizationOptions = &operatorv1beta2.AuthorizationOptions{
					RBACPermissions: map[string]string{
						"recordings:read": "Pods:Get",
					},
				}
			})

			It("should reject a value with uppercase letters", func() {
				err := t.client.Create(ctx, cr.Object)
				expectErrInvalidRBACPermissionValue(err)
			})
		})

		Context("creates a Cryostat with a rbacPermissions key missing colon", func() {
			BeforeEach(func() {
				cr.Spec.AuthorizationOptions = &operatorv1beta2.AuthorizationOptions{
					RBACPermissions: map[string]string{
						"recordings": "pods:get",
					},
				}
			})

			It("should reject a key without a colon separator", func() {
				err := t.client.Create(ctx, cr.Object)
				expectErrInvalidRBACPermissionKey(err)
			})
		})

		Context("creates a Cryostat with invalid rbacDefaultPermissions", func() {
			BeforeEach(func() {
				invalidVal := "Pods/Exec:Create"
				cr.Spec.AuthorizationOptions = &operatorv1beta2.AuthorizationOptions{
					RBACDefaultPermissions: &operatorv1beta2.RBACDefaultPermissions{
						DefaultReadPermission: &invalidVal,
					},
				}
			})

			It("should reject a default permission with uppercase letters", func() {
				err := t.client.Create(ctx, cr.Object)
				expectErrInvalidRBACDefault(err, "defaultReadPermission")
			})
		})

		Context("creates a Cryostat with an invalid clientCacheExpireAfterAccess duration", func() {
			BeforeEach(func() {
				badDur := "5minutes"
				cr.Spec.AuthorizationOptions = &operatorv1beta2.AuthorizationOptions{
					RBACCacheOptions: &operatorv1beta2.RBACCacheOptions{
						ClientCacheExpireAfterAccess: &badDur,
					},
				}
			})

			It("should reject a duration that Go cannot parse", func() {
				err := t.client.Create(ctx, cr.Object)
				expectErrInvalidDuration(err, "clientCacheExpireAfterAccess")
			})
		})

		Context("creates a Cryostat with an invalid decisionCacheTTL duration", func() {
			BeforeEach(func() {
				badDur := "2hours"
				cr.Spec.AuthorizationOptions = &operatorv1beta2.AuthorizationOptions{
					RBACCacheOptions: &operatorv1beta2.RBACCacheOptions{
						DecisionCacheTTL: &badDur,
					},
				}
			})

			It("should reject a duration that Go cannot parse", func() {
				err := t.client.Create(ctx, cr.Object)
				expectErrInvalidDuration(err, "decisionCacheTTL")
			})
		})

		Context("creates a Cryostat with valid rbacPermissions", func() {
			BeforeEach(func() {
				cr.Spec.AuthorizationOptions = &operatorv1beta2.AuthorizationOptions{
					RBACPermissions: map[string]string{
						"activerecordings:read":   "pods:get",
						"activerecordings:create": "pods/exec:create",
					},
				}
			})

			It("should allow valid permission entries", func() {
				err := t.client.Create(ctx, cr.Object)
				Expect(err).ToNot(HaveOccurred())
			})
		})

		Context("creates a Cryostat with valid cache duration strings", func() {
			BeforeEach(func() {
				expiry := "5m"
				ttl := "1m30s"
				cr.Spec.AuthorizationOptions = &operatorv1beta2.AuthorizationOptions{
					RBACCacheOptions: &operatorv1beta2.RBACCacheOptions{
						ClientCacheExpireAfterAccess: &expiry,
						DecisionCacheTTL:             &ttl,
					},
				}
			})

			It("should allow valid Go duration strings", func() {
				err := t.client.Create(ctx, cr.Object)
				Expect(err).ToNot(HaveOccurred())
			})
		})
	})

	Context("unauthorized user", func() {
		var cr *model.CryostatInstance
		var sa *corev1.ServiceAccount
		var saClient ctrlclient.Client

		BeforeEach(func() {
			cr = t.NewCryostat()
			sa = t.NewWebhookTestServiceAccount()
			t.objs = append(t.objs,
				sa,
				t.NewWebhookTestRole(t.Namespace),
				t.NewWebhookTestRoleBinding(t.Namespace),
			)
		})

		JustBeforeEach(func() {
			config := rest.CopyConfig(cfg)
			config.Impersonate = rest.ImpersonationConfig{
				UserName: fmt.Sprintf("system:serviceaccount:%s:%s", sa.Namespace, sa.Name),
			}
			client, err := ctrlclient.New(config, ctrlclient.Options{Scheme: k8sScheme})
			Expect(err).ToNot(HaveOccurred())
			saClient = client
		})

		Context("creates a Cryostat", func() {
			It("should deny the request", func() {
				err := saClient.Create(ctx, cr.Object)
				Expect(err).To((HaveOccurred()))
				expectErrNotPermitted(err, "create", otherNS)
			})
		})

		Context("updates a Cryostat", func() {
			BeforeEach(func() {
				t.objs = append(t.objs, cr.Object)
			})

			It("should deny the request", func() {
				err := saClient.Update(ctx, cr.Object)
				Expect(err).To((HaveOccurred()))
				expectErrNotPermitted(err, "update", otherNS)
			})
		})

		Context("deletes a Cryostat", func() {
			BeforeEach(func() {
				t.objs = append(t.objs, cr.Object)
			})

			It("should allow the request", func() {
				err := saClient.Delete(ctx, cr.Object)
				Expect(err).ToNot(HaveOccurred())
			})
		})

		Context("updates a Cryostat that is being deleted", func() {
			BeforeEach(func() {
				// A finalizer keeps the object present after it is marked for
				// deletion, allowing an update to be issued while the deletion
				// timestamp is set (e.g. finalizer removal during an uninstall).
				cr.Object.SetFinalizers([]string{"operator.cryostat.io/cryostat.finalizer"})
				t.objs = append(t.objs, cr.Object)
			})

			JustBeforeEach(func() {
				err := t.client.Delete(ctx, cr.Object)
				Expect(err).ToNot(HaveOccurred())
				err = t.client.Get(ctx, ctrlclient.ObjectKeyFromObject(cr.Object), cr.Object)
				Expect(err).ToNot(HaveOccurred())
				Expect(cr.Object.GetDeletionTimestamp()).ToNot(BeNil())
			})

			JustAfterEach(func() {
				// Remove the finalizer so the object can be garbage collected.
				err := t.client.Get(ctx, ctrlclient.ObjectKeyFromObject(cr.Object), cr.Object)
				if err == nil {
					cr.Object.SetFinalizers(nil)
					Expect(t.client.Update(ctx, cr.Object)).To(Succeed())
				}
			})

			It("should allow a metadata-only update even without create permissions", func() {
				err := saClient.Update(ctx, cr.Object)
				Expect(err).ToNot(HaveOccurred())
			})

			It("should still validate the spec on a spec change during deletion", func() {
				cryostat, ok := cr.Object.(*operatorv1beta2.Cryostat)
				Expect(ok).To(BeTrue())
				// Attempt to widen the target namespaces while the CR is being
				// deleted; this must not bypass validation.
				cryostat.Spec.TargetNamespaces = append(cryostat.Spec.TargetNamespaces,
					namespaceWithSuffix("unauthorized"))

				err := saClient.Update(ctx, cr.Object)
				Expect(err).To(HaveOccurred())
				// Validation runs again; the SA lacks create permission in
				// otherNS (the first unauthorized target namespace), so the
				// update is rejected.
				expectErrNotPermitted(err, "update", otherNS)
			})
		})
	})

	Context("user sets a custom Route host (externalHost)", func() {
		var cr *model.CryostatInstance
		var sa *corev1.ServiceAccount
		var saClient ctrlclient.Client
		host := "custom.example.com"

		BeforeEach(func() {
			cr = t.NewCryostat()
			// Narrow the target namespaces to the single namespace the test SA
			// is authorized in, so the targetNamespaces check passes and only
			// the custom-host check can cause a denial.
			cr.Spec.TargetNamespaces = []string{t.Namespace}
			cr.Spec.NetworkOptions = &operatorv1beta2.NetworkConfigurationList{
				CoreConfig: &operatorv1beta2.NetworkConfiguration{
					ExternalHost: &host,
				},
			}
			sa = t.NewWebhookTestServiceAccount()
			t.objs = append(t.objs,
				sa,
				t.NewWebhookTestRoleBinding(t.Namespace),
			)
		})

		JustBeforeEach(func() {
			config := rest.CopyConfig(cfg)
			config.Impersonate = rest.ImpersonationConfig{
				UserName: fmt.Sprintf("system:serviceaccount:%s:%s", sa.Namespace, sa.Name),
			}
			client, err := ctrlclient.New(config, ctrlclient.Options{Scheme: k8sScheme})
			Expect(err).ToNot(HaveOccurred())
			saClient = client
		})

		Context("without routes/custom-host permission", func() {
			BeforeEach(func() {
				t.objs = append(t.objs, t.NewWebhookTestRole(t.Namespace))
			})

			It("should deny the request", func() {
				err := saClient.Create(ctx, cr.Object)
				Expect(err).To(HaveOccurred())
				expectErrCustomHostNotPermitted(err, "create", t.Namespace)
			})
		})

		Context("with routes/custom-host permission", func() {
			BeforeEach(func() {
				t.objs = append(t.objs, t.NewWebhookTestRoleWithCustomHost(t.Namespace))
			})

			It("should allow the request", func() {
				err := saClient.Create(ctx, cr.Object)
				Expect(err).ToNot(HaveOccurred())
			})
		})
	})

})

func expectErrCustomHostNotPermitted(actual error, op string, namespace string) {
	expectedErr := webhook.NewErrCustomHostNotPermitted(op, namespace)
	Expect(kerrors.IsForbidden(actual)).To(BeTrue(), "expected Forbidden API error")
	Expect(actual.Error()).To(ContainSubstring(expectedErr.Error()))
}

func expectErrNotPermitted(actual error, op string, namespace string) {
	expectedErr := webhook.NewErrNotPermitted(op, namespace)
	Expect(kerrors.IsForbidden(actual)).To(BeTrue(), "expected Forbidden API error")
	Expect(actual.Error()).To(ContainSubstring(expectedErr.Error()))
}

func expectErrInvalidTrustedCertEntry(actual error) {
	Expect(kerrors.IsInvalid(actual)).To(BeTrue(), "expected Invalid API error")
	Expect(actual.Error()).To(ContainSubstring("spec.trustedCertSecrets[0]"))
	Expect(actual.Error()).To(ContainSubstring("exactly one of secretName or configMapName must be specified"))
}

func expectErrInvalidRBACPermissionKey(actual error) {
	Expect(kerrors.IsInvalid(actual)).To(BeTrue(), "expected Invalid API error")
	Expect(actual.Error()).To(ContainSubstring("spec.authorizationOptions.rbacPermissions"))
	Expect(actual.Error()).To(ContainSubstring("key must use the form"))
}

func expectErrInvalidRBACPermissionValue(actual error) {
	Expect(kerrors.IsInvalid(actual)).To(BeTrue(), "expected Invalid API error")
	Expect(actual.Error()).To(ContainSubstring("spec.authorizationOptions.rbacPermissions"))
	Expect(actual.Error()).To(ContainSubstring("value must use the form"))
}

func expectErrInvalidRBACDefault(actual error, fieldName string) {
	Expect(kerrors.IsInvalid(actual)).To(BeTrue(), "expected Invalid API error")
	Expect(actual.Error()).To(ContainSubstring("spec.authorizationOptions.rbacDefaultPermissions." + fieldName))
}

func expectErrInvalidDuration(actual error, fieldName string) {
	Expect(kerrors.IsInvalid(actual)).To(BeTrue(), "expected Invalid API error")
	Expect(actual.Error()).To(ContainSubstring("spec.authorizationOptions.rbacCacheOptions." + fieldName))
}
