// Copyright 2023 Greptime Team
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

package dbconfig

import (
	"fmt"
	"reflect"

	"github.com/GreptimeTeam/greptimedb-operator/apis/v1alpha1"
	"github.com/pelletier/go-toml"
)

const (
	// TOMLMappingFieldTag is the special tag for the field in the config struct.
	// The value of the tag is the key in the toml.
	TOMLMappingFieldTag = "tomlmapping"

	// InlinedFieldTag indicates the field should be inlined.
	InlinedFieldTag = ",inline"
)

// Config is the interface for the config of greptimedb.
type Config interface {
	// Kind returns the component kind of the config.
	Kind() v1alpha1.RoleKind

	// ConfigureByCluster configures the config by the given cluster.
	ConfigureByCluster(cluster *v1alpha1.GreptimeDBCluster, roleSpec v1alpha1.RoleSpec) error

	// ConfigureByStandalone configures the config by the given standalone.
	ConfigureByStandalone(standalone *v1alpha1.GreptimeDBStandalone) error

	// GetInputConfig returns the input config.
	GetInputConfig() string

	// SetInputConfig sets the input config.
	SetInputConfig(input string) error
}

// NewFromRoleKind creates config from the role kind.
func NewFromRoleKind(kind v1alpha1.RoleKind) (Config, error) {
	switch kind {
	case v1alpha1.MetaRoleKind:
		return &MetaConfig{}, nil
	case v1alpha1.DatanodeRoleKind:
		return &DatanodeConfig{}, nil
	case v1alpha1.FrontendRoleKind:
		return &FrontendConfig{}, nil
	case v1alpha1.FlownodeRoleKind:
		return &FlownodeConfig{}, nil
	case v1alpha1.CacheServerRoleKind:
		return &CacheServerConfig{}, nil
	case v1alpha1.StandaloneRoleKind:
		return &StandaloneConfig{}, nil
	default:
		return nil, fmt.Errorf("unknown component kind: %s", kind)
	}
}

// Marshal marshals the input config to toml.
func Marshal(config Config, strategy v1alpha1.ConfigMergeStrategy) ([]byte, error) {
	tree, err := toml.Load(config.GetInputConfig())
	if err != nil {
		return nil, err
	}

	output, err := mergeConfig(tree, config, strategy)
	if err != nil {
		return nil, err
	}

	return []byte(output), nil
}

// FromCluster creates config data from the cluster CRD.
func FromCluster(cluster *v1alpha1.GreptimeDBCluster, roleSpec v1alpha1.RoleSpec) ([]byte, error) {
	cfg, err := NewFromRoleKind(roleSpec.GetRoleKind())
	if err != nil {
		return nil, err
	}

	if err := cfg.ConfigureByCluster(cluster, roleSpec); err != nil {
		return nil, err
	}

	return Marshal(cfg, cluster.Spec.ConfigMergeStrategy)
}

// FromStandalone creates config data from the standalone CRD.
func FromStandalone(standalone *v1alpha1.GreptimeDBStandalone) ([]byte, error) {
	cfg, err := NewFromRoleKind(v1alpha1.StandaloneRoleKind)
	if err != nil {
		return nil, err
	}

	if err := cfg.ConfigureByStandalone(standalone); err != nil {
		return nil, err
	}

	return Marshal(cfg, standalone.Spec.ConfigMergeStrategy)
}

func mergePluginConfig(input *toml.Tree, field reflect.Value, strategy v1alpha1.ConfigMergeStrategy) error {
	if field.Kind() != reflect.Slice || field.Type().Elem().Kind() != reflect.Map || field.Len() == 0 {
		return nil
	}

	operatorPlugins := make([]*toml.Tree, 0, field.Len())
	for i := 0; i < field.Len(); i++ {
		plugin, ok := field.Index(i).Interface().(map[string]interface{})
		if !ok {
			continue
		}
		tree, err := toml.TreeFromMap(plugin)
		if err != nil {
			return err
		}
		operatorPlugins = append(operatorPlugins, tree)
	}
	if len(operatorPlugins) == 0 {
		return nil
	}

	var existing []*toml.Tree
	switch value := input.Get("plugins").(type) {
	case []*toml.Tree:
		existing = append(existing, value...)
	case []interface{}:
		for _, item := range value {
			if tree, ok := item.(*toml.Tree); ok {
				existing = append(existing, tree)
			}
		}
	}

	if len(existing) == 0 {
		input.Set("plugins", operatorPlugins)
		return nil
	}

	for _, operatorPlugin := range operatorPlugins {
		matched := -1
		for i, existingPlugin := range existing {
			for _, key := range operatorPlugin.Keys() {
				if existingPlugin.Has(key) {
					matched = i
					break
				}
			}
			if matched >= 0 {
				break
			}
		}

		if matched == -1 {
			existing = append(existing, operatorPlugin)
			continue
		}
		mergePluginTree(existing[matched], operatorPlugin, strategy)
	}

	input.Set("plugins", existing)
	return nil
}

// mergePluginTree merges operator-generated plugin fields into an existing
// plugin table without discarding non-conflicting user or generated fields.
// Under InjectedDataFirst, user-specified fields keep priority while missing
// operator-generated fields are filled in; under OperatorFirst, operator fields
// override matching user fields.
func mergePluginTree(dst, src *toml.Tree, strategy v1alpha1.ConfigMergeStrategy) {
	for _, key := range src.Keys() {
		srcValue := src.Get(key)
		if !dst.Has(key) {
			dst.Set(key, srcValue)
			continue
		}
		dstTree, dstIsTree := dst.Get(key).(*toml.Tree)
		srcTree, srcIsTree := srcValue.(*toml.Tree)
		if strategy == v1alpha1.ConfigMergeStrategyInjectedDataFirst {
			if dstIsTree && srcIsTree {
				mergePluginTree(dstTree, srcTree, strategy)
			}
			continue
		}
		if dstIsTree && srcIsTree {
			mergePluginTree(dstTree, srcTree, strategy)
			continue
		}
		dst.Set(key, srcValue)
	}
}

// mergeConfig merges the input config data with the config struct.
// The config struct have higher priority than the input config data.
func mergeConfig(input *toml.Tree, config interface{}, strategy v1alpha1.ConfigMergeStrategy) (string, error) {
	valueOf := reflect.ValueOf(config)

	if valueOf.Kind() == reflect.Ptr {
		// Get the real value of the pointer.
		config = valueOf.Elem().Interface()
		valueOf = reflect.ValueOf(config)
	}

	if valueOf.Kind() == reflect.Struct {
		config = valueOf.Interface()
		valueOf = reflect.ValueOf(config)
	}

	// The `config` will override the `input`.
	typeOf := reflect.TypeOf(config)
	for i := 0; i < valueOf.NumField(); i++ {
		tag := typeOf.Field(i).Tag.Get(TOMLMappingFieldTag)
		if tag == "" {
			continue
		}

		if tag == "plugins" {
			if err := mergePluginConfig(input, valueOf.Field(i), strategy); err != nil {
				return "", err
			}
			continue
		}

		// If the input config has the same key as the config that generated by the operator, the value of the input config will be used.
		if input.Has(tag) && strategy == v1alpha1.ConfigMergeStrategyInjectedDataFirst {
			continue
		}

		// Handle the `,inline` field.
		if tag == InlinedFieldTag {
			_, err := mergeConfig(input, valueOf.Field(i).Interface(), strategy)
			if err != nil {
				return "", err
			}
			continue
		}

		field := valueOf.Field(i)
		switch field.Kind() {
		case reflect.Ptr:
			if !field.IsNil() {
				elem := field.Elem()
				switch elem.Kind() {
				case reflect.Uint64, reflect.Uint32, reflect.Uint16, reflect.Uint8, reflect.Uint:
					input.Set(tag, elem.Uint())
				case reflect.Int32, reflect.Int16, reflect.Int8, reflect.Int:
					input.Set(tag, elem.Int())
				case reflect.Float64, reflect.Float32:
					input.Set(tag, elem.Float())
				case reflect.String:
					input.Set(tag, elem.String())
				case reflect.Bool:
					input.Set(tag, elem.Bool())
				case reflect.Map:
					if elem.Len() > 0 {
						mapInterface := make(map[string]interface{})
						iter := elem.MapRange()
						for iter.Next() {
							k := iter.Key().String()
							v := iter.Value().Interface()
							mapInterface[k] = v
						}
						tree, err := toml.TreeFromMap(mapInterface)
						if err != nil {
							return "", err
						}
						input.Set(tag, tree)
					}
				default:
					return "", fmt.Errorf("tag '%s' with type '%s is not supported", tag, elem.Kind())
				}
			}
		case reflect.Slice:
			if field.Len() > 0 {
				// If the slice contains maps, convert each map to a *toml.Tree
				// so that go-toml renders them as [[array_of_tables]].
				if field.Type().Elem().Kind() == reflect.Map {
					trees := make([]*toml.Tree, 0, field.Len())
					for j := 0; j < field.Len(); j++ {
						elem := field.Index(j).Interface()
						tree, err := toml.TreeFromMap(elem.(map[string]interface{}))
						if err != nil {
							return "", err
						}
						trees = append(trees, tree)
					}
					input.Set(tag, trees)
				} else {
					input.Set(tag, field.Interface())
				}
			}
		case reflect.Map:
			if !field.IsNil() {
				if field.Len() > 0 {
					mapInterface := make(map[string]interface{})
					iter := field.MapRange()
					for iter.Next() {
						k := iter.Key().String()
						v := iter.Value().Interface()
						mapInterface[k] = v
					}
					tree, err := toml.TreeFromMap(mapInterface)
					if err != nil {
						return "", err
					}
					input.Set(tag, tree)
				}
			}
		default:
			return "", fmt.Errorf("field %s is not a pointer type, got %s", tag, field.Kind())
		}
	}

	return input.String(), nil
}
