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
package root

import (
	"slices"
	"testing"
	"time"

	"github.com/go-openapi/strfmt"
	"github.com/goharbor/go-client/pkg/sdk/v2.0/models"
	"github.com/stretchr/testify/require"
)

func TestFollowCursor(t *testing.T) {
	start := time.Date(2026, time.December, 15, 8, 0, 0, 0, time.UTC)
	first := &models.AuditLogExt{ID: 1, OpTime: strfmt.DateTime(start)}
	second := &models.AuditLogExt{ID: 2, OpTime: strfmt.DateTime(start.Add(time.Second))}
	third := &models.AuditLogExt{ID: 3, OpTime: second.OpTime}
	fourth := &models.AuditLogExt{ID: 4, OpTime: strfmt.DateTime(start.Add(2 * time.Second))}

	type poll struct {
		page []*models.AuditLogExt
		want []int64
	}

	tests := []struct {
		name  string
		polls []poll
	}{
		{
			name: "descending pages print new events oldest first",
			polls: []poll{
				{[]*models.AuditLogExt{first}, []int64{1}},
				{[]*models.AuditLogExt{fourth, second, first}, []int64{2, 4}},
				{[]*models.AuditLogExt{fourth, second, first}, nil},
			},
		},
		{
			name: "ascending pages do not repeat events",
			polls: []poll{
				{[]*models.AuditLogExt{first, second, fourth}, []int64{1, 2, 4}},
				{[]*models.AuditLogExt{first, second, fourth}, nil},
				{[]*models.AuditLogExt{first, second, fourth}, nil},
			},
		},
		{
			name: "new event at cursor time survives alongside a newer event",
			polls: []poll{
				{[]*models.AuditLogExt{second}, []int64{2}},
				{[]*models.AuditLogExt{fourth, third, second}, []int64{3, 4}},
				{[]*models.AuditLogExt{fourth, third, second}, nil},
			},
		},
		{
			name: "retains all IDs observed at the cursor time",
			polls: []poll{
				{[]*models.AuditLogExt{third}, []int64{3}},
				{[]*models.AuditLogExt{third, second}, []int64{2}},
				{[]*models.AuditLogExt{second, third}, nil},
			},
		},
		{
			name: "orders equal timestamps by ID and emits duplicate IDs once",
			polls: []poll{
				{[]*models.AuditLogExt{third, second, third, first}, []int64{1, 2, 3}},
			},
		},
		{
			name: "empty and older pages do not move the cursor backward",
			polls: []poll{
				{nil, nil},
				{[]*models.AuditLogExt{second}, []int64{2}},
				{nil, nil},
				{[]*models.AuditLogExt{first}, nil},
				{[]*models.AuditLogExt{second, first}, nil},
				{[]*models.AuditLogExt{fourth}, []int64{4}},
			},
		},
		{
			name: "ignores entries without a timestamp",
			polls: []poll{
				{[]*models.AuditLogExt{nil, {ID: 5}, first}, []int64{1}},
			},
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			var cursor followCursor
			for i, poll := range tt.polls {
				original := slices.Clone(poll.page)
				var ids []int64
				for _, entry := range cursor.selectNew(poll.page) {
					ids = append(ids, entry.ID)
				}
				require.Equal(t, poll.want, ids, "poll %d", i+1)
				require.Equal(t, original, poll.page, "poll %d must preserve the response order", i+1)
			}
		})
	}
}
