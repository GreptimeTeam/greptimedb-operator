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
	out := `2026-12-04 12:00:00   12345 s3://greptimedb-bucket/e2e-standalone-s3-123/a/b.parquet
2026-12-04 12:00:01       67 s3://greptimedb-bucket/e2e-standalone-s3-123/c.parquet
`
	got := parseS3Keys(out, "greptimedb-bucket", "e2e-standalone-s3-123")
	want := []string{"e2e-standalone-s3-123/a/b.parquet", "e2e-standalone-s3-123/c.parquet"}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("parseS3Keys() = %v, want %v", got, want)
	}

	if got := parseS3Keys("", "greptimedb-bucket", "x"); len(got) != 0 {
		t.Fatalf("parseS3Keys() for empty output = %v, want empty", got)
	}
}
