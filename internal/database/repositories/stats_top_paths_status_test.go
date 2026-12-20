package repositories

import (
	"testing"
	"time"

	"loglynx/internal/database/models"

	"github.com/stretchr/testify/assert"
)

func pathHits(rows []*PathStats) map[string]int64 {
	hits := map[string]int64{}
	for _, row := range rows {
		hits[row.Path] = row.Hits
	}
	return hits
}

func TestGetTopPathsByStatus(t *testing.T) {
	db, repo := setupTestDB(t)
	now := time.Now()

	requests := []models.HTTPRequest{
		{RequestHash: "ps-1", ClientIP: "1.1.1.1", Timestamp: now.Add(-1 * time.Hour), Host: "a.example", Path: "/", StatusCode: 200},
		{RequestHash: "ps-2", ClientIP: "2.2.2.2", Timestamp: now.Add(-1 * time.Hour), Host: "a.example", Path: "/", StatusCode: 200},
		{RequestHash: "ps-3", ClientIP: "1.1.1.1", Timestamp: now.Add(-1 * time.Hour), Host: "a.example", Path: "/", StatusCode: 304},
		{RequestHash: "ps-4", ClientIP: "1.1.1.1", Timestamp: now.Add(-2 * time.Hour), Host: "a.example", Path: "/blog/", StatusCode: 200},
		{RequestHash: "ps-5", ClientIP: "1.1.1.1", Timestamp: now.Add(-2 * time.Hour), Host: "a.example", Path: "/alt.html", StatusCode: 404},
		{RequestHash: "ps-6", ClientIP: "2.2.2.2", Timestamp: now.Add(-2 * time.Hour), Host: "a.example", Path: "/alt.html", StatusCode: 404},
		{RequestHash: "ps-7", ClientIP: "1.1.1.1", Timestamp: now.Add(-3 * time.Hour), Host: "a.example", Path: "/api/form", StatusCode: 500},
		{RequestHash: "ps-8", ClientIP: "1.1.1.1", Timestamp: now.Add(-3 * time.Hour), Host: "a.example", Path: "/api/form", StatusCode: 502},
		{RequestHash: "ps-9", ClientIP: "1.1.1.1", Timestamp: now.Add(-3 * time.Hour), Host: "a.example", Path: "/api/form", StatusCode: 502},
		{RequestHash: "ps-10", ClientIP: "1.1.1.1", Timestamp: now.Add(-3 * time.Hour), Host: "b.example", Path: "/", StatusCode: 200},
		{RequestHash: "ps-11", ClientIP: "1.1.1.1", Timestamp: now.Add(-240 * time.Hour), Host: "a.example", Path: "/old", StatusCode: 200},
	}
	assert.NoError(t, db.Create(&requests).Error)
	host := []ServiceFilter{{Name: "a.example", Type: "host"}}

	t.Run("exact code", func(t *testing.T) {
		rows, err := repo.GetTopPathsByStatus(24, 10, host, nil, &PathStatusFilter{Codes: []int{200}})
		assert.NoError(t, err)
		assert.Equal(t, map[string]int64{"/": 2, "/blog/": 1}, pathHits(rows))
		assert.Equal(t, "/", rows[0].Path)
		assert.Equal(t, int64(2), rows[0].UniqueVisitors)
		assert.Zero(t, rows[0].StatusCode)
	})

	t.Run("class", func(t *testing.T) {
		rows, err := repo.GetTopPathsByStatus(24, 10, host, nil, &PathStatusFilter{Classes: []int{5}})
		assert.NoError(t, err)
		assert.Equal(t, map[string]int64{"/api/form": 3}, pathHits(rows))
	})

	t.Run("codes and classes are combined with OR", func(t *testing.T) {
		rows, err := repo.GetTopPathsByStatus(24, 10, host, nil, &PathStatusFilter{Codes: []int{404}, Classes: []int{3}})
		assert.NoError(t, err)
		assert.Equal(t, map[string]int64{"/alt.html": 2, "/": 1}, pathHits(rows))
	})

	t.Run("split by status code", func(t *testing.T) {
		rows, err := repo.GetTopPathsByStatus(24, 10, host, nil, &PathStatusFilter{Classes: []int{5}, ByStatus: true})
		assert.NoError(t, err)
		assert.Len(t, rows, 2)
		assert.Equal(t, 502, rows[0].StatusCode)
		assert.Equal(t, int64(2), rows[0].Hits)
		assert.Equal(t, 500, rows[1].StatusCode)
		assert.Equal(t, int64(1), rows[1].Hits)
	})

	t.Run("empty filter with by_status splits all codes", func(t *testing.T) {
		rows, err := repo.GetTopPathsByStatus(24, 10, host, nil, &PathStatusFilter{ByStatus: true})
		assert.NoError(t, err)
		assert.Len(t, rows, 6)
	})

	t.Run("honors limit", func(t *testing.T) {
		rows, err := repo.GetTopPathsByStatus(24, 1, host, nil, &PathStatusFilter{Codes: []int{200}})
		assert.NoError(t, err)
		assert.Len(t, rows, 1)
	})

	t.Run("honors hours", func(t *testing.T) {
		rows, err := repo.GetTopPathsByStatus(0, 10, host, nil, &PathStatusFilter{Codes: []int{200}})
		assert.NoError(t, err)
		assert.Equal(t, int64(1), pathHits(rows)["/old"])
	})

	t.Run("honors host filter", func(t *testing.T) {
		other := []ServiceFilter{{Name: "b.example", Type: "host"}}
		rows, err := repo.GetTopPathsByStatus(24, 10, other, nil, &PathStatusFilter{Codes: []int{200}})
		assert.NoError(t, err)
		assert.Equal(t, map[string]int64{"/": 1}, pathHits(rows))
	})

	t.Run("honors exclude IPs", func(t *testing.T) {
		rows, err := repo.GetTopPathsByStatus(24, 10, host, &ExcludeIPFilter{ClientIPs: []string{"1.1.1.1"}}, &PathStatusFilter{Codes: []int{200, 404}})
		assert.NoError(t, err)
		assert.Equal(t, map[string]int64{"/": 1, "/alt.html": 1}, pathHits(rows))
	})
}
