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

package options

import (
	"testing"

	"github.com/spf13/pflag"
)

func TestWatchNamespacesFlag(t *testing.T) {
	parse := func(args ...string) *Options {
		o := NewDefaultOptions()
		fs := pflag.NewFlagSet("test", pflag.ContinueOnError)
		o.AddFlags(fs)
		if err := fs.Parse(args); err != nil {
			t.Fatalf("Parse(%v) error = %v", args, err)
		}
		return o
	}

	t.Run("default is empty", func(t *testing.T) {
		if got := parse().WatchNamespaces; len(got) != 0 {
			t.Fatalf("WatchNamespaces = %v, want empty", got)
		}
	})

	t.Run("comma separated values", func(t *testing.T) {
		got := parse("--watch-namespaces=a,b").WatchNamespaces
		if len(got) != 2 || got[0] != "a" || got[1] != "b" {
			t.Fatalf("WatchNamespaces = %v, want [a b]", got)
		}
	})

	t.Run("repeated flags", func(t *testing.T) {
		got := parse("--watch-namespaces", "a", "--watch-namespaces", "b").WatchNamespaces
		if len(got) != 2 || got[0] != "a" || got[1] != "b" {
			t.Fatalf("WatchNamespaces = %v, want [a b]", got)
		}
	})
}
