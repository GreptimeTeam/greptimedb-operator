// Copyright 2024 Greptime Team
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

package v1alpha1

import (
	"context"

	ctrl "sigs.k8s.io/controller-runtime"
	logf "sigs.k8s.io/controller-runtime/pkg/log"
	"sigs.k8s.io/controller-runtime/pkg/webhook/admission"
)

// log is for logging in this package.
var greptimedbclusterlog = logf.Log.WithName("greptimedbcluster-resource")

func (r *GreptimeDBCluster) SetupWebhookWithManager(mgr ctrl.Manager) error {
	return ctrl.NewWebhookManagedBy(mgr, r).
		WithValidator(r).
		Complete()
}

// TODO(liyang): change verbs to "verbs=create;update;delete" if you want to enable deletion validation.
//+kubebuilder:webhook:path=/validate-greptime-io-v1alpha1-greptimedbcluster,mutating=false,failurePolicy=fail,sideEffects=None,groups=greptime.io,resources=greptimedbclusters,verbs=create;update,versions=v1alpha1,name=vgreptimedbcluster.kb.io,admissionReviewVersions=v1

var _ admission.Validator[*GreptimeDBCluster] = &GreptimeDBCluster{}

// ValidateCreate implements admission.Validator so a webhook will be registered for the type.
func (r *GreptimeDBCluster) ValidateCreate(_ context.Context, obj *GreptimeDBCluster) (admission.Warnings, error) {
	greptimedbclusterlog.Info("validate create", "name", obj.Name)

	if err := obj.Validate(); err != nil {
		return nil, err
	}

	return nil, nil
}

// ValidateUpdate implements admission.Validator so a webhook will be registered for the type.
func (r *GreptimeDBCluster) ValidateUpdate(_ context.Context, _, newObj *GreptimeDBCluster) (admission.Warnings, error) {
	greptimedbclusterlog.Info("validate update", "name", newObj.Name)

	if err := newObj.Validate(); err != nil {
		return nil, err
	}

	return nil, nil
}

// ValidateDelete implements admission.Validator so a webhook will be registered for the type.
func (r *GreptimeDBCluster) ValidateDelete(_ context.Context, _ *GreptimeDBCluster) (admission.Warnings, error) {
	// FIXME(liyang): Unnecessary validation when object deletion.
	return nil, nil
}
