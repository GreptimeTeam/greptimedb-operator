// Copyright 2022 Greptime Team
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

package app

import "testing"

func TestBuildCacheOptions(t *testing.T) {
	t.Run("empty watches all namespaces", func(t *testing.T) {
		opts := buildCacheOptions(nil)
		if opts.DefaultNamespaces != nil {
			t.Fatalf("DefaultNamespaces = %v, want nil", opts.DefaultNamespaces)
		}
	})

	t.Run("multiple namespaces", func(t *testing.T) {
		opts := buildCacheOptions([]string{"a", "b"})
		if len(opts.DefaultNamespaces) != 2 {
			t.Fatalf("len(DefaultNamespaces) = %d, want 2", len(opts.DefaultNamespaces))
		}
		if _, ok := opts.DefaultNamespaces["a"]; !ok {
			t.Fatal("DefaultNamespaces is missing namespace a")
		}
		if _, ok := opts.DefaultNamespaces["b"]; !ok {
			t.Fatal("DefaultNamespaces is missing namespace b")
		}
	})

	t.Run("skips empty strings", func(t *testing.T) {
		opts := buildCacheOptions([]string{"a", "", "b"})
		if len(opts.DefaultNamespaces) != 2 {
			t.Fatalf("len(DefaultNamespaces) = %d, want 2", len(opts.DefaultNamespaces))
		}
		if _, ok := opts.DefaultNamespaces[""]; ok {
			t.Fatal("DefaultNamespaces should not contain an empty namespace")
		}
	})
}

func TestNormalizeWatchNamespaces(t *testing.T) {
	t.Run("omitted flag returns nil without error", func(t *testing.T) {
		got, err := normalizeWatchNamespaces(nil, false)
		if err != nil {
			t.Fatalf("normalizeWatchNamespaces() error = %v, want nil", err)
		}
		if got != nil {
			t.Fatalf("normalizeWatchNamespaces() = %v, want nil", got)
		}
	})

	t.Run("supplied empty value is rejected", func(t *testing.T) {
		// --watch-namespaces= (empty) and --watch-namespaces=, (only empty items)
		for _, in := range [][]string{nil, {""}, {"", ""}} {
			if _, err := normalizeWatchNamespaces(in, true); err == nil {
				t.Fatalf("normalizeWatchNamespaces(%v, true) error = nil, want error", in)
			}
		}
	})

	t.Run("trims whitespace and drops empty entries", func(t *testing.T) {
		got, err := normalizeWatchNamespaces([]string{"a", " b", "", "c "}, true)
		if err != nil {
			t.Fatalf("normalizeWatchNamespaces() error = %v, want nil", err)
		}
		want := []string{"a", "b", "c"}
		if len(got) != len(want) {
			t.Fatalf("normalizeWatchNamespaces() = %v, want %v", got, want)
		}
		for i := range want {
			if got[i] != want[i] {
				t.Fatalf("normalizeWatchNamespaces() = %v, want %v", got, want)
			}
		}
	})
}
