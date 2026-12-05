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

package helper

import (
	"reflect"
	"testing"
)

func TestParseS3Keys(t *testing.T) {
	got, err := parseS3Keys(`["e2e-standalone-s3-123/a/b.parquet","e2e-standalone-s3-123/c.parquet"]`)
	if err != nil {
		t.Fatalf("parseS3Keys() error = %v", err)
	}
	want := []string{"e2e-standalone-s3-123/a/b.parquet", "e2e-standalone-s3-123/c.parquet"}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("parseS3Keys() = %v, want %v", got, want)
	}

	// An empty prefix yields the literal "null".
	got, err = parseS3Keys("null")
	if err != nil {
		t.Fatalf("parseS3Keys(\"null\") error = %v", err)
	}
	if len(got) != 0 {
		t.Fatalf("parseS3Keys(\"null\") = %v, want empty", got)
	}

	// Two keys in one JSON array must decode as two distinct entries.
	got, err = parseS3Keys(`["run/old.parquet","run/new.parquet"]`)
	if err != nil {
		t.Fatalf("parseS3Keys() error = %v", err)
	}
	if !reflect.DeepEqual(got, []string{"run/old.parquet", "run/new.parquet"}) {
		t.Fatalf("parseS3Keys() = %v, want two distinct entries", got)
	}
}

func TestFilterSSTKeys(t *testing.T) {
	// A new .parquet file after flush is counted as a new SST.
	got := FilterSSTKeys(
		[]string{"run/manifest/0.json"},
		[]string{"run/manifest/0.json", "run/data/1.parquet"},
	)
	if !reflect.DeepEqual(got, []string{"run/data/1.parquet"}) {
		t.Fatalf("FilterSSTKeys() = %v, want only the new .parquet key", got)
	}

	// Only a manifest added: no SST data, so the assertion must fail.
	got = FilterSSTKeys(
		[]string{"run/manifest/0.json"},
		[]string{"run/manifest/0.json", "run/manifest/1.json"},
	)
	if len(got) != 0 {
		t.Fatalf("FilterSSTKeys() = %v, want empty when only a manifest is added", got)
	}
}
