package handlers

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"

	"loglynx/internal/database/repositories"

	"github.com/gin-gonic/gin"
	"github.com/pterm/pterm"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/mock"
)

func TestGetTopPathsStatusFilter(t *testing.T) {
	gin.SetMode(gin.TestMode)

	mockRepo := new(MockStatsRepository)
	logger := pterm.DefaultLogger
	handler := NewDashboardHandler(mockRepo, nil, &logger)

	call := func(query string) *httptest.ResponseRecorder {
		w := httptest.NewRecorder()
		c, _ := gin.CreateTestContext(w)
		c.Request, _ = http.NewRequest("GET", "/api/v1/stats/top/paths?"+query, nil)
		handler.GetTopPaths(c)
		return w
	}

	t.Run("without status uses the unfiltered query", func(t *testing.T) {
		mockRepo.On("GetTopPaths", 24, 10, mock.Anything, mock.Anything).
			Return([]*repositories.PathStats{{Path: "/", Hits: 3}}, nil).Once()

		w := call("hours=24")

		assert.Equal(t, http.StatusOK, w.Code)
		assert.NotContains(t, w.Body.String(), "status_code")
		mockRepo.AssertExpectations(t)
	})

	t.Run("parses codes, classes and by_status", func(t *testing.T) {
		expected := &repositories.PathStatusFilter{Codes: []int{404, 410}, Classes: []int{5}, ByStatus: true}
		mockRepo.On("GetTopPathsByStatus", 168, 50, mock.Anything, mock.Anything, expected).
			Return([]*repositories.PathStats{{Path: "/api", Hits: 2, StatusCode: 502}}, nil).Once()

		w := call("status=404,5XX&status=410&by_status=true&limit=50")

		assert.Equal(t, http.StatusOK, w.Code)
		var rows []map[string]interface{}
		assert.NoError(t, json.Unmarshal(w.Body.Bytes(), &rows))
		assert.Equal(t, float64(502), rows[0]["status_code"])
		mockRepo.AssertExpectations(t)
	})

	t.Run("by_status alone splits without restricting", func(t *testing.T) {
		expected := &repositories.PathStatusFilter{ByStatus: true}
		mockRepo.On("GetTopPathsByStatus", 168, 10, mock.Anything, mock.Anything, expected).
			Return([]*repositories.PathStats{}, nil).Once()

		assert.Equal(t, http.StatusOK, call("by_status=1").Code)
		mockRepo.AssertExpectations(t)
	})

	for _, query := range []string{
		"status=abc", "status=99", "status=600", "status=6xx", "status=0xx", "status=20x",
		"by_status=vielleicht",
		"status=1,2,3,4,5,6,7,8,9,10,11,12,13,14,15,16,17,18,19,20,21",
	} {
		t.Run("rejects "+query, func(t *testing.T) {
			assert.Equal(t, http.StatusBadRequest, call(query).Code)
		})
	}
}
