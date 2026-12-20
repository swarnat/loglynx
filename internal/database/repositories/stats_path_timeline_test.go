package repositories

import (
	"testing"
	"time"

	"loglynx/internal/database/models"

	"github.com/stretchr/testify/assert"
)

func sumRequests(points []*TimelineData) int64 {
	var total int64
	for _, p := range points {
		total += p.Requests
	}
	return total
}

func TestGetPathTimeline(t *testing.T) {
	db, repo := setupTestDB(t)
	now := time.Now()

	requests := []models.HTTPRequest{
		{RequestHash: "pt-1", ClientIP: "1.1.1.1", Timestamp: now.Add(-1 * time.Hour), Path: "/api/users", BackendName: "svc-a", StatusCode: 200},
		{RequestHash: "pt-2", ClientIP: "2.2.2.2", Timestamp: now.Add(-2 * time.Hour), Path: "/api/users", BackendName: "svc-b", StatusCode: 200},
		{RequestHash: "pt-3", ClientIP: "1.1.1.1", Timestamp: now.Add(-3 * time.Hour), Path: "/api/users/42", BackendName: "svc-a", StatusCode: 200},
		{RequestHash: "pt-4", ClientIP: "1.1.1.1", Timestamp: now.Add(-4 * time.Hour), Path: "/static/100%_done", BackendName: "svc-a", StatusCode: 200},
		{RequestHash: "pt-5", ClientIP: "1.1.1.1", Timestamp: now.Add(-4 * time.Hour), Path: "/static/100x", BackendName: "svc-a", StatusCode: 200},
		{RequestHash: "pt-6", ClientIP: "1.1.1.1", Timestamp: now.Add(-240 * time.Hour), Path: "/api/users", BackendName: "svc-a", StatusCode: 200},
	}
	assert.NoError(t, db.Create(&requests).Error)

	t.Run("exact match", func(t *testing.T) {
		tl, err := repo.GetPathTimeline("/api/users", PathMatchExact, 24, nil, nil)
		assert.NoError(t, err)
		assert.Equal(t, int64(2), sumRequests(tl))
	})

	t.Run("prefix match", func(t *testing.T) {
		tl, err := repo.GetPathTimeline("/api/", PathMatchPrefix, 24, nil, nil)
		assert.NoError(t, err)
		assert.Equal(t, int64(3), sumRequests(tl))
	})

	t.Run("contains match", func(t *testing.T) {
		tl, err := repo.GetPathTimeline("users", PathMatchContains, 24, nil, nil)
		assert.NoError(t, err)
		assert.Equal(t, int64(3), sumRequests(tl))
	})

	t.Run("LIKE wildcards are matched literally", func(t *testing.T) {
		tl, err := repo.GetPathTimeline("100%_", PathMatchContains, 24, nil, nil)
		assert.NoError(t, err)
		assert.Equal(t, int64(1), sumRequests(tl))
	})

	t.Run("honors hours", func(t *testing.T) {
		tl, err := repo.GetPathTimeline("/api/users", PathMatchExact, 0, nil, nil)
		assert.NoError(t, err)
		assert.Equal(t, int64(3), sumRequests(tl))
	})

	t.Run("honors service filters", func(t *testing.T) {
		filters := []ServiceFilter{{Name: "svc-a", Type: "backend_name"}}
		tl, err := repo.GetPathTimeline("/api/users", PathMatchExact, 24, filters, nil)
		assert.NoError(t, err)
		assert.Equal(t, int64(1), sumRequests(tl))
	})

	t.Run("honors exclude IPs", func(t *testing.T) {
		tl, err := repo.GetPathTimeline("/api/users", PathMatchExact, 24, nil, &ExcludeIPFilter{ClientIPs: []string{"1.1.1.1"}})
		assert.NoError(t, err)
		assert.Equal(t, int64(1), sumRequests(tl))
	})
}
