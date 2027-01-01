// Copyright Project Harbor Authors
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

package policies

import (
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"

	v2client "github.com/goharbor/go-client/pkg/sdk/v2.0/client"
	"github.com/goharbor/go-client/pkg/sdk/v2.0/models"
	replicationconfig "github.com/goharbor/harbor-cli/pkg/config/replication"
	"github.com/goharbor/harbor-cli/pkg/utils"
	policycreate "github.com/goharbor/harbor-cli/pkg/views/replication/policies/create"
	"github.com/stretchr/testify/require"
	"go.yaml.in/yaml/v4"
)

func TestCreateCommandPreservesTagFiltersFromFile(t *testing.T) {
	include := replicationconfig.ReplicationFilter{Type: "tag", Value: "v*", Decoration: "matches"}
	exclude := replicationconfig.ReplicationFilter{Type: "tag", Value: "*-rc*", Decoration: "excludes"}
	tests := []struct {
		name  string
		input []replicationconfig.ReplicationFilter
		want  []*models.ReplicationFilter
	}{
		{
			name:  "include_then_exclude",
			input: []replicationconfig.ReplicationFilter{include, exclude},
			want: []*models.ReplicationFilter{
				{Type: "tag", Value: "v*", Decoration: "matches"},
				{Type: "tag", Value: "*-rc*", Decoration: "excludes"},
			},
		},
		{
			name:  "exclude_then_include",
			input: []replicationconfig.ReplicationFilter{exclude, include},
			want: []*models.ReplicationFilter{
				{Type: "tag", Value: "*-rc*", Decoration: "excludes"},
				{Type: "tag", Value: "v*", Decoration: "matches"},
			},
		},
		{
			name:  "single_filter_defaults_to_matches",
			input: []replicationconfig.ReplicationFilter{{Type: "tag", Value: "v*"}},
			want:  []*models.ReplicationFilter{{Type: "tag", Value: "v*", Decoration: "matches"}},
		},
		{name: "no_filters"},
	}
	for _, tc := range tests {
		for _, format := range []string{"yaml", "json"} {
			t.Run(format+"/"+tc.name, func(t *testing.T) {
				config := replicationconfig.PolicyConfig{Name: "release-pair", ReplicationMode: "push", TargetRegistry: "local-mirror"}
				for i := range tc.input {
					config.Filter = append(config.Filter, &tc.input[i])
				}
				marshal := json.Marshal
				if format == "yaml" {
					marshal = yaml.Marshal
				}
				data, err := marshal(config)
				require.NoError(t, err)
				path := filepath.Join(t.TempDir(), "release."+format)
				require.NoError(t, os.WriteFile(path, data, 0600))
				policy := createPolicyFromFile(t, path)
				got, err := json.Marshal(policy.Filters)
				require.NoError(t, err)
				t.Logf("outgoing policy filters: %s", got)
				if len(tc.want) == 0 {
					require.Empty(t, policy.Filters)
					return
				}
				require.Equal(t, tc.want, policy.Filters)
			})
		}
	}
}

func createPolicyFromFile(t *testing.T, path string) models.ReplicationPolicy {
	t.Helper()

	var sent models.ReplicationPolicy
	created := false
	transport := roundTripFunc(func(r *http.Request) (*http.Response, error) {
		status := http.StatusOK
		header := http.Header{"Content-Type": []string{"application/json"}}
		var body string
		switch r.Method + " " + strings.TrimPrefix(r.URL.Path, "/api/v2.0") {
		case "GET /registries":
			body = `[{"id":1,"name":"local-mirror"}]`
		case "GET /registries/1":
			body = `{"id":1,"name":"local-mirror"}`
		case "POST /replication/policies":
			if err := json.NewDecoder(r.Body).Decode(&sent); err != nil {
				return nil, err
			}
			created = true
			status = http.StatusCreated
			header.Set("Location", "/api/v2.0/replication/policies/1")
		default:
			return nil, fmt.Errorf("unexpected request: %s %s", r.Method, r.URL.Path)
		}
		return &http.Response{
			StatusCode: status,
			Header:     header,
			Body:       io.NopCloser(strings.NewReader(body)),
			Request:    r,
		}, nil
	})
	utils.ClientOnce = sync.Once{}
	utils.ClientOnce.Do(func() {})
	utils.ClientInstance = v2client.New(v2client.Config{Transport: transport})
	utils.ClientErr = nil
	t.Cleanup(func() {
		utils.ClientOnce = sync.Once{}
		utils.ClientInstance = nil
		utils.ClientErr = nil
	})

	cmd := CreateCommand()
	cmd.SetArgs([]string{"-f", path})
	require.NoError(t, cmd.Execute())
	require.True(t, created, "the create command should send a POST")
	return sent
}

func TestConvertToPolicyKeepsSingleInteractiveTagFilter(t *testing.T) {
	view := &policycreate.CreateView{TagPattern: "v*", TagFilter: "matches"}
	policy := ConvertToPolicy(view, &models.Registry{ID: 1})
	require.Equal(t, []*models.ReplicationFilter{{Type: "tag", Value: "v*", Decoration: "matches"}}, policy.Filters)
}
