// SPDX-FileCopyrightText: Contributors to the Gardener project
//
// SPDX-License-Identifier: Apache-2.0

package loader

import "testing"

func TestLoadWithEmptyLegacyBastionConfig(t *testing.T) {
	for _, legacyConfig := range []string{
		"",
		"bastionConfig: null\n",
		"bastionConfig: {}\n",
		"bastionConfig:\n  imageRef:\n  flavorRef:\n",
		"bastionConfig:\n  imageRef: \"\"\n  flavorRef: \"\"\n",
	} {
		t.Run(legacyConfig, func(t *testing.T) {
			cfg, err := Load([]byte(`apiVersion: openstack.provider.extensions.config.gardener.cloud/v1alpha1
kind: ControllerConfiguration
etcd:
  storage:
    className: standard
` + legacyConfig))
			if err != nil {
				t.Fatalf("unexpected configuration error: %v", err)
			}
			if cfg.ETCD.Storage.ClassName == nil || *cfg.ETCD.Storage.ClassName != "standard" {
				t.Fatalf("expected storage class standard, got %v", cfg.ETCD.Storage.ClassName)
			}
		})
	}
}
